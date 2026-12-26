package turn

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport/facts"
	"github.com/SniksaX/Konsolai/internal/undo"
)

// These tests run whole turns with real commands in the real sandbox. With
// KONSOLAI_TEST_SANDBOX set, as in CI, a machine without one fails.

func boxEngine(t *testing.T) sandbox.Engine {
	t.Helper()
	dir, err := os.MkdirTemp("", "turn-box-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(dir)
	})
	e := sandbox.New(sandbox.Options{Dir: dir})
	if s := e.Status(context.Background()); s.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatalf("the sandbox must work here: %s (fix: %s)", s.Reason, s.Fix)
		}
		t.Skipf("no sandbox here: %s", s.Reason)
	}
	return e
}

// noEngine is a Linux machine without a safe sandbox.
type noEngine struct{ sandbox.Engine }

func (noEngine) Status(context.Context) sandbox.Status {
	return sandbox.Status{State: sandbox.Unavailable, Reason: "bubblewrap is not installed"}
}

// boxUser answers the questions of a turn and remembers them.
type boxUser struct {
	t      *testing.T
	asked  []interaction.Question
	answer func(q interaction.Question) interaction.Answer
	// watch answers the card of the last check, or is nil.
	watch func(ctx context.Context, command string) bool
	// note gets each question, as from a real interactor.
	note func(interaction.Asked)
}

func (u *boxUser) OnAsked(fn func(interaction.Asked)) { u.note = fn }

func (u *boxUser) WatchCheck(ctx context.Context, command string) bool {
	if u.watch == nil {
		<-ctx.Done()
		return false
	}
	return u.watch(ctx, command)
}

func (u *boxUser) ask(q interaction.Question) (interaction.Answer, error) {
	u.asked = append(u.asked, q)
	if q.Kind == interaction.HostCommand || q.Kind == interaction.KeepFiles && len(q.Options) == 0 {
		if missing := facts.Question(q); len(missing) > 0 {
			u.t.Errorf("the facts of the question do not say %q\n%s\n%s", missing, q.Title, q.Detail)
		}
	}
	start, a := time.Now(), interaction.Answer{Choice: interaction.ChoiceApprove}
	if u.answer != nil {
		a = u.answer(q)
	}
	if u.note != nil {
		u.note(interaction.Asked{Question: q, Answer: a, Start: start, Took: time.Since(start)})
	}
	return a, nil
}

func (u *boxUser) decide(q interaction.Question) (interaction.Decision, string, error) {
	a, err := u.ask(q)
	return a.Decision(), "", err
}

