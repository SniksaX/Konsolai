package sandbox

import (
	"context"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"
)

func (b *box) changed() (list, mark string) {
	b.t.Helper()
	c, err := b.l.Changed(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	var s []string
	for _, w := range c.List {
		s = append(s, string(w.Kind)+" "+w.Path)
	}
	sort.Strings(s)
	return strings.Join(s, ", "), c.Mark
}

func TestChanged(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "a\n", "same": "s\n", "d/x": "x\n", "d/y": "y\n", "swap/x": "x\n", "swap/y": "y\n", "f2d": "f\n", "gone": "g\n", "run": "r\n"})
		if list, _ := b.changed(); list != "" {
			t.Fatalf("an empty layer has %q", list)
		}
		b.run("git init -q; echo b >> a; echo s > same; rm -r d; rm -r swap; mkdir swap; echo z > swap/x; rm f2d; mkdir f2d; echo n > f2d/n; rm gone; chmod +x run; ln -s a l; mkfifo p; mkdir -p new/deep; echo n > new/deep/n; chmod 000 new")
		list, mark := b.changed()
		want(t, "list", list, "changed a, changed run, changed swap/x, deleted d, deleted f2d, deleted gone, deleted swap/y, link l, new f2d/n, new new/deep/n, special p")
		// Reading changes nothing, any write does, also one that leaves the text.
		b.run("cat a > /dev/null; ls -R . > /dev/null 2>&1; echo x > /tmp/x; git status > /dev/null")
		if _, again := b.changed(); again != mark {
			t.Error("the mark changed although no file did")
		}
		for _, line := range []string{"touch a", "sed -i s/n/n/ new/deep/n", "chmod -x run", "rm swap/x", "rm p", "echo n > new2"} {
			b.run(line)
			_, next := b.changed()
			if next == mark {
				t.Errorf("%q did not change the mark", line)
			}
			mark = next
		}
		// The user's own edit is no change of the layer.
		put(t, b.path("other"), "o\n")
		if _, again := b.changed(); again != mark {
			t.Error("a new file in the project changed the mark")
		}
		b.runCmd(Command{Line: "echo n > net; echo n > a2", Network: true})
		b.run("echo m >> a2")
		c, err := b.l.Changed(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range c.List {
			if w.Fetched != (w.Path == "net") {
				t.Errorf("fetched: %+v", w)
			}
		}
		_ = b.l.Close()
		if _, err := b.l.Changed(context.Background()); !errors.Is(err, ErrLayerGone) {
			t.Errorf("after Close: %v", err)
		}
		if _, err := os.Stat(b.path("a")); err != nil {
			t.Error(err)
		}
	})
}
