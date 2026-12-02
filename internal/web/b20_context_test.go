package web_test

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"net/http/httptest"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// b20TurnReply is a finish call whose summary reads like an offer, which is the
// shape that used to trip the clarification carry-over on a new web session.
func b20TurnReply() llm.Message {
	return testsupport.Assistant(testsupport.ToolCall("f1", "finish", `{"summary":"Created the module; run go build or go test"}`))
}

// b20Server builds one real web server over a fresh runner. The memory variant
// has no store service, so the local last-session file is written under the
// temp XDG directories; the Postgres variant uses the test database and skips
// cleanly without it.
func b20Server(t *testing.T, backend string, replies ...llm.Message) *approvalServer {
	t.Helper()
	if backend == "postgres" {
		if os.Getenv("KONSOLAI_TEST_DATABASE_URL") == "" {
			t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
		}
		server := startPostgresWeb(t, approvalActDecision, replies...)
		return server.approvalServer
	}
	// The in-memory backend shares one session service between the runner and
	// the page, exactly like the Postgres path shares one store.
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, provider, endpoint := testsupport.NewProvider(t, approvalActDecision, replies...)
	profile := approvalProfile(endpoint)
	svc := session.NewMemory(session.MemoryOptions{})
	mem := memory.NewGuardService(svc, nil)
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: mem,
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "not-saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	return &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: svc}
}

// b20ClearAll clears every session through the real page route.
func b20ClearAll(t *testing.T, a *approvalServer) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"scope": "all", "include_facts": false, "confirm": "clear all history"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/sessions/clear", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("clear all history: status %d body %s", resp.StatusCode, raw)
	}
}

// b20StoredUserMessages returns the stored user-role message contents of one
// session through the real page API.
func b20StoredUserMessages(t *testing.T, a *approvalServer, sessionID string) []string {
	t.Helper()
	var detail struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+sessionID, &detail)
	out := make([]string, 0, 2)
	for _, message := range detail.Messages {
		if message.Role == "user" {
			out = append(out, message.Content)
		}
	}
	return out
}

