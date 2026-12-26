package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// ErrNeedsAccess says the command did not run, because it turned out to need
// more than the sandbox gives. AccessQuestion then has the question.
var ErrNeedsAccess = errors.New("the command needs the user's yes to run outside the sandbox")

// systemTool finds a program that only root can change; tests replace it.
var systemTool = sandbox.SystemTool

// shellPlace is where a command runs.
type shellPlace int

const (
	// onHost is today's shell, with the user's access.
	onHost shellPlace = iota
	// asCheck runs a host check (ps, ss) with system programs and a clean
	// environment.
	asCheck
	// inBox, withNetwork and asGit run in the sandbox.
	inBox
	withNetwork
	asGit
)

// boxScratch is the scratch folder in the sandbox.
const boxScratch = "/tmp/scratch"

// networkRules keep the model from asking for a network that it does not need.
const networkRules = "Never test whether the network works. " +
	"A server needs no network when one command starts it, calls it on localhost and stops it. "

const boxDescription = " Commands run in a sandbox without network and without the user's home; localhost has only what the same command started. " + networkRules +
	"Only changes to files of the approved plan reach the project. Other changed files stay in the sandbox: later run_shell calls see them, " +
	"read_file and the other tools do not, and the user decides about them when the turn ends. " +
	"If a command cannot work without the network or without something outside the project, set \"needs\"; the user is asked every time. " +
	"To commit, run git as a command of its own."

const tryFirstDescription = " Commands run in a sandbox without network and without the user's home; localhost has only what the same command started. " + networkRules +
	"What they change, and what write_file and edit_file change, waits in the sandbox: every tool sees it, and the user decides about it when the turn ends. " +
	"If a command cannot work without the network or without something outside the project, set \"needs\"; the user is asked every time. A command with network does not see what waits, except the files you name in \"files\": to add a dependency, name the manifest and the lock file that wait. " +
	"Git commands that write work only before the first change, as a command of their own."

// processRules say what a command can see of the machine.
const processRules = " A command of only ps, pgrep, ss or lsof, also with | grep, looks at the user's machine. In every other command they see only the sandbox, and pkill, kill, killall and fuser always do: " +
	"never say that you saw or stopped a program of the user or a started app with them. The user stops a started app with Stop on the page or /apps stop."

const boxNeeds = `"needs":{"type":"string","enum":["network","host"],"description":"Only when the command cannot work without it. network: internet or localhost. host: files, services or keys outside the project. The user is asked, so never use it only to try."},"files":{"type":"array","items":{"type":"string"},"description":"Only with needs network: the changed files that wait in the sandbox and that this command must see or change, such as package.json and package-lock.json, or a folder for all below it. The user sees their diffs. An empty list says that it needs none."},`

