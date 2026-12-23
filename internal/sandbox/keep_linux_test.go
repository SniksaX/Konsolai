package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestTwoDependentCommands: the second command sees what the first built, and
// a planned file is copied after each one.
func TestTwoDependentCommands(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "one\n"}, "a.go")
		b.run("mkdir -p out && echo built > out/bin; echo tmp > /tmp/x; echo two > a.go")
		want(t, "kept", kept(b.keep()), "a.go")
		want(t, "a.go", b.read("a.go"), "two\n")
		out, code := b.run("cat out/bin /tmp/x a.go && echo three >> a.go")
		if code != 0 || out != "built\ntmp\ntwo\n" {
			t.Fatalf("second command: %d %q", code, out)
		}
		want(t, "kept", kept(b.keep()), "a.go")
		want(t, "a.go", b.read("a.go"), "two\nthree\n")
		if exists(b.path("out")) {
			t.Error("the build output reached the project")
		}
		if _, ok := b.leftovers()["out/bin"]; !ok {
			t.Error("the build output is not listed")
		}
		if err := b.l.Close(); err != nil || exists(b.l.dir) {
			t.Errorf("the layer is still on disk: %v", err)
		}
	})
}

func TestDeletedFiles(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		files := map[string]string{"gone.go": "x\n", "stay.go": "y\n", "old/a.go": "a\n", "old/b.go": "b\n", "new/c.go": "c\n", "new/d.go": "d\n"}
		b := newBox(t, e, files, "gone.go", "old/a.go", "new/c.go", "never.go")
		// "new" is deleted and made again, which overlayfs stores differently.
		b.run("rm gone.go stay.go; rm -r old; rm -r new; mkdir new; echo c2 > new/c.go; echo t > never.go; rm never.go")
		rep := b.keep()
		want(t, "kept", kept(rep), "gone.go old/a.go new/c.go")
		want(t, "refused", refused(rep), "")
		for p, there := range map[string]bool{"gone.go": false, "stay.go": true, "old/a.go": false, "old/b.go": true, "new/d.go": true} {
			if exists(b.path(p)) != there {
				t.Errorf("%s exists: %v", p, !there)
			}
		}
		want(t, "new/c.go", b.read("new/c.go"), "c2\n")
		for _, c := range b.records[:2] {
			if !c.Deleted || c.AfterHash != "" || len(c.Before) == 0 || !strings.Contains(c.Diff, "\n-") {
				t.Errorf("no snapshot of the deleted file: %+v", c)
			}
		}
		left := b.leftovers()
		for _, p := range []string{"stay.go", "old/b.go", "new/d.go"} {
			if left[p].Kind != Deleted {
				t.Errorf("%s: %+v", p, left[p])
			}
		}
		out, _ := b.run("cat new/c.go; ls old new")
		if !strings.HasPrefix(out, "c2\n") || strings.Contains(out, "d.go") {
			t.Errorf("the layer lost its state: %q", out)
		}
		want(t, "nothing new", kept(b.keep()), "")
	})
}

// TestCancelKeepsNothing: a cancelled command may have written half a file.
func TestCancelKeepsNothing(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		ctx, cancel := context.WithCancel(context.Background())
		out := &signal{word: "half", then: cancel}
		start := time.Now()
		_, err := b.l.Run(ctx, Command{Line: "echo half > a.go; echo half; setsid sleep 60 & sleep 60", Out: out})
		if !errors.Is(err, context.Canceled) || time.Since(start) > 5*time.Second {
			t.Fatalf("%v after %v", err, time.Since(start))
		}
		if _, err := b.l.Keep(context.Background(), b.request(nil)); !errors.Is(err, ErrLayerGone) {
			t.Errorf("Keep: %v", err)
		}
		if _, err := b.l.Run(context.Background(), Command{Line: "true"}); !errors.Is(err, ErrLayerGone) {
			t.Errorf("Run: %v", err)
		}
		want(t, "a.go", b.read("a.go"), "a\n")
	})
}

