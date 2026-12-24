package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDiskLimit: a command must not fill the user's disk, wherever it writes.
func TestDiskLimit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		e.maxBytes = 64 << 20
		for _, where := range []string{"big", "/tmp/big", "$HOME/big", "$GOCACHE/big", "$GOMODCACHE/big"} {
			b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
			start := time.Now()
			// Many files and a slow end: a limit for one file is not enough.
			_, err := b.l.Run(context.Background(), Command{Line: "echo b > a.go; mkdir -p $GOCACHE; for i in $(seq 30); do head -c 10M /dev/zero > " + where + "$i; done; sleep 20"})
			if !errors.Is(err, ErrDiskLimit) || time.Since(start) > 10*time.Second {
				t.Errorf("%s: %v after %v", where, err, time.Since(start))
			}
			// The layer is dropped, and nothing of it reaches the project or
			// stays on the disk.
			if _, err := b.l.Keep(context.Background(), b.request(nil)); !errors.Is(err, ErrLayerGone) {
				t.Errorf("Keep: %v", err)
			}
			want(t, "a.go", b.read("a.go"), "a\n")
			if err := b.l.Close(); err != nil {
				t.Error(err)
			}
			if n := diskUse(e.base); n > 32<<20 {
				t.Errorf("%s: %d MB stay on the disk", where, n>>20)
			}
		}
		b := newBox(t, e, nil)
		if out, _ := b.run("head -c 20M /dev/zero > ok; echo done"); out != "done\n" {
			t.Errorf("a normal command: %q", out)
		}
	})
}

// TestDiskLimitOfAFastCommand: a command can write gigabytes and end before the
// first look at the disk.
func TestDiskLimitOfAFastCommand(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		e.maxBytes, e.watchEvery = 64<<20, time.Hour
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		over := func(what string, err error) {
			t.Helper()
			if !errors.Is(err, ErrDiskLimit) {
				t.Errorf("%s: %v", what, err)
			}
			if _, err := b.l.Keep(context.Background(), b.request(nil)); !errors.Is(err, ErrLayerGone) {
				t.Errorf("%s: Keep: %v", what, err)
			}
			if got := b.read("a.go"); strings.Contains(got, "b") {
				t.Errorf("%s: a.go is %q", what, got)
			}
			if err := b.l.Close(); err != nil {
				t.Error(err)
			}
			if n := diskUse(e.base); n > 32<<20 {
				t.Errorf("%s: %d MB stay on the disk", what, n>>20)
			}
		}
		// fallocate takes the space at once.
		_, err := b.l.Run(context.Background(), Command{Line: "echo b > a.go; fallocate -l 100M big"})
		over("at the end", err)

		// Several small commands count together.
		b = newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		for i := range 3 {
			if _, err = b.l.Run(context.Background(), Command{Line: fmt.Sprintf("fallocate -l 30M big%d", i)}); err != nil {
				break
			}
		}
		over("together", err)

		// Data can reach the disk after the command that wrote it.
		b = newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		b.run("echo b > a.go")
		if err := os.WriteFile(filepath.Join(b.l.dir, "up/late"), make([]byte, 100<<20), 0o600); err != nil {
			t.Fatal(err)
		}
		out := &signal{word: "ran", then: func() { t.Error("the next command ran") }}
		_, err = b.l.Run(context.Background(), Command{Line: "echo ran", Out: out})
		over("before the next command", err)

		// A folder that cannot be listed does not hide what is in it.
		b = newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		b.run("mkdir d; fallocate -l 30M d/big; chmod 000 d")
		e.maxBytes = 16 << 20
		_, err = b.l.Run(context.Background(), Command{Line: "true"})
		over("in a closed folder", err)
		e.maxBytes = 64 << 20
		// Data behind very deep folders is not measured, so it is refused.
		b = newBox(t, e, nil)
		_, err = b.l.Run(context.Background(), Command{Line: "for i in $(seq 310); do mkdir d && cd d; done; fallocate -l 100M big"})
		over("in very deep folders", err)
		// A file with several names is one file.
		b = newBox(t, e, nil)
		b.run("fallocate -l 30M a; for i in 1 2 3 4; do ln a l$i; done")
		b.run("true")
		if err := b.l.Close(); err != nil {
			t.Error(err)
		}
		// The caches have a limit of their own.
		b = newBox(t, e, nil)
		_, err = b.l.Run(context.Background(), Command{Line: "mkdir -p $GOCACHE; fallocate -l 150M $GOCACHE/big"})
		over("in the caches", err)
		// Looking inside must not leave a trace.
		b = newBox(t, e, nil)
		b.run("mkdir -p d/e; echo x > d/e/f; chmod 000 d/e; chmod 100 d")
		if out, _ := b.run("stat -c %a d d/e"); out != "100\n0\n" {
			t.Errorf("modes %q", out)
		}
	})
}

