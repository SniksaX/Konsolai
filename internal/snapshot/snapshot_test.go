package snapshot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
	"github.com/SniksaX/Konsolai/internal/undo"
)

func put(t testing.TB, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func shell(t testing.TB, root, line string) {
	t.Helper()
	cmd := exec.Command("bash", "-ec", line)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", line, err, out)
	}
}

// project has files of every kind, with git or without.
func project(t testing.TB, git bool) string {
	t.Helper()
	root := t.TempDir()
	for rel, text := range map[string]string{
		"a.txt": "one\ntwo\n", "b.txt": "b\n", "sub/c.txt": "c\n", "run.sh": "echo\n", "node_modules/x/i.js": "x\n", "build/out.js": "out\n",
		".gitignore": "build/\n*.log\nnode_modules/\n",
	} {
		put(t, root, rel, text)
	}
	if err := os.Symlink("a.txt", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if git {
		shell(t, root, "git init -q -b main && git add . && git commit -qm first")
	}
	return root
}

func summary(c Changes) string {
	var out []string
	for _, ch := range c.List {
		sign := "~"
		if ch.Deleted {
			sign = "-"
		} else if !ch.Existed {
			sign = "+"
		}
		out = append(out, sign+ch.Path)
	}
	for _, p := range c.Missed {
		out = append(out, "?"+p)
	}
	if c.Unknown != "" {
		out = append(out, "unknown")
	}
	return strings.Join(out, " ")
}

// rows are the changes as the history keeps them, newest first.
func rows(list []sandbox.Change) (out []store.FileChangeRow) {
	for _, c := range list {
		out = append(out, store.MaskFileChange(store.FileChangeIn{Path: c.Path, ExistedBefore: c.Existed, Before: c.Before, AfterHash: c.AfterHash, Diff: c.Diff}))
	}
	slices.Reverse(out)
	return out
}

func tree(t testing.TB, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		text, _ := os.ReadFile(p)
		fmt.Fprintf(&b, "%s %v %q\n", p[len(root):], fi.Mode(), text)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestChangesAndTheirUndo runs a command, looks at what is found, and takes it
// back.
func TestChangesAndTheirUndo(t *testing.T) {
	for name, c := range map[string]struct {
		line, want string
		// stays says that not everything can be undone.
		stays bool
	}{
		"nothing":            {line: "cat a.txt", want: ""},
		"same text":          {line: "cp a.txt x && mv x a.txt; touch b.txt", want: ""},
		"append":             {line: "echo three >> a.txt", want: "~a.txt"},
		"old time":           {line: "echo xxx > b.txt; echo X > b.txt; touch -d 2001-01-01 b.txt", want: "~b.txt"},
		"new and deleted":    {line: "echo n > sub/new.txt; rm b.txt; : > empty", want: "-b.txt +empty +sub/new.txt"},
		"rename":             {line: "mv a.txt z.txt", want: "-a.txt +z.txt"},
		"execute bit":        {line: "chmod +x run.sh", want: "~run.sh"},
		"new program":        {line: "printf 'echo\\n' > p.sh; chmod 755 p.sh", want: "+p.sh"},
		"file to folder":     {line: "rm b.txt; mkdir b.txt; echo x > b.txt/in", want: "-b.txt +b.txt/in"},
		"folder to file":     {line: "rm -r sub; echo x > sub", want: "-sub/c.txt +sub"},
		"small binary":       {line: "printf '\\0\\1' > a.txt", want: "~a.txt"},
		"before a failure":   {line: "echo x > a.txt; false || true", want: "~a.txt"},
		"link changed":       {line: "ln -sfn b.txt link", want: "?link", stays: true},
		"new link":           {line: "ln -s /etc out", want: "?out", stays: true},
		"link in its place":  {line: "ln -sf /etc/passwd a.txt", want: "?a.txt", stays: true},
		"name with an arrow": {line: "echo x > $'a\\u202eb'", want: "?a\u202eb", stays: true},
	} {
		for _, git := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/git=%v", name, git), func(t *testing.T) {
				t.Parallel()
				root := project(t, git)
				before := tree(t, root)
				s := Take(t.Context(), root)
				shell(t, root, c.line)
				got := s.Compare(t.Context())
				if summary(got) != c.want {
					t.Fatalf("got %q, want %q", summary(got), c.want)
				}
				if c.stays {
					return
				}
				res, err := undo.Apply(root, rows(got.List), nil, func(store.FileChangeRow) error { return nil })
				if err != nil || len(res.Changed)+len(res.Skipped) > 0 {
					t.Fatalf("undo: %+v %v", res, err)
				}
				if after := tree(t, root); after != before {
					t.Errorf("after the undo:\n%s\nbefore the command:\n%s", after, before)
				}
			})
		}
	}
}