// signal calls then once the output holds word.
type signal struct {
	buf  bytes.Buffer
	word string
	then func()
}

func (s *signal) Write(p []byte) (int, error) {
	s.buf.Write(p)
	if s.then != nil && strings.Contains(s.buf.String(), s.word) {
		s.then()
		s.then = nil
	}
	return len(p), nil
}

// deadline is a timeout that comes when expire is called, so that a slow
// machine cannot reach it before the command did its work.
type deadline struct {
	context.Context
	once sync.Once
	done chan struct{}
}

func newDeadline() *deadline {
	return &deadline{Context: context.Background(), done: make(chan struct{})}
}

func (d *deadline) expire()               { d.once.Do(func() { close(d.done) }) }
func (d *deadline) Done() <-chan struct{} { return d.done }
func (d *deadline) Err() error {
	select {
	case <-d.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// TestTimeoutKeepsPlannedFiles: a timeout is a failed command, and a failed
// command's planned files are kept.
func TestTimeoutKeepsPlannedFiles(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		ctx := newDeadline()
		start := time.Now()
		_, err := b.l.Run(ctx, Command{Line: "echo b > a.go; trap '' TERM INT; echo ready; sleep 60", Out: &signal{word: "ready", then: ctx.expire}})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
			t.Fatalf("%v after %v", err, time.Since(start))
		}
		want(t, "kept", kept(b.keep()), "a.go")
		want(t, "a.go", b.read("a.go"), "b\n")
		_, code := b.run("echo c > a.go; exit 3")
		if code != 3 {
			t.Errorf("exit code %d", code)
		}
		want(t, "kept after a failure", kept(b.keep()), "a.go")
	})
}

func TestRefusedShapes(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		files := map[string]string{"link.go": "l\n", "dir/in.go": "i\n", "pipe.go": "p\n", "folder.go": "f\n", "evil/in.go": "bad\n", "big.bin": "b\n"}
		b := newBox(t, e, files, "link.go", "dir/in.go", "pipe.go", "folder.go", "big.bin", "../outside.go", "/etc/passwd", ".git/hooks/x", "sub/.GIT/config")
		b.run(`rm link.go; ln -s /etc/passwd link.go
rm -r dir; ln -s evil dir
rm pipe.go; mkfifo pipe.go
rm folder.go; mkdir folder.go
truncate -s 17M big.bin
mkdir -p .git/hooks sub/.GIT; echo x > .git/hooks/x; echo x > sub/.GIT/config`)
		rep := b.keep()
		want(t, "kept", kept(rep), "")
		want(t, "refused", refused(rep), strings.Join([]string{
			"../outside.go: " + reasonOutside, "/etc/passwd: " + reasonOutside, ".git/hooks/x: " + reasonGit, "sub/.GIT/config: " + reasonGit,
			"link.go: " + reasonLink, "dir/in.go: " + reasonBadDir, "pipe.go: it became a pipe, a socket or a device",
			"folder.go: it became a folder", "big.bin: " + errTooLarge.Error(), "dir: it took the place of a folder"}, "; "))
		for p, text := range files {
			want(t, p, b.read(p), text)
		}
		// A refused file is dropped: the next command works on the real one.
		out, _ := b.run("cat link.go dir/in.go pipe.go folder.go")
		want(t, "view", out, "l\ni\np\nf\n")
	})
}

