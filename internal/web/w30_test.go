package web_test

// WEB-30: a failed turn keeps its user message and one reason, the bootstrap
// carries the runtime store-disabled banner, and --trace records the provider
// failure without leaking secrets.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

func startW30BadProvider(t *testing.T) *postgresWeb {
	t.Helper()
	client := llm.New("http://127.0.0.1:1/v1", "bad-model")
	client.SetRetry(0, 0)
	_, provider, _ := testsupport.NewProvider(t, approvalAnswerDecision)
	return startPostgresWebClient(t, client, "http://127.0.0.1:1/v1", provider)
}

func TestW30FailedTurnKeepsUserMessageAndReason(t *testing.T) {
	server := startW30BadProvider(t)
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	frames := stream.collectUntilClosed()
	var reason string
	for _, frame := range frames {
		if frame.Type != "turn_ended" {
			continue
		}
		var envelope struct {
			Data struct {
				Status string `json:"status"`
				Reason string `json:"reason"`
			} `json:"data"`
		}
		if err := json.Unmarshal(frame.Data, &envelope); err == nil {
			if envelope.Data.Status != "failed" {
				t.Fatalf("turn_ended status %q, want failed", envelope.Data.Status)
			}
			reason = strings.TrimSpace(envelope.Data.Reason)
		}
	}
	if reason == "" {
		t.Fatal("failed turn has no reason")
	}
	_, raw := server.getRaw("/api/sessions/" + sessionID)
	var detail struct {
		Status     string `json:"status"`
		LastReason string `json:"last_reason"`
		Messages   []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Status != "failed" || detail.LastReason != reason {
		t.Fatalf("detail status=%q last_reason=%q, want failed and the turn_ended reason", detail.Status, detail.LastReason)
	}
	if len(detail.Messages) != 1 || detail.Messages[0].Role != "user" || detail.Messages[0].Content != "say hello" {
		t.Fatalf("messages %+v, want the stored user message (no empty failed session)", detail.Messages)
	}
	_, sessionsRaw := server.getRaw("/api/sessions")
	if !strings.Contains(string(sessionsRaw), `"last_reason":"`) {
		t.Fatalf("failed session row has no last_reason for the sidebar tooltip: %s", sessionsRaw)
	}
}

func TestW30ModelResolveFailureKeepsUserMessage(t *testing.T) {
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		http.Error(w, "no model", http.StatusInternalServerError)
	}))
	t.Cleanup(endpoint.Close)
	client := llm.New(endpoint.URL, "missing")
	client.SetRetry(0, 0)
	_, provider, _ := testsupport.NewProvider(t, approvalAnswerDecision)
	server := startPostgresWebClient(t, client, endpoint.URL, provider)
	turnID, sessionID := e2eBrowserTurn(t, server.approvalServer, "hello model", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	stream.collectUntilClosed()
	_, raw := server.getRaw("/api/sessions/" + sessionID)
	var detail struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages) == 0 || detail.Messages[0].Role != "user" || detail.Messages[0].Content != "hello model" {
		t.Fatalf("messages %+v, want the user message even when the model fails first", detail.Messages)
	}
}

