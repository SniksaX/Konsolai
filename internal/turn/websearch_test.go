package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// A lookup searches with a SearXNG server on this machine, without a question.
func TestLookupSearchesTheWeb(t *testing.T) {
	searx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"results":[{"title":"A page","url":"https://a.example.test/","content":"words"}]}`)
	}))
	defer searx.Close()
	for provider, want := range map[string]bool{config.SearchSearxng: true, config.SearchOff: false} {
		var bodies []string
		model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/models") {
				_, _ = io.WriteString(w, `{"data":[{"id":"test","max_model_len":32768}]}`)
				return
			}
			raw, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(raw))
			msg := matrixCall("1", "web_search", `{"query":"a page"}`)
			if len(bodies) > 1 {
				msg = matrixCall("2", "finish", `{"summary":"done"}`)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": msg}}})
		}))
		defer model.Close()
		c := llm.New(model.URL+"/v1", "test")
		c.PinContext(32768)
		c.SetRetry(0, 0)
		r := testRunner(t, c, autoConfirm{})
		r.Profile.Tools.Web = config.ToolWeb{Enabled: true, Search: provider, SearxngURL: searx.URL}
		if res := r.RunTurn(context.Background(), Request{Text: "look up a page", Intent: "lookup", Yes: true, Cwd: t.TempDir(), New: true}); res.ExitCode != 0 {
			t.Fatalf("%s: exit code %d", provider, res.ExitCode)
		}
		if got := strings.Contains(bodies[1], "https://a.example.test/"); got != want {
			t.Errorf("%s: found %v", provider, got)
		}
		rule, _ := json.Marshal(agent.SearchRule)
		if got := strings.Contains(bodies[0], strings.Trim(string(rule), `"`)); got != want {
			t.Errorf("%s: the prompt has the rule: %v", provider, got)
		}
	}
}