// b20Message is one stored message through the page API.
type b20Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// b20StoredMessages returns all stored messages of one session.
func b20StoredMessages(t *testing.T, a *approvalServer, sessionID string) []b20Message {
	t.Helper()
	var detail struct {
		Messages []b20Message `json:"messages"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+sessionID, &detail)
	return detail.Messages
}

// b20ScanFiles returns every regular file under the temp XDG roots with its
// path and content, so a test can prove no carry-over content survives there.
func b20ScanFiles(t *testing.T, roots ...string) []string {
	t.Helper()
	var found []string
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, rerr := os.ReadFile(path)
			if rerr == nil {
				found = append(found, path+"\n"+string(b))
			}
			return nil
		})
	}
	return found
}

// TestNewSessionHasNoCarriedContext is B1: after one session ends, a NEW web
// session must start with no carried exchange. Before the fix the runner kept
// the previous turn and the short "hey !" reply took the clarification path,
// pasting "<previous_exchange>" into the model request and the stored user
// message. Then "Clear history" (all) plus a new session must leave no trace in
// the stored messages, the model request or any file under the temp XDG roots.
func TestNewSessionHasNoCarriedContext(t *testing.T) {
	for _, backend := range []string{"memory", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			xdgState := t.TempDir()
			xdgCache := t.TempDir()
			xdgConfig := t.TempDir()
			t.Setenv("XDG_STATE_HOME", xdgState)
			t.Setenv("XDG_CACHE_HOME", xdgCache)
			t.Setenv("XDG_CONFIG_HOME", xdgConfig)
			server := b20Server(t, backend,
				b20TurnReply(), // turn 1 finishes
				testsupport.ContentMessage("Hello my friend."), // turn 2 prose: the agent nudges, then
				b20TurnReply(), //   the nudge is followed by a finish
				b20TurnReply(), // turn 3 continuation
			)
			const oldMarker = "created the module and ran go build or go test"

			// Turn 1: one finished session that ends with an offer-like summary.
			turn1, session1 := server.postTurnIDs("create a Go module named shop and run go build or go test", "")
			stream := server.openEvents()
			assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
			_ = turn1
			if got := b20StoredUserMessages(t, server, session1); len(got) != 1 {
				t.Fatalf("turn 1 stored user messages %q", got)
			}

			// Seed the local last-session file with the old content, then clear
			// every history source through the page: it must remove the file.
			if err := memory.SaveLast(memory.LastSession{
				Profile: "web-approval",
				CWD:     server.projectDir,
				Title:   "old session",
				Messages: []llm.Message{
					{Role: llm.RoleUser, Content: "old question " + oldMarker},
					{Role: llm.RoleAssistant, Content: "old answer"},
				},
			}); err != nil {
				t.Fatalf("seed the last-session file: %v", err)
			}
			b20ClearAll(t, server)
			if _, err := os.Stat(memory.LastPath()); err == nil {
				t.Fatalf("clear history left the last-session file at %s", memory.LastPath())
			}

			// Turn 2: a brand new session with a short follow-up shape.
			before := len(server.provider.ChatRequests())
			turn2, session2 := server.postTurnIDs("hey !", "")
			stream2 := server.openEvents()
			assertTurnEnd(t, stream2.collectUntilClosed(), 0, "finished")
			_ = turn2
			for _, messages := range server.provider.ChatRequests()[before:] {
				for _, message := range messages {
					joined := message.Content
					if strings.Contains(joined, "previous_exchange") || strings.Contains(joined, oldMarker) {
						t.Fatalf("new session model request carried the old exchange: role=%s content=%q", message.Role, joined)
					}
				}
			}
			stored := b20StoredUserMessages(t, server, session2)
			if len(stored) != 1 || stored[0] != "hey !" {
				t.Fatalf("new session stored user message %q, want exactly the typed %q", stored, "hey !")
			}
			// B3: the reminder to the model is a system note, never a user
			// message, in the transcript or in the model request.
			notes := 0
			for _, message := range b20StoredMessages(t, server, session2) {
				if message.Role == "system" && strings.Contains(message.Content, "propose_plan") {
					notes++
				}
				if message.Role == "user" && strings.Contains(message.Content, "propose_plan") {
					t.Fatalf("the internal reminder was stored as a user message: %q", message.Content)
				}
			}
			if notes == 0 {
				t.Fatalf("no system reminder was stored for the nudged turn: %+v", b20StoredMessages(t, server, session2))
			}
			sawSystemNudge := false
			for _, messages := range server.provider.ChatRequests()[before:] {
				for _, message := range messages {
					if !strings.Contains(message.Content, "propose_plan") {
						continue
					}
					if message.Role == llm.RoleUser {
						t.Fatalf("the internal reminder reached the model as a user message: %q", message.Content)
					}
					sawSystemNudge = true
				}
			}
			if !sawSystemNudge {
				t.Fatal("the model request did not carry the reminder as a system note")
			}
			// Titles stay the typed text, never the internal note.
			var listed struct {
				Projects []struct {
					Sessions []struct {
						ID    string `json:"id"`
						Title string `json:"title"`
					} `json:"sessions"`
				} `json:"projects"`
			}
			e2eGetJSON(t, server, "/api/sessions", &listed)
			title := ""
			for _, project := range listed.Projects {
				for _, row := range project.Sessions {
					if row.ID == session2 {
						title = row.Title
					}
				}
			}
			if title != "hey !" {
				t.Fatalf("session title %q, want the typed text", title)
			}

			// Continuing the new session must send that session's own history and
			// nothing from the older one.
			before3 := len(server.provider.ChatRequests())
			_, session3 := e2ePostTurn(t, server, "what should we do next?", "", session2)
			stream3 := server.openEvents()
			assertTurnEnd(t, stream3.collectUntilClosed(), 0, "finished")
			if session3 != session2 {
				t.Fatalf("continued session %q, want %q", session3, session2)
			}
			sawHistory, sawOld := false, false
			for _, messages := range server.provider.ChatRequests()[before3:] {
				for _, message := range messages {
					if message.Role == llm.RoleUser && strings.Contains(message.Content, "hey !") {
						sawHistory = true
					}
					if strings.Contains(message.Content, oldMarker) || strings.Contains(message.Content, "previous_exchange") {
						sawOld = true
					}
				}
			}
			if !sawHistory {
				t.Fatalf("continuing the session did not send its stored history: %+v", server.provider.ChatRequests()[before3:])
			}
			if sawOld {
				t.Fatal("continuing the session sent content from another session")
			}

			for _, file := range b20ScanFiles(t, xdgState, xdgCache, xdgConfig) {
				if strings.Contains(file, oldMarker) || strings.Contains(file, "previous_exchange") {
					t.Fatalf("a temp XDG file still carries the old exchange:\n%s", file)
				}
			}
		})
	}
}
