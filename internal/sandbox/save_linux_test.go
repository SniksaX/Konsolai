package sandbox

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

// TestSaveAndRestore: a layer that is lost during a command leaves a copy from
// before it, with the same conflicts and the same content.
func TestSaveAndRestore(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		e.maxBytes = 64 << 20
		ctx := context.Background()
		b := newBox(t, e, map[string]string{"a": "a\n", "x.sh": "echo 1\n", "gone": "g\n", "d/one": "1\n", "d/two": "2\n", "turned": "t\n", "mine": "m\n"})
		if err := os.Chmod(b.path("x.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		b.stage("a", "b\n")
		b.run("echo 'echo 2' > x.sh; rm gone; rm -r d; rm turned; mkdir turned; echo in > turned/in; ln -s a link; mkdir -p new/deep; echo n > new/deep/n; echo theirs > mine; mkfifo pipe")
		before := b.preview()
		var last Saved
		for range 2 {
			s, err := b.l.Save(ctx, last)
			if err != nil {
				t.Fatal(err)
			}
			want(t, "left", strings.Join(s.Left(), " "), "pipe")
			last = s
		}
		_, err := b.l.Run(ctx, Command{Line: "echo broken > a; head -c 100M /dev/zero > big; sleep 5"})
		if !errors.Is(err, ErrDiskLimit) {
			t.Fatal(err)
		}
		put(t, b.path("mine"), "edited\n")
		_ = b.l.Close()
		b.reopen(Turn{})
		if err := b.l.Restore(ctx, last); err != nil {
			t.Fatal(err)
		}
		p := b.preview()
		want(t, "conflicts", strings.Join(p.Conflicts, " "), "mine")
		want(t, "offers", offers(p)+" mine", strings.Replace(offers(before), " mine", "", 1)+" mine")
		out, _ := b.run("cat a turned/in new/deep/n; ./x.sh; ls gone d 2>/dev/null; readlink link")
		want(t, "view", out, "b\nin\nn\n2\na\n")
		r := b.keepAll(b.all(b.preview()))
		if len(r.Kept) != len(p.Offers) || len(r.Refused) > 0 {
			t.Errorf("kept %d of %d: %+v", len(r.Kept), len(p.Offers), r.Refused)
		}
		want(t, "a", b.read("a"), "b\n")
		want(t, "mine", b.read("mine"), "edited\n")
		if _, err := os.Stat(b.path("d/two")); !errors.Is(err, os.ErrNotExist) {
			t.Error("d/two is still there")
		}
	})
}

// TestSaveKeepsTheModelsFilesFirst: a large build must not push them out.
func TestSaveKeepsTheModelsFilesFirst(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		ctx := context.Background()
		b := newBox(t, e, map[string]string{"a": "a\n"})
		b.run("for i in 1 2 3 4 5 6; do head -c 15M /dev/zero > big$i; done")
		b.stage("z", "mine\n")
		s, err := b.l.Save(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = b.l.Close()
		b.reopen(Turn{})
		if err := b.l.Restore(ctx, s); err != nil {
			t.Fatal(err)
		}
		if f, err := b.l.Read(ctx, "z"); err != nil || string(f.Data) != "mine\n" {
			t.Errorf("z: %+v %v", f, err)
		}
		if s.Len() != 5 || len(s.Left()) != 2 {
			t.Errorf("saved %d, left %v", s.Len(), s.Left())
		}
	})
}
