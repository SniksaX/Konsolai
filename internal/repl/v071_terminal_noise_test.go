package repl

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// 0.7.1 A14: a terminal that types its own control sequences into a fresh
// shell (VS Code shell integration, bracketed paste) must never start a turn.
func TestV071StripTerminalNoise(t *testing.T) {
	cases := map[string]string{
		"\x1b]633;A\x07":              "",
		"\x1b]633;E;ls -la\x1b\\":     "",
		"\x1b[200~\x1b[201~":          "",
		"\x1b[?2004h":                 "",
		"\x1bOA":                      "",
		"\x00\x07\x08":                "",
		"fix the bug\x1b[0m":          "fix the bug",
		"\x1b]633;A\x07explain retry": "explain retry",
		"tabs\tstay":                  "tabs\tstay",
		"two\nlines":                  "two\nlines",
		"=konsolai":                   "=konsolai",
		"héllo":                       "héllo",
	}
	for in, want := range cases {
		if got := StripTerminalNoise(in); got != want {
			t.Errorf("StripTerminalNoise(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestV071EscapeOnlyLinesMakeNoModelCall(t *testing.T) {
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			calls.Add(1)
		}
		http.Error(w, "no model here", http.StatusInternalServerError)
	}))
	t.Cleanup(provider.Close)
	var out, errb bytes.Buffer
	prof := config.WithMain(provider.URL+"/v1", "m")
	env := &commands.Env{Profile: prof, Out: &out, Err: &errb, Cwd: t.TempDir(), Version: "test"}
	code := Run(context.Background(), Config{
		Runner: &turn.Runner{Profile: prof, Client: llm.New(provider.URL+"/v1", "m"), Out: &out, Err: &errb},
		Env:    env,
		Reg:    commands.Default(),
		Reader: &scriptReader{lines: []string{
			"\x1b]633;A\x07",
			"\x1b]633;P;Cwd=/somewhere\x07\x1b]633;B\x07",
			"\x1b[200~\x1b[201~",
			"  \t ",
			"/exit",
		}},
		Version: "test", Model: "m", Out: &out, Err: &errb,
	})
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("escape-only input made %d model calls; stderr %q", n, errb.String())
	}
}