// TestLowDisk: the limit is also what the disk has left.
func TestLowDisk(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		e.minFree = 1 << 60
		b := newBox(t, e, nil)
		b.run("echo small > x; sleep 0.5") // a full disk does not stop everything
		_, err := b.l.Run(context.Background(), Command{Line: "head -c 100M /dev/zero > big; sleep 20"})
		if !errors.Is(err, ErrDiskLimit) {
			t.Errorf("%v", err)
		}
		if err := b.l.Close(); err != nil {
			t.Error(err)
		}
		b, e.watchEvery = newBox(t, e, nil), time.Hour
		if _, err := b.l.Run(context.Background(), Command{Line: "fallocate -l 100M big"}); !errors.Is(err, ErrDiskLimit) {
			t.Errorf("a fast command: %v", err)
		}
		e.watchEvery = defaultWatchEvery
		if err := b.l.Close(); err != nil {
			t.Error(err)
		}
		// Caches outlive the turn, so they must not keep the disk full.
		b = newBox(t, e, nil)
		_, err = b.l.Run(context.Background(), Command{Line: "mkdir -p $GOCACHE; head -c 100M /dev/zero > $GOCACHE/big; sleep 20"})
		if !errors.Is(err, ErrDiskLimit) {
			t.Errorf("%v", err)
		}
		if err := b.l.Close(); err != nil {
			t.Error(err)
		}
		if n := diskUse(e.base); n > 32<<20 {
			t.Errorf("%d MB stay in the caches", n>>20)
		}
	})
}

// TestNewFilesObeyTheUmask, as files the user's own shell makes do.
func TestNewFilesObeyTheUmask(t *testing.T) {
	if os.Getenv("SANDBOX_UMASK") == "" {
		// The umask belongs to the whole process, so each value gets its own.
		for _, mask := range []string{"002", "022", "077"} {
			cmd := exec.Command("bash", "-c", "umask "+mask+`; exec "$0" -test.run='^TestNewFilesObeyTheUmask$' -test.v`, os.Args[0])
			cmd.Env = append(os.Environ(), "SANDBOX_UMASK="+mask)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("umask %s: %v\n%s", mask, err, out)
			}
		}
		return
	}
	onEachMethod(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"old": "o\n"}, "n/f", "n/x", "old")
		if err := os.Chmod(b.path("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		b.run("mkdir n; echo f > n/f; echo x > n/x; chmod +x n/x; echo x > old; echo l > l")
		b.keep()
		b.keepLeft(nil, "l")
		out, err := exec.Command("bash", "-c", `cd "$0" && mkdir r && echo > r/f && echo > r/x && chmod +x r/x && stat -c '%a' r r/f r/x r/f && echo 600`, filepath.Dir(b.project)).Output()
		if err != nil {
			t.Fatal(err)
		}
		got, err := exec.Command("stat", "-c", "%a", b.path("n"), b.path("n/f"), b.path("n/x"), b.path("l"), b.path("old")).Output()
		if err != nil {
			t.Fatal(err)
		}
		want(t, "modes", string(got), string(out))
	})
}

func diskUse(d string) (n int64) {
	_ = filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if err == nil {
			if i, err := e.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return
}
