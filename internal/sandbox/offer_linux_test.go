package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func (b *box) preview() Preview {
	b.t.Helper()
	p, err := b.l.Preview(context.Background(), true)
	if err != nil {
		b.t.Fatal(err)
	}
	return p
}

// all is the user's yes to everything in p.
func (b *box) all(p Preview) Selection {
	s := Selection{Approved: map[string]string{}, Mark: p.Mark, Record: b.request(nil).Record}
	for _, o := range p.Offers {
		s.Approved[o.Path] = o.Approval
	}
	for _, f := range p.Folders {
		s.Folders = append(s.Folders, f.Path)
	}
	return s
}

func (b *box) keepAll(s Selection) Report {
	b.t.Helper()
	r, err := b.l.KeepAll(context.Background(), s)
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func offers(p Preview) string {
	var s []string
	for _, o := range p.Offers {
		s = append(s, o.Path)
	}
	return strings.Join(s, " ")
}

func (b *box) stage(rel, text string) {
	b.t.Helper()
	seen, err := b.l.Read(context.Background(), rel)
	if err == nil && !seen.Staged {
		if data, readErr := os.ReadFile(b.path(rel)); readErr == nil {
			seen = File{Exists: true, Data: data}
		}
	}
	if err == nil {
		err = b.l.Stage(context.Background(), rel, seen, []byte(text))
	}
	if err != nil {
		b.t.Fatal(err)
	}
}

func git(t testing.TB, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=a", "-c", "user.email=a@example.org"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// TestPreviewAndKeepAll: the preview names every change and writes nothing; the
// copy brings exactly that.
func TestPreviewAndKeepAll(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "node_modules/\n", "a.txt": "a\n", "gone.txt": "g\n", "d/x": "x\n"})
		git(t, b.project, "init", "-q")
		b.run(`echo b >> a.txt; rm gone.txt; mkdir -p new/deep node_modules/p .github/workflows; echo n > new/deep/f; echo p > node_modules/p/i.js; ln -s a.txt l; ln -s /etc/passwd out
echo 'on: push' > .github/workflows/ci.yml; mkfifo pipe; printf 'x\0' > bin; echo x > .git/planted; cp d/x d/y; mv d/y d/x`)
		p := b.preview()
		want(t, "offers", offers(p), ".github/workflows/ci.yml a.txt bin gone.txt l new/deep/f")
		held := ""
		for _, o := range p.Offers {
			if o.Reason != "" {
				held += o.Path + " "
			}
			if o.Diff == "" || o.Approval == "" {
				t.Errorf("%s: no diff or approval", o.Path)
			}
		}
		want(t, "held", held, ".github/workflows/ci.yml bin ")
		if len(p.Folders) != 1 || p.Folders[0].Path != "node_modules" || p.Folders[0].Files != 1 {
			t.Errorf("folders %+v", p.Folders)
		}
		want(t, "refused", refused(Report{Refused: p.Refused}), ".git: "+reasonGit+"; out: the link points outside the project; pipe: it is a pipe, a socket or a device")
		if exists(b.path("new")) || b.read("a.txt") != "a\n" || len(b.records) != 0 {
			t.Error("the preview wrote something")
		}
		r := b.keepAll(b.all(p))
		want(t, "kept", kept(r), ".github/workflows/ci.yml a.txt bin gone.txt new/deep/f l node_modules")
		if b.read("a.txt") != "a\nb\n" || exists(b.path("gone.txt")) || b.read("l") != "a\nb\n" || b.read("node_modules/p/i.js") != "p\n" || len(b.records) != 7 {
			t.Errorf("the project is not as shown, %d records", len(b.records))
		}
		if p := b.preview(); len(p.Offers)+len(p.Folders) != 0 {
			t.Errorf("still offered: %+v", p)
		}
	})
}

