package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// lockedBuffer is a trace sink the server keeps writing (the SSE stream close
// line) while a test reads it, so a plain bytes.Buffer would race.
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

func installNoiseTrace(t *testing.T) *lockedBuffer {
	t.Helper()
	var buf lockedBuffer
	logger, err := trace.Open(t.TempDir(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})
	return &buf
}

// 0.7.1 A17: busy, model_status and streamed text frames arrive several times
// per second; they are not traced. Tool, provider and turn frames stay.
func TestV071TraceSkipsHighFrequencyFrames(t *testing.T) {
	logs := installNoiseTrace(t)
	lt := &liveTurn{id: "turn-1", session: "session-1", startedAt: time.Now().UTC()}
	sink := &webSink{turn: lt}
	for i := 0; i < 5; i++ {
		sink.Emit(event.Busy{ID: "agent-step", Label: "planning", On: true})
		sink.Emit(event.ModelStatus{Phase: "streaming", Tokens: i})
		sink.Emit(event.TextDelta{Text: "x"})
	}
	sink.Emit(event.ToolStarted{ID: "c1", Tool: "list_dir"})
	out := logs.String()
	for _, noisy := range []string{"type=busy", "type=model_status", "type=text_delta"} {
		if strings.Contains(out, noisy) {
			t.Fatalf("trace logged %s:\n%s", noisy, out)
		}
	}
	if !strings.Contains(out, "type=tool_started") {
		t.Fatalf("trace lost the tool frame:\n%s", out)
	}
}

// A17: the page polls /api/turns/active and /api/status every couple of
// seconds; successful polls are not traced, failures and other requests are.
func TestV071TraceSkipsSuccessfulPolling(t *testing.T) {
	logs := installNoiseTrace(t)
	s := &Server{}
	ok := s.traceHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	fail := s.traceHTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	for _, path := range []string{"/api/turns/active", "/api/status"} {
		ok.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	ok.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/turns", nil))
	fail.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/status", nil))
	out := logs.String()
	if strings.Count(out, "path=/api/turns/active") != 0 {
		t.Fatalf("successful active-turn poll traced:\n%s", out)
	}
	if strings.Count(out, "path=/api/status") != 1 || !strings.Contains(out, "status=500") {
		t.Fatalf("want only the failed status poll traced:\n%s", out)
	}
	if !strings.Contains(out, "method=POST path=/api/turns") {
		t.Fatalf("turn start request not traced:\n%s", out)
	}
}
