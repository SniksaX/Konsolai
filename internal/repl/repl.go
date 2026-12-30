package repl

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/banner"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/shellmode"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/reeflective/readline"
	"golang.org/x/term"
)

type Config struct {
	Runner  *turn.Runner
	Env     *commands.Env
	Reg     *commands.Registry
	Reader  LineReader
	Version string
	Model   string
	Out     io.Writer
	Err     io.Writer
	Trace   bool
	Pastes  *PasteStore
	// Notice is one line for the first prompt. What was printed before Run is
	// gone when it clears the terminal.
	Notice string
}

type session struct {
	mu         sync.Mutex
	id         string
	cwd        string
	yes        bool
	trace      bool
	down       bool
	ctxPct     int
	showCtx    bool
	shell      bool
	pastes     *PasteStore
	mode       *shellmode.Session
	welcome    *welcomeState
	resumeIdle bool
	pinRows    int
	regionOn   bool
	cancel     context.CancelFunc
	// toldAtStart says that the start screen shows what the probes find.
	toldAtStart bool
	warns       []string
}

// nlWriter tracks whether the last byte written was a newline. The welcome
// banner, the welcome probe updater and the REPL all write through it, so every
// method holds mu: the tracking state and the underlying write stay together,
// and one writer's output is never split by another's.
type nlWriter struct {
	mu   sync.Mutex
	w    io.Writer
	last byte
	any  bool
}

func (n *nlWriter) Write(p []byte) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	// Clearing what is below leaves the cursor where it was.
	if text := bytes.TrimSuffix(p, []byte(theme.ClearBelow)); len(text) > 0 {
		n.last = text[len(text)-1]
		n.any = true
	}
	return n.w.Write(p)
}

func (n *nlWriter) ensureNL() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.any && n.last != '\n' {
		_, _ = n.w.Write([]byte("\n"))
		n.last = '\n'
	}
}