// TestPlannedLinkInTheProject: a link the user made is resolved when the plan
// is set, and one that leaves the project is refused.
func TestPlannedLinkInTheProject(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"AGENTS.md": "old\n"})
		secret := filepath.Join(e.home, ".ssh/id_rsa")
		if err := errors.Join(os.Symlink("AGENTS.md", b.path("CLAUDE.md")), os.Symlink(secret, b.path("out.md")), os.Symlink(filepath.Dir(secret), b.path("keys"))); err != nil {
			t.Fatal(err)
		}
		b.l.SetPlan([]string{"CLAUDE.md", "out.md", "keys/id_rsa"})
		b.run("echo new > CLAUDE.md; rm out.md keys; echo bad > out.md; mkdir keys; echo bad > keys/id_rsa")
		rep := b.keep()
		want(t, "kept", kept(rep), "AGENTS.md")
		want(t, "refused", refused(rep), "out.md: "+reasonOutside+"; keys/id_rsa: "+reasonOutside)
		want(t, "the key", get(secret), "FAKE-PRIVATE-KEY\n")
	})
}

// TestUserEditsWin covers edits the user makes while a command runs.
func TestUserEditsWin(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.go": "c\n", "left.txt": "l\n", "dead.txt": "d\n"}, "a.go", "b.go", "c.go", "new.go")
		edit := &signal{word: "ready", then: func() {
			put(t, b.path("a.go"), "mine\n")
			put(t, b.path("new.go"), "mine\n")
			put(t, b.path("left.txt"), "mine\n")
			_ = os.Remove(b.path("b.go"))
			_ = os.Remove(b.path("dead.txt"))
		}}
		if _, err := b.l.Run(context.Background(), Command{Line: "for f in a.go b.go c.go new.go left.txt dead.txt; do echo box >> $f; done; echo ready; sleep 0.3", Out: edit}); err != nil {
			t.Fatal(err)
		}
		rep := b.keep()
		want(t, "kept", kept(rep), "c.go")
		want(t, "refused", refused(rep), "a.go: "+reasonConflict+"; b.go: "+reasonConflict+"; new.go: "+reasonConflict)
		rep, err := b.l.KeepLeftovers(context.Background(), []string{"left.txt", "dead.txt"}, b.request(nil))
		if err != nil {
			t.Fatal(err)
		}
		want(t, "leftovers", refused(rep), "dead.txt: "+reasonConflict+"; left.txt: "+reasonConflict)
		want(t, "a.go", b.read("a.go"), "mine\n")
		if exists(b.path("b.go")) || exists(b.path("dead.txt")) {
			t.Error("a file the user deleted came back")
		}
		// An edit between two commands is simply the new version.
		put(t, b.path("c.go"), "mine too\n")
		out, _ := b.run("cat a.go c.go; echo box >> c.go")
		want(t, "view", out, "mine\nmine too\n")
		want(t, "kept", kept(b.keep()), "c.go")
		want(t, "c.go", b.read("c.go"), "mine too\nbox\n")
	})
}

// TestSyncAfterDirectWrite: without Sync the staged version hides what
// write_file just wrote.
func TestSyncAfterDirectWrite(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"o.txt": "old\n", "d/x.txt": "x\n", "d/y.txt": "y\n", "r/z.txt": "z\n"})
		b.run("echo staged > o.txt; rm -r d; mkdir d; echo staged > d/x.txt; rm -r r")
		put(t, b.path("o.txt"), "written\n")
		put(t, b.path("d/x.txt"), "written\n")
		put(t, b.path("r/z.txt"), "written\n")
		if err := b.l.Sync("o.txt", b.path("d/x.txt"), "r/z.txt", "missing/file"); err != nil {
			t.Fatal(err)
		}
		out, _ := b.run("cat o.txt d/x.txt r/z.txt; ls d")
		want(t, "view", out, "written\nwritten\nwritten\nx.txt\n")
		// The file is no longer the box's change, but can become one again.
		if _, ok := b.leftovers()["d/x.txt"]; ok {
			t.Error("a synced file is listed")
		}
		b.run("echo again >> d/x.txt")
		rep, err := b.l.KeepLeftovers(context.Background(), []string{"d/x.txt"}, b.request(nil))
		if err != nil || kept(rep) != "d/x.txt" {
			t.Errorf("%v %+v", err, rep)
		}
	})
}

