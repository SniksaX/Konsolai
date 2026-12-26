package web_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/testsupport/grow"
)

// An app that the memory limit stopped says why, and starts again in its folder
// after the usual question. The last turn named no command.
func TestStartAgain(t *testing.T) {
	m := apps.New()
	m.Limits = limits.New(limits.Options{NoSystemd: true, Max: 80 << 20})
	t.Cleanup(func() { m.Close(time.Second) })
	server := startSandboxSiteWith(t, m, writesA, ends)
	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, f := stream.collectUntilQuestion()
	server.answerQuestion(turnID, f.question(t).QuestionID, "approve")
	stream.collectUntilClosed()
	server.requireNoActiveTurns()

	root, err := filepath.EvalSymlinks(server.projectDir)
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	grow.Copy(t, sub)
	const command = "test -e fixed && exec sleep 60; GROW_MB=200 ./grow"
	app, err := m.Start(context.Background(), apps.Spec{SessionID: id, Project: root, Folder: "sub", Command: command, Env: os.Environ()})
	if err != nil || app.Reason == "" {
		t.Fatalf("%+v, %v", app, err)
	}
	if list := server.appsOf(); len(list) != 1 || list[0]["state"] != "ended" || list[0]["reason"] != app.Reason || !strings.HasPrefix(app.Reason, "Stopped at 80 MB of memory after ") {
		t.Fatalf("apps %v", list)
	}

	if status, body := server.post("/api/sessions/" + id + "/start-app?again=nope"); status != http.StatusConflict || !strings.Contains(mustJSON(t, body), "cannot be started again") {
		t.Errorf("another app: %d %v", status, body)
	}
	if err := os.WriteFile(filepath.Join(sub, "fixed"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	status, body := server.post("/api/sessions/" + id + "/start-app?again=" + app.ID)
	if status != http.StatusCreated {
		t.Fatalf("start: %d %v", status, body)
	}
	turnID = body["turn_id"].(string)
	started := server.openEventsForTurn(turnID)
	defer started.close()
	_, f = started.collectUntilQuestion()
	if q := f.question(t); q.Kind != "start_app" || !strings.Contains(string(f.Data), `"folder":"sub"`) || len(server.appsOf()) != 1 {
		t.Fatalf("question %s", f.Data)
	}
	server.answerQuestion(turnID, f.question(t).QuestionID, "approve")
	if end := ended(t, started.collectUntilClosed()); end["exit_code"] != 0.0 || end["start"] != nil {
		t.Errorf("end %v", end)
	}
	if list := server.appsOf(); len(list) != 1 || list[0]["state"] != "running" || list[0]["folder"] != "sub" || list[0]["reason"] != nil {
		t.Errorf("apps %v", list)
	}
}
