package web_test

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// startSandboxSite is the page with the real sandbox, where a turn works first
// and asks at the end. The turns write to the history that the page reads.
func startSandboxSite(t *testing.T, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startSandboxSiteWith(t, nil, replies...)
}

// startSandboxSiteWith is startSandboxSite whose turns can start apps.
func startSandboxSiteWith(t *testing.T, running *apps.Manager, replies ...llm.Message) *approvalServer {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	dir, err := os.MkdirTemp("", "web-box-")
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
			t.Fatalf("the sandbox must work here: %s", s.Reason)
		}
		t.Skipf("no sandbox here: %s", s.Reason)
	}
	svc := session.NewMemory(session.MemoryOptions{})
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, func(o *web.Options) { o.Sessions, o.Apps = svc, running },
		func(p config.Profile, c *llm.Client, _ *testsupport.ScriptedProvider, cwd string) web.StartTurn {
			return app.WebStarter(app.WebStarterOptions{
				Profile: p, Client: c, Mem: memory.NewGuardService(svc, nil), Sandbox: e, Apps: running,
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: cwd,
			})
		}, replies...)
	server.sessions = svc
	if err := os.WriteFile(filepath.Join(server.projectDir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return server
}

func toolCall(id, name string, args map[string]any) llm.Message {
	raw, _ := json.Marshal(args)
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{
		ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: string(raw)},
	}}}
}

var (
	writesA = toolCall("w", "write_file", map[string]any{"path": "a.txt", "content": "two\n"})
	sleeps  = toolCall("s", "run_shell", map[string]any{"cmd": "echo now; sleep 30"})
	ends    = toolCall("f", "finish", map[string]any{"summary": "done"})
)

// post sends one request without a body and returns the status and the answer.
func (a *approvalServer) post(target string) (int, map[string]any) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.base+target, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