// TestKeepAllOrNothing: whatever is wrong with one file, no other is copied.
func TestKeepAllOrNothing(t *testing.T) {
	const cmd = "echo new >> a; echo new > n/b; mkdir -p f; echo new > f/c; rm z"
	for name, c := range map[string]struct {
		spoil func(b *box, s *Selection)
		why   string
	}{
		"edited by the user":  {func(b *box, _ *Selection) { put(b.t, b.path("z"), "mine\n") }, "z: " + reasonConflict},
		"created by the user": {func(b *box, _ *Selection) { put(b.t, b.path("f/c"), "mine\n") }, "f/c: " + reasonConflict},
		"deleted by the user": {func(b *box, _ *Selection) { os.Remove(b.path("a")) }, "a: " + reasonConflict},
		"not what was shown":  {func(_ *box, s *Selection) { s.Approved["a"] = "other" }, "a: it is not the version you saw"},
		"no record":           {func(_ *box, s *Selection) { s.Record = failAt(s.Record, 3) }, "n/b: its change could not be recorded: full"},
		"write fails": {func(b *box, s *Selection) {
			record := s.Record
			s.Record = func(c Change) error {
				if c.Path == "z" && c.Deleted {
					put(b.t, b.path("z"), "mine\n")
				}
				return record(c)
			}
		}, "z: " + reasonConflict},
		"a folder in the way": {func(b *box, s *Selection) { s.Folders = []string{"n"} }, "n: " + reasonConflict},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"a": "old\n", "n/keep": "k\n", "z": "z\n"})
				if err := os.Chmod(b.path("a"), 0o640); err != nil {
					t.Fatal(err)
				}
				b.run(cmd)
				s := b.all(b.preview())
				c.spoil(b, &s)
				before := tree(t, b.project)
				r, err := b.l.KeepAll(context.Background(), s)
				if err != nil {
					t.Fatal(err)
				}
				want(t, "refused", refused(r), c.why)
				want(t, "kept", kept(r), "")
				after := tree(t, b.project)
				if name == "write fails" {
					before = strings.Replace(before, `z 644 "z\n"`, `z 644 "mine\n"`, 1)
				}
				want(t, "project", after, before)
				// The records tell the same: what was written came back.
				last := map[string]string{}
				for _, c := range b.records {
					last[c.Path] = c.AfterHash
				}
				if h, ok := last["a"]; ok && h != hashOf([]byte("old\n")) {
					t.Error("the records say that a changed")
				}
				// Nothing is lost: the user can still say yes to the rest.
				if out, _ := b.run("cat a"); !strings.HasSuffix(out, "new\n") {
					t.Errorf("the staged version is gone: %q", out)
				}
			})
		})
	}
}

func failAt(record func(Change) error, n int) func(Change) error {
	return func(c Change) error {
		if n--; n == 0 {
			return errors.New("full")
		}
		return record(c)
	}
}

func tree(t testing.TB, dir string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		fmt.Fprintf(&out, "%s %o", p[len(dir)+1:], fi.Mode().Perm())
		if fi.Mode().IsRegular() {
			fmt.Fprintf(&out, " %q", get(p))
		}
		out.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// TestKeepAllNeedsTheSameLayer: a command that ran after the preview may have
// changed anything.
func TestKeepAllNeedsTheSameLayer(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run("echo x > a")
		s := b.all(b.preview())
		b.run("echo y > b")
		if _, err := b.l.KeepAll(context.Background(), s); !errors.Is(err, ErrMoved) {
			t.Fatal(err)
		}
		want(t, "a", b.read("a"), "")
	})
}

// TestUserEditBetweenCommands: the second command works on the user's new
// version, so that is no conflict. An edit during or after it is one.
func TestUserEditBetweenCommands(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "1\n", "b": "1\n"})
		b.run("true")
		time.Sleep(20 * time.Millisecond)
		put(t, b.path("a"), "2\n")
		time.Sleep(20 * time.Millisecond)
		b.run("echo box >> a; echo box >> b")
		p := b.preview()
		want(t, "offers", offers(p), "a b")
		put(t, b.path("b"), "mine\n")
		b.run("true")
		p = b.preview()
		want(t, "offers", offers(p), "a")
		want(t, "conflicts", strings.Join(p.Conflicts, " "), "b")
	})
}

