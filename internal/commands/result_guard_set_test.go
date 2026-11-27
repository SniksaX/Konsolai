package commands

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// TestMigratedSetDataPathsDoNotWrite is the print guard for the scalar /set
// data paths. Dispatch now picks the data path by arguments (setUsesData); the
// interactive menu, pickers, secret prompts and MCP prompts still stay on the
// legacy path. These leaf data functions must only return items.
func TestMigratedSetDataPathsDoNotWrite(t *testing.T) {
	cases := []struct {
		name string
		run  func(*Env)
	}{
		{"show", func(env *Env) { _, _ = setOneResult(env, "llm.top_p", nil, false) }},
		{"show unknown", func(env *Env) { _, _ = setOneResult(env, "nope.nope", nil, false) }},
		{"scalar", func(env *Env) {
			_, _ = setOneResult(env, "agent.max_steps.act", []string{"20"}, false)
		}},
		{"scalar default", func(env *Env) {
			_, _ = setOneResult(env, "ui.theme", []string{"default"}, false)
		}},
		{"secret refusal", func(env *Env) {
			_, _ = commitKeyResult(env, mustKey("database.url"), "postgres://user:pass@example.test/db", false, false)
		}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			env, out, errw := guardEnv(t)
			env.Profile = config.Builtin()
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte("defaults:\n  ui:\n    theme: amber\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			env.ConfigPath = path
			stdout, stderr := captureProcessStdio(t, func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("set data path panicked: %v", r)
					}
				}()
				c.run(env)
			})
			if out.Len() != 0 || errw.Len() != 0 {
				t.Fatalf("set data path wrote Env: out=%q err=%q", out.String(), errw.String())
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("set data path wrote stdio: out=%q err=%q", stdout, stderr)
			}
		})
	}
}

// TestSetDataDispatcherDoesNotWrite is the print guard for the argument-based
// data dispatch: runSetData must return items and effects, never bytes.
func TestSetDataDispatcherDoesNotWrite(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"generic show", []string{"llm.top_p"}},
		{"generic write", []string{"agent.max_steps.act", "20"}},
		{"theme write", []string{"theme", "jade"}},
		{"alias cursor", []string{"cursor", "off"}},
		{"group think", []string{"think", "act", "on"}},
		{"emoji show", []string{"emoji"}},
		{"unknown", []string{"nope"}},
		{"secret refusal", []string{"database", "postgres://user:pass@example.test/db"}},
		{"database write", []string{"database", "postgres://example.test/db"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			env, out, errw := guardEnv(t)
			env.Profile = config.Builtin()
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte("profiles:\n  default: {}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			env.ConfigPath = path
			stdout, stderr := captureProcessStdio(t, func() {
				defer func() {
					if r := recover(); r != nil {
						t.Fatalf("set data dispatch panicked: %v", r)
					}
				}()
				_, _ = runSetData(context.Background(), env, c.args)
			})
			if out.Len() != 0 || errw.Len() != 0 {
				t.Fatalf("set data dispatch wrote Env: out=%q err=%q", out.String(), errw.String())
			}
			if stdout != "" || stderr != "" {
				t.Fatalf("set data dispatch wrote stdio: out=%q err=%q", stdout, stderr)
			}
		})
	}
}
