package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

var ErrLookupMutating = errors.New("lookup can only run read-only commands")

type shellTool struct {
	guard          *safety.Guard
	extra          []string
	out            io.Writer
	readOnlyOnly   bool
	docsTask       bool
	displayLines   int
	defaultTimeout time.Duration
	maxTimeout     time.Duration
	waitDelay      time.Duration
	quiet          Quiet
	config         configPort
	scratch        *Scratch
	// box is the turn's sandbox. nil runs commands on the host.
	box *staging.Box
	// session is where stops at the memory limit are counted. limits is nil for
	// the limit of the process.
	session string
	limits  *limits.Group
}

func (t *shellTool) setConfig(p configPort) {
	t.config = p
	t.extra = p.classifierExtra(t.extra)
}

func newShell(g *safety.Guard, out io.Writer, readOnlyOnly, docsTask bool) *shellTool {
	return newShellLimit(g, out, readOnlyOnly, docsTask, 0)
}

func newShellLimit(g *safety.Guard, out io.Writer, readOnlyOnly, docsTask bool, displayLines int) *shellTool {
	b := config.Builtin()
	return &shellTool{
		guard: g, out: out, readOnlyOnly: readOnlyOnly, docsTask: docsTask, displayLines: displayLines,
		defaultTimeout: b.ShellDefaultTimeout(),
		maxTimeout:     b.ShellMaxTimeout(),
		waitDelay:      b.ShellWaitDelay(),
	}
}

func (t *shellTool) withExtraSensitive(extra []string) *shellTool {
	t.extra = extra
	return t
}

func (t *shellTool) withLimits(def, max, wait time.Duration) *shellTool {
	if t == nil {
		return nil
	}
	if def > 0 {
		t.defaultTimeout = def
	}
	if max > 0 {
		t.maxTimeout = max
	}
	if wait > 0 {
		t.waitDelay = wait
	}
	return t
}

func (t *shellTool) Spec() llm.ToolSpec {
	boxed, needs := "", ""
	if t.box != nil && !t.box.Off() {
		boxed = boxDescription
		if t.box.TryFirst {
			boxed = tryFirstDescription
		}
		if !t.box.BoxOnly {
			boxed += processRules
			needs = boxNeeds
		}
	}
	return llm.ToolSpec{
		Type: "function",
		Function: llm.FunctionSpec{
			Name: "run_shell",
			Description: "Run a bash command in a fresh process. Non-interactive only. " +
				"Each call is a new process; do not use cd; set the cwd argument instead (relative to the current directory). " +
				"Never start servers or watchers. " +
				"When a command may hang, such as an endless loop that you want to reproduce, set timeout_sec to 20. " +
				"For throwaway files (smoke tests, temporary venvs, downloads) use cwd \"scratch\": a per-turn temporary directory outside the project, for run_shell only, removed when the turn ends. " +
				"Avoid recursive listings (ls -R, find without -maxdepth, tree) over dependency dirs like node_modules, .git, dist, vendor." + boxed,
			Parameters: WithDescription(fmt.Sprintf(`{"type":"object","properties":{"cmd":{"type":"string","description":"Bash command to execute."},"cwd":{"type":"string","description":"Working directory relative to the current directory, or \"scratch\" for the per-turn temporary directory. Defaults to the current directory."},%s"timeout_sec":{"type":"integer","description":"Timeout in seconds. Default %d, maximum %d."}},"required":["cmd"]}`, needs, int(t.defaultTimeout/time.Second), int(t.maxTimeout/time.Second))),
		},
	}
}

type shellArgs struct {
	Described
	Cmd string `json:"cmd"`
	// Command is the same field under the name some models emit; it is accepted
	// as an alias so a model's argument naming never becomes a decoder error.
	Command    string `json:"command"`
	Cwd        string `json:"cwd"`
	TimeoutSec int    `json:"timeout_sec"`
	// Needs is "network" or "host": what the command cannot work without.
	Needs string `json:"needs"`
	// Files are the waiting files that a command with network gets. nil says
	// that the model did not name any, an empty list that none is needed.
	Files []string `json:"files"`
}