func Run(ctx context.Context, cfg Config) int {
	out, errw := cfg.Out, cfg.Err
	if out == nil {
		out = os.Stdout
	}
	if errw == nil {
		errw = os.Stderr
	}
	origOut := out
	tracked := &nlWriter{w: out}
	out = tracked
	if cfg.Env != nil && (cfg.Env.Out == origOut || cfg.Env.Out == nil) {
		cfg.Env.Out = tracked
	}
	if cfg.Runner != nil && (cfg.Runner.Out == origOut || cfg.Runner.Out == nil) {
		cfg.Runner.Out = tracked
	}
	if cfg.Runner != nil && cfg.Runner.Sink == nil {
		cfg.Runner.Sink = ui.NewEventSink(ui.EventSinkOptions{
			Out: tracked, Err: errw,
			Panel:        cfg.Runner.Profile.AnswerPanelOn(),
			JSONMaxLines: cfg.Runner.Profile.JSONMaxLines(),
			Trace:        cfg.Runner.Profile.UI.Trace,
			ShowSummary:  cfg.Runner.Profile.ShowStatsLine(),
			// v0.8.3: the step transcript only on the process terminal.
			Transcript: origOut == os.Stdout && ui.TranscriptEnabled(false),
		})
	}
	if cfg.Runner != nil && cfg.Runner.Out == tracked {
		if es, ok := cfg.Runner.Sink.(*ui.EventSink); ok {
			// The turn's own lines erase the transcript's to-do block first.
			cfg.Runner.Out = es.GuardWriter(tracked)
		}
	}
	env := cfg.Env
	reg := cfg.Reg
	if reg == nil {
		reg = commands.Default()
	}
	cwd := env.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	pastes := cfg.Pastes
	if pastes == nil {
		pastes = NewPasteStore()
	}
	if env != nil {
		pastes.SetChipLimits(env.Profile.PasteChipLines(), env.Profile.PasteChipChars())
	}
	st := &session{cwd: cwd, yes: env.Yes, trace: cfg.Trace, pastes: pastes}
	addNote(st, cfg.Notice)
	st.mode = shellmode.New(cwd)
	st.mode.Stdout = tracked
	st.mode.Stderr = errw
	st.mode.Stdin = os.Stdin
	if g, err := safety.NewAt(repo.Root(cwd), cwd); err == nil {
		st.mode.Guard = g
	}
	env.InRepl = true
	env.Cwd = cwd
	wireEnv(env, st, cfg)

	p := ui.Current()
	model := cfg.Model
	if model == "" && env != nil {
		model = env.Profile.MainModelID()
	}
	if model == "" {
		model = "-"
	}
	info := banner.Info{
		Version: cfg.Version, Model: shortModel(model), Dir: shortPath(cwd),
		Branch: gitBranch(cwd),
	}
	if env != nil {
		info.Host = banner.HostOf(env.Profile.MainEndpoint())
	}
	if info.Model == "-" {
		info.Model = ""
	}
	tty := banner.IsTTY(origOut)
	if tty && env != nil && env.Profile.ClearOnStart() {
		fmt.Fprint(out, theme.ClearHome)
	}
	show := env == nil || env.Profile.ShowBanner()
	welcome, err := openWelcome(ctx, out, env, info, tty, show)
	if err != nil {
		fmt.Fprintln(errw, "konsolai:", err)
		return 1
	}
	st.welcome = welcome
	st.toldAtStart = tty && show && lookSplit(env.Profile.WelcomeLayout())

	go probeBackground(ctx, env.Profile, errw, st)

	if tty {
		if f, ok := origOut.(*os.File); ok {
			theme.DetectOnce(f)
		}
		if env != nil && env.Profile.CursorColorOn() && term.IsTerminal(int(os.Stdout.Fd())) {
			theme.SetCursorColor(true)
			theme.ApplyCursor(origOut)
			undoCur := theme.InstallCursorRestore(origOut)
			defer undoCur()
		}
	}

	rd := cfg.Reader
	if rd == nil {
		inner := Completer(reg, func() string { return st.cwd })
		completer := func(line []rune, cursor int) readline.Completions {
			st.mu.Lock()
			shell := st.shell
			st.mu.Unlock()
			if shell && st.mode != nil {
				return st.mode.Complete(string(line), cursor)
			}
			return inner(line, cursor)
		}
		var err error
		rd, err = NewReadline(completer, func() string {
			return sessionFooter(st, cfg)
		}, st.pastes, reg)
		if err != nil {
			fmt.Fprintln(errw, "konsolai:", err)
			return 1
		}
	}
	if s, ok := rd.(interface{ SetMenuEnv(*commands.Env) }); ok {
		s.SetMenuEnv(env)
	}
	box, _ := rd.(*rlReader)
	if box != nil {
		flow := &nextFlow{ctx: ctx, cfg: cfg, wake: box.sh.Keys.RequestRefresh}
		box.SetBox(func() string { return boxWordOf(st, flow) }, func() footerInfo { return sessionFacts(st, cfg) })
		defer ui.SetBoxHooks(ui.BoxHooks{
			Erase: func(line string) { box.EraseFrame(os.Stdout, line) },
			Above: box.Above,
		})()
	}
	editorRead := answerReader(rd, st.pastes)
	commands.SetEditorLineReader(editorRead)
	interactor := ui.NewInteractor(ui.InteractorOptions{AutoApprove: func() bool {
		st.mu.Lock()
		defer st.mu.Unlock()
		return st.yes
	}})
	env.Interactor = interactor
	if cfg.Runner != nil {
		cfg.Runner.AlsoAsks = interactor
		notePrivatePrompt(cfg.Runner, interactor)
	}
	if cfg.Runner != nil && cfg.Runner.OpenConfirm == nil {
		cfg.Runner.OpenConfirm = func(bool) (agent.Confirmer, func(), error) {
			return newServiceHintConfirmer(interactor, editorRead), func() {}, nil
		}
	}
	if cfg.Runner != nil && cfg.Runner.AskRemote == nil {
		cfg.Runner.AskRemote = interactor.Ask
	}
	// The REPL only starts on two TTYs, so this run has an interactive
	// terminal; the one-shot entry installs its own runtime instead.
	config.SetRemoteInteractive(func() bool { return true })
	defer config.SetRemoteInteractive(nil)
	restorePromptReader := installEditorPromptReader(editorRead)
	defer restorePromptReader()
	restoreRemotePrompt := wireRemotePrompt(interactor)
	defer restoreRemotePrompt()
	if s, ok := rd.(interface{ SetEscTimeout(func() time.Duration) }); ok && env != nil {
		s.SetEscTimeout(func() time.Duration { return env.Profile.EscTimeout() })
	}
	if s, ok := rd.(interface{ SetFileRoot(func() string) }); ok {
		s.SetFileRoot(func() string {
			st.mu.Lock()
			defer st.mu.Unlock()
			return st.cwd
		})
	}
	bindWelcome(welcome, rd)
	if kr, ok := rd.(interface{ ReadKey() (byte, error) }); ok {
		var drop func()
		if d, ok := rd.(interface{ DropKeys() }); ok {
			drop = d.DropKeys
		}
		ui.SetTerminalKeys(kr.ReadKey, drop)
		defer ui.SetKeyReader(nil)
	}
	paintClear := func() { st.afterClear(out, env, info) }
	if clr, ok := rd.(interface{ SetOnClear(func()) }); ok {
		clr.SetOnClear(paintClear)
	}
	env.OnClear = paintClear
	if st.mode != nil {
		st.mode.OnClear = paintClear
	}
	if tty {
		defer func() {
			if rec := recover(); rec != nil {
				st.resetRegion(out)
				panic(rec)
			}
		}()
		defer st.resetRegion(out)
		sigCh := make(chan os.Signal, 4)
		done := make(chan struct{})
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM, syscall.SIGWINCH)
		defer close(done)
		defer signal.Stop(sigCh)
		go func() {
			for {
				select {
				case <-done:
					return
				case s := <-sigCh:
					st.resetRegion(out)
					if s == syscall.SIGWINCH {
						st.reapplyRegion(out)
					}
				}
			}
		}()
		if env.Profile.PinnedHeader() {
			st.holdHeader(out, welcome.rows)
			welcome.setOnRows(func(n int) { st.holdHeader(out, n) })
		}
	}
	defer func() { _ = rd.Close() }()
	env.Apps.OnLimit(func(a apps.App) { fmt.Fprintln(ui.BackgroundWriter(errw), p.Warn(limitNote(a))) })
	defer env.Apps.OnLimit(nil)
	defer turn.DropAllHeld()
	// leaves asks once before changes that can still come back are lost.
	asked := false
	leaves := func() bool {
		if asked || len(turn.HeldSessions()) == 0 {
			return true
		}
		asked = true
		fmt.Fprintln(out, leaveQuestion)
		fmt.Fprintln(out, p.Muted(leaveHint))
		return false
	}
	setShell := func(on bool) {
		st.mu.Lock()
		st.shell = on
		st.mu.Unlock()
		if s, ok := rd.(interface{ SetShellMode(bool) }); ok {
			s.SetShellMode(on)
		}
	}
	env.OnCmd = func() int {
		st.mu.Lock()
		on := !st.shell
		st.mu.Unlock()
		setShell(on)
		return 0
	}
	env.OnCmdClear = func() {
		if st.mode != nil {
			st.mode.Hist.Clear()
		}
	}
	if env != nil {
		env.FailedShell = func() (string, int, string, bool) {
			if st.mode == nil {
				return "", 0, "", false
			}
			e, ok := st.mode.Hist.LastFailure()
			if !ok {
				return "", 0, "", false
			}
			return e.Cmd, e.Exit, e.Output, true
		}
	}

	for {
		select {
		case <-ctx.Done():
			endSession(ctx, env, st)
			return 0
		default:
		}
		look := box != nil && box.framed && tty && ui.Look()
		if look && errw == os.Stderr && term.IsTerminal(int(os.Stderr.Fd())) {
			for _, m := range st.takeWarns() {
				box.Note(m)
			}
		}
		flushWarns(errw, st)
		st.reapplyRegion(out)
		ui.ResetDisplay()
		tracked.ensureNL()
		st.mu.Lock()
		shell := st.shell
		st.mu.Unlock()
		modeName, inputMode := commands.ActiveInputMode()
		prompt := inputPrompt(shell, modeName)
		ui.HoldPrompt(true)
		line, err := rd.ReadLine(ctx, prompt)
		ui.HoldPrompt(false)
		if err != nil {
			if look {
				box.EraseFrame(origOut, line)
			}
			if err == ErrEOF {
				if shell {
					setShell(false)
					continue
				}
				if !leaves() {
					continue
				}
				endSession(ctx, env, st)
				return 0
			}
			if err == ErrInterrupt && look {
				if strings.TrimSpace(line) == "" {
					box.Note(p.Muted("press Ctrl+D or type /exit to quit"))
				} else {
					st.welcome.freeze()
					echoInput(out, line)
					fmt.Fprintln(out)
				}
				continue
			}
			if err == ErrInterrupt {
				if strings.TrimSpace(line) == "" {
					clearEmptyPrompt(origOut)
					fmt.Fprintln(out, p.Muted("press Ctrl+D or type /exit to quit"))
				}
				continue
			}
			fmt.Fprintln(errw, "konsolai:", err)
			return 1
		}
		leaving := asked
		line = StripTerminalNoise(strings.TrimRight(line, "\n"))
		if strings.TrimSpace(line) == "" {
			if look {
				box.EraseFrame(origOut, line)
			}
			continue
		}
		// The welcome is done: probe updates must not repaint over the session.
		st.welcome.freeze()
		line = st.pastes.Expand(line)
		if fe, ok := rd.(interface{ EraseFrame(io.Writer, string) }); ok && tty {
			fe.EraseFrame(origOut, line)
		}
		echoInput(out, line)
		fmt.Fprintln(out)
		trim := strings.TrimSpace(line)
		if leaving && slices.Contains([]string{"y", "yes"}, strings.ToLower(trim)) {
			endSession(ctx, env, st)
			return 0
		}
		if !isLeave(trim) {
			asked = false
		}
		if trim == "?" {
			line = "/help"
			trim = "/help"
		}
		if shell {
			if trim == "/cmd" || trim == "exit" {
				setShell(false)
				fmt.Fprintln(out)
				continue
			}
			if strings.HasPrefix(trim, "/") {
				code := dispatchLine(ctx, reg, env, line)
				if code == -1 && leaves() {
					endSession(ctx, env, st)
					return 0
				}
				fmt.Fprintln(out)
				continue
			}
			toAI, _ := st.mode.Handle(ctx, line)
			if toAI {
				setShell(false)
			}
			fmt.Fprintln(out)
			continue
		}
		if strings.HasPrefix(trim, "!") {
			_, _ = st.mode.Handle(ctx, strings.TrimPrefix(trim, "!"))
			fmt.Fprintln(out)
			continue
		}
		if strings.HasPrefix(trim, "/") {
			if handled, err := claimLine(inputMode, line); handled {
				if err != nil {
					fmt.Fprintln(errw, "konsolai:", err)
				}
				fmt.Fprintln(out)
				continue
			}
			code := dispatchLine(ctx, reg, env, line)
			if code == -1 && leaves() {
				endSession(ctx, env, st)
				return 0
			}
			fmt.Fprintln(out)
			continue
		}
		if inputMode != nil {
			if err := inputMode.Handle(ctx, env, line); err != nil {
				fmt.Fprintln(errw, "konsolai:", err)
			}
			fmt.Fprintln(out)
			continue
		}
		if st.mode != nil && st.mode.Hist.Len() > 0 && !turn.IsContinue(line) {
			n := st.mode.Hist.Len()
			noun := "commands"
			if n == 1 {
				noun = "command"
			}
			fmt.Fprintln(out, p.Muted(fmt.Sprintf("including %d shell %s as context", n, noun)))
			line = st.mode.Hist.Format() + line
			st.mode.Hist.Clear()
		}
		turnCtx, cancel := ui.InterruptContext(ctx)
		st.mu.Lock()
		st.cancel = cancel
		turnID, turnCwd, resumeIdle := st.id, st.cwd, st.resumeIdle
		st.mu.Unlock()
		res := cfg.Runner.RunTurn(turnCtx, turn.Request{
			Text: line, Yes: st.yes, Attended: true, Trace: st.trace, Cwd: turnCwd,
			ResumeSession: turnID, New: turnID == "" && !resumeIdle, KeepOpen: true,
			AfterStop: func(atQuestion bool) (context.Context, bool) {
				if atQuestion || ctx.Err() != nil {
					return nil, false
				}
				cancel()
				turnCtx, cancel = ui.InterruptContext(ctx)
				st.mu.Lock()
				st.cancel = cancel
				st.mu.Unlock()
				return turnCtx, true
			},
		})
		cancelled := (res.ExitCode == 130 && res.Outcome != "kept") || (turnCtx.Err() != nil && ctx.Err() == nil)
		cancel()
		st.mu.Lock()
		st.cancel = nil
		st.resumeIdle = false
		if res.SessionID != "" {
			st.id = res.SessionID
		}
		if res.Window > 0 && res.PromptTokens > 0 {
			st.ctxPct = int(float64(res.PromptTokens) / float64(res.Window) * 100)
			st.showCtx = true
		}
		st.mu.Unlock()
		if cancelled {
			fmt.Fprintln(out, p.Muted("cancelled"))
		}
		if hint := startHint(res.Start, env.Apps); hint != "" {
			fmt.Fprintln(out, p.Muted(hint))
		}
		fmt.Fprintln(out)
	}
}

