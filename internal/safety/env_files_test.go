package safety

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		".env", ".env.local", ".env.production.local", ".ENV.Test", "web/.env", "node_modules/a/.env", ".env.d/x", ".env.d/.env.local",
		".env.example", ".env.sample", "web/.env.template", ".envrc", ".npmrc", "x.env", "env", ".environment", ".git/refs/heads/.env", "shared/keys",
	} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, to := range map[string]string{"shared/.env": "keys", "shared/.env.gone": "nowhere", "shared/.env.folder": "../web"} {
		if err := os.Symlink(to, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	const want = ".ENV.Test .env .env.d/.env.local .env.local .env.production.local node_modules/a/.env shared/.env web/.env"
	if got := strings.Join(EnvFiles(root), " "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