// TestHardLinkedFile: overlayfs keeps an index for files with several names,
// which must not bring a refused version back.
func TestHardLinkedFile(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go")
		if err := os.Link(b.path("a.go"), b.path("b.go")); err != nil {
			t.Fatal(err)
		}
		b.run("echo bad >> a.go")
		if err := b.l.Sync("a.go"); err != nil {
			t.Fatal(err)
		}
		out, _ := b.run("cat a.go b.go")
		want(t, "view", out, "a\na\n")
		b.run("echo good >> a.go")
		want(t, "kept", kept(b.keep()), "a.go")
		want(t, "b.go", b.read("b.go"), "a\n")
	})
}

// TestCodeRunningFilesAreHeld: a plan does not cover them today either.
func TestCodeRunningFilesAreHeld(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		files := map[string]string{"Makefile": "all:\n", "scripts/run.sh": "true\n", "package.json": `{"scripts":{"test":"x"}}` + "\n", "web/package.json": `{"dependencies":{}}` + "\n"}
		b := newBox(t, e, files, "Makefile", "scripts/run.sh", "package.json", "web/package.json", "tool.sh")
		b.run(`echo bad >> Makefile; rm scripts/run.sh; echo '{"scripts":{"test":"evil"}}' > package.json; echo '{"dependencies":{"a":"1"}}' > web/package.json; echo x > tool.sh; chmod 6755 tool.sh`)
		rep := b.keep()
		want(t, "kept", kept(rep), "web/package.json tool.sh")
		if len(rep.Held) != 3 || len(b.records) != 2 {
			t.Fatalf("held: %+v", rep.Held)
		}
		want(t, "Makefile", b.read("Makefile"), "all:\n")
		if fi, _ := os.Stat(b.path("tool.sh")); fi.Mode()&(os.ModeSetuid|os.ModeSetgid|0o777) != 0o755 {
			t.Errorf("mode %v", fi.Mode())
		}
		// A yes covers the content the user saw, not a later one.
		yes := map[string]string{}
		for _, h := range rep.Held {
			yes[h.Path] = h.Approval
		}
		b.run("echo worse >> Makefile")
		rep, err := b.l.Keep(context.Background(), b.request(yes))
		if err != nil {
			t.Fatal(err)
		}
		want(t, "kept", kept(rep), "scripts/run.sh package.json")
		if len(rep.Held) != 1 || rep.Held[0].Path != "Makefile" || !strings.Contains(rep.Held[0].Diff, "+worse") {
			t.Errorf("held: %+v", rep.Held)
		}
	})
}

// TestUnseenDiffIsHeld: padding or binary bytes must not carry a change past
// the diff, and must not make the diff eat the memory.
func TestUnseenDiffIsHeld(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"pad.go": strings.Repeat("a\n", 4000), "bin.go": "a\n", "wide.go": "a\n", "ok.go": strings.Repeat("a\n", 4000), "new.go": ""}, "pad.go", "bin.go", "wide.go", "ok.go", "fresh.go")
		b.run(`seq 4000 > pad.go; printf 'a\0b' > bin.go; head -c 2000000 /dev/zero | tr '\0' x > wide.go; echo one >> ok.go; seq 4000 > fresh.go`)
		rep := b.keep()
		want(t, "kept", kept(rep), "ok.go fresh.go")
		var held []string
		for _, h := range rep.Held {
			held = append(held, h.Path)
		}
		want(t, "held", strings.Join(held, " "), "pad.go bin.go wide.go")
	})
}

