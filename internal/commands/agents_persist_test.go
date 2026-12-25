package commands

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/configsvc"
)

// agentsPersistEnv is a REPL env over a profile config with agents off,
// wired to the config service the way the REPL and one-shot paths wire it.
func agentsPersistEnv(t *testing.T) (*Env, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	body := "default_profile: home\ndefaults:\n  ui:\n    theme: jade\n  agents:\n    enabled: false\nprofiles:\n  home: {}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path, Profile: "home"})
	snap, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if snap.AgentsOn() {
		t.Fatal("agents on before /set")
	}
	return &Env{Out: &bytes.Buffer{}, Err: &bytes.Buffer{}, InRepl: true, Profile: snap, ConfigSvc: svc, ConfigPath: path}, path
}

// newProcessAgentsOn loads the file with a fresh service, as a new process
// (kns web, the next REPL) does.
func newProcessAgentsOn(t *testing.T, path string) bool {
	t.Helper()
	snap, err := configsvc.New(configsvc.Options{Path: path, Profile: "home"}).Load()
	if err != nil {
		t.Fatal(err)
	}
	return snap.AgentsOn()
}

// TestSetAgentsEnabledPersistsThroughConfigService: /set agents.enabled true
// (and the /set agents on short form) writes the profile config through the
// config service, so a new process reads scouts on; --session writes nothing.
func TestSetAgentsEnabledPersistsThroughConfigService(t *testing.T) {
	for _, args := range [][]string{{"agents.enabled", "true"}, {"agents", "on"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			env, path := agentsPersistEnv(t)
			if code := Default().Dispatch(context.Background(), env, "set", args); code != 0 {
				t.Fatalf("exit %d: %s", code, env.Err.(*bytes.Buffer).String())
			}
			if !strings.Contains(env.Out.(*bytes.Buffer).String(), "from the next turn") {
				t.Fatalf("output %q", env.Out.(*bytes.Buffer).String())
			}
			if !env.Profile.AgentsOn() {
				t.Fatal("this process still has agents off")
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "agents:\n    enabled: true") {
				t.Fatalf("agents.enabled not written:\n%s", raw)
			}
			if !strings.Contains(string(raw), "theme: jade") {
				t.Fatalf("other keys lost:\n%s", raw)
			}
			if !newProcessAgentsOn(t, path) {
				t.Fatal("a new process reads agents off")
			}
		})
	}
	t.Run("session", func(t *testing.T) {
		env, path := agentsPersistEnv(t)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if code := Default().Dispatch(context.Background(), env, "set", []string{"agents.enabled", "true", "--session"}); code != 0 {
			t.Fatalf("exit %d", code)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) || newProcessAgentsOn(t, path) {
			t.Fatal("--session wrote the file")
		}
		if !env.Profile.AgentsOn() {
			t.Fatal("--session did not apply to this process")
		}
	})
}
