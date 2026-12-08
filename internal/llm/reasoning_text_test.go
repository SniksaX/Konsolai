package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestOnReasoningGetsTheStreamedText: both reasoning field names reach the
// callback in order, and the answer text never does.
func TestOnReasoningGetsTheStreamedText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w,
			`{"choices":[{"delta":{"reasoning":"first "}}]}`,
			`{"choices":[{"delta":{"reasoning_content":"second"}}]}`,
			`{"choices":[{"delta":{"content":"answer"}}]}`,
			`{"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":2}}`,
		)
	}))
	t.Cleanup(srv.Close)
	var got strings.Builder
	c := New(srv.URL+"/v1", "main-model")
	msg, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{
		OnReasoning: func(text string) { got.WriteString(text) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != "first second" || msg.Content != "answer" {
		t.Fatalf("reasoning %q, content %q", got.String(), msg.Content)
	}
}

// TestOnReasoningGetsANonStreamedReply: a JSON reply hands its reasoning over
// once.
func TestOnReasoningGetsANonStreamedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": "ok", "reasoning_content": "thought"}}},
			"usage":   map[string]int{"prompt_tokens": 4, "completion_tokens": 2},
		})
	}))
	t.Cleanup(srv.Close)
	var got []string
	c := New(srv.URL+"/v1", "main-model")
	if _, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{
		OnReasoning: func(text string) { got = append(got, text) },
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "thought" {
		t.Fatalf("reasoning calls %q", got)
	}
}