func TestLeftOut(t *testing.T) {
	root := project(t, true)
	put(t, root, "old.log", "log\n")
	put(t, root, "other/x", "x\n")
	shell(t, root, "git -C other init -q")
	for _, c := range []struct{ line, want string }{
		{"echo x > build/out.js; echo x > new.log; echo x > node_modules/x/i.js; git commit -q --allow-empty -m x; echo y > other/x", ""},
		// The old text of old.log is not known, and build/out.js is as it was.
		{"echo 'node_modules/' > .gitignore; echo more >> old.log", "~.gitignore ?old.log"},
		// Files that git ignores now are still there.
		{"echo '*.txt' >> .gitignore; echo x >> a.txt", "~.gitignore ~a.txt"},
	} {
		time.Sleep(2 * tick)
		s := Take(t.Context(), root)
		shell(t, root, c.line)
		if got := summary(s.Compare(t.Context())); got != c.want {
			t.Errorf("%s: got %q, want %q", c.line, got, c.want)
		}
	}
}

func TestLimits(t *testing.T) {
	set := func(t *testing.T, change func()) {
		a, b, c, d, e, f := maxFiles, maxBefore, maxAfter, maxTotal, maxChanges, readFor
		t.Cleanup(func() { maxFiles, maxBefore, maxAfter, maxTotal, maxChanges, readFor = a, b, c, d, e, f })
		change()
	}
	for _, c := range []struct {
		name, line, want string
		set              func()
	}{
		{"large before", "echo x >> a.txt; echo x >> b.txt", "~b.txt ?a.txt", func() { maxBefore = 4 }},
		{"large before is deleted", "rm a.txt", "?a.txt", func() { maxBefore = 4 }},
		{"large before is as it was", "cat a.txt", "", func() { maxBefore = 4 }},
		{"large after", "echo 123456 > b.txt; echo 123456 > n", "?b.txt ?n", func() { maxAfter = 4 }},
		{"no time", "echo x >> a.txt; echo x > n", "+n ?a.txt", func() { readFor = -1 }},
		{"no room", "echo x >> a.txt; echo x > n", "+n ?a.txt", func() { maxTotal = 3 }},
		{"many changes", "echo x > n; rm a.txt; echo x > b.txt", "?a.txt ?b.txt ?n", func() { maxChanges = 2 }},
		{"many files", "echo x > n", "unknown", func() { maxFiles = 3 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			set(t, c.set)
			root := project(t, true)
			s := Take(t.Context(), root)
			shell(t, root, c.line)
			if got := summary(s.Compare(t.Context())); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A link that leads out of the project shows nothing of what is there.
func TestNoLinkIsFollowed(t *testing.T) {
	root, out := project(t, true), t.TempDir()
	put(t, out, "c.txt", "secret\n")
	s := Take(t.Context(), root)
	shell(t, root, "rm -r sub && ln -s "+out+" sub")
	c := s.Compare(t.Context())
	if got := summary(c); got != "?sub ?sub/c.txt" && got != "-sub/c.txt ?sub" {
		t.Errorf("got %q", got)
	}
	for _, ch := range c.List {
		if strings.Contains(ch.Diff+string(ch.After), "secret") {
			t.Error("the diff shows a file outside the project")
		}
	}
}

func BenchmarkTakeAndCompare(b *testing.B) {
	root := b.TempDir()
	for i := range 3000 {
		put(b, root, fmt.Sprintf("d%d/e%d/f%d.txt", i%20, i%100, i), strings.Repeat("a line of text\n", 400))
	}
	shell(b, root, "git init -q && git add .")
	for b.Loop() {
		s := Take(context.Background(), root)
		if c := s.Compare(context.Background()); summary(c) != "" {
			b.Fatal(summary(c))
		}
	}
}