// place decides where the command runs and what the user must be asked.
func (t *shellTool) place(a *shellAction, needs string, files []string) error {
	b := t.box
	if needs != "" && needs != "network" && needs != "host" {
		return errors.New(`tools: run_shell: needs must be "network" or "host"`)
	}
	a.box = b
	if b.Off() {
		a.ask = "No sandbox on this machine: " + b.Reason + ". This command runs with your full access to files and network."
		a.access = interaction.Access{Host: true, NoSandbox: true, Why: b.Reason}
		return nil
	}
	if err := t.checkGit(a); err != nil {
		return err
	}
	why := ""
	if programs, ok := safety.HostCheck(a.cmd); ok && needs == "" {
		if b.BoxOnly {
			return errors.New("run_shell: sub-agents run inside a sandbox and cannot see the machine's processes, ports or services; leave this to the lead")
		}
		if missing := notSystem(programs); missing == "" {
			a.place = asCheck
			return nil
		} else {
			why = missing + " is not a system program"
		}
	}
	if why == "" {
		why = t.hostReason(a, needs)
	}
	switch network := needs == "network" || safety.NeedsNetwork(a.cmd); {
	case why != "" && b.BoxOnly:
		return fmt.Errorf("run_shell: sub-agents cannot run outside the sandbox: %s", why)
	case why != "":
		if err := noFiles(files); err != nil {
			return err
		}
		a.askHost(why)
		if b.TryFirst {
			c, err := b.Changes(context.Background())
			if err != nil {
				return fmt.Errorf("tools: run_shell: %w", err)
			}
			a.unseen = len(c.List)
		}
		if a.cwd == boxScratch {
			dir, err := t.scratch.Dir()
			if err != nil {
				return fmt.Errorf("tools: run_shell: scratch directory: %w", err)
			}
			a.cwd = dir
		}
	case network && b.BoxOnly:
		return errors.New("run_shell: sub-agents have no network in the shell; use web_fetch or leave this to the lead")
	case network:
		// Also when something of the turn's own work could run in it.
		_, a.noEnv = safety.PlainInstall(a.cmd)
		if err := t.lend(a, files); err != nil {
			return err
		}
		a.place, a.unseen = withNetwork, len(a.lending.Unseen)+len(a.lending.Downloads)
		a.ask = "This command gets the whole network, including localhost. It can send the project's files out." + a.lending.title()
		a.access = interaction.Access{Network: true}
		more := func(sentence string) {
			a.ask += " " + sentence
			a.access.Notes = append(a.access.Notes, sentence)
		}
		if text := a.lending.newLocks(); text != "" {
			more(text)
		}
		if git, ok := safety.PlainGit(a.cmd); ok && a.cwd != boxScratch && safety.RemoteGit(git) {
			a.git = git
			more(interaction.RealGit)
		}
		if a.install = t.plainInstall(a); a.install != nil {
			more(t.coversInstall(a))
		}
		if text := t.envFiles(a); text != "" {
			more(text)
		}
		if b.Desktop {
			more("This kernel cannot close your desktop to it, so it could also type into your other windows.")
		}
	default:
		a.place = inBox
		if a.kind != ReadOnly {
			if git, ok := safety.PlainGit(a.cmd); ok {
				a.place, a.git = asGit, git
			}
		}
	}
	return nil
}