// TestStage: a file tool and the commands work on one set of files.
func TestStage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		ctx := context.Background()
		b := newBox(t, e, map[string]string{"run.sh": "echo 1\n", "d/a": "a\n", "d/b": "b\n", "f": "f\n"})
		if err := os.Chmod(b.path("run.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		b.stage("run.sh", "echo 2\n")
		b.stage("new/deep/x", "x\n")
		out, _ := b.run("./run.sh; cat new/deep/x; echo 3 >> new/deep/x; rm -r d; ln -s run.sh link; ln -s d2 way; mkdir d2")
		want(t, "view", out, "2\nx\n")
		b.stage("new/deep/x", "y\n")
		b.stage("d/a", "again\n")
		out, _ = b.run("cat new/deep/x; ls d; cat d/a")
		want(t, "view", out, "y\na\nagain\n")
		if f, err := b.l.Read(ctx, "d/b"); err != nil || !f.Staged || f.Exists {
			t.Errorf("a deleted file: %+v %v", f, err)
		}
		if f, err := b.l.Read(ctx, "f"); err != nil || f.Staged {
			t.Errorf("an untouched file: %+v %v", f, err)
		}
		for _, p := range []string{"link", "way/x"} {
			if _, err := b.l.Read(ctx, p); !errors.Is(err, ErrLink) {
				t.Errorf("read %s: %v", p, err)
			}
			if err := b.l.Stage(ctx, p, File{}, []byte("x")); !errors.Is(err, ErrLink) {
				t.Errorf("stage %s: %v", p, err)
			}
		}
		for p, seen := range map[string]File{"f": {}, "run.sh": {Exists: true, Data: []byte("echo 1\n")}, "nothere": {Exists: true}} {
			if err := b.l.Stage(ctx, p, seen, []byte("x")); !errors.Is(err, ErrMoved) {
				t.Errorf("stage %s: %v", p, err)
			}
		}
		for _, p := range []string{"f/x", "d", ".git/config", "../x", "."} {
			if err := b.l.Stage(ctx, p, File{}, []byte("x")); err == nil {
				t.Errorf("stage %s worked", p)
			}
		}
		r := b.keepAll(b.all(b.preview()))
		want(t, "kept", kept(r), "d/a d/b new/deep/x run.sh link way")
		if fi, _ := os.Stat(b.path("run.sh")); fi.Mode().Perm() != 0o755 || b.read("run.sh") != "echo 2\n" {
			t.Errorf("run.sh: %v %q", fi.Mode(), b.read("run.sh"))
		}
	})
}

// TestStageKeepsTheUsersEdit: only the first draft reads the project.
func TestStageKeepsTheUsersEdit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "1\n"})
		b.stage("a", "2\n")
		put(t, b.path("a"), "mine\n")
		b.stage("a", "3\n")
		p := b.preview()
		want(t, "conflicts", strings.Join(p.Conflicts, " "), "a")
	})
}

// TestManyFilesOfTheFileTools: the limit is for what commands leave.
func TestManyFilesOfTheFileTools(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.stage("out/mine", "x\n")
		b.run("cd out; touch $(seq 501)")
		p := b.preview()
		want(t, "offers", offers(p), "out/mine")
		want(t, "refused", refused(Report{Refused: p.Refused}), "out: "+tooManyFiles(501))
	})
}