// startHint is the terminal's form of the page's button "Start it". The answer
// itself does not name the command.
func startHint(start *tools.StartCommand, running *apps.Manager) string {
	if start == nil {
		return ""
	}
	for _, a := range running.List() {
		if a.State != apps.Ended && a.Command == start.Command {
			return ""
		}
	}
	return "to start it: " + sandbox.Visible(start.Command)
}

// limitNote tells about an app that the memory limit stopped.
func limitNote(a apps.App) string {
	return a.StoppedText() + ` "/apps start" starts it again`
}

// What is said before leaving ends changes that could still come back.
const (
	leaveQuestion = "Leave Konsolai? The changes that were not kept end with it."
	leaveHint     = `yes, Ctrl+D or /exit again leaves; "continue" brings the changes back`
)

func isLeave(line string) bool {
	name, _ := splitCmd(line)
	return strings.HasPrefix(line, "/") && (name == "exit" || name == "quit")
}

// claimLine gives an active input mode a chance to take a slash line first.
func claimLine(m commands.InputMode, line string) (bool, error) {
	if m == nil {
		return false, nil
	}
	c, ok := m.(commands.Claimer)
	if !ok {
		return false, nil
	}
	return c.Claim(line)
}

func dispatchLine(ctx context.Context, reg *commands.Registry, env *commands.Env, line string) int {
	line = strings.TrimSpace(line)
	name, args := splitCmd(line)
	if name == "exit" || name == "quit" {
		return -1
	}
	return reg.Dispatch(ctx, env, name, args)
}