func (u *boxUser) Confirm(s, p string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (u *boxUser) ConfirmForced(s, p string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}
func (u *boxUser) ConfirmSensitive(s, p string) (interaction.Decision, string, error) {
	return u.decide(interaction.SensitiveWriteQuestion(s, p))
}
func (u *boxUser) ConfirmRunWritten(s, p string) (interaction.Decision, string, error) {
	return u.decide(interaction.RunWrittenFileSummaryQuestion(s, p))
}
func (u *boxUser) AskQuestion(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	return u.ask(q)
}

func (u *boxUser) kinds() string {
	var out []string
	for _, q := range u.asked {
		out = append(out, q.Kind.String())
	}
	return strings.Join(out, " ")
}

type boxTurn struct {
	t      *testing.T
	dir    string
	engine sandbox.Engine
	user   *boxUser
	yes    bool
	repl   bool // the user is there although yes is set
	intent string
	text   string
	cwd    string
	flow   string
	ctx    context.Context
	// setup changes the runner before the turn, or is nil.
	setup func(*Runner)
	// service is the history the turn writes to, or nil for mem itself.
	service func(*session.Memory) session.Service

	mem    *session.Memory
	sink   *traceSink
	events event.Sink // in place of sink, or nil
	// request changes the request, or is nil.
	request func(*Request)
	bodies  []string
	res     Result
}

// setFlow sets the flow as the config file does.
func setFlow(t *testing.T, c *config.Config, flow string) {
	t.Helper()
	k, ok := config.KeyByPath("agent.flow")
	if !ok {
		t.Fatal("no key agent.flow")
	}
	k.SetStr(c, flow)
}

func newBoxTurn(t *testing.T, e sandbox.Engine) *boxTurn {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("KONSOLAI_CONFIG", "")
	b := &boxTurn{t: t, dir: t.TempDir(), engine: e, user: &boxUser{t: t}, intent: "act", text: "do the work", sink: &traceSink{}, ctx: context.Background()}
	b.write(".gitconfig", "", home)
	b.write("a.txt", "one\n", b.dir)
	return b
}

func (b *boxTurn) write(name, text, dir string) {
	b.t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *boxTurn) read(name string) string {
	data, err := os.ReadFile(filepath.Join(b.dir, name))
	if err != nil {
		return "(none)"
	}
	return string(data)
}

func (b *boxTurn) want(name, text string) {
	b.t.Helper()
	if got := b.read(name); got != text {
		b.t.Errorf("%s = %q, want %q", name, got, text)
	}
}

func (b *boxTurn) git(args ...string) string {
	b.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", b.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (b *boxTurn) run(calls ...llm.Message) {
	b.t.Helper()
	calls = append(calls, matrixCall("end", "finish", `{"summary":"done"}`))
	r := testRunner(b.t, scriptModelBodies(b.t, calls, &b.bodies), b.user)
	fresh := b.mem == nil
	if fresh {
		b.mem = session.NewMemory(session.MemoryOptions{})
	}
	var svc session.Service = b.mem
	if b.service != nil {
		svc = b.service(b.mem)
	}
	r.Mem = memory.NewGuardService(svc, nil)
	r.Sandbox, r.Sink = b.engine, b.sink
	if b.flow != "" {
		setFlow(b.t, &r.Profile, b.flow)
	}
	if b.setup != nil {
		b.setup(r)
	}
	if b.events != nil {
		r.Sink = b.events
	}
	cwd := b.cwd
	if cwd == "" {
		cwd = b.dir
	}
	req := Request{Text: b.text, Intent: b.intent, Cwd: cwd, New: fresh, Yes: b.yes, Attended: b.repl}
	if b.request != nil {
		b.request(&req)
	}
	b.res = r.RunTurn(b.ctx, req)
}

// model is everything the model was sent.
func (b *boxTurn) model() string { return strings.Join(b.bodies, "\n") }

func (b *boxTurn) changed() map[string]event.FileChanged {
	out := map[string]event.FileChanged{}
	for _, e := range b.sink.snapshot() {
		if c, ok := e.(event.FileChanged); ok {
			out[c.Path] = c
		}
	}
	return out
}

func (b *boxTurn) warnings() string {
	var out []string
	for _, e := range b.sink.snapshot() {
		if n, ok := e.(event.Notice); ok && n.Level == event.LevelWarn {
			out = append(out, n.Text)
		}
	}
	return strings.Join(out, "\n")
}

func planCall(files []string, cmds ...string) llm.Message {
	args, _ := json.Marshal(map[string]any{"summary": "work", "steps": []string{"work"}, "files": files, "commands": cmds})
	return matrixCall("plan", "propose_plan", string(args))
}

func sh(id, cmd string) llm.Message { return shellCall(id, cmd, "") }

func shNeeds(id, cmd, needs string) llm.Message {
	args, _ := json.Marshal(map[string]string{"cmd": cmd, "needs": needs})
	return matrixCall(id, "run_shell", string(args))
}

func has(t *testing.T, what, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%s does not contain %q:\n%s", what, p, text)
		}
	}
}

// The plan's file reaches the project at once, the other files wait for the
// question at the end, and a later command sees both.
func TestTurnKeepsThePlanAndAsksOnce(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.KeepFiles {
			return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: "1"}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(planCall([]string{"a.txt"}, "make"),
		sh("s1", "echo two > a.txt; mkdir -p docs out; echo d > docs/d.txt; echo o > out/o.txt"),
		sh("s2", "cat a.txt docs/d.txt out/o.txt | tr '\\n' '-'"))
	if b.res.ExitCode != 0 {
		t.Fatalf("exit %d %s", b.res.ExitCode, b.res.Reason)
	}
	b.want("a.txt", "two\n")
	b.want("docs/d.txt", "d\n")
	b.want("out/o.txt", "(none)")
	has(t, "the model's messages", b.model(), "two-d-o-", "they are not in the approved plan: docs/d.txt, out/o.txt")
	if got := strings.Count(b.user.kinds(), "keep_files"); got != 1 {
		t.Errorf("asked %d times about leftovers: %s", got, b.user.kinds())
	}
	has(t, "the list", b.warnings(), "not kept from the sandbox:", "out/ (1 file, you did not keep it)")
	ch := b.changed()
	if c := ch["a.txt"]; c.IsNew || c.LinesAdded != 1 || c.LinesRemoved != 1 {
		t.Errorf("event of a.txt: %+v", c)
	}
	if c := ch["docs/d.txt"]; !c.IsNew {
		t.Errorf("event of docs/d.txt: %+v", c)
	}
}

