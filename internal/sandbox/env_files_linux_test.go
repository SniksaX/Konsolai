package sandbox

import (
	"os"
	"strings"
	"testing"
)

// TestNoEnvFiles: with NoEnvFiles a command finds an empty file wherever the
// project has a .env, whatever it tries, and the project's files stay as they are.
func TestNoEnvFiles(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".env": "KEY=FAKE1\n", "web/.env.local": "KEY=FAKE2\n", ".env.example": "KEY=\n", ".npmrc": "registry=x\n",
			"keys/real": "KEY=FAKE3\n", "gone/.env": "KEY=FAKE4\n"})
		if err := os.Symlink("../keys/real", b.path("web/.env")); err != nil {
			t.Fatal(err)
		}
		b.run("mkdir -p node_modules/a; echo KEY=FAKE5 > node_modules/a/.env; rm -r gone")
		line := `cat .env web/.env web/.env.local keys/real node_modules/a/.env .env.example .npmrc; ls gone 2>&1; echo KEY=NEW > .env; rm -f web/.env.local; echo yes > made`
		look := func(none bool) string {
			var out strings.Builder
			lent := b.lend("node_modules/a/.env", "gone")
			_, err := b.l.Run(t.Context(), Command{Line: line, Network: true, NoEnvFiles: none, Lend: lent, Out: &out})
			if err != nil {
				t.Fatal(err)
			}
			return out.String()
		}
		got := look(true)
		if strings.Contains(got, "FAKE") || !strings.HasPrefix(got, "KEY=\nregistry=x\nls: cannot access 'gone'") {
			t.Errorf("a plain install read:\n%s", got)
		}
		// Nothing of the hiding stays: no file is deleted, changed or new.
		out, _ := b.run("cat .env web/.env web/.env.local node_modules/a/.env made")
		want(t, "afterwards", out, "KEY=FAKE1\nKEY=FAKE3\nKEY=FAKE2\nKEY=FAKE5\nyes\n")
		for rel := range b.leftovers() {
			if strings.Contains(rel, ".env") && rel != "gone/.env" && !strings.HasPrefix(rel, "node_modules") || strings.HasPrefix(rel, "keys") {
				t.Errorf("%s waits", rel)
			}
		}
		if got = look(false); strings.Count(got, "FAKE") != 5 {
			t.Errorf("any other command with network reads them:\n%s", got)
		}
	})
}

// TestPythonCaches: they are never offered and always named, in every folder of
// the project and after every kind of command. Only one in which git tracks a file
// works like any other folder.
func TestPythonCaches(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"src/a.py": "a\n", "src/__pycache__/old.pyc": "old\n", "kept/__pycache__/x.pyc": "x\n", "del/__pycache__/y.pyc": "y\n", "del/b.py": "b\n",
			"both/b.py": "b\n", "both/__pycache__/z.pyc": "z\n"})
		git(t, b.project, "init", "-q")
		git(t, b.project, "add", "kept", "del", "src/a.py", "both/b.py")
		b.run(`echo b >> src/a.py; echo n > src/__pycache__/old.pyc; echo n > src/__pycache__/new.pyc; mkdir -p .pytest_cache/v .mypy_cache/3 new/__pycache__; echo 1 > .pytest_cache/v/x
echo 1 > .mypy_cache/3/x; echo 1 > new/c.py; echo 1 > new/__pycache__/c.pyc; echo y >> kept/__pycache__/x.pyc; echo y > kept/__pycache__/n.pyc; rm -r del both`)
		b.runCmd(Command{Line: "mkdir .ruff_cache; echo 1 > .ruff_cache/x", Network: true})
		p := b.preview()
		want(t, "left out", p.Packages.LeftOut(), "Left out: 6 tool caches (.mypy_cache, .pytest_cache, .ruff_cache, both/__pycache__, new/__pycache__, src/__pycache__)")
		const all = "both/b.py del/__pycache__/y.pyc del/b.py kept/__pycache__/n.pyc kept/__pycache__/x.pyc new/c.py src/a.py"
		var offered []string
		for _, o := range p.Offers {
			offered = append(offered, o.Path)
		}
		want(t, "offered", strings.Join(offered, " "), all)
		_, left, err := b.l.Leftovers(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		want(t, "left out with a plan", left.LeftOut(), p.Packages.LeftOut())
		if n := len(b.leftovers()); n != len(offered) {
			t.Errorf("with a plan it offers %d: %v", n, b.leftovers())
		}
		if rep := b.keepAll(b.all(p)); len(rep.Refused) > 0 {
			t.Errorf("refused %s", refused(rep))
		}
		if b.read("src/__pycache__/old.pyc") != "old\n" || b.read("both/__pycache__/z.pyc") != "z\n" || exists(b.path("src/__pycache__/new.pyc")) || exists(b.path(".ruff_cache")) || exists(b.path("new/__pycache__")) {
			t.Error("a cache reached the project")
		}
		want(t, "tracked", b.read("kept/__pycache__/n.pyc")+b.read("new/c.py"), "y\n1\n")
	})
}
