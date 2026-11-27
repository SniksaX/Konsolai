package commands

import (
	"context"
	"testing"
)

// TestStep0ResultPathStats runs the frozen offline stats scenario through
// Registry.Dispatch and pins the usage error on the same data path. The online
// table bytes are pinned by TestStatsRenderGolden, which now renders the same
// data items.
func TestStep0ResultPathStats(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		wantOut  string
		wantErr  string
		wantCode int
	}{
		{"stats.offline", nil, "", "", 0},
		{"stats.usage", []string{"month"}, "", "usage: /stats [today|week|all]\n", 2},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.offlineEnv()
			code := Default().Dispatch(context.Background(), env, "stats", c.args)
			got := step0Out(t, site, env, out, errb, code)
			if c.name == "stats.offline" {
				want := step0Golden[c.name]
				if got != want {
					t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
						c.name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
				}
				return
			}
			if got.Out != c.wantOut || got.Err != c.wantErr || got.Code != c.wantCode {
				t.Fatalf("stats usage data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					got.Out, got.Err, got.Code, c.wantOut, c.wantErr, c.wantCode)
			}
		})
	}
}
