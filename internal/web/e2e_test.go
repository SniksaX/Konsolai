package web_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// This file is the end-to-end contract test for the shipped web UI. Every test
// drives the real production chain: web.New with the embedded build (Options.Dist
// nil), the production middleware and the shared core runner built by
// app.WebStarter over a scripted OpenAI-compatible provider. The helpers in
// approval_helpers_test.go build that chain; this file only adds the pieces the
// page-flow assertions need.

// e2eBootstrap is the /api/bootstrap body the page reads on load.
type e2eBootstrap struct {
	Version      string          `json:"version"`
	App          string          `json:"app"`
	CWD          string          `json:"cwd"`
	History      string          `json:"history"`
	Approval     string          `json:"approval"`
	Models       []web.Model     `json:"models"`
	Capabilities map[string]bool `json:"capabilities"`
}

// e2eExchange walks the token exchange for a fresh browser client: the wrong or
// missing token is refused, the real one redirects with the cookie, and every
// later request carries it.
func e2eExchange(t *testing.T, a *approvalServer) *http.Client {
	t.Helper()
	verify := func(status int, what string) {
		t.Helper()
		if status == http.StatusNotImplemented {
			t.Fatalf("%s: placeholder 501", what)
		}
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	withLoopbackOrigin(browser, a.base)
	for _, target := range []string{"/", "/api/bootstrap", "/assets/app.js", "/events"} {
		resp, err := browser.Get(a.base + target)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		verify(resp.StatusCode, "unauthenticated GET "+target)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s: status %d", target, resp.StatusCode)
		}
	}
	resp, err := browser.Get(a.base + "/?token=" + a.srv.Token())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	verify(resp.StatusCode, "token exchange")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: status %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/" {
		t.Fatalf("token exchange redirect %q", loc)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("token exchange cookies %+v", cookies)
	}
	c := cookies[0]
	if c.Name != "konsolai_web" || !c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteStrictMode || len(c.Value) < 32 {
		t.Fatalf("token exchange cookie %+v", c)
	}
	u, err := url.Parse(a.base)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, cookies)
	return browser
}

// e2eGet performs one authenticated GET and returns the response together with
// its fully read body.
func e2eGet(t *testing.T, browser *http.Client, target string) (*http.Response, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), approvalDeadline)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read %s: %v", target, err)
	}
	return resp, raw
}

// e2eWantStatus asserts one status and rejects the old placeholder 501 on every
// route the page uses.
func e2eWantStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode == http.StatusNotImplemented {
		t.Fatalf("%s %s: placeholder 501", resp.Request.Method, resp.Request.URL.Path)
	}
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, want)
	}
}

// e2eGetJSON performs one authenticated GET, asserts a JSON 200 response and
// decodes it.
func e2eGetJSON(t *testing.T, a *approvalServer, target string, dst any) *http.Response {
	t.Helper()
	resp, raw := e2eGet(t, a.browser, a.base+target)
	e2eWantStatus(t, resp, http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("GET %s: content-type %q", target, ct)
	}
	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatalf("GET %s: decode %s: %v", target, raw, err)
		}
	}
	return resp
}

// e2eStatus is the /api/status body the page polls; the model rows carry no
// endpoint URL or key.
type e2eStatus struct {
	Models []struct {
		Name      string `json:"name"`
		Model     string `json:"model"`
		Remote    bool   `json:"remote"`
		Status    string `json:"status"`
		CheckedAt string `json:"checked_at"`
	} `json:"models"`
}

// e2eAssertSecurityHeaders checks the headers the docs promise on every page,
// asset and API response.
func e2eAssertSecurityHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	csp := resp.Header.Get("Content-Security-Policy")
	for _, part := range []string{"default-src 'none'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, part) {
			t.Fatalf("%s: CSP %q misses %q", resp.Request.URL.Path, csp, part)
		}
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("%s: X-Content-Type-Options %q", resp.Request.URL.Path, got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("%s: Referrer-Policy %q", resp.Request.URL.Path, got)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("%s: Cache-Control %q", resp.Request.URL.Path, got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("%s: CORS header %q", resp.Request.URL.Path, got)
	}
}

