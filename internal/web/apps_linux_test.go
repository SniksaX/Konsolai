package web_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/web"
)

const serverScript = "import sys, http.server\nprint('up', flush=True)\nhttp.server.HTTPServer(('127.0.0.1', int(sys.argv[1])), http.server.SimpleHTTPRequestHandler).serve_forever()\n"

// appsOf is GET /api/apps.
func (a *approvalServer) appsOf() []map[string]any {
	a.t.Helper()
	status, raw := a.getRaw("/api/apps")
	var out struct {
		Apps []map[string]any `json:"apps"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || status != http.StatusOK || out.Apps == nil {
		a.t.Fatalf("apps: %d %s", status, raw)
	}
	return out.Apps
}

// The button starts the stored command after the usual question, and the three
// routes show, read and stop the app.
func TestStartAppRoute(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	command := fmt.Sprintf("python3 server.py %d", port)
	m := apps.New()
	t.Cleanup(func() { m.Close(time.Second) })
	server := startSandboxSiteWith(t, m, toolCall("w", "write_file", map[string]any{"path": "server.py", "content": serverScript}),
		toolCall("f", "finish", map[string]any{"summary": "done", "start_command": command, "start_port": port}))
	if list := server.appsOf(); len(list) != 0 {
		t.Fatalf("apps %v", list)
	}

	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, f := stream.collectUntilQuestion()
	if status, _ := server.post("/api/sessions/" + id + "/start-app"); status != http.StatusConflict {
		t.Errorf("while the turn runs: %d", status)
	}
	server.answerQuestion(turnID, f.question(t).QuestionID, "approve")
	want := fmt.Sprintf(`{"command":"%s","port":%d}`, command, port)
	if end := ended(t, stream.collectUntilClosed()); mustJSON(t, end["start"]) != want {
		t.Errorf("end %v", end)
	}
	server.requireNoActiveTurns()
	if turns := mustJSON(t, server.sessionDetail(id)["turns"]); !strings.Contains(turns, `"start":`+want) {
		t.Errorf("turns %s", turns)
	}

	if status, _ := server.post("/api/sessions/00000000-0000-0000-0000-000000000000/start-app"); status != http.StatusNotFound {
		t.Errorf("another session: %d", status)
	}
	status, body := server.post("/api/sessions/" + id + "/start-app")
	if status != http.StatusCreated || body["session_id"] != id {
		t.Fatalf("start: %d %v", status, body)
	}
	turnID = body["turn_id"].(string)
	started := server.openEventsForTurn(turnID)
	defer started.close()
	_, f = started.collectUntilQuestion()
	q := f.question(t)
	if q.Kind != "start_app" || !strings.Contains(q.Detail, command) || !q.choiceDecision("approve") || !q.choiceDecision("reject") ||
		!strings.Contains(string(f.Data), fmt.Sprintf(`"app":{"command":"%s","folder":".","port":%d,"replaces":""}`, command, port)) {
		t.Fatalf("question %s", f.Data)
	}
	server.answerQuestion(turnID, q.QuestionID, "approve")
	if end := ended(t, started.collectUntilClosed()); end["exit_code"] != 0.0 {
		t.Errorf("end %v", end)
	}
	list := server.appsOf()
	if len(list) != 1 || list[0]["state"] != "running" || list[0]["url"] != fmt.Sprintf("http://localhost:%d", port) || list[0]["session_id"] != id || list[0]["exit_code"] != nil {
		t.Fatalf("apps %v", list)
	}
	app := "/api/apps/" + list[0]["id"].(string)
	if status, raw := server.getRaw(app + "/output"); status != http.StatusOK || !strings.Contains(string(raw), `"output":"up\n`) || !strings.Contains(string(raw), `"truncated":false`) {
		t.Errorf("output: %d %s", status, raw)
	}
	if status, _ := server.post(app + "/stop"); status != http.StatusNoContent || len(server.appsOf()) != 0 {
		t.Errorf("stop: %d, left %v", status, server.appsOf())
	}
	if status, _ := server.post(app + "/stop"); status != http.StatusNotFound {
		t.Errorf("a second stop: %d", status)
	}
	if status, _ := server.getRaw(app + "/output"); status != http.StatusNotFound {
		t.Errorf("the output after the stop: %d", status)
	}
}

func TestNothingToStart(t *testing.T) {
	server := startSandboxSiteWith(t, apps.New(), writesA, ends)
	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, f := stream.collectUntilQuestion()
	server.answerQuestion(turnID, f.question(t).QuestionID, "approve")
	if end := ended(t, stream.collectUntilClosed()); end["start"] != nil {
		t.Errorf("end %v", end)
	}
	server.requireNoActiveTurns()
	if status, body := server.post("/api/sessions/" + id + "/start-app"); status != http.StatusConflict || !strings.Contains(mustJSON(t, body), "There is nothing to start") {
		t.Errorf("%d %v", status, body)
	}
}

// Ctrl+C and SIGTERM end the context of the server, and the apps with it.
func TestServeEndsTheApps(t *testing.T) {
	m := apps.New()
	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	app, err := m.Start(context.Background(), apps.Spec{Project: t.TempDir(), Folder: ".", Port: port, Env: os.Environ(),
		Command: fmt.Sprintf("python3 -m http.server --bind 127.0.0.1 %d", port)})
	if err != nil || app.State != apps.Running {
		t.Fatalf("%+v, %v", app, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = web.Serve(ctx, web.RunOptions{NoOpen: true, Options: web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: t.TempDir(), Version: "test", Apps: m, Models: []web.Model{{Name: "main", Model: "m"}},
	}}, func(string) { cancel() })
	if err != nil {
		t.Fatal(err)
	}
	if list := m.List(); len(list) != 1 || list[0].State != apps.Ended {
		t.Errorf("apps %+v", list)
	}
}
