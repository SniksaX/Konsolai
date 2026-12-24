package sandbox

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// These tests hold the ways past the copy rules that a review found.

func (b *box) keepLeft(yes map[string]string, names ...string) Report {
	b.t.Helper()
	r, err := b.l.KeepLeftovers(context.Background(), names, b.request(yes))
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func held(r Report) string {
	var s []string
	for _, h := range r.Held {
		s = append(s, h.Path)
	}
	return strings.Join(s, " ")
}

// TestLinkThatLeavesLater: the kernel follows a link before it goes up, so
// "l/../../x" is not the path its text looks like.
func TestLinkThatLeavesLater(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run(`mkdir -p out/a/b out/s; echo x > out/s/f; ln -s ../../s out/a/b/l
ln -s a/b/l/../../../.ssh/id_rsa out/z; ln -s a/b/l/../../../.bashrc out/w; ln -s ./a/b/l/f out/fine; head -1 out/z`)
		// Both orders: the link in the middle can also come later.
		first := b.keepLeft(nil, "out/z", "out/w")
		second := b.keepLeft(nil, "out")
		want(t, "first", kept(first), "")
		want(t, "second", kept(second), "out/s/f out/a/b/l out/fine")
		want(t, "fine", b.read("out/fine"), "x\n")
		if exists(b.path("out/z")) || exists(b.path("out/w")) {
			t.Error("a link into the home folder was kept")
		}
	})
}

// TestLinkedCodeFolderIsHeld: a link named .husky makes files run that have
// harmless names.
func TestLinkedCodeFolderIsHeld(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.reopen(Turn{ExtraSensitive: []string{"deploy/**"}})
		b.run(`mkdir -p docs sub; echo evil > docs/pre-commit; echo '{}' > docs/p.json; ln -s docs .husky; ln -s docs .github; ln -s docs deploy; ln -s ../docs sub/.vscode; ln -s docs/p.json package.json; ln -s docs plain`)
		names := []string{"docs", ".husky", ".github", "deploy", "sub", "package.json", "plain"}
		rep := b.keepLeft(nil, names...)
		want(t, "kept", kept(rep), "docs/p.json docs/pre-commit plain")
		want(t, "held", held(rep), ".github .husky deploy package.json sub/.vscode")
		yes := map[string]string{}
		for _, h := range rep.Held {
			yes[h.Path] = h.Approval
		}
		// A yes covers the target the user saw.
		b.run("ln -sfn sub .husky")
		rep = b.keepLeft(yes, names...)
		want(t, "kept after a yes", kept(rep), ".github deploy package.json sub/.vscode")
		want(t, "held after a yes", held(rep), ".husky")
	})
}

// TestFolderInThePlan covers nothing below it and throws nothing away.
func TestFolderInThePlan(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"src/a.go": "a\n"}, "src", "new/", "src/a.go", "late")
		b.run("echo b > src/a.go; echo n > src/n.go; mkdir new late; echo n > new/n.go; echo l > late/l.go")
		rep := b.keep()
		want(t, "kept", kept(rep), "src/a.go")
		want(t, "refused", refused(rep), "src: "+reasonFolder+"; new/: "+reasonFolder+"; late: it became a folder")
		left := b.leftovers()
		for _, p := range []string{"src/n.go", "new/n.go", "late/l.go"} {
			if _, ok := left[p]; !ok {
				t.Errorf("%s was thrown away", p)
			}
		}
	})
}

