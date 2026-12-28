package turn

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// A server that hangs costs one message its wait, not every message. A message
// that names it, and /mcp, try it again.
func TestAFailingServerCostsOneMessage(t *testing.T) {
	old := mcpStatusDelay
	mcpStatusDelay = 50 * time.Millisecond
	t.Cleanup(func() { mcpStatusDelay = old })
	var tried atomic.Int32
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tried.Add(1)
		select {
		case <-time.After(300 * time.Millisecond):
		case <-r.Context().Done():
		}
		if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(dead.Close)
	p := &mcpProvider{}
	r, _, _ := twoServerRunner(t, p)
	b := r.Profile.MCP.Servers["billy"]
	b.URL = dead.URL
	r.Profile.MCP.Servers["billy"] = b
	message := func(text string) (requests int32, notices string) {
		t.Helper()
		p.mu.Lock()
		p.script = append(p.script, llm.Message{Role: llm.RoleAssistant, Content: routerSaysAct}, finishCall("done"))
		p.mu.Unlock()
		sink := &traceSink{}
		r.Sink = sink
		before := tried.Load()
		if res := routedTurn(t, r, text); res.ExitCode != 0 {
			t.Fatalf("%q: exit %d", text, res.ExitCode)
		}
		for _, e := range sink.snapshot() {
			if n, ok := e.(event.Notice); ok {
				notices += n.Text + "\n"
			}
		}
		return tried.Load() - before, notices
	}
	first, notices := message("Rename the file")
	if first == 0 || !strings.Contains(notices, "billy does not answer. Konsolai tries it again in 5 min, or when your message names it\n") || strings.Contains(notices, "connected") {
		t.Fatalf("the first message: %d requests, notices %q", first, notices)
	}
	for range 2 {
		if n, notices := message("Rename the file again"); n != 0 || strings.Contains(notices, "billy") {
			t.Fatalf("a later message: %d requests, notices %q", n, notices)
		}
	}
	if n, _ := message("Ask billy for the file"); n == 0 {
		t.Fatal("a message that names the server does not try it")
	}
	before := tried.Load()
	if st := r.MCPRuntime.Status(t.Context(), "billy"); st.State != "down" || tried.Load() == before {
		t.Fatalf("/mcp test: %+v, %d requests", st, tried.Load()-before)
	}
}
