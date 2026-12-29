package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCompleteParsesToolCallsAndSendsTools(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{
				Role: RoleAssistant,
				ToolCalls: []ToolCall{{
					ID:   "call-1",
					Type: "function",
					Function: FunctionCall{
						Name:      "run_shell",
						Arguments: `{"cmd":"true"}`,
					},
				}},
			}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.SetThinkKwargs(true)
	specs := []ToolSpec{{
		Type: "function",
		Function: FunctionSpec{
			Name:        "run_shell",
			Description: "run",
			Parameters:  json.RawMessage(`{"type":"object"}`),
		},
	}}
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, specs, ChatOptions{Thinking: true, Temperature: 0.2})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Name != "run_shell" {
		t.Fatalf("tool calls: %+v", msg.ToolCalls)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["tools"]; !ok {
		t.Fatal("missing tools")
	}
	var choice string
	if err := json.Unmarshal(raw["tool_choice"], &choice); err != nil || choice != "auto" {
		t.Fatalf("tool_choice %s %v", raw["tool_choice"], err)
	}
	var kwargs chatTemplateKwargs
	if err := json.Unmarshal(raw["chat_template_kwargs"], &kwargs); err != nil {
		t.Fatal(err)
	}
	if !kwargs.EnableThinking {
		t.Fatal("enable_thinking want true")
	}
}

func TestNamedToolChoice(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	specs := []ToolSpec{{
		Type: "function",
		Function: FunctionSpec{
			Name:       "propose_plan",
			Parameters: json.RawMessage(`{"type":"object"}`),
		},
	}}
	_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, specs, ChatOptions{ToolChoice: "propose_plan"})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	var choice struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw["tool_choice"], &choice); err != nil {
		t.Fatal(err)
	}
	if choice.Type != "function" || choice.Function.Name != "propose_plan" {
		t.Fatalf("tool_choice %s", raw["tool_choice"])
	}
}

func TestCompleteOmitsToolsWhenEmpty(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["tools"]; ok {
		t.Fatal("tools should be omitted")
	}
	if _, ok := raw["tool_choice"]; ok {
		t.Fatal("tool_choice should be omitted")
	}
	var stream bool
	if err := json.Unmarshal(raw["stream"], &stream); err != nil || !stream {
		t.Fatalf("stream %s", raw["stream"])
	}
	var so struct {
		IncludeUsage bool `json:"include_usage"`
	}
	if err := json.Unmarshal(raw["stream_options"], &so); err != nil || !so.IncludeUsage {
		t.Fatalf("stream_options %s", raw["stream_options"])
	}
}

func TestCompleteHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.retryWait = time.Millisecond
	_, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("got %v", err)
	}
}

func TestCompleteErrorObject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(completeResponse{Error: &struct {
			Message string `json:"message"`
		}{Message: "bad model"}})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "bad model") {
		t.Fatalf("got %v", err)
	}
}

func TestCompleteEmptyChoices(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(completeResponse{})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "no choices") {
		t.Fatalf("got %v", err)
	}
}

func TestStreamDeltasAndDone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n")
		fl.Flush()
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"lo\"}}]}\n\n")
		fl.Flush()
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
		fl.Flush()
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	var got string
	_, err := c.Stream(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, ChatOptions{}, func(d string) error {
		got += d
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello" {
		t.Fatalf("got %q", got)
	}
}

func TestStreamErrorChunk(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"error\":{\"message\":\"boom\"}}\n\n")
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, err := c.Stream(context.Background(), nil, ChatOptions{}, func(string) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveModelCaches(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		n.Add(1)
		_ = json.NewEncoder(w).Encode(struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}{Data: []struct {
			ID string `json:"id"`
		}{{ID: "main-model"}}})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "")
	id, err := c.ResolveModel(context.Background())
	if err != nil || id != "main-model" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	id2, err := c.ResolveModel(context.Background())
	if err != nil || id2 != id {
		t.Fatalf("second id=%q err=%v", id2, err)
	}
	if n.Load() != 1 {
		t.Fatalf("models requests %d want 1", n.Load())
	}
}