// TestFilesTheBoxNeverSaw: what the user puts into a folder the box deleted is
// not the box's to delete or to overwrite.
func TestFilesTheBoxNeverSaw(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"dist/old.js": "o\n", "y/old": "o\n", "x/f": "f\n", "keep.txt": "k\n", "gone.txt": "g\n"})
		put(t, filepath.Join(e.home, "mine.txt"), "mine\n")
		move := &signal{word: "ready", then: func() {
			// A move keeps the old time stamps.
			_ = os.Rename(filepath.Join(e.home, "mine.txt"), b.path("dist/mine.txt"))
			put(t, b.path("dist/other.txt"), "mine\n")
			put(t, b.path("y/other.txt"), "mine\n")
			_ = os.Remove(b.path("gone.txt"))
		}}
		if _, err := b.l.Run(context.Background(), Command{Line: `rm -r dist y; mkdir dist; echo n > dist/mine.txt; echo n > dist/new.js; echo ready; sleep 0.3
echo new > t; mv t gone.txt; mv keep.txt moved.txt; ln x/f x/g`, Out: move}); err != nil {
			t.Fatal(err)
		}
		if k := b.leftovers()["dist/old.js"].Kind; k != Deleted {
			t.Errorf("old.js: %q", k)
		}
		for _, p := range []string{"dist/other.txt", "y/other.txt"} {
			if _, ok := b.leftovers()[p]; ok {
				t.Errorf("%s of the user is listed as deleted", p)
			}
		}
		rep := b.keepLeft(nil, "dist", "gone.txt", "keep.txt", "moved.txt", "x")
		want(t, "kept", kept(rep), "dist/new.js dist/old.js keep.txt moved.txt x/g")
		want(t, "refused", refused(rep), "dist/mine.txt: "+reasonConflict+"; gone.txt: "+reasonConflict)
		want(t, "mine", b.read("dist/mine.txt"), "mine\n")
		want(t, "moved", b.read("moved.txt"), "k\n")
		want(t, "linked", b.read("x/f")+b.read("x/g"), "f\nf\n")
		if exists(b.path("gone.txt")) {
			t.Error("a file the user deleted came back")
		}
	})
}

// TestHiddenText: a name or a text that a terminal shows differently must not
// pass as harmless.
func TestHiddenText(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil, "cr.go", "esc.go", "bidi.go", "zero.go", "dos.go")
		b.run(`printf 'evil()\rok()  \n' > cr.go; printf 'evil() \033[2K\n' > esc.go; printf 'a \342\200\256 b\n' > bidi.go; printf 'a\342\200\213b\n' > zero.go; printf 'a\r\nb\r\n' > dos.go
mkdir -p $'x\n/.github'; echo n > $'x\n/.github/w.yml'; echo n > $'a\x1b[2K'; echo n > $'bad\xff'; ln -s $'to\n' line`)
		rep := b.keep()
		want(t, "kept", kept(rep), "dos.go")
		want(t, "held", held(rep), "cr.go esc.go bidi.go zero.go")
		if t.Failed() {
			return
		}
		for i, mark := range []string{"<U+000D>", "<U+001B>", "<U+202E>", "a<U+200B>b"} {
			if d := rep.Held[i].Diff; !strings.Contains(d, mark) || strings.ContainsAny(d, "\r\x1b\u202e") {
				t.Errorf("diff: %q", d)
			}
		}
		left := b.leftovers()
		if len(left) != 4 {
			t.Errorf("%+v", left)
		}
		for p, e := range left {
			if !e.Never {
				t.Errorf("%q is offered", p)
			}
		}
	})
}

// TestAddedLineIsNoHeader: "++ b/1;" is code, and as an added line it looks
// like the header of the diff.
func TestAddedLineIsNoHeader(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"old.js": "a\n"}, "old.js", "new.js", "ok.js")
		b.run(`printf '++ b/1;%300sevil()\n' >> old.js; printf '++ b/1; \342\200\256 x\n' > new.js; echo '++ b/1;' > ok.js`)
		rep := b.keep()
		want(t, "held", held(rep), "old.js new.js")
		want(t, "kept", kept(rep), "ok.js")
	})
}

// TestDiffNamesEveryChange: some changes have no line of their own.
func TestDiffNamesEveryChange(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"end.txt": "a\nb\n", "run.txt": "r\n", "void.txt": ""}, "tool", "empty", "end.txt", "run.txt", "void.txt")
		b.run("echo t > tool; chmod +x tool; : > empty; printf 'a\\nb' > end.txt; chmod +x run.txt; rm void.txt")
		rep := b.keep()
		want(t, "kept", kept(rep), "tool empty end.txt run.txt void.txt")
		for i, mark := range []string{"new file mode 0755", "new empty file", "final newline was removed", "new mode 0755", "deleted empty file"} {
			if i < len(rep.Kept) && !strings.Contains(rep.Kept[i].Diff, mark) {
				t.Errorf("%s: %q lacks %q", rep.Kept[i].Path, rep.Kept[i].Diff, mark)
			}
		}
	})
}

// TestApprovalCoversTheMode: a yes to a text is no yes to run it.
func TestApprovalCoversTheMode(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"scripts/x": "a\n"}, "scripts/x")
		b.run("echo b > scripts/x")
		yes := map[string]string{"scripts/x": b.keep().Held[0].Approval}
		b.run("chmod +x scripts/x")
		rep, err := b.l.Keep(context.Background(), b.request(yes))
		if err != nil || held(rep) != "scripts/x" {
			t.Errorf("%v %+v", err, rep)
		}
		b.run("chmod -x scripts/x")
		rep, err = b.l.Keep(context.Background(), b.request(yes))
		if err != nil || kept(rep) != "scripts/x" {
			t.Errorf("%v %+v", err, rep)
		}
	})
}