func TestW30DeadHostFailsFast(t *testing.T) {
	server := startW30BadProvider(t)
	started := time.Now()
	turnID, _ := e2eBrowserTurn(t, server.approvalServer, "fail fast", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	stream.collectUntilClosed()
	if elapsed := time.Since(started); elapsed > 1500*time.Millisecond {
		t.Fatalf("dead host took %s, want under 1.5s", elapsed)
	}
}

type failingAppendService struct {
	session.Service
	fail    bool
	deleted []string
}

func (f *failingAppendService) AppendMessage(ctx context.Context, id string, seq int, m store.Message) error {
	if f.fail {
		f.fail = false
		return errors.New("forced store write failure")
	}
	return f.Service.AppendMessage(ctx, id, seq, m)
}

func (f *failingAppendService) DeleteSession(ctx context.Context, profile, id string) (session.HistoryCounts, error) {
	f.deleted = append(f.deleted, id)
	return f.Service.DeleteSession(ctx, profile, id)
}

func TestW30UserMessageWriteFailureAnswersTheComposer(t *testing.T) {
	st, _ := openIsolatedStore(t)
	base := session.NewPostgres(st)
	svc := &failingAppendService{Service: base, fail: true}
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: "/tmp/w30", Profile: "w30b", Version: "test", History: "saved",
		Approval: "ask", Token: "exchange-token",
		StartTurn: func(context.Context, web.TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{ExitCode: 1}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	browser := approvalExchange(t, srv, h.URL)
	req, err := http.NewRequest(http.MethodPost, h.URL+"/api/turns", strings.NewReader(`{"text":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", h.URL)
	resp, err := browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d body %s, want 500", resp.StatusCode, raw)
	}
	if !strings.Contains(strings.ToLower(string(raw)), "could not store the user message") {
		t.Fatalf("composer error misses the reason: %s", raw)
	}
	if len(svc.deleted) != 1 {
		t.Fatalf("empty session rows deleted %d, want 1", len(svc.deleted))
	}
	rows, err := base.NumberedSessions(context.Background(), "w30b", nil, "/tmp/w30", 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("an empty session row remained after the failed start: %+v", rows)
	}
}

func TestW30BootstrapCarriesTheStoreWarning(t *testing.T) {
	srv, err := web.New(web.Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: "/tmp/w30", Profile: "w30",
		Version: "test", History: "not-saved", Approval: "ask", Token: "exchange-token",
		StoreWarning: func() string { return "memory disabled after a store error: disk is full" },
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	browser := approvalExchange(t, srv, h.URL)
	resp, err := browser.Get(h.URL + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	body := new(bytes.Buffer)
	_, _ = body.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bootstrap status %d", resp.StatusCode)
	}
	if !strings.Contains(body.String(), `"store_warning":"memory disabled after a store error: disk is full"`) {
		t.Fatalf("bootstrap misses the store warning: %s", body.String())
	}
}

// lockedBuffer is a trace writer the test can read while the server still
// writes to it: the SSE handler logs "stream close" after the client has seen
// stream_closed, so a plain bytes.Buffer would race with the read below.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestW30TraceRecordsProviderFailureWithoutSecrets(t *testing.T) {
	dir := t.TempDir()
	var buf lockedBuffer
	logger, err := trace.Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		logger.Close()
		trace.Install(nil)
	})
	trace.AddSecret("web-token-1234")
	server := startW30BadProvider(t)
	status, _ := server.getRaw("/api/bootstrap")
	if status != http.StatusOK {
		t.Fatalf("bootstrap status %d", status)
	}
	turnID, _ := e2eBrowserTurn(t, server.approvalServer, "say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	stream.collectUntilClosed()
	out := buf.String()
	for _, want := range []string{" info http request ", " info turn create ", " info provider call start ", " provider call end "} {
		if !strings.Contains(out, want) {
			t.Fatalf("trace misses %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, " error provider call end ") {
		t.Fatalf("the final provider failure is not level error:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, " info ") && strings.Contains(line, "error=") {
			t.Fatalf("an info line carries an error: %s", line)
		}
		if strings.Contains(line, " info turn create ") && (strings.Contains(line, "model= ") || strings.HasSuffix(strings.TrimSpace(line), "model=")) {
			t.Fatalf("turn create has an empty model: %s", line)
		}
	}
	// B3: turn create and the provider lines name the same identifier in the
	// same profile=<name> model=<id> format.
	field := func(line, key string) string {
		for _, f := range strings.Fields(line) {
			if strings.HasPrefix(f, key+"=") {
				return strings.TrimPrefix(f, key+"=")
			}
		}
		return ""
	}
	createProfile, createModel := "", ""
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, " info turn create ") {
			createProfile, createModel = field(line, "profile"), field(line, "model")
		}
	}
	if createProfile == "" || createModel == "" {
		t.Fatalf("turn create does not carry profile=<name> model=<id>:\n%s", out)
	}
	providerLines := 0
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, " provider call ") {
			continue
		}
		providerLines++
		if profile, model := field(line, "profile"), field(line, "model"); profile != createProfile || model != createModel {
			t.Fatalf("provider line identifiers profile=%q model=%q do not match turn create profile=%q model=%q: %s",
				profile, model, createProfile, createModel, line)
		}
	}
	if providerLines == 0 {
		t.Fatalf("no provider call line in trace:\n%s", out)
	}
	for _, secret := range []string{"web-token-1234", "Bearer "} {
		if strings.Contains(out, secret) {
			t.Fatalf("trace leaked %q:\n%s", secret, out)
		}
	}
}
