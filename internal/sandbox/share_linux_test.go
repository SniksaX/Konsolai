package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// second opens another layer of the same project.
func (b *box) second(turn Turn) *box {
	b.t.Helper()
	o := &box{t: b.t, e: b.e, project: b.project}
	o.reopen(turn)
	return o
}

// TestSharedPackages: another layer sees what the first one installed, deleted and
// replaced, reads it with the file tools too, and cannot change it for others.
func TestSharedPackages(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		ctx := context.Background()
		b := newBox(t, e, map[string]string{
			"package.json": "{}\n", "node_modules/old/index.js": "old\n", "node_modules/both/a.js": "a\n", "web/app.js": "app\n", "web/node_modules/x/index.js": "x\n",
		})
		if err := os.Chmod(b.path("web"), 0o750); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(tempDir(t), "packages")
		if mark, err := b.l.SharePackages(ctx, dir, ""); err != nil || mark != "" || exists(dir) {
			t.Fatalf("nothing is installed: %q %v", mark, err)
		}
		b.run("echo draft > package.json; mkdir -p node_modules/new/bin node_modules/.cache node_modules/.bin; echo new > node_modules/new/index.js; ln node_modules/new/index.js node_modules/new/same.js; " +
			"echo 'echo tool' > node_modules/new/bin/tool; chmod 755 node_modules/new/bin/tool; ln -s ../new/bin/tool node_modules/.bin/tool; echo c > node_modules/.cache/c; echo b > node_modules/both/b.js; " +
			"rm -r node_modules/old web/node_modules; mkdir -p web/node_modules/y; echo y > web/node_modules/y/index.js; touch -d 2020-01-02 node_modules/new/index.js")
		mark, err := b.l.SharePackages(ctx, dir, "")
		if err != nil || mark == "" {
			t.Fatalf("mark %q: %v", mark, err)
		}
		if again, err := b.l.SharePackages(ctx, filepath.Join(dir, "no"), mark); err != nil || again != mark || exists(filepath.Join(dir, "no")) {
			t.Errorf("nothing changed, and it was copied again: %q %v", again, err)
		}

		o := b.second(Turn{Throwaway: true, Packages: dir})
		out, _ := o.run("cat package.json; node_modules/.bin/tool || sh node_modules/.bin/tool; cat node_modules/new/same.js; ls node_modules node_modules/both web/node_modules web; stat -c %a web; stat -c %y node_modules/new/index.js | cut -c1-10")
		want(t, "view", out, "{}\ntool\nnew\nnode_modules:\nboth\nnew\n\nnode_modules/both:\na.js\nb.js\n\nweb:\napp.js\nnode_modules\n\nweb/node_modules:\ny\n750\n2020-01-02\n")
		read := func(rel string) File {
			f, err := o.l.Read(ctx, rel)
			if err != nil {
				t.Errorf("%s: %v", rel, err)
			}
			return f
		}
		want(t, "a new file", string(read("node_modules/new/index.js").Data), "new\n")
		if f := read("node_modules/old/index.js"); !f.Staged || f.Exists {
			t.Errorf("a deleted package: %+v", f)
		}
		if f := read("web/node_modules/x/index.js"); !f.Staged || f.Exists {
			t.Errorf("a file of a replaced folder: %+v", f)
		}
		if f := read("node_modules/both/a.js"); f.Staged {
			t.Errorf("a file of the project: %+v", f)
		}
		if f := read("web/node_modules"); !f.Dir || !f.Alone || f.Path == "" {
			t.Errorf("a replaced folder: %+v", f)
		}
		if c, err := o.l.Changed(ctx); err != nil || len(c.List) != 0 {
			t.Errorf("lent packages count as changes: %+v %v", c.List, err)
		}

		// What one layer writes, the others do not see.
		o.run("echo bad > node_modules/new/index.js; rm -r node_modules/both; echo more > node_modules/new/more.js")
		b.run("echo later > node_modules/new/index.js")
		out, _ = b.second(Turn{Throwaway: true, Packages: dir}).run("cat node_modules/new/index.js; ls node_modules/new node_modules/both")
		want(t, "a third layer", out, "new\nnode_modules/both:\na.js\nb.js\n\nnode_modules/new:\nbin\nindex.js\nsame.js\n")
		if next, err := b.l.SharePackages(ctx, filepath.Join(tempDir(t), "p"), mark); err != nil || next == mark {
			t.Errorf("a change in place was not seen: %q %v", next, err)
		}
	})
}

// TestSharedDownloads: modules that a command with network got, in this turn or an
// earlier one, are there without network.
func TestSharedDownloads(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		ctx := context.Background()
		b := newBox(t, e, map[string]string{"go.mod": "module x\n"})
		const show = `cat "$GOMODCACHE"/*/x "$CARGO_HOME"/registry/cache/x 2>/dev/null; true`
		get := func(name string) string {
			return `mkdir -p "$GOMODCACHE/` + name + `" "$CARGO_HOME/registry/cache"; echo ` + name + ` > "$GOMODCACHE/` + name + `/x"; echo cargo-` + name + ` > "$CARGO_HOME/registry/cache/x"`
		}
		net := func(line string) {
			if _, err := b.l.Run(ctx, Command{Line: line, Network: true}); err != nil {
				t.Fatal(err)
			}
		}
		net(get("one"))
		_ = b.l.Close()
		b.reopen(Turn{})
		net(get("two"))
		b.run(`mkdir -p "$GOMODCACHE/offline"; echo offline > "$GOMODCACHE/offline/x"`)
		dir := filepath.Join(tempDir(t), "packages")
		if mark, err := b.l.SharePackages(ctx, dir, ""); err != nil || mark == "" {
			t.Fatalf("mark %q: %v", mark, err)
		}
		out, _ := b.second(Turn{Throwaway: true, Packages: dir, Downloads: true}).run(show)
		want(t, "a worker", out, "one\ntwo\ncargo-two\n")
		out, _ = b.second(Turn{Throwaway: true}).run(show)
		want(t, "a layer without them", strings.TrimSpace(out), "")
	})
}