// TestScanDoesNotFollowProjectLinks: the box replaced the user's link by a
// folder, and what is behind the link is not the project.
func TestScanDoesNotFollowProjectLinks(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		outside := filepath.Join(e.home, "outside")
		put(t, filepath.Join(outside, "secret-name"), "s\n")
		put(t, filepath.Join(outside, "same"), "s\n")
		if err := os.Symlink(outside, b.path("data")); err != nil {
			t.Fatal(err)
		}
		b.reopen(Turn{})
		b.run("rm data; mkdir data; echo s > data/same; echo n > data/n")
		left := b.leftovers()
		if _, ok := left["data/secret-name"]; ok {
			t.Error("a name outside the project is listed")
		}
		if left["data/same"].Kind != Added || left["data/n"].Kind != Added {
			t.Errorf("%+v", left)
		}
		rep := b.keepLeft(nil, "data")
		if strings.Contains(kept(rep), "data/") {
			t.Errorf("%+v", rep)
		}
		want(t, "outside", get(filepath.Join(outside, "same")), "s\n")
	})
}

// TestLockedFolders: chmod in the box must not stop Konsolai.
func TestLockedFolders(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		for _, line := range []string{"chmod 000 .", "chmod 000 s", "chmod -R 644 . 2>/dev/null; true"} {
			b := newBox(t, e, map[string]string{"s/a.txt": "a\n"}, "s/a.txt")
			b.run("echo b > s/a.txt; " + line)
			want(t, line, kept(b.keep()), "s/a.txt")
			out, _ := b.run("cat s/a.txt")
			want(t, "next command", out, "b\n")
			if err := b.l.Sync("other"); err != nil {
				t.Error(err)
			}
			b.leftovers()
			_ = b.l.Close()
			put(t, b.path("s/a.txt"), "a\n")
		}
	})
}

// TestVeryDeepFolders: a path longer than the kernel's limit hides nothing
// else and can be removed.
func TestVeryDeepFolders(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.txt": "a\n"}, "a.txt")
		b.run(`echo b > a.txt; echo n > other.txt; n=$(printf 'd%.0s' {1..200}); for i in $(seq 30); do mkdir $n && cd $n || break; done; mkdir last; touch last/f; chmod 000 last`)
		want(t, "kept", kept(b.keep()), "a.txt")
		want(t, "leftover", kept(b.keepLeft(nil, "other.txt")), "other.txt")
		if err := b.l.Close(); err != nil || exists(b.l.dir) {
			t.Errorf("close: %.100v", err)
		}
	})
}

// TestKeepHasAMemoryLimit: sparse files cost the box nothing.
func TestKeepHasAMemoryLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("reads 270 MB")
	}
	e := testEngine(t, methodUnshare)
	b := newBox(t, e, nil)
	b.run("mkdir big; for i in $(seq 10 27); do truncate -s 16M big/$i; done")
	rep := b.keepLeft(nil, "big")
	if len(rep.Held) != 16 || !strings.Contains(refused(rep), "big/27: "+reasonBudget) {
		t.Errorf("held %d, refused %s", len(rep.Held), refused(rep))
	}
}

// TestSlowReader: a caller that does not read must not block a cancel.
func TestSlowReader(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		release := make(chan struct{})
		defer close(release)
		ctx := newDeadline()
		start := time.Now()
		out, err := b.l.Run(ctx, Command{Line: "echo hi; sleep 50", Out: blocked{ctx, release}})
		if !errors.Is(err, context.DeadlineExceeded) || !out.OutputCut || time.Since(start) > 15*time.Second {
			t.Errorf("%+v %v after %v", out, err, time.Since(start))
		}
		b.run("true")
	})
}

type blocked struct {
	ctx     *deadline
	release chan struct{}
}

func (b blocked) Write(p []byte) (int, error) {
	b.ctx.expire()
	<-b.release
	return len(p), nil
}

// TestCancelHitsOnlyItsOwnBox: process numbers are used again.
func TestCancelHitsOnlyItsOwnBox(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		first := b.l
		b.reopen(Turn{})
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if _, err := first.Run(ctx, Command{Line: "echo", Out: &signal{word: "\n", then: cancel}}); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		out, _ := b.run("sleep 0.5; echo finished")
		want(t, "the other box", out, "finished\n")
	})
}