func TestResponseSchemaShape(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: `{"intent":"answer"}`}}},
		})
	}))
	t.Cleanup(srv.Close)
	schema := json.RawMessage(`{"type":"object","properties":{"intent":{"type":"string"}}}`)
	c := New(srv.URL+"/v1", "main-model")
	_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{
		ResponseSchema: schema, MaxTokens: 120,
	})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	var rf struct {
		Type       string `json:"type"`
		JSONSchema struct {
			Name   string          `json:"name"`
			Schema json.RawMessage `json:"schema"`
			Strict bool            `json:"strict"`
		} `json:"json_schema"`
	}
	if err := json.Unmarshal(raw["response_format"], &rf); err != nil {
		t.Fatal(err)
	}
	if rf.Type != "json_schema" || rf.JSONSchema.Name != "out" || !rf.JSONSchema.Strict {
		t.Fatalf("%+v", rf)
	}
	if string(rf.JSONSchema.Schema) != string(schema) {
		t.Fatalf("schema %s", rf.JSONSchema.Schema)
	}
	var max int
	if err := json.Unmarshal(raw["max_tokens"], &max); err != nil || max != 120 {
		t.Fatalf("max_tokens %s", raw["max_tokens"])
	}
}

func TestCompleteUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
			Usage:   &usageJSON{PromptTokens: 1200, CompletionTokens: 80},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, u, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if u.PromptTokens != 1200 || u.CompletionTokens != 80 {
		t.Fatalf("%+v", u)
	}
}

func TestStreamUsageAndOptions(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n")
		_, _ = io.WriteString(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":4100,\"completion_tokens\":300}}\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	u, err := c.Stream(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, ChatOptions{}, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if u.PromptTokens != 4100 || u.CompletionTokens != 300 {
		t.Fatalf("%+v", u)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	var so struct {
		IncludeUsage bool `json:"include_usage"`
	}
	if err := json.Unmarshal(raw["stream_options"], &so); err != nil || !so.IncludeUsage {
		t.Fatalf("stream_options %s %v", raw["stream_options"], err)
	}
}

func writeSSE(w http.ResponseWriter, payloads ...string) {
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	for _, p := range payloads {
		_, _ = io.WriteString(w, "data: "+p+"\n\n")
		if fl != nil {
			fl.Flush()
		}
	}
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
	if fl != nil {
		fl.Flush()
	}
}

func TestCompleteSSEContentOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			`{"choices":[{"delta":{"content":"hel"}}]}`,
			`{"choices":[{"delta":{"content":"lo"}}]}`,
		)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "hello" {
		t.Fatalf("got %q", msg.Content)
	}
}

func TestCompleteSSEToolCallsInterleaved(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"read_file"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"list_dir"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"{\"path\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\".\"}"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"\"src\"}"}}]}}]}`,
		)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.ToolCalls) != 2 {
		t.Fatalf("calls %+v", msg.ToolCalls)
	}
	if msg.ToolCalls[0].ID != "a" || msg.ToolCalls[0].Function.Name != "read_file" || msg.ToolCalls[0].Function.Arguments != `{"path":"."}` {
		t.Fatalf("call0 %+v", msg.ToolCalls[0])
	}
	if msg.ToolCalls[1].ID != "b" || msg.ToolCalls[1].Function.Name != "list_dir" || msg.ToolCalls[1].Function.Arguments != `{"path":"src"}` {
		t.Fatalf("call1 %+v", msg.ToolCalls[1])
	}
	if !json.Valid([]byte(msg.ToolCalls[0].Function.Arguments)) {
		t.Fatal("args 0")
	}
}

func TestCompleteSSEInvalidToolArgsPassedThrough(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"x","arguments":"{not json"}}]}}]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	msg, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if msg.ToolCalls[0].Function.Arguments != "{not json" {
		t.Fatalf("%q", msg.ToolCalls[0].Function.Arguments)
	}
}

func TestCompleteSSEUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			`{"choices":[{"delta":{"content":"hi"}}]}`,
			`{"choices":[],"usage":{"prompt_tokens":41,"completion_tokens":3}}`,
		)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	_, u, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if u.PromptTokens != 41 || u.CompletionTokens != 3 {
		t.Fatalf("%+v", u)
	}
}

func TestCompleteSSETruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, `{"choices":[{"delta":{"content":"hello"},"finish_reason":"length"}]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	msg, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("err %v", err)
	}
	if msg.Content != "hello" {
		t.Fatalf("partial %q", msg.Content)
	}
}

