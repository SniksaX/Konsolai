package safety

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// secretHome is a throwaway home with fake credential files.
func secretHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, f := range []string{".ssh/id_rsa", ".ssh/config", ".aws/credentials", ".docker/config.json", ".kube/config",
		".git-credentials", ".config/gh/hosts.yml", "notes/a.txt"} {
		p := filepath.Join(home, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func TestReadOnlyCommandsCannotReachSecrets(t *testing.T) {
	home := secretHome(t)
	t.Setenv("KEYDIR", filepath.Join(home, ".ssh"))
	g := mustGuard(t)
	for _, cmd := range []string{
		"cat $HOME/.ssh/id_rsa", "cat ${HOME}/.ssh/id_rsa", `cat "$HOME"/.ssh/config`, `cat "$HOME/.ssh/config"`,
		"cat ~/.ss*/id*", "cat ~/.ss?/config", "cat ~/.[s]sh/config", `cat ~/.s""sh/config`, `cat ~/.s\sh/config`,
		"cat $KEYDIR/config", "grep -f$HOME/.ssh/config x f", "ls ~/.ssh",
		"cat ~/.aws/credentials", "cat ~/.docker/config.json", "cat ~/.kube/config", "cat ~/.git-credentials", "cat ~/.config/gh/hosts.yml",
	} {
		if err := g.CheckCommandPaths(cmd, g.Base()); !errors.Is(err, ErrSensitiveFile) {
			t.Errorf("%q: want ErrSensitiveFile, got %v", cmd, err)
		}
	}
	for _, p := range []string{".aws/credentials", ".azure/x", ".kube/config", ".docker/config.json", ".password-store/a.gpg", ".git-credentials"} {
		if !SensitiveRead(filepath.Join(home, p)) {
			t.Errorf("SensitiveRead(%s) = false", p)
		}
	}
}

func TestUnresolvedReads(t *testing.T) {
	home := secretHome(t)
	g := mustGuard(t)
	for _, cmd := range []string{
		"cat ~/.s{s,x}h/id_rsa", "cat $KONSOLAI_TEST_UNSET/.ssh/id_rsa", "cat ~root/.profile", "cat ~+/../x",
		"cat ~/.[[:alpha:]]sh/config", "grep -r key ~", "rg --hidden key " + home, "ls && grep -rn key $HOME",
	} {
		if !g.UnresolvedReads(cmd, g.Base()) {
			t.Errorf("UnresolvedReads(%q) = false, want true", cmd)
		}
	}
	for _, cmd := range []string{
		"cat ~/notes/a.txt", "cat $HOME/notes/a.txt", "cat ~/notes/*.txt", "cat src/{a,b}.go", "ls *.go", "grep -rn x .", "grep -r x ~/notes",
		"echo $PATH", "echo $KONSOLAI_TEST_UNSET", "awk '{print $1}' /etc/passwd", "find ~ -name a.txt", "cat /etc/os-release",
	} {
		if g.UnresolvedReads(cmd, g.Base()) {
			t.Errorf("UnresolvedReads(%q) = true, want false", cmd)
		}
		if err := g.CheckCommandPaths(cmd, g.Base()); err != nil {
			t.Errorf("CheckCommandPaths(%q): %v", cmd, err)
		}
	}
}
