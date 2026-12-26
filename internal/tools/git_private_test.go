package tools

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func TestFileToolsHideTheSettingsOfGit(t *testing.T) {
	const token = "tok3nMadeUp0123456789"
	base := t.TempDir()
	root, main := filepath.Join(base, "work"), filepath.Join(base, "main")
	config := "[core]\n\tbare = false\n[remote \"origin\"]\n\turl = https://user:" + token + "@example.com/x\n"
	for p, text := range map[string]string{
		filepath.Join(root, ".git/config"):            config,
		filepath.Join(root, ".git/config.worktree"):   config,
		filepath.Join(root, ".git/modules/a/config"):  config,
		filepath.Join(root, ".git/logs/HEAD"):         "0 1 A <a@example.com> 1 +0000\tpull https://" + token + "@example.com/x: Fast-forward\n",
		filepath.Join(root, "fixture/config"):         config,
		filepath.Join(root, "fixture/HEAD"):           "ref: refs/heads/main\n",
		filepath.Join(root, "fixture/refs/heads/a"):   "",
		filepath.Join(root, "fixture/objects/info/a"): "",
		filepath.Join(main, ".git/config"):            config, // that of a linked worktree
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(".git/config", filepath.Join(root, "notes")); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(g, io.Discard, func(context.Context) ([]string, error) { return walkRel(root) }, nil, nil)
	call := func(name, args string) (string, error) {
		tool, _ := reg.Get(name)
		act, err := tool.Prepare(args)
		if err != nil {
			return "", err
		}
		res, err := act.Run(context.Background())
		return res.Output, err
	}
	for _, p := range []string{".git/config", ".git/config.worktree", ".git/modules/a/config", ".git/logs/HEAD", "fixture/config", "notes", filepath.Join(main, ".git/config")} {
		out, err := call("read_file", `{"path":"`+p+`"}`)
		if err != nil || strings.Contains(out, token) || !strings.Contains(out, "bare = false") && !strings.Contains(out, "Fast-forward") {
			t.Errorf("read_file %s: %v %s", p, err, out)
		}
		for _, tool := range []string{"read_file", "outline"} {
			if out, _ := call(tool, `{"path":"`+p+`"}`); strings.Contains(out, token) {
				t.Errorf("%s %s shows the token", tool, p)
			}
		}
		// A try must not say whether the text is there.
		_, right := call("edit_file", `{"path":"`+p+`","old_str":"`+token+`","new_str":"x"}`)
		_, wrong := call("edit_file", `{"path":"`+p+`","old_str":"nothing","new_str":"x"}`)
		if right == nil || wrong == nil || right.Error() != wrong.Error() {
			t.Errorf("edit_file %s: %v and %v", p, right, wrong)
		}
		if _, err := call("write_file", `{"path":"`+p+`","content":"x"}`); err == nil {
			t.Errorf("write_file changed %s", p)
		}
	}
	// Without a sandbox a command gets the real files, so it may not name them.
	for _, cmd := range []string{"cat .git/config", "cat < .git/config", "head -5 .git/conf*", "grep url fixture/config", "cat '" + filepath.Join(main, ".git/config") + "'"} {
		if out, err := call("run_shell", `{"cmd":"`+cmd+`"}`); err == nil {
			t.Errorf("%s ran: %s", cmd, out)
		}
	}
	if out, err := call("run_shell", `{"cmd":"cat fixture/HEAD"}`); err != nil || !strings.Contains(out, "refs/heads/main") {
		t.Errorf("an ordinary file: %v %s", err, out)
	}
	for _, args := range []string{`{"pattern":"tok3n|remote|bare"}`, `{"pattern":"tok3n|remote|bare","path":"` + main + `"}`} {
		if out, err := call("search", args); err != nil || strings.Contains(out, token) || strings.Contains(out, "remote \"") {
			t.Errorf("search %s: %v %s", args, err, out)
		}
	}
}
