package web_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// testTimeoutScale is the KONSOLAI_TEST_TIMEOUT_SCALE multiplier for long,
// fixed wall-clock waits (1 when unset or invalid). A slow machine or the race
// detector can multiply every deadline without weakening an assertion.
func testTimeoutScale() int {
	s := os.Getenv("KONSOLAI_TEST_TIMEOUT_SCALE")
	if s == "" {
		return 1
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// scaledTestTimeout multiplies one fixed wall-clock test timeout.
func scaledTestTimeout(d time.Duration) time.Duration {
	return d * time.Duration(testTimeoutScale())
}

// approvalDeadline bounds one approval test. Every request and every stream
// read must finish inside it, so a hung or half-wired turn fails loudly
// instead of blocking the package until the go test timeout.
var approvalDeadline = scaledTestTimeout(20 * time.Second)

// approvalActDecision is the scripted router reply: an act turn at high
// effort, which needs a plan under the built-in profile.
const approvalActDecision = `{"intent":"act","language":"en","reason":"test","reasoning":true,"effort":"high","task":"other","continues_session":0,"needs_memory":false}`

// approvalServer is one real web server over httptest: the handler is the
// production chain and StartTurn is app.WebStarter, so the run goes through
// the shared core exactly as `konsolai web` does. The project directory is a
// throwaway temp dir and the process cwd is moved into it (t.Chdir), so the
// guard base equals the project dir as it does in production.
type approvalServer struct {
	t          *testing.T
	base       string
	browser    *http.Client
	projectDir string
	srv        *web.Server
	provider   *testsupport.ScriptedProvider
	// sessions is the session service the server was built with, so a test can
	// create and inspect stored sessions directly.
	sessions session.Service
}

// startApprovalServer wires the real server to the shared runner and a
// scripted provider with the "ask" approval mode.
func startApprovalServer(t *testing.T, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSite(t, "ask", approvalActDecision, nil, replies...)
}

// startApprovalServerMode is startApprovalServer with an explicit page approval
// mode ("ask" or "all_safe"), so a test can prove what the web policy does not
// auto-answer.
func startApprovalServerMode(t *testing.T, approval string, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSite(t, approval, approvalActDecision, nil, replies...)
}

// startApprovalServerDecision is startApprovalServer with an explicit scripted
// router decision, for a turn of another intent.
func startApprovalServerDecision(t *testing.T, decision string, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSite(t, "ask", decision, nil, replies...)
}

// startApprovalSite is the shared server builder. A nil build keeps the plain
// app.WebStarter; a test with its own runtime or question wiring supplies one.
func startApprovalSite(t *testing.T, approval, decision string, build func(config.Profile, *llm.Client, *testsupport.ScriptedProvider, string) web.StartTurn, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSiteModels(t, approval, decision, nil, build, replies...)
}

// startApprovalServerTuned is startApprovalServer with a chance to tune the
// server Options (an injected SSE keepalive or a log buffer).
func startApprovalServerTuned(t *testing.T, tune func(*web.Options), replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune, nil, replies...)
}

// startApprovalSiteModels is startApprovalSite with extra configured model rows
// exposed by /api/bootstrap and accepted by POST /api/turns.
func startApprovalSiteModels(t *testing.T, approval, decision string, extraModels []web.Model, build func(config.Profile, *llm.Client, *testsupport.ScriptedProvider, string) web.StartTurn, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSiteTuned(t, approval, decision, extraModels, nil, build, replies...)
}

// startApprovalSiteTuned is startApprovalSiteModels with a last chance to tune
// the web.Options before the server is built.
func startApprovalSiteTuned(t *testing.T, approval, decision string, extraModels []web.Model, tune func(*web.Options), build func(config.Profile, *llm.Client, *testsupport.ScriptedProvider, string) web.StartTurn, replies ...llm.Message) *approvalServer {
	t.Helper()
	projectDir := t.TempDir()
	t.Chdir(projectDir)

	client, provider, endpoint := testsupport.NewProvider(t, decision, replies...)
	profile := approvalProfile(endpoint)
	var startTurn web.StartTurn
	if build != nil {
		startTurn = build(profile, client, provider, projectDir)
	} else {
		runtime := corestate.New(corestate.Options{})
		startTurn = app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
			Runtime: runtime, Version: "test", CWD: projectDir,
		})
	}
	models := []web.Model{{Name: "main", Model: "test"}}
	models = append(models, extraModels...)
	svc := session.NewMemory(session.MemoryOptions{})
	opts := web.Options{
		Sessions: svc,
		CWD:      projectDir, Profile: profile.Name, Version: "test", History: "not-saved",
		Approval: approval, Models: models, StartTurn: startTurn,
	}
	if tune != nil {
		tune(&opts)
	}
	srv, err := web.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown) // cancel a stuck turn before the listener closes

	browser := approvalExchange(t, srv, h.URL)
	return &approvalServer{t: t, base: h.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider, sessions: svc}
}

