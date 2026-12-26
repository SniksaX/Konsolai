package turn

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// newAppTurn is a try-first turn that can start apps, and the command of a tiny
// server on a free port.
func newAppTurn(t *testing.T) (b *boxTurn, start tools.StartCommand) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	b = newTryTurn(t, boxEngine(t))
	b.stoppable()
	m := apps.New()
	t.Cleanup(func() { m.Close(time.Second) })
	b.setup = func(r *Runner) { r.Apps = m }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	return b, tools.StartCommand{Command: fmt.Sprintf("python3 server.py %d", port), Port: port}
}

const serverScript = "import sys, http.server\nprint('up', flush=True)\nhttp.server.HTTPServer(('127.0.0.1', int(sys.argv[1])), http.server.SimpleHTTPRequestHandler).serve_forever()\n"

func (b *boxTurn) apps() []apps.App {
	r := &Runner{}
	b.setup(r)
	return r.Apps.List()
}

// The app needs the new file, so it starts after the user kept it, and the next
// turn knows its address.
func TestStartAppAfterKeep(t *testing.T) {
	b, start := newAppTurn(t)
	b.at(func(interaction.Question) interaction.Answer {
		if len(b.apps()) != 0 {
			t.Error("the app runs before the yes")
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	})
	b.run(write("w", "server.py", serverScript), matrixCall("s", tools.StartAppName, tools.StartAppCall(start)))
	if got := b.user.kinds(); b.res.ExitCode != 0 || got != "keep_files start_app" {
		t.Fatalf("exit %d %s, asked %s\n%s", b.res.ExitCode, b.res.Reason, got, b.warnings())
	}
	has(t, "what the model was sent", b.model(), "The app has not started yet: it needs the changes", "Say nothing about the start there: Konsolai shows the user whether the app runs")
	list, url := b.apps(), fmt.Sprintf("http://localhost:%d", start.Port)
	if len(list) != 1 || list[0].State != apps.Running || list[0].URL != url || list[0].SessionID != b.res.SessionID {
		t.Fatalf("apps %+v", list)
	}
	has(t, "the history", b.stored(), "system: App of this project: The app runs at "+url)
	before := b.request
	b.request = func(q *Request) { before(q); q.FullHistory = true }
	b.bodies = nil
	b.run()
	has(t, "the next turn", b.model(), "App of this project: The app runs at "+url)
}

func TestStartAppNeedsTheChanges(t *testing.T) {
	b, start := newAppTurn(t)
	b.at(pick(interaction.ChoiceReject, ""), pick(interaction.ChoiceApprove, ""))
	b.run(write("w", "server.py", serverScript), matrixCall("s", tools.StartAppName, tools.StartAppCall(start)))
	if got := b.user.kinds(); got != "keep_files" || len(b.apps()) != 0 {
		t.Fatalf("asked %s, apps %+v", got, b.apps())
	}
	has(t, "the history", b.stored(), "It was not started, because the changes were not kept.")
	// The work comes back and is kept, so the app starts too.
	b.again("")
	if got := b.user.kinds(); got != "keep_files start_app" || len(b.apps()) != 1 {
		t.Errorf("asked %s, apps %+v", got, b.apps())
	}
}

// finish names the command, and the button starts it without a model call. A
// second start asks whether the first app is replaced.
func TestStartButton(t *testing.T) {
	b, start := newAppTurn(t)
	b.at(pick(interaction.ChoiceApprove, ""))
	args, _ := json.Marshal(map[string]any{"summary": "done", "start_command": start.Command, "start_port": start.Port})
	b.run(write("w", "server.py", serverScript), matrixCall("f", "finish", string(args)))
	if b.res.Start == nil || *b.res.Start != start || b.user.kinds() != "keep_files" {
		t.Fatalf("start %+v, asked %s", b.res.Start, b.user.kinds())
	}
	if got, ok := StoredStart(context.Background(), b.mem, b.res.SessionID); !ok || got != start {
		t.Fatalf("stored %+v %v", got, ok)
	}
	press := func() {
		t.Helper()
		before := b.request
		defer func() { b.request = before }()
		b.request = func(q *Request) { before(q); q.Text, q.Intent, q.StartApp = "", "", true }
		b.bodies, b.user.asked = nil, nil
		b.run()
		if b.res.ExitCode != 0 || len(b.bodies) != 0 || b.user.kinds() != "start_app" {
			t.Fatalf("exit %d %s, %d model calls, asked %s", b.res.ExitCode, b.res.Reason, len(b.bodies), b.user.kinds())
		}
	}
	press()
	first := b.apps()
	if app := b.user.asked[0].App; len(first) != 1 || first[0].URL == "" || app.Command != start.Command || app.Port != start.Port || app.Replaces != "" {
		t.Fatalf("asked %+v, apps %+v", app, first)
	}
	press()
	if second := b.apps(); len(second) != 1 || second[0].ID == first[0].ID || second[0].URL == "" || b.user.asked[0].App.Replaces != start.Command {
		t.Errorf("asked %+v, apps %+v", b.user.asked[0].App, second)
	}
	if strings.Count(b.stored(), "user: ") != 1 {
		t.Error("the button wrote a message of the user")
	}
}

// Nothing is offered where the process ends with the turn or nobody answers.
func TestStartAppIsOffered(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*boxTurn)
		want   bool
	}{
		"try first":  {func(*boxTurn) {}, true},
		"plan first": {func(b *boxTurn) { b.flow = "plan_first" }, true},
		"/yes on":    {func(b *boxTurn) { b.yes, b.repl = true, true }, true},
		"--yes":      {func(b *boxTurn) { b.yes = true }, false},
		"one shot":   {func(b *boxTurn) { b.setup = nil }, false},
		"lookup":     {func(b *boxTurn) { b.intent = "lookup" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := newAppTurn(t)
			c.change(b)
			b.run([]llm.Message{}...)
			if len(b.bodies) == 0 {
				t.Fatalf("no request: exit %d %s", b.res.ExitCode, b.res.Reason)
			}
			for _, word := range []string{`"start_app"`, `"start_command"`} {
				if strings.Contains(b.bodies[0], word) != c.want {
					t.Errorf("%s offered: %v", word, !c.want)
				}
			}
		})
	}
}

