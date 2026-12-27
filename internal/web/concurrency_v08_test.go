package web_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// postTurnStatus POSTs a turn body without requiring success and returns the
// status, body and created ids.
func postTurnStatus(t *testing.T, server *approvalServer, body map[string]any) (int, []byte, string, string) {
	t.Helper()
	return postTurnBody(t, server, body)
}

// TestTurnWorkspaceWinsForANewSession covers the turn workspace contract: a new
// session runs in the requested directory (session cwd and guard base), while a
// continued session keeps its stored cwd and a mismatch is refused.
func TestTurnWorkspaceWinsForANewSession(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	workspace := t.TempDir()

	status, raw, turnID, sessionID := postTurnStatus(t, server, map[string]any{
		"text": "write a file", "workspace": workspace,
	})
	if status != http.StatusCreated {
		t.Fatalf("workspace turn: status %d body %s", status, raw)
	}
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)

	active := server.activeTurnFor(turnID)
	if active == nil || active.Workspace != workspace {
		t.Fatalf("active turn %+v, want workspace %q", active, workspace)
	}
	stored, err := server.sessions.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if filepath.Clean(stored.CWD) != filepath.Clean(workspace) {
		t.Fatalf("session cwd %q, want the workspace %q", stored.CWD, workspace)
	}

	server.answerQuestion(turnID, question.QuestionID, "approve")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	if content, err := os.ReadFile(filepath.Join(workspace, "a.txt")); err != nil || string(content) != "hello" {
		t.Fatalf("write in the workspace: %q %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(server.projectDir, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("write leaked into the server cwd: %v", err)
	}

	// A continued session keeps its stored cwd; another workspace is a 400.
	status, raw, _, _ = postTurnStatus(t, server, map[string]any{
		"text": "continue", "session_id": sessionID, "workspace": t.TempDir(),
	})
	if status != http.StatusBadRequest || !strings.Contains(string(raw), "workspace does not match the session") {
		t.Fatalf("mismatched workspace: status %d body %s", status, raw)
	}
	// The workspace uses the open-safety rule: a relative path and an absent
	// path are 400 invalid path, a system location or a sensitive directory is
	// 403 with the plain reason, and the error text never leaks the path.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(home, "config.yaml"))
	sensitive := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sensitive, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		workspace string
		want      int
		text      string
	}{
		{"relative/dir", http.StatusBadRequest, "invalid path"},
		{filepath.Join(workspace, "absent-child"), http.StatusBadRequest, "invalid path"},
		{"/etc", http.StatusForbidden, "system location"},
		{sensitive, http.StatusForbidden, "protected"},
	} {
		status, raw, _, _ = postTurnStatus(t, server, map[string]any{"text": "x", "workspace": tc.workspace})
		if status != tc.want || !strings.Contains(string(raw), tc.text) {
			t.Fatalf("workspace %q: status %d body %s, want %d %q", tc.workspace, status, raw, tc.want, tc.text)
		}
		if strings.Contains(string(raw), tc.workspace) && tc.workspace != "relative/dir" {
			t.Fatalf("workspace %q error leaks the path: %s", tc.workspace, raw)
		}
	}
}

// TestTurnWithoutWorkspaceUsesTheServerCWD pins the default: without a
// workspace the session and guard run in the server's configured cwd.
func TestTurnWithoutWorkspaceUsesTheServerCWD(t *testing.T) {
	server, blocker := startBlockerServer(t, nil)
	_, _, turnID, sessionID := postTurnStatus(t, server, map[string]any{"text": "hello"})
	blocker.waitStarted(t, sessionID)
	active := server.activeTurnFor(turnID)
	if active == nil || filepath.Clean(active.Workspace) != filepath.Clean(server.projectDir) {
		t.Fatalf("active turn %+v, want workspace %q", active, server.projectDir)
	}
	stored, err := server.sessions.SessionByID(context.Background(), sessionID)
	if err != nil || filepath.Clean(stored.CWD) != filepath.Clean(server.projectDir) {
		t.Fatalf("session cwd %v err=%v, want %q", stored.CWD, err, server.projectDir)
	}
	blocker.releaseTurn(sessionID)
}

// sessionTagStart is a start that emits a session-tagged line, so a test can
// prove one session's stream never carries another session's frames.
type sessionTagStart struct {
	mu      sync.Mutex
	release map[string]chan struct{}
}

func newSessionTagStart() *sessionTagStart {
	return &sessionTagStart{release: map[string]chan struct{}{}}
}

func (s *sessionTagStart) start() web.StartTurn {
	return func(ctx context.Context, req web.TurnRequest, sink event.Sink, _ interaction.Interactor) turn.Result {
		s.mu.Lock()
		release, ok := s.release[req.SessionID]
		if !ok {
			release = make(chan struct{})
			s.release[req.SessionID] = release
		}
		s.mu.Unlock()
		sink.Emit(event.TextDelta{Text: "session-" + req.SessionID})
		select {
		case <-release:
			return turn.Result{}
		case <-ctx.Done():
			return turn.Result{ExitCode: 130}
		}
	}
}

func (s *sessionTagStart) releaseSession(sessionID string) {
	s.mu.Lock()
	release := s.release[sessionID]
	s.mu.Unlock()
	if release != nil {
		close(release)
	}
}

