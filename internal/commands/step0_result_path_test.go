package commands

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// The data path of a migrated command must reproduce the frozen Step-0 bytes
// exactly. These cases run the same scenario through Registry.Dispatch (which
// renders the RunResult through ui.NewResultRenderer) and compare with the
// unmodified step0Golden map.
func TestStep0ResultPathShow(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"show.first", []string{"1"}},
		{"show.missing", []string{"9"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.offlineEnv()
			env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
			code := Default().Dispatch(context.Background(), env, "show", c.args)
			got := step0Out(t, site, env, out, errb, code)
			want := step0Golden[c.name]
			if got != want {
				t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
			}
		})
	}
}

func TestStep0ResultPathStatus(t *testing.T) {
	site := newStep0Site(t)
	env, out, errb := site.env()
	env.Profile = config.WithMain("http://127.0.0.1:9/v1", "m")
	env.Profile.Name = "home"
	env.Profile.UI.ProbeTimeoutMS = 300
	code := Default().Dispatch(context.Background(), env, "status", nil)
	got := step0Out(t, site, env, out, errb, code)
	want := step0Golden["status.offline"]
	if got != want {
		t.Fatalf("status data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
			got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
	}
}