// approvalProfile is the built-in profile pointed at the scripted provider:
// local main model, no database, quiet terminal output, ask approval.
func approvalProfile(endpoint string) config.Profile {
	prof := config.Builtin()
	prof.Name = "web-approval"
	prof.SetMain(endpoint, "test", false)
	prof.Database.URL = ""
	prof.RAG.Enabled = false
	prof.Agent.Approve = "ask"
	prof.Agent.MaxSteps.Act = 8
	prof.UI.Stats = false
	prof.UI.Trace = false
	prof.UI.Badge = false
	prof.UI.AnswerPanel = false
	prof.UI.DisplayLines = 1
	return prof
}

// keyHeader carries the key of the page.
const keyHeader = "X-Konsolai-Key"

// sameOriginTransport adds the key of the page, if it has one, to every request
// and the loopback Origin header to every state-changing
// request, exactly like a same-origin browser fetch: the server requires it for
// CSRF, and the real page never posts without it. GET/HEAD stay untouched, so
// SSE and asset reads are unaffected.
type sameOriginTransport struct {
	base   http.RoundTripper
	origin string
	key    string
}

func (t sameOriginTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if t.key != "" && r.Header.Get(keyHeader) == "" {
		r = r.Clone(r.Context())
		r.Header.Set(keyHeader, t.key)
	}
	if t.origin != "" && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") == "" {
		r = r.Clone(r.Context())
		r.Header.Set("Origin", t.origin)
	}
	return t.base.RoundTrip(r)
}

// withLoopbackOrigin makes a test browser behave like the real page: every
// non-GET request carries the loopback Origin of the server it talks to.
func withLoopbackOrigin(client *http.Client, rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return
	}
	client.Transport = sameOriginTransport{base: http.DefaultTransport, origin: u.Scheme + "://" + u.Host}
}

