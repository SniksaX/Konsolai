package web_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
)

// The button "Start the dev version" asks the usual question about the script of
// the project, and the dev version takes the place of the app.
func TestStartDev(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("no python3 here")
	}
	m := apps.New()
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
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	command := fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1", port)
	old, err := m.Start(context.Background(), apps.Spec{SessionID: id, Project: root, Folder: ".", Command: command, Port: port, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	if status, body := server.post("/api/sessions/" + id + "/start-app?dev=" + old.ID); status != http.StatusConflict || !strings.Contains(mustJSON(t, body), "no dev version") {
		t.Errorf("without a script: %d %v", status, body)
	}
	// The command comes from the project: the request only names the app.
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"scripts":{"dev":"exit 3"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	answer := func(decision string) {
		t.Helper()
		status, body := server.post("/api/sessions/" + id + "/start-app?dev=" + old.ID)
		if status != http.StatusCreated {
			t.Fatalf("start: %d %v", status, body)
		}
		turnID := body["turn_id"].(string)
		stream := server.openEventsForTurn(turnID)
		defer stream.close()
		_, f := stream.collectUntilQuestion()
		q := f.question(t)
		if data := string(f.Data); q.Kind != "start_app" || !strings.Contains(data, `"command":"npm run dev"`) || !strings.Contains(data, `"replaces":"`+command+`"`) {
			t.Fatalf("question %s", data)
		}
		server.answerQuestion(turnID, q.QuestionID, decision)
		stream.collectUntilClosed()
	}
	answer("reject")
	if list := server.appsOf(); len(list) != 1 || list[0]["id"] != old.ID || list[0]["state"] != "running" {
		t.Fatalf("after a no: %v", list)
	}
	answer("approve")
	if list := server.appsOf(); len(list) != 1 || list[0]["id"] == old.ID || list[0]["command"] != "npm run dev" || list[0]["folder"] != "." {
		t.Errorf("after a yes: %v", list)
	}
}
