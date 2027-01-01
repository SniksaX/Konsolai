package sandbox

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFill: files of another layer arrive like those of a file tool, also over
// earlier ones, and an edit of the user since then is a conflict.
func TestFill(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		ctx := context.Background()
		b := newBox(t, e, map[string]string{"a": "a\n", "gone": "g\n", "mine": "m\n", "turned": "t\n", "d/one": "1\n"})
		was := func(s string) string { return hashOf([]byte(s)) }
		put(t, b.path("mine"), "edited\n")
		first := map[string]Put{
			"a": {Data: []byte("b\n"), Mode: 0o644, Was: was("a\n")}, "gone": {Gone: true, Was: was("g\n")},
			"mine": {Data: []byte("theirs\n"), Mode: 0o644, Was: was("m\n")}, "turned": {Gone: true, Was: was("t\n")},
			"turned/in": {Data: []byte("in\n"), Mode: 0o644}, "new/x.sh": {Data: []byte("echo x\n"), Mode: 0o755}, "d/one": {Gone: true, Was: was("1\n")},
		}
		if err := b.l.Fill(ctx, first); err != nil {
			t.Fatal(err)
		}
		out, _ := b.run("cat a turned/in; ./new/x.sh; ls gone d/one 2>/dev/null")
		want(t, "view", out, "b\nin\nx\n")
		// Again, over what is there: other text, a deleted new file, a file back.
		if err := b.l.Fill(ctx, map[string]Put{"a": {Data: []byte("c\n"), Mode: 0o644}, "new/x.sh": {Gone: true}, "d/one": {Data: []byte("1\n"), Mode: 0o644}}); err != nil {
			t.Fatal(err)
		}
		out, _ = b.run("cat a d/one; ls new")
		want(t, "second view", out, "c\n1\n")
		p := b.preview()
		want(t, "conflicts", strings.Join(p.Conflicts, " "), "mine")
		for _, bad := range []string{"../x", "/etc/x", ".git/config", "d/.GIT/hooks/x", ".", "a/../b"} {
			if err := b.l.Fill(ctx, map[string]Put{bad: {Data: []byte("x"), Mode: 0o644}}); err == nil {
				t.Errorf("%q was filled in", bad)
			}
		}
	})
}

// TestFillFollowsNoLink: a command cannot lead Fill out of the layer.
func TestFillFollowsNoLink(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "a\n"})
		outside := t.TempDir()
		b.run("ln -s " + outside + " way; ln -s " + filepath.Join(outside, "f") + " f")
		if err := b.l.Fill(context.Background(), map[string]Put{"way/x": {Data: []byte("x"), Mode: 0o644}}); !errors.Is(err, ErrLink) {
			t.Errorf("through a link: %v", err)
		}
		if err := b.l.Fill(context.Background(), map[string]Put{"f": {Data: []byte("x"), Mode: 0o644}}); err != nil {
			t.Errorf("over a link: %v", err)
		}
		if left, _ := os.ReadDir(outside); len(left) > 0 {
			t.Errorf("outside has %v", left)
		}
	})
}

// TestSealGit: a command reads .git and cannot change even its own copy.
func TestSealGit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "a\n", ".git/config": "[core]\n", ".git/HEAD": "ref: refs/heads/main\n"})
		_ = b.l.Close()
		b.reopen(Turn{SealGit: true})
		out, _ := b.run("cat .git/HEAD; echo x > .git/config || echo no; echo x > .git/hooks || echo no; rm -rf .git 2>/dev/null || echo no; mv .git g 2>/dev/null || echo no; echo ok > a; cat a")
		if strings.Count(out, "no\n") != 4 || !strings.HasPrefix(out, "ref: refs/heads/main\n") || !strings.HasSuffix(out, "ok\n") {
			t.Errorf("got %q", out)
		}
		if _, _, err := b.l.RunGit(context.Background(), GitCommand{Args: [][]string{{"add", "a"}}}); err == nil || !strings.Contains(err.Error(), "cannot be changed") {
			t.Errorf("a git command that writes: %v", err)
		}
		want(t, "config", b.read(".git/config"), "[core]\n")
	})
}