// useLink swaps the token of a link for the key that every later request sends.
func useLink(t *testing.T, base, token string) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/key", strings.NewReader(`{"token":"`+token+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", base)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || resp.StatusCode != http.StatusOK || body.Key == "" || len(resp.Cookies()) != 0 {
		t.Fatalf("sign in: %d, %v, cookies %v", resp.StatusCode, err, resp.Cookies())
	}
	return body.Key
}

// keyOf is the key that a test browser sends.
func keyOf(browser *http.Client) string { return browser.Transport.(sameOriginTransport).key }

// approvalExchange is a browser that used the next link of srv.
func approvalExchange(t *testing.T, srv *web.Server, rawURL string) *http.Client {
	t.Helper()
	return &http.Client{
		Transport:     sameOriginTransport{base: http.DefaultTransport, origin: rawURL, key: useLink(t, rawURL, srv.Token())},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// postTurn POSTs one turn and returns its id.
func (a *approvalServer) postTurn(text, intent string) string {
	a.t.Helper()
	turnID, _ := a.postTurnIDs(text, intent)
	return turnID
}

// postTurnIDs POSTs one turn and returns its turn and session ids.
func (a *approvalServer) postTurnIDs(text, intent string) (string, string) {
	a.t.Helper()
	body, err := json.Marshal(map[string]string{"text": text, "intent": intent})
	if err != nil {
		a.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", bytes.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		a.t.Fatalf("POST /api/turns: status %d body %s", resp.StatusCode, raw)
	}
	var out struct {
		TurnID    string `json:"turn_id"`
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("POST /api/turns: decode %s: %v", raw, err)
	}
	if out.TurnID == "" || out.SessionID == "" {
		a.t.Fatalf("POST /api/turns: ids missing in %s", raw)
	}
	return out.TurnID, out.SessionID
}

// postTurnRaw POSTs one turn body and returns the status and response.
func (a *approvalServer) postTurnRaw(text, intent string) (int, []byte) {
	a.t.Helper()
	body, err := json.Marshal(map[string]string{"text": text, "intent": intent})
	if err != nil {
		a.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns", bytes.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// postAnswer POSTs one raw answer body and returns the status and response.
func (a *approvalServer) postAnswer(turnID, body string) (int, []byte) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns/"+turnID+"/answer", bytes.NewReader([]byte(body)))
	if err != nil {
		a.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// answerQuestion POSTs one answer to the active turn and expects 204.
func (a *approvalServer) answerQuestion(turnID, questionID, decision string) {
	a.t.Helper()
	body, err := json.Marshal(map[string]string{"question_id": questionID, "decision": decision})
	if err != nil {
		a.t.Fatal(err)
	}
	status, raw := a.postAnswer(turnID, string(body))
	if status != http.StatusNoContent {
		a.t.Fatalf("POST answer: status %d body %s", status, raw)
	}
}

// cancelTurn POSTs a cancel and expects 204.
func (a *approvalServer) cancelTurn(turnID string) {
	a.t.Helper()
	req, err := http.NewRequest(http.MethodPost, a.base+"/api/turns/"+turnID+"/cancel", nil)
	if err != nil {
		a.t.Fatal(err)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(resp.Body)
		a.t.Fatalf("POST cancel: status %d body %s", resp.StatusCode, raw)
	}
}

// projectFiles lists the files under the project dir as sorted, slash-separated
// relative paths.
func (a *approvalServer) projectFiles() []string {
	a.t.Helper()
	var files []string
	err := filepath.WalkDir(a.projectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(a.projectDir, path)
		if err != nil {
			return err
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		a.t.Fatalf("list project dir: %v", err)
	}
	sort.Strings(files)
	return files
}

// readFile reads one file of the project dir.
func (a *approvalServer) readFile(name string) (string, error) {
	b, err := os.ReadFile(filepath.Join(a.projectDir, filepath.FromSlash(name)))
	return string(b), err
}

// approvalFrame is one decoded SSE frame. Data is the event JSON payload; a
// wire frame decodes into its event value, a question frame into its typed
// payload.
type approvalFrame struct {
	ID   string
	Type string
	Data json.RawMessage
}

// wire decodes the payload as the versioned internal/event value.
func (f approvalFrame) wire(t *testing.T) event.Event {
	t.Helper()
	ev, err := event.Unmarshal(f.Data)
	if err != nil {
		t.Fatalf("decode %q frame: %v (data %s)", f.Type, err, f.Data)
	}
	return ev
}

// question decodes a question frame payload. The contract frame is the
// version-stamped envelope the browser parses ({"version":1,"type":"question",
// "data":{...}}); a bare payload is still accepted so an adapter that has not
// adopted the envelope fails at its own assertion, not here.
func (f approvalFrame) question(t *testing.T) approvalQuestion {
	t.Helper()
	payload := f.questionPayload(t)
	var q approvalQuestion
	if err := json.Unmarshal(payload, &q); err != nil {
		t.Fatalf("decode question frame: %v (data %s)", err, f.Data)
	}
	if q.QuestionID == "" {
		t.Fatalf("question frame without question_id: %s", f.Data)
	}
	return q
}

// questionPayload returns the inner question object of a question frame.
func (f approvalFrame) questionPayload(t *testing.T) json.RawMessage {
	t.Helper()
	var env struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(f.Data, &env); err == nil && env.Version != 0 && len(env.Data) > 0 {
		return env.Data
	}
	return f.Data
}

// approvalQuestion is the typed payload of one question frame.
type approvalQuestion struct {
	QuestionID string `json:"question_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	Choices    []struct {
		Label    string `json:"label"`
		Decision string `json:"decision"`
	} `json:"choices"`
}

// choiceDecision reports whether the question offers a decision.
func (q approvalQuestion) choiceDecision(decision string) bool {
	for _, c := range q.Choices {
		if c.Decision == decision {
			return true
		}
	}
	return false
}

func frameTypes(frames []approvalFrame) []string {
	types := make([]string, len(frames))
	for i, f := range frames {
		types[i] = f.Type
	}
	return types
}

// approvalStream reads one live SSE response. Reads are bounded by
// approvalDeadline through the request context.
type approvalStream struct {
	t        *testing.T
	body     io.ReadCloser
	r        *bufio.Reader
	cancel   context.CancelFunc
	closed   bool
	comments int
}

// openEvents opens GET /events for the active turn.
func (a *approvalServer) openEvents() *approvalStream {
	a.t.Helper()
	return a.openEventsURL(a.base+"/events", "")
}

// openEventsForSession opens GET /events?session=<id>.
func (a *approvalServer) openEventsForSession(sessionID string) *approvalStream {
	a.t.Helper()
	return a.openEventsURL(a.base+"/events?session="+url.QueryEscape(sessionID), "")
}