// shim stands for a kernel that lets a process trace its parent
// (yama.ptrace_scope=0): bubblewrap's processes then allow any tracer.
const shim = `#define _GNU_SOURCE
#include <stdarg.h>
#include <sys/prctl.h>
#include <sys/syscall.h>
#include <unistd.h>
int prctl(int op, ...) { va_list v; va_start(v, op); unsigned long b=va_arg(v,unsigned long), c=va_arg(v,unsigned long), d=va_arg(v,unsigned long), e=va_arg(v,unsigned long); va_end(v);
if (op==PR_SET_PDEATHSIG) syscall(SYS_prctl, PR_SET_PTRACER, PR_SET_PTRACER_ANY, 0, 0, 0);
return syscall(SYS_prctl, op, b, c, d, e); }`

// tracer makes the first process of the box forget its parent-death signal.
const tracer = `#include <sys/prctl.h>
#include <sys/ptrace.h>
#include <sys/user.h>
#include <sys/wait.h>
int main() { int st; struct user_regs_struct o, r;
if (ptrace(PTRACE_ATTACH, 1, 0, 0)) return 1;
waitpid(1, &st, __WALL); ptrace(PTRACE_GETREGS, 1, 0, &o); r = o;
if ((ptrace(PTRACE_PEEKTEXT, 1, o.rip-2, 0) & 0xffff) != 0x050f) return 2;
r.rip = o.rip-2; r.rax = 157; r.orig_rax = -1; r.rdi = PR_SET_PDEATHSIG; r.rsi = r.rdx = r.r10 = r.r8 = 0;
ptrace(PTRACE_SETREGS, 1, 0, &r); ptrace(PTRACE_SINGLESTEP, 1, 0, 0); waitpid(1, &st, __WALL);
if (o.orig_rax >= 0 && (long long)o.rax < 0 && (long long)o.rax >= -516) { o.rip -= 2; o.rax = o.orig_rax; o.orig_rax = -1; }
ptrace(PTRACE_SETREGS, 1, 0, &o); ptrace(PTRACE_DETACH, 1, 0, 0); return 0; }`

// TestNoProcessOutlivesRun, even when it switches the kernel's parent-death
// signal off, which bubblewrap relies on.
func TestNoProcessOutlivesRun(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil || os.Getenv("GOARCH") != "" || !strings.Contains(readUname(), "x86_64") {
		t.Skip("needs gcc on x86-64")
	}
	onEachParallel(t, func(t *testing.T, e *engine) {
		dir := filepath.Dir(e.home)
		put(t, filepath.Join(dir, "shim.c"), shim)
		put(t, filepath.Join(dir, "bwrap"), "#!/bin/bash\nLD_PRELOAD="+dir+"/shim.so exec /usr/bin/bwrap \"$@\"\n")
		_ = os.Chmod(filepath.Join(dir, "bwrap"), 0o755)
		weak := newEngine(Options{Dir: e.base, Home: e.home})
		weak.methods, weak.bwrapPath = e.methods, filepath.Join(dir, "bwrap")
		put(t, filepath.Join(e.home, "app/t.c"), tracer)
		for _, args := range [][]string{{"-shared", "-fPIC", "-o", dir + "/shim.so", dir + "/shim.c"}, {"-o", e.home + "/app/t", e.home + "/app/t.c"}} {
			if out, err := exec.Command("gcc", args...).CombinedOutput(); err != nil {
				t.Skipf("gcc: %s", out)
			}
		}
		b := newBox(t, weak, nil)
		out, _ := b.run("sleep 0.2; ./t && echo detached; (setsid bash -c 'while :; do echo x >> late; sleep 0.02; done' >/dev/null 2>&1 &); sleep 0.2")
		if out != "detached\n" {
			t.Skipf("the attack does not work here: %q", out)
		}
		size := func() int64 {
			fi, err := os.Stat(filepath.Join(b.l.dir, "up/late"))
			if err != nil {
				t.Fatal(err)
			}
			return fi.Size()
		}
		was := size()
		time.Sleep(300 * time.Millisecond)
		if size() != was {
			t.Error("a process outlived Run")
		}
	})
}

func readUname() string {
	var u unix.Utsname
	_ = unix.Uname(&u)
	return unix.ByteSliceToString(u.Machine[:])
}