// say sends a message in a session that exists.
func (a *approvalServer) say(session, text string) string {
	a.t.Helper()
	body, _ := json.Marshal(map[string]string{"text": text, "session_id": session})
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", strings.NewReader(string(body)))
	if err != nil {
		a.t.Fatal(err)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		TurnID string `json:"turn_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusCreated {
		a.t.Fatalf("status %d: %v", resp.StatusCode, err)
	}
	return out.TurnID
}

// stopDuring stops the turn when the frame with word comes, and returns the
// question that follows.
func (s *approvalStream) stopDuring(server *approvalServer, turnID, word string) approvalQuestion {
	s.t.Helper()
	for {
		f, ok := s.next()
		if !ok || f.Type == "turn_ended" {
			s.t.Fatalf("no frame with %q", word)
		}
		if f.Type == "tool_output" && strings.Contains(string(f.Data), word) {
			break
		}
	}
	server.cancelTurn(turnID)
	_, f := s.collectUntilQuestion()
	return f.question(s.t)
}

const stoppedQuestion = "You stopped it. What about the work so far?"

// ended is the data of the turn_ended frame.
func ended(t *testing.T, frames []approvalFrame) map[string]any {
	t.Helper()
	for _, f := range frames {
		if f.Type == "turn_ended" {
			var env struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(f.Data, &env); err != nil {
				t.Fatal(err)
			}
			return env.Data
		}
	}
	t.Fatal("no turn_ended")
	return nil
}

// Stop on the page asks about the work so far. Another Stop at the question
// changes nothing, and a reloaded page still has it.
func TestStopKeepsTheQuestionOpen(t *testing.T) {
	server := startSandboxSite(t, writesA, sleeps, ends)
	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	q := stream.stopDuring(server, turnID, "now")
	for range 2 {
		if q.Title != stoppedQuestion || !q.choiceDecision("continue") || !q.choiceDecision("reject") {
			t.Fatalf("question %+v", q)
		}
		server.cancelTurn(turnID)
		_, f := stream.collectUntilQuestion()
		q = f.question(t)
	}
	open, _ := json.Marshal(server.sessionDetail(id)["active_turn"])
	if !strings.Contains(string(open), stoppedQuestion) || !strings.Contains(string(open), `"by_user":true`) {
		t.Errorf("a reloaded page gets %s", open)
	}
	server.wantFile("a.txt", "one\n")
	server.answerQuestion(turnID, q.QuestionID, "approve")
	end := ended(t, stream.collectUntilClosed())
	if end["exit_code"] != 130.0 || end["reason"] != "canceled by user" || end["bring_back"] != nil {
		t.Errorf("end %v", end)
	}
	server.wantFile("a.txt", "two\n")
}

// Keep nothing holds the work, its route opens the question again, and then it
// is gone.
func TestBringBackRoute(t *testing.T) {
	server := startSandboxSite(t, writesA, ends)
	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, f := stream.collectUntilQuestion()
	if status, body := server.post("/api/sessions/" + id + "/bring-back"); status != http.StatusConflict || !strings.Contains(mustJSON(t, body), "a turn is running") {
		t.Errorf("while the turn runs: %d %v", status, body)
	}
	first := f.question(t)
	server.answerQuestion(turnID, first.QuestionID, "reject")
	if end := ended(t, stream.collectUntilClosed()); end["bring_back"] != true || end["exit_code"] != 6.0 {
		t.Errorf("end %v", end)
	}
	server.requireNoActiveTurns()
	if server.sessionDetail(id)["bring_back"] != true {
		t.Error("the session does not say that the work can come back")
	}
	if status, _ := server.post("/api/sessions/00000000-0000-0000-0000-000000000000/bring-back"); status != http.StatusNotFound {
		t.Errorf("another session: %d", status)
	}
	messages := len(server.sessionDetail(id)["messages"].([]any))
	status, body := server.post("/api/sessions/" + id + "/bring-back")
	if status != http.StatusCreated || body["session_id"] != id {
		t.Fatalf("bring back: %d %v", status, body)
	}
	turnID = body["turn_id"].(string)
	again := server.openEventsForTurn(turnID)
	defer again.close()
	_, f = again.collectUntilQuestion()
	q := f.question(t)
	if q.Title != first.Title || q.Detail != first.Detail {
		t.Errorf("another question: %+v, was %+v", q, first)
	}
	if server.sessionDetail(id)["bring_back"] != nil {
		t.Error("the question is open and the work is still said to be held")
	}
	server.answerQuestion(turnID, q.QuestionID, "approve")
	if end := ended(t, again.collectUntilClosed()); end["exit_code"] != 0.0 || end["bring_back"] != nil || end["fallback_summary"] != nil {
		t.Errorf("end %v", end)
	}
	server.requireNoActiveTurns()
	server.wantFile("a.txt", "two\n")
	detail := server.sessionDetail(id)
	users := 0
	for _, m := range detail["messages"].([]any) {
		if m.(map[string]any)["role"] == "user" {
			users++
		}
	}
	if users != 1 || len(detail["messages"].([]any)) < messages {
		t.Errorf("%d messages of the user", users)
	}
	if flow := mustJSON(t, detail["turns"]); !strings.Contains(flow, `"outcome":"kept"`) || strings.Contains(flow, `"outcome":"dropped"`) {
		t.Errorf("turns %s", flow)
	}
	if status, body := server.post("/api/sessions/" + id + "/bring-back"); status != http.StatusConflict || !strings.Contains(mustJSON(t, body), "nothing to bring back") {
		t.Errorf("nothing held: %d %v", status, body)
	}
}

// "continue sorry" after a stop goes on with the work, on a page whose turns
// each have a runner of their own.
func TestContinueAfterAStop(t *testing.T) {
	writesB := toolCall("b", "write_file", map[string]any{"path": "b.txt", "content": "three\n"})
	server := startSandboxSite(t, writesA, sleeps, writesB, ends)
	turnID, id := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	q := stream.stopDuring(server, turnID, "now")
	server.answerQuestion(turnID, q.QuestionID, "reject")
	stream.collectUntilClosed()
	server.requireNoActiveTurns()

	turnID = server.say(id, "continue sorry")
	next := server.openEventsForTurn(turnID)
	defer next.close()
	_, f := next.collectUntilQuestion()
	server.answerQuestion(turnID, f.question(t).QuestionID, "approve")
	if end := ended(t, next.collectUntilClosed()); end["exit_code"] != 0.0 {
		t.Errorf("end %v", end)
	}
	server.wantFile("a.txt", "two\n")
	server.wantFile("b.txt", "three\n")
	if n := strings.Count(mustJSON(t, server.sessionDetail(id)["messages"]), `"role":"user"`); n != 2 {
		t.Errorf("%d messages of the user", n)
	}
}

// A deleted session and a server that stops end the held work, and a stopping
// server asks nothing.
func TestHeldWorkEndsWithItsSession(t *testing.T) {
	server := startSandboxSite(t, writesA, ends, writesA, sleeps, ends)
	hold := func() string {
		turnID, id := server.postTurnIDs("do the work", "")
		stream := server.openEventsForTurn(turnID)
		defer stream.close()
		_, f := stream.collectUntilQuestion()
		server.answerQuestion(turnID, f.question(t).QuestionID, "reject")
		stream.collectUntilClosed()
		server.requireNoActiveTurns()
		if !turn.HasHeld(id) {
			t.Fatal("not held")
		}
		return id
	}
	id := hold()
	req, _ := http.NewRequest(http.MethodDelete, server.base+"/api/sessions/"+id, nil)
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || turn.HasHeld(id) {
		t.Fatalf("delete: %d, held %v", resp.StatusCode, turn.HasHeld(id))
	}
	turnID, _ := server.postTurnIDs("do the work", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	for {
		f, ok := stream.next()
		if !ok {
			t.Fatal("no output")
		}
		if f.Type == "tool_output" && strings.Contains(string(f.Data), "now") {
			break
		}
	}
	server.srv.Shutdown()
	for _, f := range stream.collectUntilClosed() {
		if f.Type == "question" {
			t.Error("a stopping server asked")
		}
	}
	server.wantFile("a.txt", "one\n")
}