// openEventsFrom reconnects the turn stream after one SSE id.
func (a *approvalServer) openEventsFrom(lastEventID string) *approvalStream {
	a.t.Helper()
	return a.openEventsURL(a.base+"/events", lastEventID)
}

// openEventsURL opens one bounded event-stream request.
func (a *approvalServer) openEventsURL(target, lastEventID string) *approvalStream {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), approvalDeadline)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		cancel()
		a.t.Fatal(err)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		cancel()
		a.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		a.t.Fatalf("GET %s: status %d", target, resp.StatusCode)
	}
	s := &approvalStream{t: a.t, body: resp.Body, r: bufio.NewReader(resp.Body), cancel: cancel}
	a.t.Cleanup(s.close)
	return s
}

// close releases the stream; safe to call twice.
func (s *approvalStream) close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	s.cancel()
	_ = s.body.Close()
}

// next reads one frame. The bool is false only on a clean EOF after the server
// closed the stream.
func (s *approvalStream) next() (approvalFrame, bool) {
	s.t.Helper()
	var f approvalFrame
	for {
		line, err := s.r.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return f, false
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				s.t.Fatalf("timed out after %s waiting for an SSE frame", approvalDeadline)
			}
			s.t.Fatalf("read event stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if f.Type != "" || len(f.Data) > 0 {
				return f, true
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			s.comments++
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			f.ID = value
		case "event":
			f.Type = value
		case "data":
			if len(f.Data) > 0 {
				f.Data = append(f.Data, '\n')
			}
			f.Data = append(f.Data, value...)
		}
	}
}

// waitForKeepalives reads until n keepalive comments arrived and returns the
// frames read meanwhile. A stream that closes first fails the test: a silent
// turn must keep its connection open. It reads lines directly (next() blocks
// until a frame, and during a silent model call only comments arrive).
func (s *approvalStream) waitForKeepalives(n int) []approvalFrame {
	s.t.Helper()
	var frames []approvalFrame
	var current approvalFrame
	for s.comments < n {
		line, err := s.r.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				s.t.Fatalf("stream closed after %d keepalives, want %d; frames %v", s.comments, n, frameTypes(frames))
			}
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				s.t.Fatalf("timed out after %s waiting for %d keepalives (got %d)", approvalDeadline, n, s.comments)
			}
			s.t.Fatalf("read event stream: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if current.Type != "" || len(current.Data) > 0 {
				frames = append(frames, current)
				current = approvalFrame{}
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			s.comments++
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			current.ID = value
		case "event":
			current.Type = value
		case "data":
			if len(current.Data) > 0 {
				current.Data = append(current.Data, '\n')
			}
			current.Data = append(current.Data, value...)
		}
	}
	return frames
}

// collectUntilQuestion reads frames up to and including the first question.
func (s *approvalStream) collectUntilQuestion() ([]approvalFrame, approvalFrame) {
	s.t.Helper()
	var frames []approvalFrame
	for {
		f, ok := s.next()
		if !ok {
			s.t.Fatalf("stream ended before a question; frames %v", frameTypes(frames))
		}
		frames = append(frames, f)
		switch f.Type {
		case "question":
			return frames, f
		case "turn_ended", "stream_closed":
			s.t.Fatalf("turn ended before asking a question; frames %v", frameTypes(frames))
		}
	}
}

// collectUntilClosed reads frames up to and including stream_closed.
func (s *approvalStream) collectUntilClosed() []approvalFrame {
	s.t.Helper()
	var frames []approvalFrame
	for {
		f, ok := s.next()
		if !ok {
			s.t.Fatalf("stream ended without stream_closed; frames %v", frameTypes(frames))
		}
		frames = append(frames, f)
		if f.Type == "stream_closed" {
			return frames
		}
	}
}