type shellAction struct {
	guard        *safety.Guard
	cmd          string
	cwd          string
	createCwd    bool
	timeout      time.Duration
	waitDelay    time.Duration
	out          io.Writer
	kind         ActionKind
	displayLines int
	quiet        Quiet
	sensitive    string
	scratchHint  string
	box          *staging.Box
	place        shellPlace
	// ask is what the user must agree to first, or "", and access its facts.
	ask    string
	access interaction.Access
	git    [][]string
	// lending is what the question says about the waiting files, and lent maps
	// those the command gets to the version in the question.
	lending Lending
	lent    map[string]string
	// install is set when the command is one plain install.
	install *sandbox.PlainInstall
	// noEnv says that the command does not see the files with keys.
	noEnv bool
	// unseen counts the waiting files that the command does not see.
	unseen int
	// replaced are files in the sandbox that this command did not see and
	// wrote again.
	replaced []string
	session  string
	limits   *limits.Group
}

var reCD = regexp.MustCompile(`(^|[;&|(]\s*)cd(\s|$)`)

// rewriteLeadingCD turns a leading "cd DIR && rest" or "cd DIR; rest" into
// cwd=DIR and the remaining command. Other cd uses stay in the command.
func rewriteLeadingCD(cmd, cwd string) (string, string, bool) {
	s := strings.TrimLeft(cmd, " \t\n")
	if len(s) < 3 || !strings.HasPrefix(s, "cd") || (s[2] != ' ' && s[2] != '\t') {
		return cmd, cwd, false
	}
	i := 2
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	dir, next, ok := takeShellWord(s, i)
	if !ok || dir == "" || strings.HasPrefix(dir, "-") {
		return cmd, cwd, false
	}
	for next < len(s) && (s[next] == ' ' || s[next] == '\t') {
		next++
	}
	if next >= len(s) {
		return cmd, cwd, false
	}
	var sep int
	switch {
	case strings.HasPrefix(s[next:], "&&"):
		sep = 2
	case s[next] == ';':
		sep = 1
	default:
		return cmd, cwd, false
	}
	rest := strings.TrimSpace(s[next+sep:])
	if rest == "" {
		return cmd, cwd, false
	}
	base := strings.TrimSpace(cwd)
	if base == "" || base == "." {
		cwd = dir
	} else if filepath.IsAbs(dir) || strings.HasPrefix(dir, "~") {
		cwd = dir
	} else {
		cwd = filepath.Join(base, dir)
	}
	return rest, cwd, true
}

// rewriteLeadingMkdir turns a leading "mkdir [-p] DIR && rest" or
// "mkdir [-p] DIR; rest" into cwd=DIR for the rest, but only when DIR resolves
// inside a named or plan root. The directory is created before the rest runs.
func rewriteLeadingMkdir(cmd, cwd string, guard *safety.Guard) (string, string, bool) {
	s := strings.TrimLeft(cmd, " \t\n")
	if !strings.HasPrefix(s, "mkdir ") && !strings.HasPrefix(s, "mkdir\t") {
		return cmd, cwd, false
	}
	i := 5
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	word, next, ok := takeShellWord(s, i)
	for ok && strings.HasPrefix(word, "-") {
		for next < len(s) && (s[next] == ' ' || s[next] == '\t') {
			next++
		}
		word, next, ok = takeShellWord(s, next)
	}
	dir := word
	if !ok || dir == "" || strings.HasPrefix(dir, "-") {
		return cmd, cwd, false
	}
	for next < len(s) && (s[next] == ' ' || s[next] == '\t') {
		next++
	}
	if next >= len(s) {
		return cmd, cwd, false
	}
	sep := 0
	switch {
	case strings.HasPrefix(s[next:], "&&"):
		sep = 2
	case s[next] == ';':
		sep = 1
	default:
		return cmd, cwd, false
	}
	rest := strings.TrimSpace(s[next+sep:])
	if rest == "" {
		return cmd, cwd, false
	}
	base := strings.TrimSpace(cwd)
	if base == "" || base == "." {
		base = guard.Base()
	}
	target := dir
	if strings.HasPrefix(target, "~") {
		home, _ := os.UserHomeDir()
		if home == "" {
			return cmd, cwd, false
		}
		target = filepath.Join(home, strings.TrimPrefix(target, "~"))
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(base, target)
	}
	resolved, err := guard.ResolvePath(target)
	if err != nil || !guard.InsideExtra(resolved) {
		return cmd, cwd, false
	}
	return rest, resolved, true
}

