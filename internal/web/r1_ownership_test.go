package web_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

// deadOwnerPID is a pid that cannot be alive.
const deadOwnerPID = 1 << 30

// startMemoryOwnershipServer builds a bare web server over an in-memory session
// service with a real process owner and an injectable log buffer.
func startMemoryOwnershipServer(t *testing.T) (*web.Server, *session.Memory, *bytes.Buffer) {
	t.Helper()
	svc := session.NewMemory(session.MemoryOptions{})
	var log bytes.Buffer
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: t.TempDir(), Profile: "p", Version: "test",
		Owner: store.CurrentOwner(), LogWriter: &log,
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv, svc, &log
}

func memorySessionForOwnership(t *testing.T, svc *session.Memory, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{
		Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestWebReapDeadSessionsInMemory proves the web startup cleanup closes a
// dead-owner row, leaves a live owner's row alone, and logs one line.
func TestWebReapDeadSessionsInMemory(t *testing.T) {
	srv, svc, log := startMemoryOwnershipServer(t)
	ctx := context.Background()
	me := store.CurrentOwner()
	dead := memorySessionForOwnership(t, svc, "dead")
	if err := svc.SetSessionOwner(ctx, dead, store.Owner{Host: me.Host, PID: deadOwnerPID}); err != nil {
		t.Fatal(err)
	}
	live := memorySessionForOwnership(t, svc, "live")
	if err := svc.SetSessionOwner(ctx, live, me); err != nil {
		t.Fatal(err)
	}

	if closed := srv.ReapDeadSessions(ctx); closed != 1 {
		t.Fatalf("startup cleanup closed %d, want 1", closed)
	}
	for id, want := range map[string]string{dead: "aborted", live: "active"} {
		row, err := svc.SessionByID(ctx, id)
		if err != nil || row.Status != want {
			t.Fatalf("session %s status %q want %q err=%v", id, row.Status, want, err)
		}
	}
	want := "konsolai: closed 1 session(s) left active by a dead process\n"
	if got := log.String(); got != want {
		t.Fatalf("startup log %q, want %q", got, want)
	}
	log.Reset()
	if closed := srv.ReapDeadSessions(ctx); closed != 0 || log.Len() != 0 {
		t.Fatalf("second startup closed %d log %q", closed, log.String())
	}
}

// TestWebReapDeadSessionsNeedsOwner pins the embedder behavior: a server built
// without a process owner (tests, embedders) never reaps anything.
func TestWebReapDeadSessionsNeedsOwner(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	srv, err := web.New(web.Options{Sessions: svc, CWD: t.TempDir(), Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	me := store.CurrentOwner()
	id := memorySessionForOwnership(t, svc, "dead")
	if err := svc.SetSessionOwner(context.Background(), id, store.Owner{Host: me.Host, PID: deadOwnerPID}); err != nil {
		t.Fatal(err)
	}
	if closed := srv.ReapDeadSessions(context.Background()); closed != 0 {
		t.Fatalf("cleanup without an owner closed %d", closed)
	}
}

// TestWebServeReapsAtStartup covers the real entry point path: web.Serve runs
// the cleanup before serving requests, so the page sees the dead owner's
// session as aborted on its first load.
func TestWebServeReapsAtStartup(t *testing.T) {
	st, _ := openIsolatedStore(t)
	svc := session.NewPostgres(st)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	me := store.CurrentOwner()
	dead, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "left active"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSessionOwner(ctx, dead, store.Owner{Host: me.Host, PID: deadOwnerPID}); err != nil {
		t.Fatal(err)
	}
	live, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: "/work/app", Mode: "answer", Model: "m", Title: "live"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetSessionOwner(ctx, live, me); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	urlCh := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = web.Serve(ctx, web.RunOptions{
			Options: web.Options{Sessions: svc, CWD: t.TempDir(), Profile: "p", Version: "test",
				Owner: me, LogWriter: &logs},
			NoOpen: true,
		}, func(u string) { urlCh <- u })
	}()
	var rawURL string
	select {
	case rawURL = <-urlCh:
	case <-time.After(scaledTestTimeout(10 * time.Second)):
		t.Fatal("web.Serve never reported its URL")
	}
	pageURL, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange %d", resp.StatusCode)
	}
	detailResp, err := browser.Get("http://" + pageURL.Host + "/api/sessions/" + dead)
	if err != nil {
		t.Fatal(err)
	}
	defer detailResp.Body.Close()
	body, _ := io.ReadAll(detailResp.Body)
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("session detail %d %s", detailResp.StatusCode, body)
	}
	if !strings.Contains(string(body), `"status":"aborted"`) {
		t.Fatalf("dead owner's session not aborted on first load: %s", body)
	}
	listResp, err := browser.Get("http://" + pageURL.Host + "/api/sessions")
	if err != nil {
		t.Fatal(err)
	}
	defer listResp.Body.Close()
	listBody, _ := io.ReadAll(listResp.Body)
	if !strings.Contains(string(listBody), `"status":"aborted"`) {
		t.Fatalf("session list does not show the aborted session: %s", listBody)
	}
	if !strings.Contains(logs.String(), "konsolai: closed 1 session(s) left active by a dead process") {
		t.Fatalf("startup log %q", logs.String())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(scaledTestTimeout(10 * time.Second)):
		t.Fatal("web.Serve did not stop")
	}
}

// TestWebTurnRecordsSessionOwner proves the process opening a session records
// its owner on the row through a real browser-shaped turn.
func TestWebTurnRecordsSessionOwner(t *testing.T) {
	server := startPostgresS1Server(t, approvalAnswerDecision, testsupport.ContentMessage("hello"))
	me := store.CurrentOwner()
	turn.SetProcessOwner(me)
	t.Cleanup(func() { turn.SetProcessOwner(store.Owner{}) })

	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_ = stream.collectUntilClosed()

	row, err := server.service.SessionByID(context.Background(), sessionID)
	if err != nil {
		t.Fatalf("stored session: %v", err)
	}
	if row.OwnerHost != me.Host || row.OwnerPID != me.PID || row.OwnerStart != me.Start {
		t.Fatalf("stored owner %q/%d/%q, want %q/%d/%q",
			row.OwnerHost, row.OwnerPID, row.OwnerStart, me.Host, me.PID, me.Start)
	}
}
