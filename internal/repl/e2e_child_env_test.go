package repl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ptyChildEnv builds the child environment for a PTY child test from an
// explicit allowlist: a temp HOME/XDG tree, a fixed TERM and no inherited
// KONSOLAI_* variables. Extra entries override the base and are the only way a
// test passes its child-only variables (KONSOLAI_PTY_CHILD and friends).
func ptyChildEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	configHome := filepath.Join(home, ".config")
	dirs := []string{
		home,
		configHome,
		filepath.Join(home, ".cache"),
		filepath.Join(home, ".local", "share"),
		filepath.Join(home, ".local", "state"),
		filepath.Join(root, "runtime"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	base := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"XDG_CONFIG_HOME=" + configHome,
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(root, "runtime"),
		"INPUTRC=/dev/null",
	}
	return append(withoutOverridden(base, extra), extra...)
}

// withoutOverridden drops base entries whose key an explicit extra sets, so the
// child sees exactly one value per variable.
func withoutOverridden(base, extra []string) []string {
	overridden := make(map[string]bool, len(extra))
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			overridden[k] = true
		}
	}
	out := make([]string, 0, len(base))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok && overridden[k] {
			continue
		}
		out = append(out, kv)
	}
	return out
}
