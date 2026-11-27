package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/turn"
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

func TestStep0ResultPathReadOnlyData(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*Env)
		args  []string
	}{}
	_ = cases
	run := func(t *testing.T, golden, command string, args []string, setup func(*Env)) {
		t.Helper()
		site := newStep0Site(t)
		env, out, errb := site.offlineEnv()
		if setup != nil {
			setup(env)
		}
		code := Default().Dispatch(context.Background(), env, command, args)
		got := step0Out(t, site, env, out, errb, code)
		want := step0Golden[golden]
		if got != want {
			t.Fatalf("%s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
				golden, got.Out, got.Err, got.Code, want.Out, want.Err, want.Code)
		}
	}

	t.Run("facts.offline", func(t *testing.T) {
		run(t, "facts.offline", "facts", nil, nil)
	})
	t.Run("diff.session", func(t *testing.T) {
		run(t, "diff.session", "diff", []string{"2"}, func(env *Env) {
			env.LoadHistory = func(context.Context, int) []histItem { return step0HistItems() }
		})
	})
	t.Run("diff.none", func(t *testing.T) {
		run(t, "diff.none", "diff", nil, func(env *Env) {
			env.LoadHistory = func(context.Context, int) []histItem {
				return []histItem{{ID: "s1", Title: "plain", Mode: "answer", Status: "finished", CWD: "/work/project"}}
			}
		})
	})
	t.Run("output.runner", func(t *testing.T) {
		run(t, "output.runner", "output", nil, func(env *Env) {
			r := &turn.Runner{}
			r.RememberShell("hello\nworld\n")
			env.Runner = r
		})
	})
	t.Run("output.none", func(t *testing.T) {
		run(t, "output.none", "output", nil, nil)
	})
	t.Run("recall.offline", func(t *testing.T) {
		run(t, "recall.offline", "recall", []string{"auth"}, nil)
	})
}

// TestStep0ResultPathConfigInit pins the /config init bytes that had no Step-0
// recording: the fresh write, the existing-file refusal and the usage error.
func TestStep0ResultPathConfigInit(t *testing.T) {
	cases := []struct {
		name     string
		prewrite bool
		args     []string
		wantOut  string
		wantErr  string
		wantCode int
	}{
		{"fresh", false, []string{"init"}, "<tmp>/config.yaml\n", "", 0},
		{"exists", true, []string{"init"}, "", "konsolai: config: <tmp>/config.yaml already exists (use --force to overwrite)\n", 1},
		{"bad option", false, []string{"init", "--nope"}, "", "usage: /config path|show|validate|diff|init [--force|--from-current]\n", 2},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			site := newStep0Site(t)
			env, out, errb := site.env()
			env.Profile = config.Builtin()
			path := filepath.Join(site.dir(), "config.yaml")
			env.ConfigPath = path
			if c.prewrite {
				if err := os.WriteFile(path, []byte("defaults: {}\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code := Default().Dispatch(context.Background(), env, "config", c.args)
			got := step0Out(t, site, env, out, errb, code)
			if got.Out != c.wantOut || got.Err != c.wantErr || got.Code != c.wantCode {
				t.Fatalf("config %s data path changed\n got out=%q err=%q code=%d\nwant out=%q err=%q code=%d",
					c.name, got.Out, got.Err, got.Code, c.wantOut, c.wantErr, c.wantCode)
			}
			if c.name == "fresh" {
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("init did not write the file: %v", err)
				}
			}
		})
	}
}
