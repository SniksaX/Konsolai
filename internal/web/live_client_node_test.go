package web_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestLiveClientNode is the real-client contract test: it starts the production
// web server over the scripted provider, then runs a Node script that imports the
// REAL built web/src/api.ts (Vite SSR build inside the script, with small
// window/fetch shims) and drives the page flows the client owns:
//
//  1. POST a build turn, stream it and answer the plan question from the client;
//  2. have a second client discover the running turn via GET /api/turns/active
//     and cancel it via POST /api/turns/active/cancel;
//  3. drop the stream of a third turn, reattach from the active-turn snapshot and
//     receive the pending plan question exactly once before the final frames.
//
// The script reports through stdout MARK lines and its exit code; both are
// asserted here. The test skips when node is not on PATH or the web dependencies
// are not installed (the SSR build needs vite from web/node_modules).
func TestLiveClientNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("live client script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	// Replies in order: turn 1 plan+finish, turn 2's silent reply (consumed while
	// held and cancelled), turn 3 plan+finish.
	server := startApprovalServerDecision(t, buildDecision,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
		testsupport.ContentMessage("held for the cancel"),
		approvalPlan("write the docs", []string{"docs/web.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)

	// The silent model call of turn 2 is a server-side seam the Go test owns: the
	// script asks for it with one HTTP call right before it starts that turn,
	// then waits on /wait-held until that call is in flight before it cancels.
	// A cancel that landed earlier would leave the hold armed for turn 3.
	var heldMu sync.Mutex
	var arrived chan struct{}
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/arm-hold" && r.Method == http.MethodPost:
			hold := make(chan struct{})
			heldMu.Lock()
			arrived = make(chan struct{})
			server.provider.HoldNextReplyNotify(hold, arrived)
			heldMu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/wait-held" && r.Method == http.MethodPost:
			heldMu.Lock()
			wait := arrived
			heldMu.Unlock()
			if wait == nil {
				http.Error(w, "no hold armed", http.StatusConflict)
				return
			}
			select {
			case <-wait:
				w.WriteHeader(http.StatusNoContent)
			case <-r.Context().Done():
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(control.Close)

	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(120*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.base, server.srv.Token(), control.URL)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("live client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK turn1-plan-question id=true",
		"MARK turn1-finished status=finished exit=0",
		"MARK turn2-active-discovered turn=true",
		"MARK turn2-cancel-requested",
		"MARK turn2-cancelled status=aborted exit=130",
		"MARK turn3-pending-question kind=plan_approval",
		"MARK turn3-question-once count=1",
		"MARK turn3-finished status=finished exit=0",
		"MARK idle-after-finish",
		"LIVE-CLIENT-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("live client output misses %q\n%s", marker, text)
		}
	}
}

// TestLiveClientActionsNode is the real-client WEB-18 page test: it starts the
// production web server over the scripted provider, then runs a Node script that
// imports the REAL built web/src/api.ts and drives the flows the page owns
// outside the stream: bounded session paging, the page command API, rename and
// delete, and the history clear dialogs. The script reports through stdout MARK
// lines and its exit code; both are asserted here. It skips when node is not on
// PATH or the web dependencies are not installed.
func TestLiveClientActionsNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_actions.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("live client actions script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	// A real server whose turns write into the same in-memory session service the
	// page APIs read, so the client really pages stored messages and clears them.
	projectDir := t.TempDir()
	t.Chdir(projectDir)
	sessions := session.NewMemory(session.MemoryOptions{})
	client, _, endpoint := testsupport.NewProvider(t, approvalAnswerDecision,
		testsupport.ContentMessage("answer one"),
		testsupport.ContentMessage("answer two"),
		testsupport.ContentMessage("answer three"),
	)
	profile := approvalProfile(endpoint)
	srv, err := web.New(web.Options{
		Sessions: sessions, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		Commands: securityCommandOptions(t, sessions),
		StartTurn: app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuardService(sessions, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
		}),
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	_ = browser
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, httpSrv.URL, srv.Token())
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("live client actions output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client actions script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK turn-sessions same=true other=true",
		"MARK paging page1=2 more=true page2=",
		"MARK paging-invalid code=bad_request",
		"MARK commands data=19 runnable=19 history-exit=0",
		"MARK commands-refused interactive=forbidden unknown=bad_request",
		"MARK rename-delete renamed=true deleted-404=not_found",
		"MARK clear scopes=2",
		"LIVE-ACTIONS-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("live client actions output misses %q\n%s", marker, text)
		}
	}
}