func takeShellWord(s string, i int) (string, int, bool) {
	if i >= len(s) {
		return "", i, false
	}
	if s[i] == '\'' || s[i] == '"' {
		q := s[i]
		j := i + 1
		for j < len(s) && s[j] != q {
			j++
		}
		if j >= len(s) {
			return "", i, false
		}
		return s[i+1 : j], j + 1, true
	}
	j := i
	for j < len(s) && s[j] != ' ' && s[j] != '\t' && s[j] != ';' && s[j] != '&' && s[j] != '|' && s[j] != '\n' {
		j++
	}
	if j == i {
		return "", i, false
	}
	return s[i:j], j, true
}

var shellQuietFor = time.Second

func (t *shellTool) Prepare(rawArgs string) (Action, error) {
	var args shellArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode run_shell: %w", err)
	}
	cmd := strings.TrimSpace(args.Cmd)
	if cmd == "" {
		cmd = strings.TrimSpace(args.Command)
	}
	if cmd == "" {
		return nil, errors.New("tools: run_shell: cmd is required")
	}
	if rewritten, dir, ok := rewriteLeadingCD(cmd, args.Cwd); ok {
		cmd = rewritten
		args.Cwd = dir
	}
	createCwd := false
	if t.guard != nil {
		if rest, dir, ok := rewriteLeadingMkdir(cmd, args.Cwd, t.guard); ok {
			cmd = rest
			args.Cwd = dir
			createCwd = true
			// The mkdir rewrite created the named/plan root, so a following
			// "cd <same root> && rest" is the same target.
			if rewritten, cdDir, ok := rewriteLeadingCD(cmd, args.Cwd); ok {
				cmd = rewritten
				args.Cwd = cdDir
			}
		}
	}
	if reCD.MatchString(cmd) {
		return nil, errors.New("do not use cd; set the cwd argument instead (relative to the current directory)")
	}
	if err := t.guard.CheckCommand(cmd); err != nil {
		return nil, err
	}
	if blocksExport(cmd) {
		return nil, errors.New("use the export_doc tool for diagrams and PDF/HTML export")
	}
	ro := safety.IsReadOnlyCommand(cmd)
	if t.readOnlyOnly && !ro {
		return nil, ErrLookupMutating
	}
	if t.docsTask && !ro && docsBlockedCmd(cmd) {
		return nil, errors.New(DocsSourceReject)
	}
	kind := Mutating
	if ro {
		kind = ReadOnly
	}
	cwd := args.Cwd
	if cwd == "" {
		cwd = "."
	}
	// pathGuard checks the command's paths: the project guard, plus the
	// scratch directory when the command runs there (shell only).
	pathGuard := t.guard
	var resolved string
	if strings.TrimSpace(cwd) == ScratchCwd && t.scratch != nil && t.guard != nil {
		dir := boxScratch
		if t.box.Off() {
			var err error
			if dir, err = t.scratch.Dir(); err != nil {
				return nil, fmt.Errorf("tools: run_shell: scratch directory: %w", err)
			}
		}
		resolved = dir
		pathGuard = t.guard.WithRoots(dir)
	} else {
		var err error
		resolved, err = t.guard.ResolvePath(cwd)
		if err != nil {
			var denied *safety.DeniedError
			if errors.As(err, &denied) {
				if denied.Detail != "" {
					cwd = denied.Detail
				}
				return nil, fmt.Errorf("cwd outside the project: %s%s", cwd, t.scratchHint())
			}
			return nil, err
		}
	}
	if ro && t.guard.UnresolvedReads(cmd, resolved) {
		// The path is only known once the shell runs, so the user decides.
		if t.readOnlyOnly {
			return nil, ErrLookupMutating
		}
		kind = Mutating
	}
	never, sensitive := shellSensitive(t.guard, cmd, resolved, t.extra)
	if never {
		return nil, fmt.Errorf("tools: run_shell: %s", sensitive)
	}
	if err := pathGuard.CheckCommandPaths(cmd, resolved); err != nil {
		var denied *safety.DeniedError
		if t.scratch != nil && errors.As(err, &denied) && denied.Rule == "escape" {
			// The word can be code or an address in quotes. Without a way on, models try again.
			return nil, fmt.Errorf("%w\n%s", err, pathHint)
		}
		return nil, err
	}
	if name, ok := t.config.shellProtected(cmd); ok {
		return nil, fmt.Errorf("tools: run_shell: %s is protected: %s", name, config.ProtectedRefusal)
	}
	sec := args.TimeoutSec
	if sec == 0 {
		sec = int(t.defaultTimeout / time.Second)
	}
	maxSec := int(t.maxTimeout / time.Second)
	if sec < 1 || sec > maxSec {
		return nil, fmt.Errorf("tools: run_shell: timeout_sec must be between 1 and %d", maxSec)
	}
	a := &shellAction{guard: t.guard, cmd: cmd, cwd: resolved, createCwd: createCwd, timeout: time.Duration(sec) * time.Second, waitDelay: t.waitDelay, out: t.out, kind: kind, displayLines: t.displayLines, quiet: t.quiet, sensitive: sensitive, scratchHint: t.scratchHint(), session: t.session, limits: t.memory()}
	a.box = t.box
	if err := a.refuseThird(); err != nil {
		return nil, err
	}
	if t.box != nil && t.guard != nil {
		if err := t.place(a, args.Needs, args.Files); err != nil {
			return nil, err
		}
	}
	if a.place == onHost {
		if name := safety.NamesGitSettings(cmd, a.cwd); name != "" {
			return nil, fmt.Errorf("tools: run_shell: refused: %s can hold passwords of the user. Read it with read_file, which leaves them out", name)
		}
	}
	return a, nil
}

