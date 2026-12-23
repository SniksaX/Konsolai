package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestIgnoredFolderIsOneRecord: node_modules is kept as a whole, and nothing
// in it leads out.
func TestIgnoredFolderIsOneRecord(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		put(t, b.path(".gitignore"), "node_modules/\n.venv\n.husky\nold/\n")
		put(t, b.path("old/a"), "a\n")
		b.hostGit("add", ".gitignore")
		b.reopen(Turn{})
		b.run(`mkdir -p node_modules/.bin node_modules/pkg/.git node_modules/deep/er web/node_modules/x .venv/bin .husky old/new
for i in $(seq 600); do echo $i > node_modules/pkg/$i.js; done; echo '{"scripts":{}}' > node_modules/pkg/package.json; chmod +x node_modules/pkg/1.js; chmod 000 node_modules/pkg/2.js
ln -s ../pkg/1.js node_modules/.bin/one; ln -s er/../../../../.. node_modules/deep/out; ln -s ../../a.go node_modules/pkg/up; ln -s /etc/passwd node_modules/pkg/abs; ln -s .. node_modules/deep/fine
echo x > node_modules/pkg/.git/config; mkfifo node_modules/pkg/pipe; echo x > $'node_modules/pkg/a\nb'
ln -s /usr/bin/python3 .venv/bin/python; echo v > .venv/pyvenv.cfg; echo w > web/node_modules/x/i.js; echo r > web/r.js; echo evil > .husky/pre-commit; echo o > old/new/o`)
		left := b.leftovers()
		if g := left["node_modules"]; g.Kind != Folder || g.Files < 600 || g.Never {
			t.Errorf("%+v", g)
		}
		for _, p := range []string{".venv", "web/node_modules"} {
			if left[p].Kind != Folder {
				t.Errorf("%s: %+v", p, left[p])
			}
		}
		if !left[".husky/pre-commit"].RunsCode || left["old/new"].Kind != Folder || left["web/r.js"].Kind != Added {
			t.Errorf("%+v", left)
		}
		rep := b.keepLeft(nil, "node_modules", ".venv", "web", ".husky")
		want(t, "kept", kept(rep), "web/r.js .venv node_modules web/node_modules")
		want(t, "held", held(rep), ".husky/pre-commit")
		if len(b.records) != 4 {
			t.Errorf("%d records", len(b.records))
		}
		for _, p := range []string{"node_modules/deep/out", "node_modules/pkg/up", "node_modules/pkg/abs", "node_modules/pkg/.git", "node_modules/pkg/pipe", "node_modules/pkg/a\nb", ".venv/bin/python"} {
			if exists(b.path(p)) || !strings.Contains(refused(rep), p+": ") {
				t.Errorf("%q was kept, or not reported", p)
			}
		}
		want(t, "through a link", b.read("node_modules/.bin/one")+b.read("node_modules/pkg/2.js"), "1\n2\n")
		for _, c := range b.records {
			if c.Files == 0 {
				continue
			}
			mark, err := MarkFolder(b.path(c.Path))
			if err != nil || mark != c.AfterHash {
				t.Errorf("%s: mark %q, %v, want %q", c.Path, mark, err, c.AfterHash)
			}
			if n, ok := FolderFiles(c.AfterHash); !ok || n != c.Files || !strings.Contains(c.Diff, fmt.Sprint(n)) {
				t.Errorf("%+v", c)
			}
		}
		// No link of the kept folders leads out of them.
		for _, dir := range []string{"node_modules", ".venv", "web/node_modules"} {
			_ = filepath.WalkDir(b.path(dir), func(p string, d os.DirEntry, err error) error {
				if real, evalErr := filepath.EvalSymlinks(p); evalErr == nil && !contains(b.path(dir), real) {
					t.Errorf("%s leads to %s", p, real)
				}
				return err
			})
		}
		if list, _ := filepath.Glob(b.path(".konsolai-keep-*")); len(list) != 0 {
			t.Errorf("rest: %v", list)
		}
	})
}

// TestIgnoreRulesOfTheProject: a command must not declare its own files
// ignored.
func TestIgnoreRulesOfTheProject(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.run("echo 'src/' > .gitignore; echo '/src' > .git/info/exclude; mkdir src; echo x > src/x")
		if k := b.leftovers()["src/x"].Kind; k != Added {
			t.Errorf("%q", k)
		}
		// Without a repository nothing is ignored.
		p := newBox(t, testEngine(t, e.methods[0]), map[string]string{".gitignore": "out/\n"})
		p.run("mkdir out; echo x > out/x")
		if k := p.leftovers()["out/x"].Kind; k != Added {
			t.Errorf("%q", k)
		}
	})
}

// TestLargeFolderIsRefused when git does not ignore it.
func TestLargeFolderIsRefused(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.run("mkdir many few; for i in $(seq 501); do echo $i > many/$i; done; for i in $(seq 500); do echo $i > few/$i; done; echo r > root.txt")
		groups, never := Groups(values(b.leftovers()))
		byName := map[string]Group{}
		for _, g := range groups {
			byName[g.Name] = g
		}
		if len(never) != 0 || !byName["many"].TooMany || byName["few"].TooMany || byName["few"].Files != 500 || byName["."].Files != 1 {
			t.Errorf("%d groups", len(groups))
		}
		rep := b.keepLeft(nil, "many", "few", ".")
		if len(rep.Kept) != 501 || exists(b.path("many")) || !strings.HasPrefix(refused(rep), "many: it has 501 changed files") {
			t.Errorf("%d kept, %s", len(rep.Kept), refused(rep))
		}
	})
}

func values(m map[string]Entry) (list []Entry) {
	for _, e := range m {
		list = append(list, e)
	}
	return list
}

// TestFolderNeedsARecord, and gives way to one the user made meanwhile.
func TestFolderNeedsARecord(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		put(t, b.path(".gitignore"), "dep/\n")
		b.run("mkdir -p dep/a; echo x > dep/a/x")
		rep, err := b.l.KeepLeftovers(context.Background(), []string{"dep"}, KeepRequest{Record: func(Change) error { return errors.New("no storage") }})
		if err != nil || len(rep.Kept) != 0 || !strings.Contains(refused(rep), "no storage") || exists(b.path("dep")) {
			t.Errorf("%v %+v", err, rep)
		}
		b.leftovers()
		put(t, b.path("dep/mine"), "mine\n")
		rep = b.keepLeft(nil, "dep")
		if b.read("dep/mine") != "mine\n" || exists(b.path("dep/a/x")) && len(rep.Kept) == 0 {
			t.Errorf("%+v", rep)
		}
		if list, _ := filepath.Glob(b.path(".konsolai-keep-*")); len(list) != 0 {
			t.Errorf("rest: %v", list)
		}
	})
}