// e2ePostTurn POSTs one turn through the page API and returns turn and session
// ids. It never accepts the placeholder 501.
func e2ePostTurn(t *testing.T, a *approvalServer, text, intent, sessionID string) (string, string) {
	t.Helper()
	body := map[string]string{"text": text, "intent": intent}
	if sessionID != "" {
		body["session_id"] = sessionID
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(resp.Body)
	e2eWantStatus(t, resp, http.StatusCreated)
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatalf("POST /api/turns: decode %s: %v", payload, err)
	}
	if out.TurnID == "" || out.SessionID == "" {
		t.Fatalf("POST /api/turns: ids missing in %s", payload)
	}
	return out.TurnID, out.SessionID
}

// e2eWaitSessionStream204 waits for the finished turn to leave the active slot
// so GET /events?session= answers the documented 204 instead of replaying the
// just-finished turn. The stream close is published just before the active slot
// is cleared, so one immediate poll can still see 200.
func e2eWaitSessionStream204(t *testing.T, a *approvalServer, sessionID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := a.browser.Get(a.base + "/events?session=" + url.QueryEscape(sessionID))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusNoContent {
			return
		}
		if resp.StatusCode == http.StatusOK {
			if time.Now().After(deadline) {
				t.Fatal("GET /events?session= still replays the finished turn")
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		t.Fatalf("GET /events?session=: status %d", resp.StatusCode)
	}
}

// e2eUniqueName returns a process-unique profile/cwd marker, so the shared test
// database never mixes this run's sessions with another run's.
func e2eUniqueName(prefix string) string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

// TestE2ESecureAssetsAndBootstrap is the page load contract: the token exchange
// sets an HttpOnly SameSite=Strict cookie, the embedded build serves the page
// and its assets with the documented content types, the API answers JSON, and
// every response carries the security headers (including the CSP).
func TestE2ESecureAssetsAndBootstrap(t *testing.T) {
	a := startApprovalServer(t)
	browser := e2eExchange(t, a)

	page, body := e2eGet(t, browser, a.base+"/")
	e2eWantStatus(t, page, http.StatusOK)
	if ct := page.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("GET /: content-type %q", ct)
	}
	if !strings.Contains(string(body), "<title>Konsolai</title>") || !strings.Contains(string(body), "/assets/app.js") {
		t.Fatalf("GET / is not the embedded page build: %s", body)
	}
	e2eAssertSecurityHeaders(t, page)

	for _, tc := range []struct {
		path string
		ct   string
	}{
		{"/assets/app.js", "text/javascript"},
		{"/assets/app.css", "text/css"},
	} {
		resp, asset := e2eGet(t, browser, a.base+tc.path)
		e2eWantStatus(t, resp, http.StatusOK)
		if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, tc.ct) {
			t.Fatalf("GET %s: content-type %q, want %q", tc.path, got, tc.ct)
		}
		if len(asset) == 0 {
			t.Fatalf("GET %s: empty body", tc.path)
		}
		e2eAssertSecurityHeaders(t, resp)
	}

	resp, raw := e2eGet(t, browser, a.base+"/api/bootstrap")
	e2eWantStatus(t, resp, http.StatusOK)
	e2eAssertSecurityHeaders(t, resp)
	var boot e2eBootstrap
	if err := json.Unmarshal(raw, &boot); err != nil {
		t.Fatalf("bootstrap decode %s: %v", raw, err)
	}
	if boot.Version != "v1" || boot.History != "not-saved" || boot.Approval != "ask" {
		t.Fatalf("bootstrap %+v", boot)
	}
	if filepath.Clean(boot.CWD) != filepath.Clean(a.projectDir) {
		t.Fatalf("bootstrap cwd %q, want %q", boot.CWD, a.projectDir)
	}
	for _, capability := range []string{"web", "trajectory", "commands", "files"} {
		if !boot.Capabilities[capability] {
			t.Fatalf("bootstrap capability %q missing: %+v", capability, boot.Capabilities)
		}
	}
	if len(boot.Models) != 1 || boot.Models[0].Name != "main" {
		t.Fatalf("bootstrap models %+v", boot.Models)
	}
}