// getRaw GETs one path with the key and returns the status and body.
func (a *approvalServer) getRaw(target string) (int, []byte) {
	a.t.Helper()
	resp, err := a.browser.Get(a.base + target)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// activeTurnResponse is one entry of the documented GET /api/turns/active body.
type activeTurnResponse struct {
	TurnID          string          `json:"turn_id"`
	SessionID       string          `json:"session_id"`
	Workspace       string          `json:"workspace"`
	Status          string          `json:"status"`
	StartedAt       string          `json:"started_at"`
	UserSeq         int             `json:"user_seq"`
	Intent          string          `json:"intent"`
	Model           string          `json:"model"`
	PendingQuestion json.RawMessage `json:"pending_question"`
	LastEventID     uint64          `json:"last_event_id"`
	ModelState      struct {
		Phase     string `json:"phase"`
		ElapsedMS int64  `json:"elapsed_ms"`
		Tokens    int    `json:"tokens"`
	} `json:"model_state"`
	RunningTools []struct {
		ID               string `json:"id"`
		Tool             string `json:"tool"`
		Summary          string `json:"summary"`
		StartedAt        string `json:"started_at"`
		ElapsedMS        int64  `json:"elapsed_ms"`
		WaitingForAnswer bool   `json:"waiting_for_answer"`
		Output           string `json:"output"`
		Truncated        bool   `json:"truncated"`
	} `json:"running_tools"`
}

// activeTurnList is the GET /api/turns/active body.
type activeTurnList struct {
	Turns []activeTurnResponse `json:"turns"`
}

// getActiveTurns GETs /api/turns/active and returns the turn list. An idle
// process answers 200 with an empty list.
func (a *approvalServer) getActiveTurns() []activeTurnResponse {
	a.t.Helper()
	status, raw := a.getRaw("/api/turns/active")
	if status != http.StatusOK {
		a.t.Fatalf("GET /api/turns/active: status %d body %s, want 200", status, raw)
	}
	var out activeTurnList
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode active turns: %v (body %s)", err, raw)
	}
	if out.Turns == nil {
		a.t.Fatalf("active turns body %s has no turns array", raw)
	}
	for i := range out.Turns {
		if string(out.Turns[i].PendingQuestion) == "null" {
			out.Turns[i].PendingQuestion = nil
		}
	}
	return out.Turns
}

// activeTurnFor returns one active turn by id, or nil.
func (a *approvalServer) activeTurnFor(turnID string) *activeTurnResponse {
	a.t.Helper()
	turns := a.getActiveTurns()
	for i := range turns {
		if turns[i].TurnID == turnID {
			return &turns[i]
		}
	}
	return nil
}

// requireNoActiveTurns fails when the process still reports an active turn.
func (a *approvalServer) requireNoActiveTurns() {
	a.t.Helper()
	if turns := a.getActiveTurns(); len(turns) != 0 {
		a.t.Fatalf("active turns %+v, want none", turns)
	}
}

// bootstrapActiveTurns digs the "active_turns" list out of a bootstrap body.
func bootstrapActiveTurns(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	v, ok := body["active_turns"]
	if !ok {
		t.Fatalf("bootstrap has no active_turns field: %v", body)
	}
	raw, ok := v.([]any)
	if !ok {
		t.Fatalf("active_turns is %T, want array", v)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		turn, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("active_turns entry is %T, want object", item)
		}
		out = append(out, turn)
	}
	return out
}

// bootstrapBody GETs /api/bootstrap and returns the decoded body.
func (a *approvalServer) bootstrapBody() map[string]any {
	a.t.Helper()
	status, raw := a.getRaw("/api/bootstrap")
	if status != http.StatusOK {
		a.t.Fatalf("GET /api/bootstrap: status %d body %s", status, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode bootstrap: %v (body %s)", err, raw)
	}
	return out
}

// sessionDetail GETs one stored session and returns the decoded body.
func (a *approvalServer) sessionDetail(id string) map[string]any {
	a.t.Helper()
	status, raw := a.getRaw("/api/sessions/" + url.PathEscape(id))
	if status != http.StatusOK {
		a.t.Fatalf("GET session %s: status %d body %s", id, status, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		a.t.Fatalf("decode session: %v (body %s)", err, raw)
	}
	return out
}

// activeTurnOf digs the "active_turn" field out of a bootstrap or session body.
func activeTurnOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	v, ok := body["active_turn"]
	if !ok {
		t.Fatalf("body has no active_turn field: %v", body)
	}
	if v == nil {
		return nil
	}
	turn, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("active_turn is %T, want object or null", v)
	}
	return turn
}

// openEventsForTurn opens GET /events?turn=<id>.
func (a *approvalServer) openEventsForTurn(turnID string) *approvalStream {
	a.t.Helper()
	return a.openEventsURL(a.base+"/events?turn="+url.QueryEscape(turnID), "")
}

// getBounded GETs a path with a per-request deadline and returns the status
// after closing the body, so an unexpected streaming 200 cannot hang the test.
func (a *approvalServer) getBounded(target string) int {
	a.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+target, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 0))
	return resp.StatusCode
}
