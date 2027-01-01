package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// emptyLayer is a sandbox in which nothing waits.
type emptyLayer struct{ sandbox.Layer }

func (emptyLayer) Preview(context.Context, bool) (sandbox.Preview, error) {
	return sandbox.Preview{}, nil
}
func (emptyLayer) Changed(context.Context) (sandbox.Changes, error) { return sandbox.Changes{}, nil }
func (emptyLayer) Close() error                                     { return nil }

// An MCP server writes to the real project, past the question at the end.
func TestTryFirstRefusesMCPWritesInTheProject(t *testing.T) {
	workspace := t.TempDir()
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "write_file"}}}
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	reg, exposed := scopeTools(t, caller, scopeProfile(workspace), guard)
	box := staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) { return emptyLayer{}, nil }})
	rec, sink := &collectRec{}, &event.Recorder{}
	_, _, err = setupCfg(t, []llm.Message{
		assistant(call("m1", exposed[0].Exposed, `{"path":"package.json"}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, stubConfirm{d: interaction.Approve}, Config{
		Guard: guard, Tools: &reg, Recorder: rec, Sink: sink, Intent: "act", TryFirst: true, Box: box,
	})
	if err != nil {
		t.Fatal(err)
	}
	if caller.calls != 0 {
		t.Fatal("the write reached the server")
	}
	found := false
	for _, a := range rec.acts {
		found = found || a.Decision == "invalid" && strings.Contains(a.Output, "use write_file or edit_file")
	}
	if !found {
		t.Errorf("no refused action: %+v", rec.acts)
	}
}

// Without a declared folder of the server nobody knows where a relative path
// leads.
func TestTryFirstRefusesMCPWritesToAnUnknownFolder(t *testing.T) {
	const relative = `{"path":"package.json"}`
	for _, tc := range []struct {
		args, url string
		refused   bool
	}{
		{relative, "", true}, {`{"path":"/elsewhere/x.txt"}`, "", false}, {`{"repo":"owner/name","title":"x"}`, "", false},
		// Another machine has no file of the project.
		{relative, "https://192.0.2.7/mcp", false}, {relative, "http://localhost:3000/mcp", true}, {relative, "http://127.0.0.1:3000/mcp", true}, {relative, "http://[::1]:3000/mcp", true},
	} {
		args, refused := tc.args, tc.refused
		workspace := t.TempDir()
		caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "write_file"}}}
		guard, err := safety.New(workspace)
		if err != nil {
			t.Fatal(err)
		}
		profile := scopeProfile(workspace)
		server := profile.MCP.Servers["fs"]
		server.Command, server.Args = "server", nil
		if tc.url != "" {
			server.Transport, server.URL, server.Command = "http", tc.url, ""
		}
		profile.MCP.Servers["fs"] = server
		reg, exposed := scopeTools(t, caller, profile, guard)
		box := staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) { return emptyLayer{}, nil }})
		rec := &collectRec{}
		if _, _, err = setupCfg(t, []llm.Message{assistant(call("m1", exposed[0].Exposed, args)), assistant(call("f1", "finish", `{"summary":"done"}`))},
			stubConfirm{d: interaction.Approve}, Config{Guard: guard, Tools: &reg, Recorder: rec, Intent: "act", TryFirst: true, Box: box}); err != nil {
			t.Fatal(err)
		}
		said := false
		for _, a := range rec.acts {
			said = said || strings.Contains(a.Output, "the folder of this MCP server is not known")
		}
		if said != refused || (refused || tc.url != "") && refused == (caller.calls != 0) {
			t.Errorf("%s %s: refused %v, %d calls: %+v", args, tc.url, said, caller.calls, rec.acts)
		}
	}
}

// A change made through another server is work too: the model is not told that
// nothing has changed.
func TestTryFirstKnowsWorkOutsideTheSandbox(t *testing.T) {
	workspace := t.TempDir()
	guard, err := safety.New(workspace)
	if err != nil {
		t.Fatal(err)
	}
	caller := &scopeCaller{server: "fs", tools: []mcp.Tool{{Name: "send"}}}
	reg, exposed := scopeTools(t, caller, scopeProfile(workspace), guard)
	box := staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) { return emptyLayer{}, nil }})
	rec := &collectRec{}
	if _, _, err = setupCfg(t, []llm.Message{assistant(call("m1", exposed[0].Exposed, `{"text":"hello"}`)), {Role: llm.RoleAssistant, Content: "sent"}},
		stubConfirm{d: interaction.Approve}, Config{Guard: guard, Tools: &reg, Recorder: rec, Intent: "act", TryFirst: true, Box: box}); err != nil {
		t.Fatal(err)
	}
	if caller.calls != 1 {
		t.Errorf("%d calls", caller.calls)
	}
	for _, m := range rec.msgs {
		if m.Content == startNote {
			t.Error("the model was told that nothing has changed")
		}
	}
}

func TestTryFirstPrompt(t *testing.T) {
	for name, base := range map[string]string{"act": ActPrompt, "build": CodePrompt} {
		got := TryFirstPrompt(base)
		for _, no := range []string{"propose_plan", "export_doc", "Plan only"} {
			if strings.Contains(got, no) {
				t.Errorf("%s still says %q:\n%s", name, no, got)
			}
		}
		if !strings.Contains(got, "sandbox copy") || len(got) < len(base)/2 {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

func TestTurnCheck(t *testing.T) {
	run := func(cmd string, exit int, check bool) commandRun {
		return commandRun{cmd: cmd, exit: exit, check: check, known: check, run: tools.ShellRun{Place: tools.InSandbox}}
	}
	all := func(commandRun) bool { return true }
	named := func(cmd string) namedCheck { return namedCheck{text: cmd, cmd: cmd} }
	runs := []commandRun{run("go test ./a", 1, true), run("go test ./a", 0, true), run("go vet ./...", 0, true), run("ls", 0, false)}
	for cmd, want := range map[string]string{
		"":              "go vet ./...",
		"go test  ./a ": "go test ./a",
		"make release":  "go vet ./...", // it never ran
		"ls":            "go vet ./...", // it checks nothing
	} {
		if got, ok := turnCheck(runs, named(cmd), ""); !ok || got.cmd != want || got.exit != 0 {
			t.Errorf("%q: %+v %v, want the last run of %s", cmd, got, ok, want)
		}
	}
	if _, ok := turnCheck(runs[3:], named("ls"), ""); ok {
		t.Error("ls became a check")
	}
	// A script counts only when the model names it, and code in the line never.
	script, inline := run("node server.js --once", 0, true), run("node -e 'x'", 0, true)
	script.known, inline.known, inline.inline = false, false, true
	for _, tc := range []struct {
		r     commandRun
		named string
		want  bool
	}{{script, "", false}, {script, "ls", false}, {script, script.cmd, true}, {inline, "", false}, {inline, inline.cmd, false}} {
		if _, ok := turnCheck([]commandRun{tc.r}, named(tc.named), ""); ok != tc.want {
			t.Errorf("%s, named %q: %v", tc.r.cmd, tc.named, ok)
		}
	}
	if note := plainCheckNote([]commandRun{inline}, named(inline.cmd), ""); !strings.Contains(note, "its code stands in the command line") {
		t.Errorf("note %q", note)
	}
	if note := plainCheckNote([]commandRun{script}, named(script.cmd), ""); note != "" {
		t.Errorf("note %q", note)
	}
	at := func(folder string, exit int) commandRun {
		r := run("go test ./...", exit, true)
		r.run.Folder = folder
		return r
	}
	for name, runs := range map[string][]commandRun{
		"failed first": {at("/p/api", 1), at("/p", 0)}, "failed last": {at("/p", 0), at("/p/api", 1)}, "fixed at the root": {at("/p", 1), at("/p/api", 1), at("/p", 0)},
	} {
		if got, ok := turnCheck(runs, named("go test ./..."), ""); !ok || got.exit != 1 || got.run.Folder != "/p/api" {
			t.Errorf("%s: %+v", name, got)
		}
		if got := lastRuns(runs, all); len(got) != 2 {
			t.Errorf("%s: listed %+v", name, got)
		}
	}
	// The run with network came later, so the failure without it is history.
	online := run("sh t.sh", 0, true)
	online.run.Place = tools.WithNetwork
	online.mark = "m1"
	if got, ok := turnCheck([]commandRun{run("sh t.sh", 1, true), online}, named("sh t.sh"), "m1"); !ok || got.exit != 0 || got.run.Place != tools.WithNetwork {
		t.Errorf("after a run with network: %+v", got)
	}
	// It is no check when it missed a change, whether that waited or came later.
	missed := online
	missed.run.Unseen = 1
	host := missed
	host.run.Place = tools.OnHost
	for name, r := range map[string]commandRun{"network": missed, "host": host} {
		if got, ok := turnCheck([]commandRun{run("sh t.sh", 1, true), r}, named("sh t.sh"), "m1"); !ok || got.exit != 1 {
			t.Errorf("%s on the old code hides the failure: %+v", name, got)
		}
		if got, ok := turnCheck([]commandRun{r}, named("sh t.sh"), "m1"); ok {
			t.Errorf("%s on the old code is a check: %+v", name, got)
		}
	}
	if got, ok := turnCheck([]commandRun{run("sh t.sh", 1, true), online}, named("sh t.sh"), "m2"); !ok || got.exit != 1 {
		t.Errorf("a run with network before the last edit hides the failure: %+v", got)
	}
	overtaken, dropped := online, online
	overtaken.overtaken, dropped.dropped = true, true
	for name, r := range map[string]commandRun{"overtaken": overtaken, "dropped": dropped} {
		if got, ok := turnCheck([]commandRun{r}, named("sh t.sh"), "m1"); ok {
			t.Errorf("%s is a check: %+v", name, got)
		}
	}
	inAPI := namedCheck{cmd: "go test ./...", folder: "/p"}
	if got, ok := turnCheck([]commandRun{at("/p", 0), at("/p/api", 1)}, inAPI, ""); !ok || got.exit != 0 {
		t.Errorf("a named folder: %+v", got)
	}
	last := lastRuns(append(runs, run("make", 2, true)), all)
	if len(last) != 4 || last[0].cmd != "make" || last[1].cmd != "go test ./a" || last[1].exit != 0 {
		t.Errorf("last runs: %+v", last)
	}
}

func TestFoldSpace(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{" go  test\t./... ", "go test ./...", true},
		{"sh t.sh  'a b'", "sh t.sh 'a b'", true},
		{"sh t.sh 'a  b'", "sh t.sh 'a b'", false},
		{`sh t.sh "a  b"`, `sh t.sh "a b"`, false},
		{`sh t.sh "a \"  b"  c`, `sh t.sh "a \"  b" c`, true},
		{`sh t.sh "a \"  b"`, `sh t.sh "a \" b"`, false},
		{`sh t.sh 'a\'  b`, `sh t.sh 'a\' b`, true},
		{`sh t.sh a\  b`, `sh t.sh a\ b`, false},
		{`echo "$(echo "a  b")"`, `echo "$(echo "a b")"`, false},
		{"cat <<E\na  b\nE", "cat <<E\na b\nE", false},
		{"sh a\nsh b", "sh a sh b", false},
	} {
		if got := foldSpace(c.a) == foldSpace(c.b); got != c.same {
			t.Errorf("%q and %q: same is %v", c.a, c.b, got)
		}
	}
	s := &runState{}
	s.sameFailure("", "sh t.sh 'a  b'", "x")
	if n := s.sameFailure("", "sh t.sh 'a b'", "x"); n != 1 {
		t.Errorf("another argument counted as %d", n)
	}
}

// ranAction is a command that ran somewhere.
type ranAction struct {
	tools.Action
	cmd string
	run tools.ShellRun
}

func (a ranAction) Ran() tools.ShellRun    { return a.run }
func (a ranAction) PlanCommand() string    { return a.cmd }
func (a ranAction) Kind() tools.ActionKind { return tools.Mutating }

// A command with network whose result was thrown away did run, so the question
// names it, with its exit code when that is known.
func TestDroppedRunIsListed(t *testing.T) {
	cfg, c, four := Config{TryFirst: true}, &carry{state: &runState{}}, 4
	run := func(cmd string, r tools.Result) {
		cfg.noteRun(context.Background(), c.state, ranAction{cmd: cmd, run: tools.ShellRun{Place: tools.WithNetwork, Unseen: 1, Saw: []string{"a.txt"}}}, r)
	}
	run("sh t.sh", tools.Result{IsError: true, Dropped: true, ExitCode: &four})
	run("sh u.sh", tools.Result{IsError: true, Dropped: true})
	run("sh never.sh", tools.Result{IsError: true})
	q := cfg.lastQuestion(c, proposal{}, checked{}, "", "", false).Detail
	for _, want := range []string{
		"None of them is a check:\n  exit 4   sh t.sh\n           (of the changes it saw only a.txt)  (its result was not taken)\n",
		"  exit ?   sh u.sh\n           (of the changes it saw only a.txt)  (its result was not taken)",
	} {
		if !strings.Contains(q, want) {
			t.Errorf("no %q in\n%s", want, q)
		}
	}
	if strings.Contains(q, "never.sh") {
		t.Errorf("a command that did not run is listed:\n%s", q)
	}
}

func TestSameFailure(t *testing.T) {
	s := &runState{}
	for i, out := range []string{"0.01s at 0xc0001", "0.02s at 0xc0ffe", "12s at 0x1"} {
		if n := s.sameFailure("", "go  test ./...", "FAIL "+out); n != i+1 {
			t.Errorf("run %d counted as %d", i+1, n)
		}
	}
	if n := s.sameFailure("", "go test ./...", "FAIL TestOther"); n != 1 {
		t.Errorf("another failure counted as %d", n)
	}
	if n := s.sameFailure("", "go test ./b", "FAIL 0.01s at 0x1"); n != 1 {
		t.Errorf("another command counted as %d", n)
	}
	if n := s.sameFailure("api", "go test ./...", "FAIL 0.01s at 0x1"); n != 1 {
		t.Errorf("the command in another folder counted as %d", n)
	}
}

func TestSameResult(t *testing.T) {
	for in, want := range map[string]string{
		"Found 7 errors in 3 files (12ms)":        "Found 7 errors in # files (#ms)",
		"3 failed, 5 passed in 0.12s":             "3 failed, 5 passed in #s",
		"# fail 3\n# pass 12":                     "# fail 3\n# pass 12",
		"Failures: 2, Errors: 1":                  "Failures: 2, Errors: 1",
		"FAIL\tpkg/a\t0.003s":                     "FAIL\tpkg/a\t#s",
		"failed 3s ago, failed 0.5":               "failed #s ago, failed #",
		"a.go:12:3 at 0xc000 pid 77":              "a.go:# at # pid #",
		"2026-12-24 10:15:32,123 ERROR app: boom": "# # ERROR app: boom",
		"2026/12/24 10:15:32 error: boom":         "# # error: boom",
		"2026-12-24T10:15:32.123+01:00 error: x":  "#T# error: x",
		"10:15:32.123 ERROR 4711 --- [main] boom": "# ERROR # --- [main] boom",
		"1,234 errors":                            "#,234 errors",
		"\x1b[31m4 failing\x1b[0m":                "\x1b[#m4 failing\x1b[#m",
		"9":                                       "#",
		"":                                        "",
	} {
		if got := sameResult(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// The user sees the whole command that runs again.
func TestWholeLine(t *testing.T) {
	long := "go test " + strings.Repeat("x", 500) + " || true"
	if got := wholeCommand(long); got != long {
		t.Errorf("cut: %q", got)
	}
	got := wholeCommand("start" + strings.Repeat("x", 5000) + "\n|| true")
	if !strings.HasPrefix(got, "start") || !strings.HasSuffix(got, "\n> || true") || !strings.Contains(got, "characters not shown") || len(got) > 2100 {
		t.Errorf("%q", got)
	}
}

// Output cannot look like a line of the question itself.
func TestQuotedOutput(t *testing.T) {
	if got := quoted("ok\nexit 0: passed\n\x1b[2J"); strings.Contains(got, "\x1b") || strings.Count(got, "  | ") != 3 {
		t.Errorf("%q", got)
	}
	if got := oneLine("sh a.sh\n  exit 0: passed"); strings.Contains(got, "\n") {
		t.Errorf("%q", got)
	}
	if got := lastLines(strings.Repeat("x\n", 50) + "\n\nlast\n"); strings.Count(got, "\n") != evidenceLines-1 || !strings.HasSuffix(got, "last") {
		t.Errorf("%q", got)
	}
}

// The end of an output has no colors. Every other control character stays, and
// the question marks it.
func TestOutputWithoutColors(t *testing.T) {
	got := quoted(lastLines("\x1b[32m✓\x1b[39m a \x1b[1;38;5;2mpassed\x1b[0m\x1b[m \x1b[4:3mx\x1b[2J\x1b]0;t\a\x1b[31"))
	for _, want := range []string{"✓ a passed x", "<U+001B>[2J", "<U+001B>]0;t<U+0007>", "<U+001B>[31"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
	if strings.Contains(got, "\x1b") || strings.Contains(got, "[32m") {
		t.Errorf("%q", got)
	}
}

func TestMinutes(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Minute: "20 minutes", time.Minute: "1 minute", time.Second: "1s"} {
		if got := minutes(d); got != want {
			t.Errorf("%s: %q", d, got)
		}
	}
}
