package turn

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// fakeBilly is an in-process MCP server with three tools and no readOnlyHint
// annotation on any of them, so every tool is unclassified under every trust
// level until the user marks it read-only.
type fakeBilly struct {
	URL   string
	mu    sync.Mutex
	calls []string
}

func newFakeBilly(t *testing.T) *fakeBilly {
	t.Helper()
	b := &fakeBilly{}
	srv := sdk.NewServer(&sdk.Implementation{Name: "billy", Version: "0.0.1"}, nil)
	add := func(name, desc string, reply string) {
		srv.AddTool(&sdk.Tool{
			Name:        name,
			Description: desc,
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{"period": map[string]any{"type": "string"}}},
		}, func(_ context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
			b.mu.Lock()
			b.calls = append(b.calls, name)
			b.mu.Unlock()
			return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: reply}}}, nil
		})
	}
	add("count_items", "Count items grouped by month.", "2026-01: 12 items; 2026-02: 9 items")
	add("list_items", "List items with their month.", "item-1 2026-01; item-2 2026-02")
	add("create_item", "Create one item in a month.", "created")
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return srv }, nil)
	ts := httptest.NewServer(handler)
	// An open MCP stream would make Close wait, and a runtime built after this
	// server is closed by a cleanup that runs before this one.
	t.Cleanup(func() {
		ts.CloseClientConnections()
		ts.Close()
	})
	b.URL = ts.URL
	return b
}

// Calls lists the tool names the server ran, in order.
func (b *fakeBilly) Calls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.calls...)
}

// mcpProvider is a scripted OpenAI-compatible provider that keeps every chat
// request body, so a test can read the tools offered and the messages sent.
type mcpProvider struct {
	mu     sync.Mutex
	script []llm.Message
	bodies []mcpBody
}

type mcpBody struct {
	Stream   bool          `json:"stream"`
	Messages []llm.Message `json:"messages"`
	Tools    []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

func (b mcpBody) toolNames() []string {
	names := make([]string, 0, len(b.Tools))
	for _, tl := range b.Tools {
		names = append(names, tl.Function.Name)
	}
	sort.Strings(names)
	return names
}

func (b mcpBody) text() string {
	var parts []string
	for _, m := range b.Messages {
		parts = append(parts, m.Content)
	}
	return strings.Join(parts, "\n")
}

func (b mcpBody) lastToolResult() string {
	for i := len(b.Messages) - 1; i >= 0; i-- {
		if b.Messages[i].Role == llm.RoleTool {
			return b.Messages[i].Content
		}
	}
	return ""
}

func (p *mcpProvider) client(t *testing.T) *llm.Client {
	t.Helper()
	return p.clientOn(t, "127.0.0.1")
}

// clientOn serves the provider on the given local address, so a test can put
// the model on a LAN address while the MCP servers stay on loopback.
func (p *mcpProvider) clientOn(t *testing.T, host string) *llm.Client {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body mcpBody
		_ = json.Unmarshal(raw, &body)
		p.mu.Lock()
		p.bodies = append(p.bodies, body)
		i := len(p.bodies) - 1
		if i >= len(p.script) {
			i = len(p.script) - 1
		}
		msg := p.script[i]
		p.mu.Unlock()
		if body.Stream && len(msg.ToolCalls) == 0 && msg.Content != "" {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"delta": map[string]any{"content": msg.Content}}}})
			_, _ = io.WriteString(w, "data: "+string(payload)+"\n\ndata: [DONE]\n\n")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	})
	l, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Skipf("cannot listen on %s: %v", host, err)
	}
	srv := httptest.NewUnstartedServer(handler)
	_ = srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	return c
}

func (p *mcpProvider) requests() []mcpBody {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]mcpBody(nil), p.bodies...)
}

func finishCall(summary string) llm.Message {
	return matrixCall("fin", "finish", `{"summary":`+quoteJSON(summary)+`}`)
}
