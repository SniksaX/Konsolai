package commands

import (
	"context"
	"testing"
)

// TestStep0ResultPathHistory runs the frozen history scenarios through
// Registry.Dispatch, so the RunResult table and the terminal renderer must
// reproduce the legacy bytes exactly.
func TestStep0ResultPathHistory(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"history.default", nil},
		{"history.here", []string{"--here"}},
		{"history.empty", nil},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.offlineEnv()
			if c.name != "history.empty" {
				env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
			}
			code := Default().Dispatch(context.Background(), env, "history", c.args)
			got := step0Out(t, site, env, out, errb, code)
			want := step0Golden[c.name]
			if got != want {
				t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
			}
		})
	}
}