// pathHint says how to go on after a command was refused for a path.
const pathHint = `A command may name only paths in the project, and each word that begins with / or ../ counts as one, also in code in quotes or in an address. Write such code into a file with write_file, such as scratch/try.mjs, and run the file. For a temporary folder use "$(mktemp -d)" in the same command.`

// scratchHint points a cwd error at the scratch directory when the turn has one.
func (t *shellTool) scratchHint() string {
	if t == nil || t.scratch == nil {
		return ""
	}
	return `; for throwaway files use cwd "scratch" (a temporary directory outside the project)`
}

func (a *shellAction) Summary() string { return "run: " + CommandHeadline(a.cmd) }
func (a *shellAction) Preview() string {
	preview := ""
	if shown := displayCommandPaths(a.guard, a.cmd); shown != a.cmd {
		preview = shown
	}
	if strings.Count(strings.TrimRight(a.cmd, "\n"), "\n") != 0 {
		preview = a.cmd
	}
	if note := installNoteFor(a.cmd); note != "" {
		if preview == "" {
			return note
		}
		return preview + "\n" + note
	}
	return preview
}
func (a *shellAction) Kind() ActionKind { return a.kind }

// SensitiveReason is non-empty when this command writes a code-running path of
// the project. In the sandbox the file itself is asked about, with its diff,
// before it is copied.
func (a *shellAction) SensitiveReason() string {
	if a.Boxed() {
		return ""
	}
	return a.sensitive
}
func (a *shellAction) PlanCommand() string { return a.cmd }

// EffectiveCwd is the resolved directory the command will run in, including a
// rewritten leading cd. The core uses it to resolve a target for the
// run-after-write question.
func (a *shellAction) EffectiveCwd() string { return a.cwd }

// hostEnv is the environment of a command on the host.
func (a *shellAction) hostEnv() []string {
	env := append(scrubEnv(os.Environ()),
		"CI=1",
		"npm_config_yes=true",
		"GIT_TERMINAL_PROMPT=0",
		"DEBIAN_FRONTEND=noninteractive",
		"PAGER=cat",
		"GIT_PAGER=cat",
	)
	if a.guard != nil {
		// $OLDPWD is the directory the cwd is relative to, as a real "cd" (or
		// the rewritten leading "cd DIR &&") leaves it; the OLDPWD Konsolai
		// inherited from its own shell names an unrelated directory.
		env = append(env, "OLDPWD="+a.guard.Base())
	}
	return env
}

