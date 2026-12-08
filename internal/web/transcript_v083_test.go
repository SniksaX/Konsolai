package web

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestTurnStatsCarryTheTurnsRateLimits: the 429 waits of a turn's calls are
// listed on its footer block in order; a turn without any has none.
func TestTurnStatsCarryTheTurnsRateLimits(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	msgs := []store.Message{{Seq: 1, Role: "user", CreatedAt: at}, {Seq: 2, Role: "assistant", CreatedAt: at}, {Seq: 3, Role: "user", CreatedAt: at}}
	calls := []store.LLMCall{
		{Turn: 1, StartedAt: at, RateLimits: []byte(`[{"attempt":1,"retry_after_s":2,"waited_ms":2001}]`)},
		{Turn: 1, StartedAt: at, RateLimits: []byte(`[{"attempt":1,"retry_after_s":3,"waited_ms":3002}]`)},
		{Turn: 2, StartedAt: at},
	}
	turns := turnStatsList(msgs, 1, calls, nil, nil)
	if len(turns) != 2 {
		t.Fatalf("%d turns", len(turns))
	}
	if got := turns[0].RateLimits; len(got) != 2 || got[0].WaitedMS != 2001 || got[1].RetryAfterS != 3 {
		t.Fatalf("turn 1 rate limits %+v", got)
	}
	if turns[1].RateLimits != nil {
		t.Fatalf("turn 2 gained rate limits: %+v", turns[1].RateLimits)
	}
}

// TestShellCwdIsTheNamedFolderOnly: a shell call's own folder is kept (and
// masked), the workspace root and other tools give none.
func TestShellCwdIsTheNamedFolderOnly(t *testing.T) {
	if got := shellCwd("run_shell", []byte(`{"cmd":"go test ./...","cwd":"web"}`)); got != "web" {
		t.Fatalf("got %q", got)
	}
	for _, args := range []string{`{"cmd":"ls"}`, `{"cmd":"ls","cwd":"."}`, `not json`} {
		if got := shellCwd("run_shell", []byte(args)); got != "" {
			t.Fatalf("%s gave %q", args, got)
		}
	}
	if got := shellCwd("read_file", []byte(`{"cwd":"web"}`)); got != "" {
		t.Fatalf("read_file gave %q", got)
	}
	key := "sk-" + strings.Repeat("Q7", 20)
	if got := shellCwd("run_shell", []byte(`{"cmd":"ls","cwd":"`+key+`"}`)); strings.Contains(got, key) {
		t.Fatalf("cwd not masked: %q", got)
	}
}