// envFiles says what a command with network finds where the project keeps its
// keys, or "".
func (t *shellTool) envFiles(a *shellAction) string {
	const most = 4
	names := safety.EnvFiles(t.guard.Root())
	for p := range a.lent {
		if safety.IsEnvFile(path.Base(p)) && !slices.Contains(names, p) {
			names = append(names, p)
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return ""
	}
	n := len(names)
	for i, name := range names {
		names[i] = sandbox.ShownName(name)
	}
	list := strings.Join(names, ", ")
	if n > most {
		list = strings.Join(names[:most], ", ") + fmt.Sprintf(" and %d more", n-most)
	}
	switch {
	case !a.noEnv:
		return "It can read " + list + "."
	case n == 1:
		return interaction.NoEnvFiles + list + ": it finds an empty file there."
	}
	return interaction.NoEnvFiles + list + ": it finds empty files there."
}

// plainInstall says what the command installs when it is one plain install, or
// nil. It is not plain when something of this turn's own work could run in it:
// its author could then put anything into the installed packages.
func (t *shellTool) plainInstall(a *shellAction) *sandbox.PlainInstall {
	in, ok := safety.PlainInstall(a.cmd)
	dir := t.projectDir(a)
	if !ok || dir == "" {
		return nil
	}
	for _, f := range a.lending.Files {
		runs := f.Scripts != ""
		if path.Base(f.Path) == "package.json" {
			runs = !f.Deleted && safety.RunsOnInstall(f.After) // no other script of it runs
		}
		if runs {
			return nil
		}
	}
	wrote := t.box.Wrote()
	for _, rel := range wrote {
		if safety.SteersInstall(rel) {
			return nil
		}
	}
	for at := dir; len(wrote) > 0; at = path.Dir(at) {
		text, err := os.ReadFile(filepath.Join(t.guard.Root(), at, "package.json"))
		if err == nil && safety.RunsOnInstall(text) || err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if at == "." {
			break
		}
	}
	return &sandbox.PlainInstall{Text: strings.TrimSpace(a.cmd), Dir: a.cwd, Folders: in.Folders, Locks: in.Locks, Again: in.Again}
}

// coversInstall says how the last question will show what the command installs.
func (t *shellTool) coversInstall(a *shellAction) string {
	var dirs []string
	for at := t.projectDir(a); ; at = path.Dir(at) {
		for _, name := range a.install.Folders {
			dirs = append(dirs, path.Join(at, name))
		}
		if at == "." {
			break
		}
	}
	tracked := repo.Tracked(context.Background(), t.guard.Root(), dirs)
	for _, d := range dirs {
		if tracked[d] {
			return "Git tracks files in " + sandbox.ShownName(d) + ", so the end of this turn shows what it changes there file by file."
		}
	}
	return interaction.InstallWaits
}

// checkGit refuses git commands that write while changes wait in a try-first
// turn: git sees the project without them, so a commit would miss them and a
// checkout could turn them into conflicts.
func (t *shellTool) checkGit(a *shellAction) error {
	if !t.box.TryFirst || a.cwd == boxScratch || !safety.WritesGit(a.cmd) {
		return nil
	}
	if _, plain := safety.PlainGit(a.cmd); !plain {
		return errors.New("run_shell: refused: run a git command that writes as a command of its own, with plain words and no pipe, variable or $(...)")
	}
	c, err := t.box.Changes(context.Background())
	if err != nil {
		return fmt.Errorf("tools: run_shell: %w", err)
	}
	if len(c.List) == 0 {
		return nil
	}
	return errors.New("run_shell: refused: changes wait in the sandbox, and git does not see them. Finish the work first; the user can ask for the commit in the next message. Read-only git commands work")
}

func (a *shellAction) askHost(why string) {
	a.place = onHost
	a.ask = "This command runs outside the sandbox: " + why + ". It has your full access to files and network."
	a.access = interaction.Access{Host: true, Why: why}
}

// hostReason says why the sandbox cannot run the command, or "".
func (t *shellTool) hostReason(a *shellAction, needs string) string {
	home, _ := os.UserHomeDir()
	if a.cwd != boxScratch && !within(t.guard.Root(), a.cwd) {
		return "it runs in " + safety.DisplayRoots([]string{a.cwd}, home) + ", outside the project"
	}
	if p := t.guard.OutsidePath(a.cmd, a.cwd); p != "" {
		return "it uses " + safety.DisplayRoots([]string{p}, home) + ", outside the project"
	}
	if name := safety.NeedsHost(a.cmd); name != "" {
		return name + " works with your services or keys"
	}
	if t.box.GitHost != "" && a.kind != ReadOnly {
		if git, ok := safety.PlainGit(a.cmd); ok && makesCommit(git) {
			return t.box.GitHost
		}
	}
	if needs == "host" {
		return "the model asks for something outside the project"
	}
	return ""
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && filepath.IsLocal(rel)
}

func makesCommit(git [][]string) bool {
	for _, args := range git {
		switch args[0] {
		case "commit", "merge", "cherry-pick", "revert", "tag":
			return true
		}
	}
	return false
}

func notSystem(programs []string) string {
	for _, p := range append([]string{"bash"}, programs...) {
		if systemTool(p) == "" {
			return p
		}
	}
	return ""
}

// AccessQuestion is what the user must agree to before Run, or "".
func (a *shellAction) AccessQuestion() string { return a.ask }

// Access are the facts of AccessQuestion.
func (a *shellAction) Access() interaction.Access { return a.access }

// ShellRun says where a command ran, so that the last check of a turn can run
// again.
type ShellRun struct {
	// Place is InSandbox, WithNetwork or OnHost.
	Place     string
	Line, Dir string
	// Folder is where the command started; Line goes there from Dir.
	Folder string
	// Scratch says that Folder is the scratch folder, not in the project.
	Scratch bool
	// Unseen counts the files that waited in the sandbox and that the command
	// could not see. Saw are those that it got with network.
	Unseen int
	Saw    []string
}

const (
	InSandbox   = "sandbox"
	WithNetwork = "network"
	OnHost      = "host"
)

// Ran is where the command runs.
func (a *shellAction) Ran() ShellRun {
	r := ShellRun{Place: OnHost, Folder: a.cwd, Scratch: a.cwd == boxScratch, Unseen: a.unseen}
	for _, f := range a.lending.Packages {
		r.Saw = append(r.Saw, f.Path+"/")
	}
	for _, f := range a.lending.Files {
		r.Saw = append(r.Saw, f.Path)
	}
	switch a.place {
	case inBox, asGit:
		r.Place = InSandbox
	case withNetwork:
		r.Place = WithNetwork
	}
	if a.guard != nil {
		r.Line, r.Dir = a.boxLine(), a.guard.Base()
	}
	return r
}

// Waits reports that the command only changes the sandbox, and that the user
// decides about it at the end of the turn.
func (a *shellAction) Waits() bool { return a.place == inBox && a.box.TryFirst }

// Offline reports a command without any network, so a failed connection says
// nothing about the service.
func (a *shellAction) Offline() bool { return a.place == inBox || a.place == asGit }

// Boxed reports that the command's changes wait for staging.Box.Keep.
func (a *shellAction) Boxed() bool { return a.place >= inBox }

// AccessKey tells the same command with other rights, or after the layer was
// lost, apart. So does another choice of waiting files.
func (a *shellAction) AccessKey() string {
	key := fmt.Sprint(int(a.place), a.box.Drops())
	if len(a.lent) == 0 {
		return key
	}
	sum := sha256.New()
	for _, rel := range slices.Sorted(maps.Keys(a.lent)) {
		fmt.Fprintf(sum, "%s\x00%s\x00", rel, a.lent[rel])
	}
	return key + hex.EncodeToString(sum.Sum(nil))
}

// start runs the command and returns its exit code.
func (a *shellAction) start(ctx context.Context, out io.Writer) (int, error) {
	switch a.place {
	case inBox, withNetwork:
		dir := a.guard.Base()
		if a.git != nil {
			dir = a.cwd // no shell changes to it
		}
		o, err := a.box.Run(ctx, sandbox.Command{Line: a.boxLine(), Shown: a.cmd, Dir: dir, Network: a.place == withNetwork, Lend: a.lent, Git: a.git, Install: a.install, NoEnvFiles: a.noEnv, ReadOnly: a.kind == ReadOnly, Out: out})
		a.replaced = o.Replaced
		return o.ExitCode, err
	case asGit:
		dir := a.cwd
		if dir == boxScratch {
			return 0, errors.New("git needs a folder of the project")
		}
		o, err := a.box.RunGit(ctx, sandbox.GitCommand{Args: a.git, Dir: dir, Out: out})
		return o.ExitCode, err
	}
	cmd := exec.CommandContext(ctx, "bash", "-o", "pipefail", "-c", a.cmd)
	cmd.Env = a.hostEnv()
	if a.place == asCheck {
		cmd = exec.CommandContext(ctx, systemTool("bash"), "--noprofile", "--norc", "-o", "pipefail", "-c", a.cmd)
		cmd.Env = checkEnv(os.Environ())
	}
	cmd.Dir = a.cwd
	cmd.Stdin = nil
	prepareProcessGroup(cmd)
	cmd.WaitDelay = a.waitDelay
	cmd.Stdout = out
	cmd.Stderr = out
	job, runErr := a.limits.Start(ctx, cmd, limits.Host)
	var none *limits.NoRoom
	if errors.As(runErr, &none) {
		return -1, runErr // also when it waited for its turn until the time was over
	}
	if runErr == nil {
		runErr = cmd.Wait()
	}
	// F14: the call owns its process group. A child started with "&" must not
	// outlive the call, so the leftover group is terminated and reaped here,
	// before the result (and its captured output) is produced.
	terminateProcessGroup(cmd)
	if stop := job.End(); stop != nil && runErr != nil && ctx.Err() == nil {
		return -1, stop
	}
	var ee *exec.ExitError
	if runErr != nil && !errors.As(runErr, &ee) && ctx.Err() == nil {
		return -1, runErr
	}
	return exitCode(runErr), nil
}

// checkEnv holds nothing that can change which program runs.
func checkEnv(environ []string) []string {
	env := []string{"PATH=/usr/bin:/bin", "HOME=/", "PAGER=cat", "SYSTEMD_PAGER=cat"}
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if name == "LANG" || strings.HasPrefix(name, "LC_") || name == "XDG_RUNTIME_DIR" {
			env = append(env, kv)
		}
	}
	return env
}