func (a *shellAction) Run(ctx context.Context) (Result, error) {
	if !a.Boxed() {
		if a.createCwd {
			if err := os.MkdirAll(a.cwd, 0o755); err != nil {
				return Result{Output: err.Error(), IsError: true, Meta: err.Error()}, nil
			}
		}
		if fi, err := os.Stat(a.cwd); err != nil || !fi.IsDir() {
			msg := fmt.Sprintf("cwd does not exist: %s%s", a.cwd, a.scratchHint)
			if err != nil && !os.IsNotExist(err) {
				msg = err.Error()
			}
			return Result{Output: msg, IsError: true, Meta: msg}, nil
		}
	}

	live := func(ctx context.Context) io.Writer {
		return io.MultiWriter(liveOutputWriters(ctx, []io.Writer{a.out})...)
	}
	if a.limits != nil {
		wait, stop := context.WithTimeout(ctx, a.timeout)
		err := a.limits.Turn(wait, func() { fmt.Fprintln(live(ctx), limits.Waiting) })
		stop()
		if r, ok := a.limited(err, live(ctx), "", 0); ok {
			return r, nil
		}
		if err != nil {
			return Result{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	var cap Capture
	lim := NewLineLimiterN(a.out, a.displayLines)
	quiet := DefaultQuiet
	if a.quiet != nil {
		quiet = a.quiet
	}
	sink := quiet("running", shellQuietFor)
	defer sink.Stop()
	// The historical capture and live display writers come first and in this
	// order, so the captured Result.Output is byte-identical to before; a live
	// output callback (web page) sits after them and only observes.
	var tests safety.TestScan
	mw := io.MultiWriter(liveOutputWriters(ctx, []io.Writer{sink.Tee(lim), &cap, &tests})...)

	code, runErr := a.start(ctx, mw)
	lim.Flush()
	hidden := lim.Hidden()
	var none *limits.NoRoom
	if ctx.Err() == nil || errors.As(runErr, &none) {
		if r, ok := a.limited(runErr, live(ctx), cap.String(), hidden); ok {
			return r, nil
		}
	}
	a.noteWrite()
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			sec := int(a.timeout.Seconds())
			if a.Boxed() {
				code = -1
			}
			lost := ""
			if errors.Is(runErr, sandbox.ErrDrafts) {
				lost = "it would also have overwritten files that wait in the sandbox, so nothing it wrote was taken\n"
			}
			return Result{
				Output:      fmt.Sprintf("timed out after %ds\nexit_code: %d\n%s%s", sec, code, lost, redact.String(cap.String())),
				IsError:     true,
				Meta:        fmt.Sprintf("timed out %ds", sec),
				HiddenLines: hidden,
				ExitCode:    &code,
				Dropped:     lost != "",
				ErrorLine:   shellErrorLine(cap.String(), fmt.Sprintf("timed out after %ds", sec)),
			}, nil
		}
		return Result{}, ctx.Err()
	}
	if runErr != nil {
		if a.Boxed() {
			return a.boxError(runErr, code, redact.String(cap.String()))
		}
		return Result{}, fmt.Errorf("tools: run_shell: %w", runErr)
	}
	errorLine := ""
	if code != 0 {
		errorLine = shellErrorLine(cap.String(), fmt.Sprintf("exit %d", code))
	}
	if code == 141 {
		if cut, ok := pipelineCutBy(a.cmd); ok {
			return Result{
				Output:      fmt.Sprintf("exit_code: 141\n%s", redact.String(cap.String())),
				IsError:     false,
				Meta:        fmt.Sprintf("exit 141 (output cut by %s)", cut),
				HiddenLines: hidden,
				ExitCode:    &code,
				ErrorLine:   errorLine,
			}, nil
		}
	}
	note := ""
	if code != 0 && a.Offline() {
		note = a.offlineNote(cap.String())
	}
	if a.Boxed() {
		note += a.processNote() + a.settingsNote()
	}
	if len(a.replaced) > 0 {
		note += "\nnote: this command replaced files in the sandbox that it did not see: " + draftNames(a.replaced)
	}
	cut := tests.Cut(safety.ReadCheck(a.cmd).Tail)
	return Result{
		Output:      fmt.Sprintf("exit_code: %d\n%s%s", code, redact.String(cap.String()), note),
		IsError:     code != 0,
		Meta:        fmt.Sprintf("exit %d", code),
		HiddenLines: hidden,
		ExitCode:    &code,
		NoTests:     tests.None() && !cut,
		Cut:         cut,
		ErrorLine:   errorLine,
	}, nil
}

// shellErrorLine is the first non-empty output line of a failed call (or the
// fallback summary), capped for display. Secrets are masked first: a cut one no
// longer looks like one.
func shellErrorLine(output, fallback string) string {
	for _, line := range strings.Split(redact.String(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "exit_code:") {
			continue
		}
		runes := []rune(line)
		if len(runes) > 200 {
			line = string(runes[:199]) + "…"
		}
		return line
	}
	return fallback
}

// CommandHeadline is the first line of cmd, plus "(+N lines)" when multi-line.
func CommandHeadline(cmd string) string {
	lines := strings.Split(strings.TrimRight(cmd, "\n"), "\n")
	if len(lines) <= 1 {
		return cmd
	}
	return lines[0] + fmt.Sprintf(" (+%d lines)", len(lines)-1)
}

func pipelineCutBy(cmd string) (string, bool) {
	segs := safety.SplitSegments(cmd)
	if len(segs) < 2 {
		return "", false
	}
	last := strings.TrimSpace(segs[len(segs)-1])
	bin := safety.SegmentBinary(last)
	fields := strings.Fields(last)
	switch bin {
	case "head", "less":
		return bin, true
	case "tail":
		if hasDashFlag(fields, "-n") {
			return bin, true
		}
	case "grep":
		if hasDashFlag(fields, "-m") {
			return bin, true
		}
	case "sed":
		if sedNPrint(fields) {
			return bin, true
		}
	}
	return "", false
}

func hasDashFlag(fields []string, flag string) bool {
	for _, f := range fields {
		if f == flag || strings.HasPrefix(f, flag) {
			return true
		}
	}
	return false
}

func sedNPrint(fields []string) bool {
	sawN := false
	for _, f := range fields[1:] {
		if strings.HasPrefix(f, "-n") {
			sawN = true
			continue
		}
		if !sawN {
			continue
		}
		t := strings.Trim(f, `'"`)
		if len(t) < 2 || t[len(t)-1] != 'p' {
			continue
		}
		ok := true
		for _, c := range t[:len(t)-1] {
			if c < '0' || c > '9' {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

var exportBins = map[string]bool{
	"mmdc": true, "pandoc": true, "typst": true, "wkhtmltopdf": true, "weasyprint": true,
}

var browserBins = map[string]bool{
	"chromium": true, "chrome": true, "google-chrome": true, "google-chrome-stable": true, "firefox": true,
}

func docsBlockedCmd(cmd string) bool {
	for _, p := range []string{"go run", "go build", "node ", "npx ", "python", "tsx ", "internal/docrender"} {
		if strings.Contains(cmd, p) {
			return true
		}
	}
	return false
}

func blocksExport(cmd string) bool {
	for _, seg := range safety.SplitSegments(cmd) {
		bin := safety.SegmentBinary(seg)
		if exportBins[bin] {
			return true
		}
		if browserBins[bin] && (strings.Contains(seg, "--headless") || strings.Contains(seg, "--print-to-pdf")) {
			return true
		}
	}
	return false
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

// scrubEnv copies the parent environment without the app's own variables and
// the secret-shaped ones, so a shell command cannot print a token or the
// database URL. PATH, HOME and the language settings stay.
func scrubEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, ok := strings.Cut(kv, "=")
		if !ok || scrubEnvName(name) {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func scrubEnvName(name string) bool {
	up := strings.ToUpper(name)
	if strings.HasPrefix(up, "KONSOLAI_") {
		return true
	}
	switch {
	case strings.HasSuffix(up, "_TOKEN"), strings.HasSuffix(up, "_SECRET"),
		strings.HasSuffix(up, "_PASSWORD"), strings.HasSuffix(up, "_PASSWD"),
		strings.HasSuffix(up, "_KEY"), strings.HasSuffix(up, "_CREDENTIAL"),
		strings.HasSuffix(up, "_CREDENTIALS"), strings.HasSuffix(up, "_DSN"),
		strings.Contains(up, "API_KEY"), strings.Contains(up, "APIKEY"),
		strings.Contains(up, "PRIVATE_KEY"), strings.Contains(up, "ACCESS_KEY"),
		up == "DATABASE_URL", up == "PGPASSWORD":
		return true
	}
	return false
}