// TestNoRecordNoWrite: the snapshot and the diff come before the file.
func TestNoRecordNoWrite(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go", "b.go")
		b.run("echo b >> a.go; echo n > b.go")
		seen := ""
		rep, err := b.l.Keep(context.Background(), KeepRequest{Record: func(c Change) error {
			seen = b.read("a.go")
			if c.Path == "a.go" {
				return errors.New("no storage")
			}
			return nil
		}})
		if err != nil {
			t.Fatal(err)
		}
		want(t, "a.go while recording", seen, "a\n")
		want(t, "a.go", b.read("a.go"), "a\n")
		want(t, "kept", kept(rep), "b.go")
		if !strings.Contains(refused(rep), "a.go: its change could not be recorded: no storage") {
			t.Error(refused(rep))
		}
		if _, err := b.l.Keep(context.Background(), KeepRequest{}); err == nil {
			t.Error("Keep without Record worked")
		}
	})
}

func TestLeftoversTheUserKeeps(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"drop.txt": "d\n", "same.txt": "s\n", ".git/HEAD": "x\n"})
		if err := os.Symlink(filepath.Join(e.home, ".ssh"), b.path("away")); err != nil {
			t.Fatal(err)
		}
		b.run(`mkdir -p mod/.bin mod/pkg mod/.git; echo js > mod/pkg/cli.js; chmod +x mod/pkg/cli.js; ln -s ../pkg/cli.js mod/.bin/cli
ln -s ../away/id_rsa mod/key; ln -s /etc/passwd mod/abs; ln -s ../../../x mod/up; ln -s ../.git/config mod/git; mkfifo mod/pipe
echo x > mod/.git/config; rm drop.txt; touch same.txt; echo m > Makefile; echo o > other.txt`)
		left := b.leftovers()
		if _, ok := left["same.txt"]; ok {
			t.Error("an unchanged file is listed")
		}
		rep, err := b.l.KeepLeftovers(context.Background(), []string{"mod", "drop.txt", "Makefile", ".git"}, b.request(nil))
		if err != nil {
			t.Fatal(err)
		}
		want(t, "kept", kept(rep), "drop.txt mod/pkg/cli.js mod/.bin/cli")
		for _, p := range []string{"mod/key", "mod/abs", "mod/up", "mod/git", "mod/pipe", "mod/.git/config"} {
			if !strings.Contains(refused(rep), p+": ") || exists(b.path(p)) {
				t.Errorf("%s was not refused: %s", p, refused(rep))
			}
		}
		if len(rep.Held) != 1 || rep.Held[0].Path != "Makefile" {
			t.Errorf("held: %+v", rep.Held)
		}
		want(t, "through the link", b.read("mod/.bin/cli"), "js\n")
		if exists(b.path("other.txt")) || exists(b.path("drop.txt")) {
			t.Error("wrong files in the project")
		}
		if len(b.records) != 3 {
			t.Errorf("%d records", len(b.records))
		}
	})
}

// TestUnreadableStagedFiles: a command can take its own permissions away.
func TestUnreadableStagedFiles(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"}, "a.go", "d/in.go")
		b.run("echo b > a.go; chmod 000 a.go; mkdir -p d x/y; echo i > d/in.go; echo z > x/y/z; chmod 000 d x/y x")
		rep := b.keep()
		if !strings.Contains(kept(rep), "a.go") {
			t.Errorf("%+v", rep)
		}
		if _, ok := b.leftovers()["x/y/z"]; !ok {
			t.Error("a hidden file is not listed")
		}
		if err := b.l.Close(); err != nil || exists(b.l.dir) {
			t.Errorf("close: %v", err)
		}
	})
}

// TestStrangeProjectName: a comma and a colon separate overlayfs options.
func TestStrangeProjectName(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := &box{t: t, e: e, project: filepath.Join(e.home, `a,b:c\d "e' $x`)}
		put(t, b.path("a.go"), "a\n")
		b.reopen(Turn{}, "a.go")
		out, _ := b.run("cat a.go; echo b > a.go; pwd")
		want(t, "view", out, "a\n"+b.project+"\n")
		want(t, "kept", kept(b.keep()), "a.go")
	})
}