// TestRecheck: a check runs again on the project with the chosen files only.
// Nothing else of the turn can make it pass.
func TestRecheck(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "deps/\n", "a": "a\n", "gone": "g\n", "tool.sh": "t\n"})
		git(t, b.project, "init", "-q")
		b.run(`mkdir -p "$GOCACHE"; echo 1 > "$GOCACHE/old"`)
		_ = b.l.Close()
		b.reopen(Turn{})
		b.run(`echo 1 > "$GOCACHE/new"; echo 1 > "$GOCACHE/old"; echo 2 > "$GOCACHE/old"; echo h > ~/h; echo t > /tmp/t; echo b >> a; rm gone; mkdir -p deps/p; echo d > deps/p/f; ln -s a link; echo no > notchosen; echo x > new`)
		b.runCmd(Command{Line: `mkdir -p "$GOCACHE"; echo 1 > "$GOCACHE/net"`, Network: true})
		var out bytes.Buffer
		check := func(line string) int {
			t.Helper()
			out.Reset()
			o, moved, err := b.l.Recheck(context.Background(), Check{Line: line, Files: []string{"a", "gone", "link", "new"}, Folders: []string{"deps"}, Out: &out})
			if err != nil {
				t.Fatal(err)
			}
			want(t, "moved", strings.Join(moved, " "), "")
			return o.ExitCode
		}
		const see = `cat a link new deps/p/f; ls gone notchosen ~/h /tmp/t "$GOCACHE/new" "$GOCACHE/net" 2>/dev/null; cat "$GOCACHE/old"; exit 3`
		for range 2 {
			if code := check(see); code != 3 {
				t.Errorf("exit %d", code)
			}
			want(t, "view", out.String(), "a\nb\na\nb\nx\nd\n1\n")
			// The check may write, and nothing of it stays.
			check(`echo x >> a && echo x >> deps/p/f && echo x > "$GOCACHE/old" && rm link && echo x > ~/h && echo wrote`)
			want(t, "writes", out.String(), "wrote\n")
		}
		if out, _ := b.run("cat deps/p/f"); out != "d\n" {
			t.Errorf("the check changed the layer: %q", out)
		}
		// The next turn starts with what this one built and downloaded.
		_ = b.l.Close()
		b.reopen(Turn{})
		if out, _ := b.run(`cat "$GOCACHE/old" "$GOCACHE/new" "$GOCACHE/net"`); out != "2\n1\n1\n" {
			t.Errorf("the caches of the next turn: %q", out)
		}
	})
}

// "cmd | tail" ends with the exit code of cmd wherever a command runs, also in
// the last check. safety.ReadCheck relies on it.
func TestPipefail(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "a\n"})
		b.run("echo b > a")
		for line, code := range map[string]int{
			"(echo x; exit 3) 2>&1 | tail -20": 3, "(seq 100000; exit 3) | tail -n 5": 3, "echo x 2>&1 | tail -20": 0, "exit 3 | tail -5 && echo no": 3, "echo x | tail -5 && exit 4": 4, "(exit 3) | tail -5; true": 0,
		} {
			for _, c := range []Command{{Line: line}, {Line: line, ReadOnly: true}, {Line: line, Network: true}} {
				if _, got := b.runCmd(c); got != code {
					t.Errorf("%q, network %v, only reads %v: exit %d, want %d", line, c.Network, c.ReadOnly, got, code)
				}
			}
			var out bytes.Buffer
			if o, _, err := b.l.Recheck(context.Background(), Check{Line: line, Files: []string{"a"}, Out: &out}); err != nil || o.ExitCode != code {
				t.Errorf("%q in the last check: exit %d %v, want %d", line, o.ExitCode, err, code)
			}
		}
	})
}

// A yes to a new folder counts for the files it had, and what a copy leaves out
// is named before the question and not there for the check.
// A path that is too long is left out of its folder. It takes no other change
// with it.
func TestTooLongPathInAFolder(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "deps/\n", "a.txt": "one\n"})
		git(t, b.project, "init", "-q")
		b.run(`echo two > a.txt; mkdir deps; cd deps; echo k > k; n=$(printf %0200d 7); for i in $(seq 25); do mkdir $n; cd $n; done; echo deep > f`)
		p, err := b.l.Preview(context.Background(), true)
		if err != nil || len(p.Folders) != 1 || len(p.Offers) != 1 || len(p.Folders[0].Left) != 1 || p.Folders[0].Left[0].Reason != reasonTooLong {
			t.Fatalf("%+v %v", p, err)
		}
		out, _, err := b.l.Recheck(context.Background(), Check{Line: "cat a.txt deps/k", Files: []string{"a.txt"}, Folders: []string{"deps"}})
		if err != nil || out.ExitCode != 0 {
			t.Fatalf("%+v %v", out, err)
		}
		if rep := b.keepAll(b.all(p)); len(rep.Kept) != 2 || len(rep.Refused) != 1 {
			t.Errorf("%+v", rep)
		}
	})
}