func TestCompleteSSEIdleTimeout(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		n.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.retryWait = time.Millisecond
	_, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{IdleTimeout: 150 * time.Millisecond})
	if !errors.Is(err, ErrIdleTimeout) {
		t.Fatalf("got %v", err)
	}
	if n.Load() != 2 { // a silence gets one extra try, however many a dropped connection gets
		t.Fatalf("%d calls, want 2", n.Load())
	}
}

func TestCompleteRetry503ThenSuccess(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		if n.Add(1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		writeSSE(w, `{"choices":[{"delta":{"content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.retryWait = time.Millisecond
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Content != "ok" {
		t.Fatalf("%q", msg.Content)
	}
	if n.Load() != 2 {
		t.Fatalf("requests %d", n.Load())
	}
}

// The provider has a problem of its own: the call is made again with the usual
// waits, and the last error says that the work can go on later. A fast model
// gives its step to the main model at once.
func TestProviderErrorIsTriedAgain(t *testing.T) {
	for _, status := range []int{500, 502, 503, 504, 529} {
		var n atomic.Int32
		bad := int32(2)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/models") {
				http.NotFound(w, r)
				return
			}
			if n.Add(1) <= atomic.LoadInt32(&bad) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"error":{"message":"Internal error"}}`))
				return
			}
			writeSSE(w, `{"choices":[{"delta":{"content":"ok"}}]}`)
		}))
		t.Cleanup(srv.Close)
		c := New(srv.URL+"/v1", "main-model")
		c.retryWait = time.Millisecond
		var tries []string
		opts := ChatOptions{OnRetry: func(r Retry) { tries = append(tries, fmt.Sprintf("%d of %d %s: %s", r.Attempt, r.Of, r.Wait, r.Why())) }}
		msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, opts)
		if err != nil || msg.Content != "ok" {
			t.Fatalf("%d: %q %v", status, msg.Content, err)
		}
		if got := strings.Join(tries, "|"); got != "1 of 3 1ms: the model server is not available right now|2 of 3 2.5ms: the model server is not available right now" {
			t.Errorf("%d: tries %q", status, got)
		}
		n.Store(0)
		atomic.StoreInt32(&bad, 100)
		if _, _, err = c.Complete(context.Background(), nil, nil, ChatOptions{}); !IsUnavailable(err) || !ConnectionFailed(err) || n.Load() != 4 {
			t.Errorf("%d for good: %v after %d calls", status, err, n.Load())
		}
		n.Store(0)
		fast := NewFast(srv.URL+"/v1", "small")
		fast.retryWait = time.Millisecond
		want := int32(4)
		if status == 500 || status == 529 {
			want = 1
		}
		if _, _, err = fast.Copy().Complete(context.Background(), nil, nil, ChatOptions{}); !IsUnavailable(err) || n.Load() != want {
			t.Errorf("%d of a fast model: %v after %d calls, want %d", status, err, n.Load(), want)
		}
	}
}

func TestCompleteNoRetry4xx(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		n.Add(1)
		http.Error(w, "bad", http.StatusBadRequest)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	c.retryWait = time.Millisecond
	_, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 400 {
		t.Fatalf("got %v", err)
	}
	if n.Load() != 1 {
		t.Fatalf("retried %d", n.Load())
	}
}

func TestContextWindowFromMaxModelLen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{"id": "other", "max_model_len": 4096},
				{"id": "main-model", "max_model_len": 94208},
			},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	if c.ContextWindow() != 32768 {
		t.Fatalf("unset window %d", c.ContextWindow())
	}
	id, err := c.ResolveModel(context.Background())
	if err != nil || id != "main-model" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if c.ContextWindow() != 94208 {
		t.Fatalf("window %d", c.ContextWindow())
	}
}

func TestContextWindowFromNCtx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "mini", "meta": map[string]any{"n_ctx": 8192}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := NewFast(srv.URL+"/v1", "mini")
	if _, err := c.ResolveModel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.ContextWindow() != 8192 {
		t.Fatalf("window %d", c.ContextWindow())
	}
}

func TestContextWindowFromProps(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/models"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "mini"}},
			})
		case strings.HasSuffix(r.URL.Path, "/props"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"default_generation_settings": map[string]any{"n_ctx": 4096},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := NewFast(srv.URL+"/v1", "mini")
	if _, err := c.ResolveModel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.ContextWindow() != 4096 {
		t.Fatalf("window %d", c.ContextWindow())
	}
}

