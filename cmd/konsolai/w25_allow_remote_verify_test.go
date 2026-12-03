package main

// WEB-25 Track T: independent verification of G2(a) at the real binary. These
// tests strengthen G's allow_remote_test.go with the assertions that matter for
// the shipped user surface:
//
//   - the non-interactive refusal names BOTH the flag and the remote host, and
//     no provider request happens before it;
//   - --yes alone is not remote consent: it still refuses without the flag;
//   - the flag is remote consent only, not an approval mode: a build turn whose
//     plan is declined non-interactively stays refused instead of being
//     auto-approved.
//
// They reuse the package's isolated child environment and fake remote provider
// helpers (loopback listener classified remote through 0.0.0.0), so no real
// remote host, key or config is involved.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// w25PlanProvider is a scripted remote provider that answers with one
// propose_plan tool call and counts requests.
type w25PlanProvider struct {
	requests atomic.Int64
}

func (p *w25PlanProvider) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m","max_model_len":8192}]}`))
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, _ *http.Request) {
		p.requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{
				"role": "assistant",
				"tool_calls": []map[string]any{{
					"id": "p1", "type": "function",
					"function": map[string]any{
						"name":      "propose_plan",
						"arguments": `{"summary":"write a file","steps":["write"],"files":["a.txt"]}`,
					},
				}},
			}}},
			"usage": map[string]int{"prompt_tokens": 4, "completion_tokens": 2},
		})
		_, _ = w.Write(payload)
	})
	return mux
}

// w25RemoteEndpoint starts the fake provider and returns its remote-classified
// endpoint plus the loopback host the refusal message must name.
func w25RemoteEndpoint(t *testing.T, handler http.Handler) (endpoint, host string) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	remote := "http://0.0.0.0:" + u.Port() + "/v1"
	if !config.URLIsRemote(remote) {
		t.Fatalf("test endpoint %q is not classified remote", remote)
	}
	return remote, "0.0.0.0:" + u.Port()
}

// TestW25AllowRemoteRefusalNamesFlagAndHostAndPrecedesRequests pins the refusal
// contract a one-shot user sees: the message names --allow-remote and the remote
// host, and the fake provider receives no request.
func TestW25AllowRemoteRefusalNamesFlagAndHostAndPrecedesRequests(t *testing.T) {
	provider := &allowRemoteProvider{}
	endpoint, host := w25RemoteEndpoint(t, provider.handler())
	code, stdout, stderr := allowRemoteRun(t, endpoint, true, "--intent", "answer", "hello")
	if code == 0 {
		t.Fatalf("a non-interactive run without --allow-remote finished: stdout %q stderr %q", stdout, stderr)
	}
	for _, want := range []string{"--allow-remote", host, "this run cannot read an answer (stdin is not a terminal)"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("refusal misses %q:\n%s", want, stderr)
		}
	}
	if got := provider.requests.Load(); got != 0 {
		t.Fatalf("the refused run contacted the remote provider %d times", got)
	}
}

// TestW25AllowRemoteYesIsNotConsent proves --yes (approve-all) is not remote
// consent: without --allow-remote the run refuses before any request, even
// though every ordinary question would be auto-approved.
func TestW25AllowRemoteYesIsNotConsent(t *testing.T) {
	provider := &allowRemoteProvider{}
	endpoint, host := w25RemoteEndpoint(t, provider.handler())
	code, stdout, stderr := allowRemoteRun(t, endpoint, true, "--yes", "--intent", "answer", "hello")
	if code == 0 {
		t.Fatalf("--yes without --allow-remote finished the run: stdout %q stderr %q", stdout, stderr)
	}
	if !strings.Contains(stderr, "--allow-remote") || !strings.Contains(stderr, host) {
		t.Fatalf("--yes refusal does not name the flag and host:\n%s", stderr)
	}
	if got := provider.requests.Load(); got != 0 {
		t.Fatalf("--yes without --allow-remote contacted the remote provider %d times", got)
	}

	// The same invocation with the flag proceeds: the flag is the difference.
	code, stdout, stderr = allowRemoteRun(t, endpoint, true, "--yes", "--allow-remote", "--intent", "answer", "hello")
	if code != 0 {
		t.Fatalf("consented --yes run exit %d: stdout %q stderr %q", code, stdout, stderr)
	}
	if provider.requests.Load() == 0 {
		t.Fatal("the consented run made no provider request")
	}
}

// TestW25AllowRemoteIsNotAnApprovalMode proves the flag does not approve other
// questions: a non-interactive build turn with the flag still gets its plan
// rejected by the non-interactive policy and ends refused instead of finishing.
func TestW25AllowRemoteIsNotAnApprovalMode(t *testing.T) {
	provider := &w25PlanProvider{}
	endpoint, _ := w25RemoteEndpoint(t, provider.handler())
	// --allow-remote + a build request: without --yes the non-interactive policy
	// declines the plan, so the turn must not finish with exit 0. This is the
	// same terminal policy an ordinary question sees, not a remote auto-approval.
	code, stdout, stderr := allowRemoteRun(t, endpoint, true, "--allow-remote", "--intent", "build", "build the project")
	if code == 0 {
		t.Fatalf("--allow-remote auto-approved the plan question and finished the build: stdout %q stderr %q", stdout, stderr)
	}
	if !strings.Contains(strings.ToLower(stdout+stderr), "plan") && !strings.Contains(strings.ToLower(stdout+stderr), "reject") {
		t.Fatalf("the refused build turn gives no plan/reject reason: stdout %q stderr %q", stdout, stderr)
	}
	if provider.requests.Load() == 0 {
		t.Fatal("the consented run never contacted the model")
	}
}
