package commands

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// TestMigratedSetDataPathsDoNotWrite is the print guard for the scalar /set
// data paths. The command-level /set dispatch is still legacy because its
// interactive menu, secrets prompts and MCP prompts write the terminal; these
// leaf data functions must only return items.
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
