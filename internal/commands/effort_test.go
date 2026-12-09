package commands

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestEffortCommands: /set effort sets the session preset, /effort the next
// turn's; both refuse other values. /effort is hidden from the listings so
// the recorded /help and the page command list stay as they were.
func TestEffortCommands(t *testing.T) {
	ctx := context.Background()
	var out, errb bytes.Buffer
	r := &turn.Runner{}
	env := &Env{Runner: r, Out: &out, Err: &errb, InRepl: true}
	if code := Default().Dispatch(ctx, env, "set", []string{"effort", "low"}); code != 0 {
		t.Fatalf("/set effort low: %d %s", code, errb.String())
	}
	if r.SessionEffort() != turn.EffortLow || !strings.Contains(out.String(), "effort = low") {
		t.Fatalf("session %q out %q", r.SessionEffort(), out.String())
	}
	out.Reset()
	if code := Default().Dispatch(ctx, env, "set", []string{"effort", "huge"}); code != 2 {
		t.Fatalf("/set effort huge: %d", code)
	}
	if code := Default().Dispatch(ctx, env, "effort", []string{"max"}); code != 0 {
		t.Fatalf("/effort max: %d %s", code, errb.String())
	}
	if r.NextEffort() != turn.EffortMax || !strings.Contains(out.String(), "next turn: max") {
		t.Fatalf("next %q out %q", r.NextEffort(), out.String())
	}
	out.Reset()
	if code := Default().Dispatch(ctx, env, "effort", nil); code != 0 || !strings.Contains(out.String(), "effort low (session), next turn max") {
		t.Fatalf("/effort: %d %q", code, out.String())
	}
	if code := Default().Dispatch(ctx, env, "effort", []string{"none"}); code != 2 {
		t.Fatalf("/effort none: %d", code)
	}
	for _, c := range Default().All() {
		if c.Name == "effort" {
			t.Fatal("/effort is listed")
		}
	}
	if Default().Lookup("effort") == nil {
		t.Fatal("/effort is not dispatchable")
	}
	if strings.Contains(Default().SlashLines(), "/effort") {
		t.Fatal("/effort reaches the model's slash list")
	}
}
