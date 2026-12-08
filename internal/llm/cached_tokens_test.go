package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCachedTokensAreReadWhenSent: prompt_tokens_details.cached_tokens is read
// from a streamed and a plain reply, a reported 0 counts as reported, and a
// reply without the field leaves the count unknown.
func TestCachedTokensAreReadWhenSent(t *testing.T) {
	cases := []struct {
		name     string
		stream   bool
		usage    string
		want     int
		reported bool
	}{
		{"streamed hit", true, `{"prompt_tokens":1200,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":800}}`, 800, true},
		{"plain hit", false, `{"prompt_tokens":1200,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":1024}}`, 1024, true},
		{"reported zero", true, `{"prompt_tokens":1200,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":0}}`, 0, true},
		{"details without cache", false, `{"prompt_tokens":1200,"completion_tokens":5,"prompt_tokens_details":{"audio_tokens":0}}`, 0, false},
		{"not sent", true, `{"prompt_tokens":1200,"completion_tokens":5}`, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.stream {
					writeSSE(w, `{"choices":[{"delta":{"content":"ok"}}]}`, `{"choices":[],"usage":`+tc.usage+`}`)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":` + tc.usage + `}`))
			}))
			t.Cleanup(srv.Close)
			c := New(srv.URL+"/v1", "main-model")
			_, usage, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if usage.CachedTokens != tc.want || usage.CachedReported != tc.reported || usage.PromptTokens != 1200 {
				t.Fatalf("usage %+v, want cached %d reported %v", usage, tc.want, tc.reported)
			}
		})
	}
}