func TestFastWindowFallback8192(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "mini"}},
		})
	}))
	t.Cleanup(srv.Close)
	c := NewFast(srv.URL+"/v1", "mini")
	if _, err := c.ResolveModel(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.ContextWindow() != 8192 {
		t.Fatalf("window %d", c.ContextWindow())
	}
}

func TestContextWindowFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "main-model"}},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "")
	id, err := c.ResolveModel(context.Background())
	if err != nil || id != "main-model" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if c.ContextWindow() != 32768 {
		t.Fatalf("window %d", c.ContextWindow())
	}
}

func TestTokensPerCharCalibration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
			Usage:   &usageJSON{PromptTokens: 60, CompletionTokens: 4},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	if math.Abs(c.TokensPerChar()-0.30) > 1e-9 {
		t.Fatalf("start ratio %v", c.TokensPerChar())
	}
	msgs := []Message{{Role: RoleUser, Content: strings.Repeat("a", 100)}}
	if _, _, err := c.Complete(context.Background(), msgs, nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	// observed 60/100 = 0.60; ema = 0.5*0.60 + 0.5*0.30 = 0.45
	if math.Abs(c.TokensPerChar()-0.45) > 1e-9 {
		t.Fatalf("after one %v", c.TokensPerChar())
	}
	if _, _, err := c.Complete(context.Background(), msgs, nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
	// observed 0.60; ema = 0.5*0.60 + 0.5*0.45 = 0.525
	if math.Abs(c.TokensPerChar()-0.525) > 1e-9 {
		t.Fatalf("after two %v", c.TokensPerChar())
	}
	tools := []ToolSpec{{
		Type:     "function",
		Function: FunctionSpec{Name: "read_file", Description: "read", Parameters: json.RawMessage(`{}`)},
	}}
	want := int(float64(MessageChars(msgs))*c.TokensPerChar() + float64(ToolsSchemaChars(tools))*c.TokensPerChar())
	if c.EstimatePromptTokens(msgs, tools) != want || want <= 0 {
		t.Fatalf("estimate %d want %d", c.EstimatePromptTokens(msgs, tools), want)
	}
}

func TestThinkKwargsOffByDefault(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "main-model")
	if c.SendsThinkKwargs() {
		t.Fatal("kwargs default on")
	}
	if _, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{Thinking: true}); err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["chat_template_kwargs"]; ok {
		t.Fatalf("default client sent chat_template_kwargs: %s", raw["chat_template_kwargs"])
	}
	c.SetThinkKwargs(true)
	if _, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{Thinking: false}); err != nil {
		t.Fatal(err)
	}
	raw = map[string]json.RawMessage{}
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	var kwargs chatTemplateKwargs
	if err := json.Unmarshal(raw["chat_template_kwargs"], &kwargs); err != nil {
		t.Fatal(err)
	}
	if kwargs.EnableThinking {
		t.Fatal("enable_thinking want false")
	}
}

func TestFastClientOmitsThinkKwargs(t *testing.T) {
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(completeResponse{
			Choices: []completeChoice{{Message: Message{Role: RoleAssistant, Content: "ok"}}},
		})
	}))
	t.Cleanup(srv.Close)
	c := NewFast(srv.URL+"/v1", "mini")
	if c.SendsThinkKwargs() {
		t.Fatal("fast client must not send think kwargs")
	}
	_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{Thinking: true})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(gotBody, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["chat_template_kwargs"]; ok {
		t.Fatalf("fast client sent chat_template_kwargs: %s", raw["chat_template_kwargs"])
	}
}

func TestReachableCache(t *testing.T) {
	ResetReachCache()
	t.Cleanup(ResetReachCache)
	n := atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m"}}})
	}))
	t.Cleanup(srv.Close)
	c := NewFast(srv.URL+"/v1", "")
	if !c.Reachable(context.Background()) {
		t.Fatal("want reachable")
	}
	if !c.Reachable(context.Background()) {
		t.Fatal("cached")
	}
	if n.Load() != 1 {
		t.Fatalf("probes %d want 1", n.Load())
	}
	down := NewFast("http://127.0.0.1:1/v1", "x")
	if down.Reachable(context.Background()) {
		t.Fatal("down endpoint")
	}
}