// TestE2EActTurnApprovalWritesFile drives one real act turn end to end through
// the page stream: plan question, approve from the page, write the file, finish.
func TestE2EActTurnApprovalWritesFile(t *testing.T) {
	a := startApprovalServer(t,
		testsupport.PlanCall("write a file", "a.txt"),
		testsupport.Assistant(testsupport.ToolCall("w1", "write_file", `{"path":"a.txt","content":"hello"}`)),
		testsupport.FinishCall(),
	)
	turnID := a.postTurn("write a file", "")
	stream := a.openEvents()
	defer stream.close()

	before, frame := stream.collectUntilQuestion()
	question := frame.question(t)
	if question.Kind != "plan_approval" {
		t.Fatalf("question kind %q, want plan_approval (title %q)", question.Kind, question.Title)
	}
	if !strings.Contains(question.Title, "plan:") {
		t.Fatalf("plan question title %q", question.Title)
	}
	if !question.choiceDecision("approve") {
		t.Fatalf("plan question choices %+v", question.Choices)
	}
	a.answerQuestion(turnID, question.QuestionID, "approve")

	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(append([]approvalFrame(nil), before...), tail...), 1)
	assertTurnEnd(t, tail, 0, "finished")

	content, err := a.readFile("a.txt")
	if err != nil {
		t.Fatalf("a.txt not written: %v; project files %v", err, a.projectFiles())
	}
	if content != "hello" {
		t.Fatalf("a.txt %q, want %q", content, "hello")
	}
}

// TestE2ERemoteModelQuestionReachesThePage is the remote-model gate: the page is
// asked the remote_confirm question and a yes proceeds with the model call.
func TestE2ERemoteModelQuestionReachesThePage(t *testing.T) {
	a := startRemoteApprovalServer(t, true, testsupport.ContentMessage("remote answer"))
	turnID := a.postTurn("hello", "")
	stream := a.openEvents()
	defer stream.close()

	question, frames := nextQuestion(t, stream, "remote_confirm")
	if !question.choiceDecision("yes") || !question.choiceDecision("no") {
		t.Fatalf("remote_confirm choices %+v", question.Choices)
	}
	if !strings.Contains(question.Title, "0.0.0.0") {
		t.Fatalf("remote_confirm title %q", question.Title)
	}
	a.answerQuestion(turnID, question.QuestionID, "yes")

	tail := stream.collectUntilClosed()
	assertTurnOrder(t, append(append([]approvalFrame(nil), frames...), tail...), 1)
	assertTurnEnd(t, tail, 0, "finished")
	if a.provider.Calls() == 0 {
		t.Fatal("approving the remote model sent no model request")
	}
}

