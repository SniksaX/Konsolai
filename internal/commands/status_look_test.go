package commands

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/ui"
)

// TestStatusShowsWhatLeftTheStartScreen: version, model count, facts, sessions
// and MCP count. Without the look, and outside the REPL, the rows stay.
func TestStatusShowsWhatLeftTheStartScreen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"main-model"}]}`))
	}))
	t.Cleanup(srv.Close)
	show := func(look, repl bool) string {
		env, out := mcpStatusEnv(t)
		env.Profile.SetMain(srv.URL+"/v1", "main-model", false)
		env.Profile.Roles.Rerank = "http://127.0.0.1:1"
		env.Version = "v0.1.0-3-gab12cd3"
		env.Mem = memory.NewGuardService(session.NewMemory(session.MemoryOptions{}), nil)
		env.InRepl = repl
		defer ui.SetLook(look)()
		if code := runStatus(context.Background(), env, nil); code != 0 {
			t.Fatalf("exit %d", code)
		}
		return out.String()
	}
	got := show(true, true)
	for _, want := range []string{"v0.1.0-3-gab12cd3", "0 facts · 0 sessions", "1/2 up"} {
		if !strings.Contains(got, want) {
			t.Errorf("/status misses %q:\n%s", want, got)
		}
	}
	for name, text := range map[string]string{"no look": show(false, true), "one-shot": show(true, false)} {
		if strings.Contains(text, " facts · ") || strings.Contains(text, "\nmodels ") {
			t.Errorf("%s has new rows:\n%s", name, text)
		}
	}
}

func TestSandboxWhy(t *testing.T) {
	why := func(st sandbox.Status, off bool) string {
		a, b := NewSandboxInfo(newFakeEngine(st), "", func() bool { return off }).Why(context.Background())
		return a + "|" + b
	}
	for want, got := range map[string]string{
		"|": why(sandbox.Status{State: sandbox.Active}, false),
		"bubblewrap is not installed|install bubblewrap": why(sandbox.Status{State: sandbox.Unavailable, Reason: "bubblewrap is not installed", Fix: "install bubblewrap"}, false),
		"safety.sandbox is off|/set sandbox auto":        why(sandbox.Status{State: sandbox.Active}, true),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := why(sandbox.Status{State: sandbox.Container}, false); got != "|" {
		t.Errorf("container %q", got)
	}
}