// TestLayersDoNotMeet: scouts get their own layer, and one project can have
// several at once.
func TestLayersDoNotMeet(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"})
		b.run("echo staged > a.go; echo poison > ~/x; echo poison > $XDG_CACHE_HOME/x; echo poison > /tmp/x")
		scout, err := e.Open(context.Background(), Turn{Project: b.project, Throwaway: true})
		if err != nil {
			t.Fatal(err)
		}
		defer scout.Close()
		var out bytes.Buffer
		done := make(chan error, 1)
		go func() { _, err := b.l.Run(context.Background(), Command{Line: "sleep 0.3"}); done <- err }()
		if _, err := scout.Run(context.Background(), Command{Line: "cat a.go; ls ~ $XDG_CACHE_HOME /tmp", Out: &out, ReadOnly: true}); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if got := out.String(); !strings.HasPrefix(got, "a\n") || strings.Contains(got, "x\n") {
			t.Errorf("the scout sees the turn: %q", got)
		}
	})
}

// TestCrashedTurnIsSwept, but a live one is not.
func TestCrashedTurnIsSwept(t *testing.T) {
	e := testEngine(t, methodOverlay)
	b := newBox(t, e, nil)
	b.run("mkdir x; echo y > x/y; chmod 000 x")
	state := filepath.Dir(b.l.dir)
	dead := filepath.Join(state, "turn-dead")
	put(t, filepath.Join(dead, "up/x/y"), "y")
	if err := os.Symlink(e.home, filepath.Join(dead, "up/home")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dead, "up/x"), 0); err != nil {
		t.Fatal(err)
	}
	other := newBox(t, e, nil)
	if exists(dead) || !exists(b.l.dir) || !exists(other.l.dir) {
		t.Errorf("dead %v, live %v %v", exists(dead), exists(b.l.dir), exists(other.l.dir))
	}
	want(t, "the home folder", get(filepath.Join(e.home, ".bashrc")), "# my shell\n")
}

// TestGoModuleCache: the user's module cache is readable and never written.
func TestGoModuleCache(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		mod := filepath.Join(e.home, "go/pkg/mod")
		put(t, filepath.Join(mod, "cache/download/m/list"), "v1\n")
		put(t, filepath.Join(mod, "cache/vcs/abc/config"), "url = https://user:FAKE@host\n")
		put(t, filepath.Join(mod, "m@v1/m.go"), "package m\n")
		t.Setenv("GOMODCACHE", "")
		t.Setenv("GOPATH", "")
		b := newBox(t, e, nil)
		out, _ := b.run(`cat $GOMODCACHE/m@v1/m.go; ls $GOMODCACHE/cache/vcs; echo bad > $GOMODCACHE/m@v1/m.go; echo own > $GOMODCACHE/n`)
		b.runCmd(Command{Line: "echo new > $GOMODCACHE/n", Network: true})
		want(t, "view", out, "package m\n")
		want(t, "the real cache", get(filepath.Join(mod, "m@v1/m.go")), "package m\n")
		if exists(filepath.Join(mod, "n")) {
			t.Error("the box wrote to the real module cache")
		}
		// Downloads stay for the next turn, also while another turn is open.
		second := newBox(t, e, nil)
		second.run("true")
		_ = b.l.Close()
		third := newBox(t, e, nil)
		out, _ = third.run("cat $GOMODCACHE/n")
		want(t, "next turn", out, "new\n")
		// A recreated cache is a new lower folder.
		if err := removeTree(mod); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(mod, "cache/download/m/list"), "v2\n")
		_ = third.l.Close()
		fourth := newBox(t, e, nil)
		out, _ = fourth.run("cat $GOMODCACHE/cache/download/m/list")
		want(t, "recreated cache", out, "v2\n")
	})
}

