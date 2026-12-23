package sandbox

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