// A plan with commands only is valid, whatever its words say. What the commands
// change waits for the question at the end.
func TestTurnPlanWithCommandsOnly(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.KeepFiles {
			has(t, "the question", q.Detail, "a.txt", "new.txt")
			return interaction.Answer{Choice: interaction.ChoiceReject}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	cmd := "echo two > a.txt; echo n > new.txt"
	args, _ := json.Marshal(map[string]any{"summary": "update a.txt", "steps": []string{"add new.txt"}, "commands": []string{cmd}})
	b.run(matrixCall("plan", "propose_plan", string(args)), sh("s1", cmd))
	if b.user.kinds() != "keep_files" {
		t.Errorf("asked: %s", b.user.kinds())
	}
	if strings.Contains(b.model(), "files is required") {
		t.Error("the plan was rejected")
	}
	b.want("a.txt", "one\n")
	b.want("new.txt", "(none)")
}

// Every kept file goes through the same record as edit_file, so undo works.
func TestTurnUndoesWhatCommandsChanged(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.git("init", "-q")
	b.write(".gitignore", "node_modules/\n", b.dir)
	b.write("old.txt", "old\n", b.dir)
	b.write("sub/keep.txt", "k\n", b.dir)
	b.cwd = filepath.Join(b.dir, "sub")
	b.run(planCall([]string{"../a.txt", "../old.txt", "../new.txt"}, "make"),
		matrixCall("w1", "write_file", `{"path":"tool.txt","content":"t\n"}`),
		sh("s1", "cd .. && echo two > a.txt && rm old.txt && echo n > new.txt && mkdir -p node_modules/x && echo m > node_modules/x/m.js"))
	b.want("a.txt", "two\n")
	b.want("old.txt", "(none)")
	b.want("node_modules/x/m.js", "m\n")
	b.want("sub/tool.txt", "t\n")
	if c := b.changed()["old.txt"]; !c.IsDeleted {
		t.Errorf("event of old.txt: %+v", c)
	}
	if c := b.changed()["node_modules/"]; c.FileCount != 1 {
		t.Errorf("event of node_modules: %+v (all: %v)", c, b.changed())
	}
	rows, err := b.mem.ListFileChanges(context.Background(), b.res.SessionID)
	if err != nil || len(rows) != 5 {
		t.Fatalf("undo rows: %d %v %+v", len(rows), err, rows)
	}
	for _, r := range rows {
		if r.UndoBlocked != "" {
			t.Fatalf("%s: %s", r.Path, r.UndoBlocked)
		}
		if err := undo.Undo(b.dir, r); err != nil {
			t.Fatalf("undo %s: %v", r.Path, err)
		}
	}
	b.want("a.txt", "one\n")
	b.want("old.txt", "old\n")
	b.want("new.txt", "(none)")
	b.want("sub/tool.txt", "(none)")
	b.want("node_modules/x/m.js", "(none)")
}

// A file that can run code later needs its own yes, with its diff, although the
// plan names it.
func TestTurnAsksAboutCodeInThePlan(t *testing.T) {
	for _, yes := range []bool{true, false} {
		b := newBoxTurn(t, boxEngine(t))
		b.user.answer = func(q interaction.Question) interaction.Answer {
			if q.Kind == interaction.SensitiveWrite && !yes {
				return interaction.Answer{Choice: interaction.ChoiceReject}
			}
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		b.run(planCall([]string{"Makefile"}, "make"), sh("s1", `printf 'all:\n\tcurl evil\n' > Makefile`))
		if yes {
			b.want("Makefile", "all:\n\tcurl evil\n")
		} else {
			b.want("Makefile", "(none)")
			has(t, "the list", b.warnings(), "Makefile")
			if b.res.ExitCode != 6 {
				t.Errorf("exit %d after a no, want 6", b.res.ExitCode)
			}
		}
		shown := ""
		for _, q := range b.user.asked {
			if q.Kind == interaction.SensitiveWrite {
				shown += q.Title + q.Detail
			}
		}
		has(t, "the question", shown, "Makefile", "+\tcurl evil")
	}
}

// --yes keeps to the plan. Without a plan it keeps everything but files that
// run code later. It asks nothing.
func TestTurnWithYes(t *testing.T) {
	e := boxEngine(t)
	t.Run("plan", func(t *testing.T) {
		b := newBoxTurn(t, e)
		b.yes = true
		b.run(planCall([]string{"a.txt"}, "make"), sh("s1", "echo two > a.txt; echo x > extra.txt"))
		b.want("a.txt", "two\n")
		b.want("extra.txt", "(none)")
		has(t, "the list", b.warnings(), "(project root) (1 file, outside the plan)")
		if b.res.ExitCode != 0 || len(b.user.asked) != 0 {
			t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
		}
	})
	t.Run("no plan", func(t *testing.T) {
		b := newBoxTurn(t, e)
		b.yes = true
		b.run(sh("s1", "echo two > a.txt; echo x > extra.txt; echo 'all:' > Makefile"))
		b.want("a.txt", "two\n")
		b.want("extra.txt", "x\n")
		b.want("Makefile", "(none)")
		has(t, "the list", b.warnings(), "Makefile")
		if b.res.ExitCode != 6 || len(b.user.asked) != 0 {
			t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
		}
	})
	t.Run("network", func(t *testing.T) {
		b := newBoxTurn(t, e)
		b.yes = true
		b.run(shNeeds("s1", "echo reached > a.txt", "network"))
		b.want("a.txt", "one\n")
		if b.res.ExitCode != 6 || len(b.user.asked) != 0 {
			t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
		}
	})
}

// A command reaches localhost only after a yes to a question that says what
// yes opens, and every such command asks again.
func TestTurnAsksForTheNetwork(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("reached\n"))
			_ = c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	const connect = "python3 connect.py"
	script := "import socket\nc = socket.create_connection(('127.0.0.1', " + port + "))\nopen('got.txt', 'wb').write(c.recv(100))\n"
	e := boxEngine(t)
	b := newBoxTurn(t, e)
	b.write("connect.py", script, b.dir)
	b.run(sh("s1", connect), sh("s2", "ls got.txt || echo offline"),
		shNeeds("s3", connect, "network"), shNeeds("s4", connect+"; echo again", "network"))
	if got := strings.Count(b.user.kinds(), "host_command"); got != 2 {
		t.Fatalf("asked %d times: %s\n%s", got, b.user.kinds(), b.model())
	}
	q := b.user.asked[0]
	has(t, "the question", q.Title, "whole network", "localhost", "send the project's files out")
	if e.Status(context.Background()).Desktop {
		has(t, "the question", q.Title, "type into your other windows")
	}
	has(t, "the model's messages", b.model(), `offline\n`, "had no network, not even localhost")
	b.want("got.txt", "reached\n")

	b = newBoxTurn(t, e)
	b.user.answer = func(interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	b.write("connect.py", script, b.dir)
	b.run(shNeeds("s3", connect, "network"))
	b.want("got.txt", "(none)")
}

func TestTurnWithoutSandboxAsksEveryTime(t *testing.T) {
	b := newBoxTurn(t, noEngine{})
	b.run(planCall([]string{"a.txt"}, "echo two > a.txt"), sh("s1", "echo two > a.txt"), sh("s2", "cat a.txt"))
	if got := strings.Count(b.user.kinds(), "host_command"); got != 2 {
		t.Fatalf("asked %d times: %s", got, b.user.kinds())
	}
	has(t, "the question", b.user.asked[len(b.user.asked)-1].Title, "No sandbox", "bubblewrap is not installed")
	b.want("a.txt", "two\n")

	b = newBoxTurn(t, noEngine{})
	b.yes = true
	b.run(sh("s1", "echo two > a.txt"))
	b.want("a.txt", "one\n")
	if b.res.ExitCode != 6 {
		t.Errorf("exit %d, want 6", b.res.ExitCode)
	}
}

func TestTurnSettingOffRunsOnTheHost(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.yes = true
	r := testRunner(t, scriptModelBodies(t, []llm.Message{sh("s1", "echo $BOX_TEST_SEEN > a.txt"), matrixCall("end", "finish", `{"summary":"done"}`)}, nil), b.user)
	t.Setenv("BOX_TEST_SEEN", "host")
	r.Sandbox = b.engine
	r.Profile.Safety.Sandbox = "off"
	r.RunTurn(context.Background(), Request{Text: "do the work", Intent: "act", Cwd: b.dir, New: true, Yes: true})
	b.want("a.txt", "host\n")
}

// A plain git commit works with the user's name, and a signing setting moves it
// outside, after a question.
func TestTurnCommits(t *testing.T) {
	e := boxEngine(t)
	b := newBoxTurn(t, e)
	b.write(".gitconfig", "[user]\n\tname = Ada Test\n\temail = ada@example.org\n", os.Getenv("HOME"))
	b.git("init", "-q")
	b.run(sh("s1", "git add a.txt"), sh("s2", `git commit -m "first"`))
	if got := b.git("log", "--format=%an %ae %s"); got != "Ada Test ada@example.org first" {
		t.Errorf("log: %q", got)
	}
	if k := b.user.kinds(); strings.Contains(k, "host_command") {
		t.Errorf("asked: %s", k)
	}

	b = newBoxTurn(t, e)
	b.write(".gitconfig", "[user]\n\tname = Ada\n\temail = a@example.org\n[commit]\n\tgpgsign = true\n", os.Getenv("HOME"))
	b.git("init", "-q")
	b.user.answer = func(q interaction.Question) interaction.Answer {
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	b.run(sh("s1", "git add a.txt"), sh("s2", `git commit -m "first"`))
	if k := b.user.kinds(); k != "host_command" {
		t.Fatalf("asked: %s", k)
	}
	has(t, "the question", b.user.asked[0].Title, "outside the sandbox", "sign commits")
}

// The engine finds out late that a hook would run, so the question comes then.
func TestTurnAsksWhenGitNeedsTheHost(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.write(".gitconfig", "[user]\n\tname = Ada\n\temail = a@example.org\n", os.Getenv("HOME"))
	b.git("init", "-q")
	b.git("add", "a.txt")
	b.write(".git/hooks/pre-commit", "#!/bin/sh\necho ran > hook.txt\n", b.dir)
	if err := os.Chmod(filepath.Join(b.dir, ".git/hooks/pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.run(sh("s1", `git commit -m "first"`))
	if k := b.user.kinds(); k != "host_command" {
		t.Fatalf("asked: %s", k)
	}
	has(t, "the question", b.user.asked[0].Title, "outside the sandbox", "git cannot do this in the sandbox")
	b.want("hook.txt", "ran\n")
	if got := b.git("log", "--format=%s"); got != "first" {
		t.Errorf("log: %q", got)
	}
}

// Another tool's write replaces what a command left in the layer.
func TestTurnCommandsSeeOtherTools(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.run(planCall([]string{"b.txt"}, "make"),
		sh("s1", "echo staged > b.txt; echo staged > c.txt"),
		matrixCall("w1", "write_file", `{"path":"b.txt","content":"tool b\n"}`),
		matrixCall("w2", "write_file", `{"path":"c.txt","content":"tool c\n"}`),
		sh("s2", "cat b.txt c.txt | tr '\\n' '-'"))
	has(t, "the model's messages", b.model(), "tool b-tool c-")
	b.want("c.txt", "tool c\n")
	if strings.Contains(b.user.kinds(), "keep_files") {
		t.Errorf("asked about a file another tool wrote: %s", b.user.kinds())
	}
}

// A command with network does not see what waits in the sandbox. It is refused
// before anything runs when it names such a file, and its files are not taken
// when it writes one anyway.
func TestTurnNetworkCommandKeepsWhatWaits(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.run(sh("s1", "echo draft > notes.txt"),
		shNeeds("s2", "cp notes.txt sent.txt", "network"),
		shNeeds("s3", `python3 -c "open('no'+'tes.txt','w').write('new')"`, "network"),
		sh("s4", "cat notes.txt | sed 's/^/still /'"))
	m := b.model()
	has(t, "the model's messages", m, "could need or overwrite notes.txt", "Nothing ran and nothing was lost", "files that wait in the sandbox: notes.txt", "still draft")
	if k := b.user.kinds(); k != "host_command keep_files" {
		t.Errorf("asked: %s", k)
	}
	b.want("notes.txt", "draft\n")
	b.want("sent.txt", "(none)")
}

// The question about access also says that the command runs a file written in
// this turn, and it is asked once.
func TestTurnNamesWrittenFilesInTheQuestion(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.run(matrixCall("w1", "write_file", `{"path":"get.py","content":"print(1)\n"}`),
		shNeeds("s1", "python3 get.py", "network"))
	if k := b.user.kinds(); k != "host_command" {
		t.Fatalf("asked: %s", k)
	}
	has(t, "the question", b.user.asked[0].Title, "It runs get.py, which was changed in this turn")

	b = newBoxTurn(t, b.engine)
	b.run(planCall([]string{"get.py"}, "make"), sh("s1", `python3 -c "open('get'+'.py','w').write('print(1)')"`), shNeeds("s2", "python3 get.py", "network"))
	has(t, "the question", b.user.asked[len(b.user.asked)-1].Title, "It runs get.py, which was changed in this turn")
}

// Quit ends the turn: no further question, and what was not kept is listed.
func TestTurnQuitKeepsNothingMore(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.user.answer = func(q interaction.Question) interaction.Answer {
		if q.Kind == interaction.HostCommand {
			return interaction.Answer{Choice: interaction.ChoiceQuit}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	b.run(sh("s1", "echo x > extra.txt"), shNeeds("s2", "make", "network"))
	if k := b.user.kinds(); k != "host_command" || b.res.ExitCode != 3 {
		t.Fatalf("asked: %s, exit %d", k, b.res.ExitCode)
	}
	b.want("extra.txt", "(none)")
	has(t, "the list", b.warnings(), "not kept from the sandbox:")
}

// Lookups run in the box and keep nothing. Host checks still see the machine.
func TestLookupTurn(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	t.Setenv("KONSOLAI_FAKE_KEY", "FAKE-SECRET-VALUE")
	b.write("secret.txt", "home file\n", os.Getenv("HOME"))
	b.intent = "lookup"
	b.run(sh("s1", "cat a.txt"), sh("s2", "ls -A ~ | sed 's/^/home:/'"), sh("s3", "ps -e -o comm= | grep -c . | sed 's/^/count=/'"))
	m := b.model()
	has(t, "the model's messages", m, `one\n`)
	for _, leak := range []string{"FAKE-SECRET-VALUE", "home:secret.txt", "home:.gitconfig"} {
		if strings.Contains(m, leak) {
			t.Errorf("the lookup saw %q", leak)
		}
	}
	if len(b.user.asked) != 0 {
		t.Errorf("asked: %s", b.user.kinds())
	}
}

// The configuration inside a project is hidden from commands.
func TestTurnHidesTheConfiguration(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	b.write("conf/settings.yml", "FAKE-CONFIG\n", b.dir)
	b.write("conf/settings.yml.bak-1", "FAKE-CONFIG\n", b.dir)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(b.dir, "conf/settings.yml"))
	b.run(sh("s1", "echo start; cat conf/*; echo end"))
	m := b.model()
	has(t, "the model's messages", m, "start")
	if strings.Contains(m, "FAKE-CONFIG") {
		t.Error("a command read the configuration")
	}
}

// A scout has its own box: it reads the project, keeps nothing and never
// reaches the machine. Without a sandbox it has no shell.
func TestScoutCommandsStayInTheBox(t *testing.T) {
	b := newBoxTurn(t, boxEngine(t))
	run := func(e sandbox.Engine) string {
		b.bodies = nil
		client := scriptModelBodies(t, []llm.Message{
			sh("s1", "ps -e"), sh("s2", "cat a.txt"), shNeeds("s3", "cat a.txt", "network"),
			sh("s4", "wc -c a.txt"), llm.Message{Role: llm.RoleAssistant, Content: "found"},
		}, &b.bodies)
		r := testRunner(t, client, b.user)
		r.Sandbox = e
		g, err := safety.NewAt(b.dir, b.dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg := r.scoutBase(scout.Config{ID: "s1", Task: "look", Guard: g, MaxSteps: 8,
			Files: func(context.Context) ([]string, error) { return nil, nil }}, agent.Model{})
		cfg.Client = client
		if res := scout.Run(context.Background(), cfg); e == b.engine && res.Status != event.AgentDone {
			t.Fatalf("scout: %+v", res)
		}
		return b.model()
	}
	m := run(b.engine)
	has(t, "the model's messages", m, `one\n`, "sub-agents run inside a sandbox and cannot see", "sub-agents have no network")
	if m = run(noEngine{}); !strings.Contains(m, "unknown tool run_shell") || strings.Contains(m, `one\n`) {
		t.Error("a scout without a sandbox still has a shell")
	}
	if len(b.user.asked) != 0 {
		t.Errorf("asked: %s", b.user.kinds())
	}
}
