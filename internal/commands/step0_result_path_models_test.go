package commands

import (
	"context"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// TestStep0ResultPathModels runs the frozen models scenarios through
// Registry.Dispatch, so the extracted model table and the terminal renderer
// must reproduce the legacy bytes.
func TestStep0ResultPathModels(t *testing.T) {
	cases := []struct {
		name    string
		profile config.Config
	}{
		{"models.default", config.WithMain("http://127.0.0.1:9/v1", "m")},
		{"models.roles", step0ModelsProfile()},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.env()
			env.Profile = c.profile
			code := Default().Dispatch(context.Background(), env, "models", nil)
			got := step0Out(t, site, env, out, errb, code)
			want := step0Golden[c.name]
			if got != want {
				t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
			}
		})
	}
}