// boxLine changes to the command's folder inside the box, where it can exist
// although the project does not have it yet.
func (a *shellAction) boxLine() string {
	switch a.cwd {
	case a.guard.Base():
		return a.cmd
	case boxScratch:
		return "mkdir -p " + boxScratch + " && cd " + boxScratch + "; " + a.cmd
	}
	dir := shellQuote(a.cwd)
	return "cd " + dir + " 2>/dev/null || { echo " + shellQuote("cwd does not exist: "+a.cwd+a.scratchHint) + " >&2; exit 1; }; " + a.cmd
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// boxError turns an error of the sandbox into the tool result.
func (a *shellAction) boxError(err error, code int, output string) (Result, error) {
	if errors.Is(err, sandbox.ErrGitNeedsHost) {
		a.askHost("git cannot do this in the sandbox (" + strings.TrimPrefix(err.Error(), sandbox.ErrGitNeedsHost.Error()+": ") + ")")
		return Result{}, ErrNeedsAccess
	}
	msg := strings.TrimPrefix(err.Error(), "sandbox: ")
	text := "the command failed in the sandbox: " + msg
	if errors.Is(err, sandbox.ErrDrafts) {
		text = msg + ". It ran with network and could not see them, so nothing it wrote was taken and the waiting files are as before. " +
			"If it must change them, name them in \"files\"; the user is asked again. Or run it without network."
		if output != "" {
			text += "\n" + output
		}
		return Result{Output: text, IsError: true, Meta: msg, ErrorLine: msg, ExitCode: &code, Dropped: true}, nil
	}
	if errors.Is(err, sandbox.ErrMoved) {
		text = errLent(err)
	}
	if output != "" {
		text += "\n" + output
	}
	return Result{Output: text, IsError: true, Meta: msg, ErrorLine: msg}, nil
}

// processNote says that a program for processes and ports saw only the sandbox.
func (a *shellAction) processNote() string {
	name := safety.AsksForProcesses(a.cmd)
	if name == "" || a.place == withNetwork && (name == "ss" || name == "lsof" || name == "fuser") {
		return "" // with network it sees the ports of the machine
	}
	note := "\nnote: " + name + " saw only this command's sandbox, not the user's machine or a started app. Do not say that it found or stopped anything there."
	if _, looks := safety.HostCheck(name); looks && !a.box.BoxOnly {
		note += " To look at the machine, run " + name + " as a command of its own."
	}
	return note
}

// settingsNote says why a command did not find the remotes of the project.
func (a *shellAction) settingsNote() string {
	if a.git != nil || !safety.AsksForRemotes(a.cmd) {
		return ""
	}
	note := "\nnote: the sandbox leaves out the remotes and most settings of the project's git, because they can hold passwords. Do not say that the project has none."
	if !a.box.BoxOnly {
		note += " git fetch, pull, push and ls-remote find the remotes when each is a command of its own with \"needs\": \"network\"."
	}
	return note
}

var offlineSigns = []string{
	"could not resolve host", "temporary failure in name resolution", "name or service not known", "network is unreachable", "enotfound", "eai_again",
	"getaddrinfo", "no address associated with hostname", "connection refused", "econnrefused", "could not connect to server", "failed to connect to", "server misbehaving",
}

// OfflineNote starts the note under a command that failed without network.
const OfflineNote = "note: this command had no network, not even localhost"

// offlineNote tells the model why a connection failed.
func (a *shellAction) offlineNote(output string) string {
	low := strings.ToLower(output)
	for _, sign := range offlineSigns {
		if !strings.Contains(low, sign) {
			continue
		}
		if safety.CallsOwnServer(a.cmd) {
			return "\nnote: this command had no network, but it can call a server that it started itself on localhost. Read the server's output: it can have failed or need more time to start."
		}
		if a.box.BoxOnly {
			return "\nnote: the sandbox has no network, not even localhost."
		}
		return "\n" + OfflineNote + ". If it needs one, call run_shell again with \"needs\": \"network\". The user is asked."
	}
	return ""
}