func splitCmd(line string) (string, []string) {
	line = strings.TrimPrefix(line, "/")
	var parts []string
	var cur strings.Builder
	inQ := false
	for _, r := range line {
		switch {
		case r == '"':
			inQ = !inQ
		case unicodeSpace(r) && !inQ:
			if cur.Len() > 0 {
				parts = append(parts, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		parts = append(parts, cur.String())
	}
	if len(parts) == 0 {
		return "", nil
	}
	return parts[0], parts[1:]
}

func unicodeSpace(r rune) bool { return r == ' ' || r == '\t' }

func clearEmptyPrompt(w io.Writer) {
	f, ok := w.(*os.File)
	if !ok {
		return
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return
	}
	fmt.Fprint(w, theme.CursorUp(1)+theme.ClearLine)
}

func echoInput(w io.Writer, text string) {
	if ui.Look() {
		fmt.Fprintln(w, lookEcho(text))
		return
	}
	limit := theme.TermWidth() - 4
	if limit < 8 {
		limit = 8
	}
	text = theme.Truncate(text, limit)
	fmt.Fprintln(w, "  "+theme.Style(theme.Accent, "›")+" "+echoBody(text))
}

// echoBody is the submitted line in the heading color, without bold.
func echoBody(text string) string {
	if text == "" || !theme.Enabled() {
		return text
	}
	return theme.InputEcho(text)
}

func sessionFooter(st *session, cfg Config) string { return formatFooter(sessionFacts(st, cfg)) }

// sessionFacts is what the status line shows.
func sessionFacts(st *session, cfg Config) footerInfo {
	st.mu.Lock()
	cwd, down, ctxPct, showCtx, shell := st.cwd, st.down, st.ctxPct, st.showCtx, st.shell
	st.mu.Unlock()
	routing, role := "main", ""
	model := cfg.Model
	remote := false
	if cfg.Runner != nil && cfg.Runner.Serving.Valid() {
		// The footer names the model that actually served the last call: the
		// resolved id with the role on the right, so a fast answer can never
		// look like a main one.
		serving := cfg.Runner.Serving
		model = serving.Display()
		if serving.Role != "" {
			routing, role = serving.Role, serving.Role
		}
		remote = serving.Remote
	} else {
		if cfg.Runner != nil && cfg.Runner.RouterSource != "" {
			routing = cfg.Runner.RouterSource
		} else if cfg.Env != nil && cfg.Env.Profile.FastEndpoint() != "" {
			routing = "fast"
		}
		if model == "" && cfg.Env != nil {
			model = cfg.Env.Profile.MainModelID()
		}
		if cfg.Env != nil {
			remote = cfg.Env.Profile.ModelRemote(cfg.Env.Profile.Roles.Main)
		}
	}
	info := footerInfo{
		Cwd: cwd, Model: model, Routing: routing, Role: role, Remote: remote,
		CtxPct: ctxPct, ShowCtx: showCtx, Down: down, Shell: shell,
	}
	if name, mode := commands.ActiveInputMode(); mode != nil {
		info.Mode = name
	}
	info.Effort = footerEffort(cfg)
	if cfg.Env != nil {
		info.Sandbox = cfg.Env.Sandbox.Label()
		p := cfg.Env.Profile
		info.GitQuery = p.GitQueryTimeout()
		info.CtxWarn = p.CtxWarnPct()
		info.CtxHot = p.CtxHotPct()
		info.CtxCells = p.CtxCells()
		info.CtxNarrow = p.CtxNarrowCols()
	}
	return info
}

func wireEnv(env *commands.Env, st *session, cfg Config) {
	env.OnCwd = func(dir string) error {
		st.mu.Lock()
		cwd := st.cwd
		st.mu.Unlock()
		abs, err := expandDir(cwd, dir)
		if err != nil {
			return err
		}
		return st.switchDir(env, abs)
	}
	if st.mode != nil {
		st.mode.OnCwd = func(abs string) error {
			return st.switchDir(env, abs)
		}
	}
	env.CurrentSession = func() string { return st.id }
	env.OnSession = func(id string) {
		st.mu.Lock()
		defer st.mu.Unlock()
		st.id = id
	}
	env.OnYes = func(on bool) { st.yes = on; env.Yes = on }
	env.OnTrace = func(on bool) { st.trace = on }
	env.OnNewSession = func() {
		endSession(context.Background(), env, st)
		if st.id == "" {
			turn.DropAllHeld() // without a stored session it belongs to this one
		}
		st.id = ""
	}
	env.OnCompact = func(ctx context.Context) int {
		return runCompact(ctx, cfg.Runner, env, st)
	}
	env.OnExit = func() int { return -1 }
}

func (st *session) afterClear(w io.Writer, env *commands.Env, base banner.Info) {
	st.mu.Lock()
	cwd := st.cwd
	wel := st.welcome
	st.regionOn = false
	st.mu.Unlock()
	mode := "full"
	pin := false
	var projectID *int64
	if env != nil {
		mode = env.Profile.ClearHeader()
		pin = env.Profile.PinnedHeader()
		projectID = env.ProjectID
	}
	base.Dir = shortPath(cwd)
	base.Branch = gitBranch(cwd)
	rows := 0
	switch mode {
	case "none":
	case "compact":
		fmt.Fprintln(w, banner.Compact(base, ui.Current()))
		rows = 1
	default:
		if wel != nil {
			wel.retarget(cwd, base.Dir, base.Branch, projectID)
			rows = wel.redraw(w)
		}
	}
	if pin && rows > 0 {
		st.holdHeader(w, rows)
		return
	}
	st.mu.Lock()
	st.pinRows = 0
	st.mu.Unlock()
}

func (st *session) holdHeader(w io.Writer, rows int) {
	if st == nil || w == nil || rows < 1 {
		return
	}
	_, height := termBox(w)
	top := rows + 1
	if top >= height {
		return
	}
	fmt.Fprint(w, theme.ScrollRegion(top, height))
	st.mu.Lock()
	st.pinRows = rows
	st.regionOn = true
	st.mu.Unlock()
}

func (st *session) reapplyRegion(w io.Writer) {
	if st == nil {
		return
	}
	st.mu.Lock()
	rows := st.pinRows
	on := st.regionOn
	st.mu.Unlock()
	if on || rows < 1 {
		return
	}
	st.holdHeader(w, rows)
}

func (st *session) resetRegion(w io.Writer) {
	if st == nil {
		return
	}
	st.mu.Lock()
	on := st.regionOn
	st.regionOn = false
	st.mu.Unlock()
	if on && w != nil {
		fmt.Fprint(w, theme.ResetScroll)
	}
}

func (st *session) switchDir(env *commands.Env, abs string) error {
	if eval, err := filepath.EvalSymlinks(abs); err == nil {
		abs = eval
	}
	st.mu.Lock()
	prev := st.cwd
	st.mu.Unlock()
	if abs == prev {
		return nil
	}
	if err := os.Chdir(abs); err != nil {
		return fmt.Errorf("chdir: %w", err)
	}
	root := repo.Root(abs)
	g, err := safety.NewAt(root, abs)
	if err != nil {
		_ = os.Chdir(prev)
		return err
	}
	oldRoot := repo.Root(prev)
	changed := oldRoot != root
	st.mu.Lock()
	st.cwd = abs
	if changed {
		st.id = ""
		st.resumeIdle = true
	}
	mode := st.mode
	wel := st.welcome
	st.mu.Unlock()
	if mode != nil {
		mode.OldPwd = prev
		mode.Cwd = abs
		mode.Guard = g
	}
	var projectID *int64
	if env != nil {
		env.Cwd = abs
		if env.Mem != nil {
			projectID = turn.UpsertProject(context.Background(), env.Mem, abs)
			env.ProjectID = projectID
		}
	}
	branch := gitBranch(abs)
	if wel != nil {
		wel.retarget(abs, shortPath(abs), branch, projectID)
	}
	if changed && env != nil {
		if branch == "" {
			branch = "-"
		}
		w := env.Out
		if w == nil {
			w = os.Stdout
		}
		fmt.Fprintln(w, ui.Current().Muted(fmt.Sprintf("now in %s (%s)", filepath.Base(root), branch)))
	}
	return nil
}

func expandDir(cwd, dir string) (string, error) {
	if strings.HasPrefix(dir, "~") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if dir == "~" {
			dir = home
		} else if strings.HasPrefix(dir, "~/") {
			dir = filepath.Join(home, dir[2:])
		}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("not a directory")
	}
	return abs, nil
}

func endSession(ctx context.Context, env *commands.Env, st *session) {
	if st.id == "" || env.Mem == nil || env.Mem.Store() == nil {
		return
	}
	endCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = env.Mem.Store().EndSession(endCtx, st.id, "finished")
}

func runCompact(ctx context.Context, r *turn.Runner, env *commands.Env, st *session) int {
	if r == nil || r.Client == nil {
		fmt.Fprintln(env.Err, "konsolai: no model client")
		return 1
	}
	cwd := st.cwd
	if r.IsChat(ctx, st.id) {
		cwd = "" // nothing of it goes to the project
	}
	hist := turn.LoadCompacted(ctx, env.Mem, st.id, env.Profile.Name, cwd)
	if len(hist) == 0 {
		fmt.Fprintln(env.Out, "nothing to compact")
		return 0
	}
	win := r.Client.ContextWindow()
	before := r.Client.EstimatePromptTokens(hist, nil)
	sum, upto, err := turn.CompactMessages(ctx, r.Client, hist)
	if err != nil {
		fmt.Fprintln(env.Err, "konsolai:", err)
		return 1
	}
	if sum == "" {
		fmt.Fprintln(env.Out, "nothing to compact")
		return 0
	}
	turn.PersistCompact(ctx, env.Mem, st.id, env.Profile.Name, cwd, sum, upto, hist)
	if r.Ingest != nil {
		r.Ingest.EnqueueSummary(turn.UpsertProject(ctx, env.Mem, cwd), st.id, sum, upto)
	}
	after := r.Client.EstimatePromptTokens(turn.HistoryWithSummary(hist, sum, upto), nil)
	fmt.Fprintln(env.Out, ui.CompactedLine(upto, before, after, win))
	return 0
}

func probeBackground(ctx context.Context, prof config.Profile, errw io.Writer, st *session) {
	p := ui.Current()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if prof.MainEndpoint() == "" {
			markDown(st, p.Warn("no main model endpoint configured")+p.Muted(" · /set model"))
			return
		}
		host := turn.EndpointHost(prof.MainEndpoint())
		cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		c := llm.New(prof.MainEndpoint(), prof.MainModelID())
		c.SetAPIKey(prof.APIKeyResolver(prof.Roles.Main))
		c.SetRemoteProbeTimeout(prof.RemoteProbeTimeout())
		res := c.Probe(cctx)
		switch res.Kind {
		case llm.ProbeOK:
		case llm.ProbeAuthFailed:
			addWarn(st, p.Warn("main model auth failed at "+host)+p.Muted(" · /set key"))
		case llm.ProbeSlow:
			addWarn(st, p.Warn("main model slow at "+host)+p.Muted(" · /doctor"))
		case llm.ProbeHTTPError:
			addWarn(st, p.Warn(fmt.Sprintf("main model answered http %d at %s", res.Status, host))+p.Muted(" · /doctor"))
		default:
			markDown(st, p.Warn("main model unreachable at "+host))
		}
	}()
	go func() {
		defer wg.Done()
		if prof.Database.URL == "" {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		s, err := store.OpenWith(cctx, prof.Database.URL, store.OpenOptions{
			QueryTimeout:   prof.StoreQueryTimeout(),
			MigrateTimeout: prof.StoreMigrateTimeout(),
		})
		if err != nil {
			addWarn(st, p.Warn("database unreachable"))
			return
		}
		addNote(st, s.Updated()) // with memory off nobody opened it before
		s.Close()
	}()
	wg.Wait()
}

func markDown(st *session, msg string) {
	st.mu.Lock()
	st.down = true
	st.mu.Unlock()
	addWarn(st, msg)
}

// addNote keeps a line for the next prompt. The start screen does not have it.
func addNote(st *session, text string) {
	if text == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.warns = append(st.warns, ui.Current().Muted(text))
}

func addWarn(st *session, msg string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.toldAtStart {
		st.warns = append(st.warns, msg)
	}
}

func (st *session) takeWarns() []string {
	st.mu.Lock()
	defer st.mu.Unlock()
	msgs := st.warns
	st.warns = nil
	return msgs
}

func flushWarns(w io.Writer, st *session) {
	for _, m := range st.takeWarns() {
		fmt.Fprintln(w, m)
	}
}

// footerEffort is the preset the next turn will run at, for the footer.
func footerEffort(cfg Config) string {
	if cfg.Runner == nil {
		return ""
	}
	return cfg.Runner.EffectiveEffort("")
}