// TestSessionStreamNeverShowsAnotherTurn proves a ?session= stream carries only
// that session's turn: two sessions run concurrently and each stream shows only
// its own tagged frames.
func TestSessionStreamNeverShowsAnotherTurn(t *testing.T) {
	tagger := newSessionTagStart()
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(_ config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, _ string) web.StartTurn {
			return tagger.start()
		})
	_, _, turnA, sessionA := postTurnStatus(t, server, map[string]any{"text": "a"})
	_, _, turnB, sessionB := postTurnStatus(t, server, map[string]any{"text": "b"})
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()

	// A session stream exists only while its turn runs; ask A's session stream
	// for the frames and check they carry A's tag only.
	sessionStream := server.openEventsURL(server.base+"/events?session="+sessionA, "")
	defer sessionStream.close()
	frame, ok := sessionStream.next()
	if !ok || frame.Type != "text_delta" || !strings.Contains(string(frame.Data), "session-"+sessionA) {
		t.Fatalf("session A stream frame %q %s, want its own tag", frame.Type, frame.Data)
	}
	if strings.Contains(string(frame.Data), "session-"+sessionB) {
		t.Fatalf("session A stream leaked session B's frame: %s", frame.Data)
	}
	tagger.releaseSession(sessionA)
	tagger.releaseSession(sessionB)
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
}

// mcpTestCaller is a fake MCP bridge caller: it records listing calls and
// serves one read-only echo tool, so two turns can share one MCP runtime
// without any real MCP server.
type mcpTestCaller struct {
	mu    sync.Mutex
	lists int
}

func (c *mcpTestCaller) Tools(context.Context, string) ([]mcp.Tool, error) {
	c.mu.Lock()
	c.lists++
	c.mu.Unlock()
	return []mcp.Tool{{Name: "echo", Description: "echo", ReadOnly: true}}, nil
}

func (c *mcpTestCaller) Call(context.Context, string, string, map[string]any) (mcp.Result, error) {
	return mcp.Result{}, nil
}

func (c *mcpTestCaller) listCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lists
}

const concurrencyLookupDecision = `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// TestTurnsShareOneMCPRuntime proves concurrent turns can share the process MCP
// runtime: both turns list its tools through the same runtime and both finish.
func TestTurnsShareOneMCPRuntime(t *testing.T) {
	client, provider := newGateProvider(t, concurrencyLookupDecision,
		testsupport.ContentMessage("answer alpha"),
		testsupport.ContentMessage("answer beta"),
	)
	caller := &mcpTestCaller{}
	profileWithMCP := func(profile config.Profile) config.Profile {
		server := config.DefaultMCPServer()
		server.Transport = "stdio"
		server.Command = "true"
		server.Enabled = true
		profile.MCP.Servers = map[string]config.MCPServer{"fake-srv": server}
		return profile
	}
	server := startApprovalSiteTuned(t, "ask", concurrencyLookupDecision, nil, nil,
		func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			profile = profileWithMCP(profile)
			runtime := corestate.New(corestate.Options{})
			mcpRT := &turn.MCPRuntime{Profile: profile, Bridge: tools.NewMCPBridge(caller, profile), MaxInline: 15}
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: runtime, MCPRuntime: mcpRT, Version: "test", CWD: projectDir,
			})
		})
	_, _, turnA, sessionA := postTurnStatus(t, server, map[string]any{"text": "look up alpha"})
	_, _, turnB, sessionB := postTurnStatus(t, server, map[string]any{"text": "look up beta"})
	if sessionA == sessionB {
		t.Fatal("the two turns shared a session")
	}
	provider.waitArrivals(t, 2)
	if lists := caller.listCount(); lists < 2 {
		t.Fatalf("MCP tool listing calls %d, want both turns to share the runtime", lists)
	}
	if turns := server.getActiveTurns(); len(turns) != 2 {
		t.Fatalf("%d active turns, want 2", len(turns))
	}
	close(provider.release)
	streamA := server.openEventsForTurn(turnA)
	defer streamA.close()
	streamB := server.openEventsForTurn(turnB)
	defer streamB.close()
	assertTurnEnd(t, streamA.collectUntilClosed(), 0, "finished")
	assertTurnEnd(t, streamB.collectUntilClosed(), 0, "finished")
}

// TestRemoteConfirmationIsAnsweredOnceInAChat proves the shared corestate
// runtime keeps the remote-model decision while every turn has its own runner:
// the first remote turn asks once, the next one of the chat does not ask again.
func TestRemoteConfirmationIsAnsweredOnceInAChat(t *testing.T) {
	server := startRemoteApprovalServer(t, true,
		testsupport.ContentMessage("remote one"),
		testsupport.ContentMessage("remote two"),
	)
	turnID, sessionID := e2ePostTurn(t, server, "hello", "", "")
	stream := server.openEvents()
	defer stream.close()
	question, _ := nextQuestion(t, stream, "remote_confirm")
	server.answerQuestion(turnID, question.QuestionID, "yes")
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")

	secondTurn, _ := e2ePostTurn(t, server, "again", "", sessionID)
	second := server.openEventsForTurn(secondTurn)
	defer second.close()
	tail := second.collectUntilClosed()
	assertNoQuestion(t, tail)
	assertTurnEnd(t, tail, 0, "finished")
}

// TestMaxTurnsOptionValidation pins the option bounds: a negative cap is
// refused and the zero value means the documented default.
func TestMaxTurnsOptionValidation(t *testing.T) {
	if _, err := web.New(web.Options{MaxTurns: -1}); err == nil {
		t.Fatal("negative max turns accepted")
	}
	srv, err := web.New(web.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_ = srv
	if web.DefaultMaxTurns != 4 {
		t.Fatalf("DefaultMaxTurns %d, want 4", web.DefaultMaxTurns)
	}
}