// TestE2EPageFlowHasNoPlaceholder501 is the page-navigation contract: bootstrap,
// the session list, one session, its trajectory and the idle session stream all
// answer without the old 501 placeholder.
func TestE2EPageFlowHasNoPlaceholder501(t *testing.T) {
	a := startApprovalServerDecision(t, approvalAnswerDecision, testsupport.ContentMessage("page flow answer"))
	_, sessionID := e2ePostTurn(t, a, "hello", "answer", "")
	stream := a.openEvents()
	defer stream.close()
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")
	e2eWaitSessionStream204(t, a, sessionID)

	var boot e2eBootstrap
	e2eGetJSON(t, a, "/api/bootstrap", &boot)
	if boot.Version != "v1" {
		t.Fatalf("bootstrap %+v", boot)
	}

	var list struct {
		Projects []struct {
			ID       string `json:"id"`
			Sessions []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	e2eGetJSON(t, a, "/api/sessions", &list)
	found := false
	for _, project := range list.Projects {
		for _, row := range project.Sessions {
			if row.ID == sessionID {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("session %s missing from /api/sessions: %+v", sessionID, list)
	}

	var detail struct {
		ID       string            `json:"id"`
		Messages []json.RawMessage `json:"messages"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+url.PathEscape(sessionID), &detail)
	if detail.ID != sessionID {
		t.Fatalf("session detail id %q, want %q", detail.ID, sessionID)
	}

	var trajectory struct {
		Events []json.RawMessage `json:"events"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+url.PathEscape(sessionID)+"/trajectory", &trajectory)

	// The status endpoint is part of the page load too. A nil StatusProbe (this
	// server wires none) keeps every configured model at "checking"; it must
	// never answer the old 501 placeholder or wait on a probe.
	var status e2eStatus
	statusResp := e2eGetJSON(t, a, "/api/status", &status)
	if len(status.Models) != 1 || status.Models[0].Name != "main" || status.Models[0].Status != "checking" {
		t.Fatalf("/api/status models %+v, want one main row checking", status.Models)
	}
	e2eAssertSecurityHeaders(t, statusResp)
}

// TestE2EInMemoryBootstrapHistoryNotSaved pins the honest bootstrap: without the
// Postgres store the page is told the history is not saved.
func TestE2EInMemoryBootstrapHistoryNotSaved(t *testing.T) {
	a := startApprovalServer(t)
	var boot e2eBootstrap
	e2eGetJSON(t, a, "/api/bootstrap", &boot)
	if boot.History != "not-saved" {
		t.Fatalf("in-memory backend bootstrap history %q, want not-saved", boot.History)
	}
}

// TestE2EPostgresHistory is the persisted-history end to end: a real turn through
// app.WebStarter records the session in the Postgres store, the page API reads it
// back (server-rendered html, trajectory events), and a second turn pinned to the
// same session_id appends to that history instead of starting a new one.
func TestE2EPostgresHistory(t *testing.T) {
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(st.Close)
	svc := session.NewPostgres(st)
	mem := memory.NewGuard(st, nil)

	projectDir := t.TempDir()
	t.Chdir(projectDir)
	client, _, endpoint := testsupport.NewProvider(t, approvalAnswerDecision,
		testsupport.ContentMessage("first stored answer"),
		testsupport.ContentMessage("second stored answer"),
	)
	profile := approvalProfile(endpoint)
	profile.Name = e2eUniqueName("web-e2e")
	t.Cleanup(func() { config.SetRuntime(nil) })
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: mem,
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	a := &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: projectDir, srv: srv}

	var boot e2eBootstrap
	e2eGetJSON(t, a, "/api/bootstrap", &boot)
	if boot.History != "saved" {
		t.Fatalf("postgres backend bootstrap history %q, want saved", boot.History)
	}
	_, sessionID := e2ePostTurn(t, a, "answer the first stored turn", "answer", "")
	stream := a.openEvents()
	defer stream.close()
	assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")

	var list struct {
		Projects []struct {
			Sessions []struct {
				ID string `json:"id"`
			} `json:"sessions"`
		} `json:"projects"`
	}
	e2eGetJSON(t, a, "/api/sessions", &list)
	found := false
	for _, project := range list.Projects {
		for _, row := range project.Sessions {
			if row.ID == sessionID {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("recorded session %s missing from /api/sessions: %+v", sessionID, list)
	}

	var detail struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			HTML    string `json:"html"`
		} `json:"messages"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+url.PathEscape(sessionID), &detail)
	if detail.ID != sessionID {
		t.Fatalf("session detail id %q, want %q", detail.ID, sessionID)
	}
	if detail.Status != "finished" {
		t.Fatalf("session status %q, want finished", detail.Status)
	}
	firstCount := len(detail.Messages)
	if firstCount < 2 {
		t.Fatalf("stored messages %d, want at least the user and assistant turns", firstCount)
	}
	assistantHTML := false
	for _, msg := range detail.Messages {
		if msg.Role != "assistant" {
			continue
		}
		if strings.TrimSpace(msg.HTML) == "" {
			t.Fatalf("assistant message %q has no server-rendered html", msg.Content)
		}
		if strings.Contains(msg.HTML, "<p>first stored answer</p>") {
			assistantHTML = true
		}
	}
	if !assistantHTML {
		t.Fatalf("assistant answer is not rendered: %+v", detail.Messages)
	}

	var trajectory struct {
		Events []json.RawMessage `json:"events"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+url.PathEscape(sessionID)+"/trajectory", &trajectory)
	if len(trajectory.Events) == 0 {
		t.Fatal("trajectory has no events for the stored turn")
	}

	// A second turn pinned to the same session_id continues it: the same id
	// comes back and the stored message count grows.
	_, continuedID := e2ePostTurn(t, a, "answer the second stored turn", "answer", sessionID)
	if continuedID != sessionID {
		t.Fatalf("second turn session %q, want %q", continuedID, sessionID)
	}
	stream2 := a.openEvents()
	defer stream2.close()
	assertTurnEnd(t, stream2.collectUntilClosed(), 0, "finished")

	var continued struct {
		Messages []json.RawMessage `json:"messages"`
	}
	e2eGetJSON(t, a, "/api/sessions/"+url.PathEscape(sessionID), &continued)
	if len(continued.Messages) <= firstCount {
		t.Fatalf("second turn did not append: %d messages, had %d", len(continued.Messages), firstCount)
	}
}