func TestPreviewLooksIntoAFolder(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{".gitignore": "deps/\n"})
		git(t, b.project, "init", "-q")
		b.run(`mkdir -p deps/x/.git deps/y; echo a > deps/f; ln -s f deps/in; ln -s /etc/hostname deps/out; echo c > deps/x/.git/config; echo k > deps/x/k; mkfifo deps/y/p`)
		look := func() Entry {
			t.Helper()
			p, err := b.l.Preview(context.Background(), true)
			if err != nil || len(p.Folders) != 1 {
				t.Fatalf("%+v %v", p, err)
			}
			var left, refused []string
			for _, r := range p.Folders[0].Left {
				left = append(left, r.Path)
			}
			for _, r := range p.Refused {
				refused = append(refused, r.Path)
			}
			want(t, "left out", strings.Join(left, " "), "deps/out deps/x/.git deps/y/p")
			want(t, "refused", strings.Join(refused, " "), strings.Join(left, " "))
			return p.Folders[0]
		}
		first := look()
		b.run("cat deps/f")
		if look().Version != first.Version {
			t.Error("a look at the folder changed its version")
		}
		b.run("echo b > deps/f")
		if now := look(); now.Files != first.Files || now.Version == first.Version {
			t.Errorf("another content has the version of the first: %+v", now)
		}
		var out bytes.Buffer
		if _, _, err := b.l.Recheck(context.Background(), Check{Line: "cat deps/in deps/x/k; ls -A deps deps/x deps/y | tr '\\n' ' '", Folders: []string{"deps"}, Out: &out}); err != nil {
			t.Fatal(err)
		}
		want(t, "what the check sees", out.String(), "b\nk\ndeps: f in x y  deps/x: k  deps/y: ")
	})
}

// The reason for a question can hold text of the file. It stays on one line and
// shows what a terminal would obey.
func TestReasonIsPlainText(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run(`printf '{"scripts":{"a":"x\342\200\256y"},"main":"m.js"}' > package.json`)
		p, err := b.l.Preview(context.Background(), true)
		if err != nil || len(p.Offers) != 1 {
			t.Fatalf("%+v %v", p, err)
		}
		if r := p.Offers[0].Reason; strings.ContainsAny(r, "\n\u202e") || !strings.Contains(r, "x<U+202E>y") || !strings.Contains(r, "; main: ") {
			t.Errorf("reason %q", r)
		}
	})
}

// TestCachesPassToTheNextTurn: a program that starts while a turn ends has a
// copy of its lock files for a moment. The next turn finds the caches anyway.
func TestCachesPassToTheNextTurn(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run(`mkdir -p "$GOCACHE"; echo 1 > "$GOCACHE/built"`)
		for _, f := range b.l.locks {
			fd, err := unix.Dup(int(f.Fd()))
			if err != nil {
				t.Fatal(err)
			}
			defer unix.Close(fd)
		}
		_ = b.l.Close()
		b.reopen(Turn{})
		if out, _ := b.run(`cat "$GOCACHE/built"`); out != "1\n" {
			t.Errorf("the build cache is gone: %q", out)
		}
	})
}

// TestRecheckNamesWhatMoved: the project changed while the check ran.
func TestRecheckNamesWhatMoved(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "a\n", "b": "b\n", "c": "c\n"})
		b.run("echo x > new")
		edit := &signal{word: "ready", then: func() { put(t, b.path("b"), "mine\n"); os.Remove(b.path("c")) }}
		_, moved, err := b.l.Recheck(context.Background(), Check{Line: "echo ready; sleep 0.3", Files: []string{"new"}, Out: edit})
		if err != nil {
			t.Fatal(err)
		}
		want(t, "moved", strings.Join(moved, " "), "b c")
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(300*time.Millisecond, cancel)
		if _, _, err := b.l.Recheck(ctx, Check{Line: "sleep 20"}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		// Skipping the check costs nothing else.
		want(t, "offers", offers(b.preview()), "new")
	})
}
