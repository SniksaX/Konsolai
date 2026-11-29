package tools

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

type namedShellEnv struct {
	base, home, proj, named, outside string
	guard                            *safety.Guard
	shell                            *shellTool
}

func newNamedShellEnv(t *testing.T) *namedShellEnv {
	t.Helper()
	base := t.TempDir()
	e := &namedShellEnv{
		base: base, home: filepath.Join(base, "userhome"),
		proj: filepath.Join(base, "proj"), named: filepath.Join(base, "userhome", "named"),
		outside: filepath.Join(base, "outside"),
	}
	for _, d := range []string{e.home, e.proj, e.named, filepath.Join(e.named, "sub"), e.outside, filepath.Join(e.home, ".ssh")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.home, ".ssh", "id_rsa"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(e.named, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.named, ".git", "config"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(e.outside, filepath.Join(e.named, "link-out")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", e.home)
	cfg := filepath.Join(e.proj, "config.yaml")
	if err := os.WriteFile(cfg, []byte("defaults: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KONSOLAI_CONFIG", cfg)
	g, err := safety.NewAt(e.proj, e.proj)
	if err != nil {
		t.Fatal(err)
	}
	g.AllowRoots([]string{e.named})
	e.guard = g
	e.shell = newShell(g, io.Discard, false, false)
	return e
}

func (e *namedShellEnv) prepare(t *testing.T, cmd, cwd string) error {
	t.Helper()
	args := map[string]string{"cmd": cmd}
	if cwd != "" {
		args["cwd"] = cwd
	}
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.shell.Prepare(string(b))
	return err
}

func TestNamedRootShellAllows(t *testing.T) {
	e := newNamedShellEnv(t)
	cases := []struct{ name, cmd, cwd string }{
		{"npm tilde prefix", "npm --prefix ~/named run typecheck 2>&1 | tail -20", ""},
		{"npm absolute prefix", "npm --prefix " + e.named + " run typecheck 2>&1 | tail -20", ""},
		{"cwd dotdot inside named", "ls", "../userhome/named/sub"},
		{"quoted slash literal", `node -p "'a' + ' / ' + 'b'"`, ""},
		{"leading cd named", "cd ~/named && ls", ""},
		{"mkdir then cd named", "mkdir -p ~/named && cd ~/named && ls", ""},
	}
	for _, c := range cases {
		if err := e.prepare(t, c.cmd, c.cwd); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestNamedRootShellRefused(t *testing.T) {
	e := newNamedShellEnv(t)
	cases := []struct{ name, cmd, cwd, want string }{
		{"outside tilde", "npm --prefix ~/other run typecheck", "", "denied by rule tilde"},
		{"prefix sharing", "npm --prefix ~/named-evil run typecheck", "", "denied by rule tilde"},
		{"outside absolute", "printf x > " + filepath.Join(e.outside, "written"), "", "denied by rule escape"},
		{"symlink out", "printf x > " + filepath.Join(e.named, "link-out", "written"), "", "symlink-escape"},
		{"cwd dotdot leaves named", "ls", "../userhome/named/../other", "cwd outside the project"},
		{"cwd home sensitive", "ls", "~/.ssh", "cwd outside the project"},
		{"root cwd", "ls", "/", "cwd outside the project"},
		{"cd elsewhere", "cd /tmp && ls", "", "cwd outside the project"},
		{"cd elsewhere after named", "cd ~/named && cd /tmp && ls", "", "do not use cd"},
		{"sudo", "sudo ls", "", "denied by rule privilege"},
		{"su", "su root -c ls", "", "denied by rule privilege"},
		{"doas", "doas ls", "", "denied by rule privilege"},
		{"denylist read", "cat ~/.ssh/id_rsa", "", "sensitive"},
		{"git metadata in named", "printf x > " + filepath.Join(e.named, ".git", "config"), "", "git metadata"},
		{"config in project", "printf x > config.yaml", "", "is protected"},
	}
	for _, c := range cases {
		err := e.prepare(t, c.cmd, c.cwd)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", c.name, err, c.want)
		}
	}
}