// "/apps start" is a turn of the REPL: it asks and starts the app that ended,
// and the session stays open.
func TestStartAgain(t *testing.T) {
	b, _ := newAppTurn(t)
	b.at(pick(interaction.ChoiceApprove, ""))
	b.run()
	r := &Runner{}
	b.setup(r)
	press := func(id string) {
		t.Helper()
		before := b.request
		defer func() { b.request = before }()
		b.request = func(q *Request) {
			before(q)
			q.Text, q.Intent, q.StartApp, q.StartAgain, q.KeepOpen = "", "", true, id, true
		}
		b.bodies, b.user.asked = nil, nil
		b.run()
	}
	spec := apps.Spec{Project: t.TempDir(), Folder: ".", Command: "exit 3"}
	other, err := r.Apps.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if press(other.ID); b.res.ExitCode != 1 || b.user.kinds() != "" {
		t.Errorf("an app of another project: exit %d, asked %s", b.res.ExitCode, b.user.kinds())
	}
	spec.Project = b.dir
	first, err := r.Apps.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	press(first.ID)
	app, _ := r.Apps.Of(spec.Project)
	if b.res.ExitCode != 0 || b.user.kinds() != "start_app" || b.user.asked[0].App.Command != "exit 3" || app.ID == first.ID || app.Folder != "." || len(b.bodies) != 0 {
		t.Errorf("exit %d %s, asked %+v, app %+v", b.res.ExitCode, b.res.Reason, b.user.asked, app)
	}
}