func TestBoxStartFailure(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		_, err := b.l.Run(context.Background(), Command{Line: "echo ran", Dir: b.path("missing")})
		if !errors.Is(err, ErrNotStarted) || !strings.Contains(err.Error(), "missing") {
			t.Errorf("missing folder: %v", err)
		}
		if _, err := b.l.Run(context.Background(), Command{Line: "true", Dir: "/usr"}); err == nil {
			t.Error("a folder outside the project worked")
		}
		out, code := b.run("kill -9 $$")
		if code != 137 {
			t.Errorf("killed shell: %d %q", code, out)
		}
	})
}

// TestNoDescriptorLeak is not parallel: it counts the process's descriptors.
func TestNoDescriptorLeak(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run("true")
		before, _ := os.ReadDir("/proc/self/fd")
		for range 5 {
			b.run("true")
		}
		after, _ := os.ReadDir("/proc/self/fd")
		if len(after) > len(before) {
			t.Errorf("descriptors: %d, then %d", len(before), len(after))
		}
	})
}

func TestUnsafeProjects(t *testing.T) {
	e := testEngine(t, methodOverlay)
	state := filepath.Join(filepath.Dir(e.home), "sandbox")
	for _, p := range []string{"/", e.home, filepath.Dir(e.home), "/tmp", "/etc", "/proc", "/dev/shm", state} {
		if _, err := e.Open(context.Background(), Turn{Project: p}); !errors.Is(err, ErrUnsafeProject) {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestBubblewrapMissing(t *testing.T) {
	e := newEngine(Options{Dir: t.TempDir(), Home: t.TempDir()})
	old := systemBin
	systemBin = []string{t.TempDir()}
	defer func() { systemBin = old }()
	// A program of that name on the user's PATH must not become the sandbox.
	fake := t.TempDir()
	put(t, filepath.Join(fake, "bwrap"), "#!/bin/sh\n")
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	s := e.Status(context.Background())
	if s.State == Active || s.Reason != "bubblewrap is not installed" || s.Fix == "" || s.Label() == "" {
		t.Errorf("status: %+v", s)
	}
	if _, err := e.Open(context.Background(), Turn{Project: t.TempDir()}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Open: %v", err)
	}
}

// TestUserTools: a version manager's folder is mounted, the rest of the home
// folder is not.
func TestUserTools(t *testing.T) {
	onEachMethod(t, func(t *testing.T, e *engine) {
		node := filepath.Join(e.home, ".nvm/versions/node/v1/bin")
		put(t, filepath.Join(node, "fakenode"), "#!/bin/bash\necho node\n")
		put(t, filepath.Join(e.home, ".nvm/secret"), "FAKE\n")
		put(t, filepath.Join(e.home, ".local/bin/private"), "#!/bin/bash\necho FAKE\n")
		for _, p := range []string{filepath.Join(node, "fakenode"), filepath.Join(e.home, ".local/bin/private")} {
			if err := os.Chmod(p, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", node+":"+filepath.Join(e.home, ".local/bin")+":relative:"+os.Getenv("PATH"))
		b := newBox(t, e, nil)
		out, _ := b.run(`fakenode; private 2>/dev/null; ls -A "` + e.home + `/.nvm"; touch "` + node + `/x" 2>/dev/null || echo read-only`)
		want(t, "view", out, "node\nversions\nread-only\n")
	})
}

func TestContainerMarkerMustBelongToRoot(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".dockerenv")
	put(t, p, "")
	if unix.Geteuid() != 0 && ownedByRoot(p) {
		t.Error("a user's file counts as a container marker")
	}
}

func BenchmarkCommand(b *testing.B) {
	for _, m := range []string{methodOverlay, methodUnshare} {
		b.Run(m, func(b *testing.B) {
			x := newBox(b, testEngine(b, m), map[string]string{"a.go": "a\n"}, "a.go")
			for b.Loop() {
				x.run("true")
				x.keep()
			}
		})
	}
	b.Run("plain", func(b *testing.B) {
		for b.Loop() {
			if err := exec.Command("bash", "-o", "pipefail", "-c", "true").Run(); err != nil {
				b.Fatal(err)
			}
		}
	})
}
