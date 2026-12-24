package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// lend returns the versions of waiting files, as a question would show them.
func (b *box) lend(paths ...string) map[string]string {
	b.t.Helper()
	list, err := b.l.Lend(context.Background(), paths)
	if err != nil {
		b.t.Fatal(err)
	}
	out := map[string]string{}
	for _, x := range list {
		if x.Refuse != "" {
			b.t.Fatalf("%s: %s", x.Path, x.Refuse)
		}
		out[x.Path] = x.Approval
	}
	return out
}

// online runs a command with network that gets some of the waiting files.
func (b *box) online(line string, paths ...string) (string, error) {
	b.t.Helper()
	var out strings.Builder
	_, err := b.l.Run(context.Background(), Command{Line: line, Network: true, Lend: b.lend(paths...), Out: &out})
	return out.String(), err
}

// TestTwoInstalls: the second install works on the result of the first one, and
// nothing is lost.
func TestTwoInstalls(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"package.json": "base\n", "src/a": "a\n"})
		install := func(name string, paths ...string) {
			t.Helper()
			if _, err := b.online("echo "+name+" >> package.json; echo lock-"+name+" >> lock; mkdir -p mods/"+name+"; echo x > mods/"+name+"/x", paths...); err != nil {
				t.Fatal(err)
			}
		}
		b.run("echo mine >> package.json; echo draft > src/a")
		install("one", "package.json")
		install("two", "package.json", "lock")
		out, _ := b.run("cat package.json lock src/a; ls mods")
		want(t, "view", out, "base\nmine\none\ntwo\nlock-one\nlock-two\ndraft\none\ntwo\n")
		want(t, "project", b.read("package.json")+b.read("src/a"), "base\na\n")
		// Without the first result in view, the second install is refused.
		if _, err := b.online("echo three >> package.json", "lock"); !errors.Is(err, ErrDrafts) || !strings.HasSuffix(err.Error(), ": package.json") {
			t.Errorf("a draft that the command did not see: %v", err)
		}
		p := b.preview()
		if len(p.Conflicts) > 0 {
			t.Errorf("conflicts %v", p.Conflicts)
		}
		b.keepAll(b.all(p))
		want(t, "kept", b.read("package.json")+b.read("lock")+b.read("src/a"), "base\nmine\none\ntwo\nlock-one\nlock-two\ndraft\n")
	})
}

// TestLentWorkIsNoDownload: a new file of the turn that a command with network
// got and changed still holds the turn's work, so no later download replaces it.
func TestLentWorkIsNoDownload(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"x": "x\n"})
		b.run("echo draft > new")
		if _, err := b.online("echo net >> new", "new"); err != nil {
			t.Fatal(err)
		}
		if _, err := b.online("echo lost > new"); !errors.Is(err, ErrDrafts) {
			t.Errorf("a second download over it: %v", err)
		}
		out, _ := b.run("cat new")
		want(t, "view", out, "draft\nnet\n")
	})
}

// What the command's own layer saw of a lent file must not take the place of the
// version that the draft was made from, or an edit of the user in that moment is
// no conflict any more.
func TestLentFileKeepsItsBase(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"p": "p\n", "q": "q\n"})
		b.run("echo draft > p")
		if _, err := b.online("echo net >> p; echo net > q", "p"); err != nil {
			t.Fatal(err)
		}
		old, now := b.l.was("p"), fingerprint{size: 2}
		sub := &layer{base: map[string]fingerprint{"p": now, "q": now}, lent: map[string]bool{"p": true}}
		if err := b.l.noteBrought(sub, Changes{}, nil, ""); err != nil {
			t.Fatal(err)
		}
		if b.l.was("p") != old || b.l.was("q") != now {
			t.Errorf("p %+v, q %+v", b.l.was("p"), b.l.was("q"))
		}
	})
}

// TestMovedWorkIsNoDownload: wherever a command with network puts the turn's
// work, no later download replaces it.
func TestMovedWorkIsNoDownload(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"d/a": "a\n", "p": "p\n"})
		b.run("echo draft-n > n; echo draft-p > p; echo draft-a > d/a")
		if _, err := b.online("mv n moved; cat p > p2; rm p; mv d e", "n", "p", "d/a"); err != nil {
			t.Fatal(err)
		}
		for _, to := range []string{"moved", "p2", "e/a"} {
			if _, err := b.online("mkdir -p e; echo net > " + to); !errors.Is(err, ErrDrafts) {
				t.Errorf("%s: %v", to, err)
			}
		}
		out, _ := b.run("cat moved p2 e/a")
		want(t, "view", out, "draft-n\ndraft-p\ndraft-a\n")
	})
}

// TestNamesOfDownloadsAreNoOrigin: a file of the turn that takes the name of a
// download, or is a hard link next to one, is still the turn's work.
func TestNamesOfDownloadsAreNoOrigin(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"x": "x\n"})
		b.run("mkdir a sub sub/.git; echo draft > a/f; echo evil > tool; ln tool sub/.git/HEAD")
		if _, err := b.online("mkdir b; echo net > b/f; mkdir -p sub/.git; echo net > sub/.git/HEAD"); err != nil {
			t.Fatal(err)
		}
		b.run("rm -r b; mv a b")
		for _, rel := range []string{"b/f", "tool"} {
			list, err := b.l.Lend(context.Background(), []string{rel})
			if err != nil || list[0].Refuse != "" || list[0].Online {
				t.Errorf("%s: %+v %v", rel, list, err)
			}
		}
		if _, err := b.online("mkdir b; echo net > b/f"); !errors.Is(err, ErrDrafts) {
			t.Errorf("a download over it: %v", err)
		}
	})
}

// TestReplacedBelowGit: files below a nested .git are never kept, but the user
// hears when a command with network writes them again.
func TestReplacedBelowGit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"x": "x\n"})
		b.run("mkdir -p sub/.git; echo mine > sub/.git/x; echo same > sub/.git/y")
		out, err := b.l.Run(context.Background(), Command{Line: "mkdir -p sub/.git; echo net > sub/.git/x; echo same > sub/.git/y; echo new > sub/.git/z", Network: true})
		if err != nil || !slices.Equal(out.Replaced, []string{"sub/.git/x"}) {
			t.Errorf("%+v %v", out, err)
		}
	})
}

// TestClosedFolderKeepsTheBase: a command closes a folder, the user edits a file
// in it, and a later command opens it again. That is a conflict, and what waited
// in there is no download.
func TestClosedFolderKeepsTheBase(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"read/f": "v1\n", "shut/f": "v1\n", "net/keep": "k\n"})
		b.run("echo draft | tee read/f shut/f net/work; chmod 555 read; chmod 000 shut net")
		put(t, b.path("read/f"), "mine\n")
		put(t, b.path("shut/f"), "mine\n")
		time.Sleep(20 * time.Millisecond)
		if _, err := b.online("chmod 711 net; chmod 755 net; echo net > net/new"); err != nil {
			t.Fatal(err)
		}
		b.run("chmod 755 read shut net")
		p := b.preview()
		slices.Sort(p.Conflicts)
		if !slices.Equal(p.Conflicts, []string{"read/f", "shut/f"}) {
			t.Errorf("conflicts %q, offers %s", p.Conflicts, offers(p))
		}
		c, err := b.l.Changed(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range c.List {
			if w.Path == "net/work" && (w.Online || w.Fetched) {
				t.Errorf("the turn's own work passes for a download: %+v", w)
			}
		}
	})
}

// TestEditsAfterACommandStayConflicts: the user edits a file, or makes one, that
// a command changed. No later command makes that go away.
func TestEditsAfterACommandStayConflicts(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"lock": "base\n", "late": "base\n"})
		b.run("echo off > fresh")
		if _, err := b.online("echo net >> lock; mkdir -p dir; echo net > dir/new"); err != nil {
			t.Fatal(err)
		}
		edit := &signal{word: "ready", then: func() { put(t, b.path("late"), "mine\n") }}
		if _, err := b.l.Run(context.Background(), Command{Line: "echo off > late; echo ready; sleep 0.3", Out: edit}); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{"lock", "fresh", "dir/new"} {
			put(t, b.path(rel), "mine\n")
		}
		time.Sleep(20 * time.Millisecond)
		b.run("echo tested > log")
		p := b.preview()
		slices.Sort(p.Conflicts)
		if !slices.Equal(p.Conflicts, []string{"dir/new", "fresh", "late", "lock"}) {
			t.Errorf("conflicts %q, offers %s", p.Conflicts, offers(p))
		}
	})
}

// TestDeletionsOfTheFirstCommand: nothing ran before the command with network,
// so nobody had listed the project yet.
func TestDeletionsOfTheFirstCommand(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"node_modules/l/a": "a\n", "node_modules/l/b": "b\n", "d/x": "x\n"})
		if _, err := b.online("rm -r node_modules/l d; mkdir node_modules/l d; echo 2 > node_modules/l/a; echo n > d/n"); err != nil {
			t.Fatal(err)
		}
		b.lend("node_modules/l/b", "d/x") // nobody changed them in the project
		p := b.preview()
		if len(p.Conflicts) > 0 {
			t.Errorf("conflicts %q", p.Conflicts)
		}
		b.keepAll(b.all(p))
		want(t, "project", b.read("node_modules/l/a")+b.read("d/n"), "2\nn\n")
		for _, rel := range []string{"node_modules/l/b", "d/x"} {
			if _, err := os.Lstat(b.path(rel)); err == nil {
				t.Errorf("%s is still there", rel)
			}
		}
	})
}

// TestPackagesAreLentAsTheyAre: what a command with network installed goes back
// with links and deletions, without its text. A file that the turn wrote in
// there is shown like any other.
func TestPackagesAreLentAsTheyAre(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"node_modules/old/i": "old\n"})
		if _, err := b.online("cd node_modules; rm -r old; mkdir -p a .bin; echo 1 > a/i; ln -s ../a/i .bin/a"); err != nil {
			t.Fatal(err)
		}
		b.run("echo mine > node_modules/a/patch; echo more >> node_modules/a/i")
		all := []string{"node_modules/old", "node_modules/.bin/a", "node_modules/a/patch", "node_modules/a/i"}
		list, err := b.l.Lend(context.Background(), all)
		if err != nil {
			t.Fatal(err)
		}
		for i, wanted := range []bool{true, true, false, false} {
			if x := list[i]; x.Package != wanted || x.Refuse != "" || !wanted && x.Diff == "" {
				t.Errorf("%+v", x)
			}
		}
		out, err := b.online("cat node_modules/.bin/a node_modules/a/patch; ls node_modules; rm node_modules/.bin/a", all...)
		if err != nil {
			t.Fatal(err)
		}
		want(t, "the command's view", out, "1\nmore\nmine\na\n")
		out, _ = b.run("ls -A node_modules | LC_ALL=C sort; ls -A node_modules/.bin; cat node_modules/a/i")
		want(t, "view", out, ".bin\na\n1\nmore\n")
	})
}

// TestOnlyLentFilesAreSeen: everything that waits and was not lent stays out of
// the command's sight.
func TestOnlyLentFilesAreSeen(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a": "real a\n", "b": "real b\n", "d/x": "real x\n", "gone": "g\n", "old/f": "f\n"})
		b.run("echo draft > a; echo draft > b; echo draft > d/x; echo draft > d/new; echo draft > n; rm gone; rm -r old; chmod +x a; echo t > /tmp/t; echo h > ~/h")
		out, err := b.online("cat a; test -x a && echo runs; cat b d/x; ls d gone old n; ls /tmp ~ | grep -v :", "a", "d/new", "gone")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(out, "draft\nruns\nreal b\nreal x\n") || !strings.Contains(out, "d:\nnew\nx\n") || !strings.Contains(out, "cannot access 'gone'") ||
			!strings.Contains(out, "old:\nf\n") || !strings.Contains(out, "cannot access 'n'") || strings.Contains(out, "\nt\n") || strings.Contains(out, "\nh\n") {
			t.Errorf("seen:\n%s", out)
		}
		if out, err = b.online("ls old", "old"); err != nil || !strings.Contains(out, "cannot access") {
			t.Errorf("a lent deletion: %v\n%s", err, out)
		}
		out, _ = b.run("cat a b d/x d/new n; ls")
		want(t, "view after", out, "draft\ndraft\ndraft\ndraft\ndraft\na\nb\nd\nn\n")
	})
}

// TestLentFileChanges: what the command does to a lent file counts, whatever it
// is, and touches no other waiting file.
func TestLentFileChanges(t *testing.T) {
	files := map[string]string{"p": "base\n", "d/a": "a\n", "d/b": "b\n", "other": "o\n"}
	const first = "echo draft > p; echo draft > d/a; mkdir n; echo draft > n/f; echo draft > n/g; echo draft > other"
	for name, c := range map[string]struct {
		line  string
		lend  string
		check string
		view  string
		lost  string
	}{
		"leaves it":            {"cat p >/dev/null", "p", "cat p", "draft\n", ""},
		"changes it":           {"echo net >> p", "p", "cat p", "draft\nnet\n", ""},
		"replaces it":          {"echo net > q; mv q p", "p", "cat p; ls q 2>/dev/null", "net\n", ""},
		"deletes it":           {"rm p", "p", "ls", "d\nn\nother\n", ""},
		"deletes a new one":    {"rm n/f", "n/f", "ls n; cat n/g", "g\ndraft\n", ""},
		"deletes its folder":   {"rm -r n", "n/f", "ls n; cat n/g", "g\ndraft\n", ""},
		"makes it a folder":    {"rm p; mkdir p; echo net > p/x", "p", "cat p/x", "net\n", ""},
		"makes it a link":      {"rm p; ln -s other p", "p", "readlink p; cat other", "other\ndraft\n", ""},
		"back to the project":  {"echo base > p", "p", "cat p", "base\n", ""},
		"new again":            {"rm n/f; echo net > n/f", "n/f", "cat n/f n/g", "net\ndraft\n", ""},
		"makes it executable":  {"chmod +x p", "p", "test -x p; echo $?; cat p", "0\ndraft\n", ""},
		"replaces the folder":  {"rm -r d; mkdir d; echo net > d/n", "d/a", "ls d; cat d/n", "n\nnet\n", ""},
		"folder, not all lent": {"rm -r n; mkdir n; echo net > n/g", "n/f", "cat n/f n/g", "draft\ndraft\n", "n/g"},
		"another draft":        {"echo net >> p; echo net > other", "p", "cat p other", "draft\ndraft\n", "other"},
		"moves the folder":     {"mv d e", "d/a", "cat e/a e/b; ls d", "draft\nb\n", ""},
		"file for a folder":    {"rm -r n; echo net > n", "n/f", "cat n/f n/g", "draft\ndraft\n", "n/g"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, files)
				b.run(first)
				_, err := b.online(c.line, c.lend)
				if wanted := c.lost != ""; errors.Is(err, ErrDrafts) != wanted || !wanted && err != nil {
					t.Fatalf("lost %q: %v", c.lost, err)
				}
				if c.lost != "" {
					want(t, "message", err.Error(), ErrDrafts.Error()+": "+c.lost)
				}
				var out strings.Builder
				_, _ = b.l.Run(context.Background(), Command{Line: "(" + c.check + ") 2>/dev/null", Out: &out})
				want(t, "view", out.String(), c.view)
				want(t, "project", b.read("p")+b.read("d/a")+b.read("other"), "base\na\no\n")
			})
		})
	}
}

// TestLentVersionIsTheOneSeen: between the question and the command anything can
// change. Then nothing runs.
func TestLentVersionIsTheOneSeen(t *testing.T) {
	for name, change := range map[string]func(b *box){
		"content":       func(b *box) { b.run("echo evil >> p") },
		"same size":     func(b *box) { b.run("echo drafT > p") },
		"mode":          func(b *box) { b.run("chmod +x p") },
		"deleted":       func(b *box) { b.run("rm p") },
		"link":          func(b *box) { b.run("rm p; ln -s q p") },
		"folder":        func(b *box) { b.run("rm p; mkdir p") },
		"file tool":     func(b *box) { b.stage("p", "evil\n") },
		"undone":        func(b *box) { b.run("echo base > p") },
		"user's edit":   func(b *box) { put(b.t, b.path("p"), "mine\n") },
		"user's delete": func(b *box) { _ = os.Remove(b.path("p")) },
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"p": "base\n", "q": "q\n"})
				b.run("echo draft > p")
				seen := b.lend("p")
				change(b)
				_, err := b.l.Run(context.Background(), Command{Line: "echo ran > ran", Network: true, Lend: seen})
				if !errors.Is(err, ErrMoved) {
					t.Fatalf("%v", err)
				}
				if _, code := b.run("ls ran"); code == 0 {
					t.Error("the command ran")
				}
			})
		})
	}
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"p": "base\n"})
		b.run("echo draft > p")
		for _, lend := range []map[string]string{{"p": ""}, {"nothing": "x"}, {"../p": "x"}, {".git/config": "x"}, {"p": "folder gone"}} {
			if _, err := b.l.Run(context.Background(), Command{Line: "true", Network: true, Lend: lend}); !errors.Is(err, ErrMoved) {
				t.Errorf("%v: %v", lend, err)
			}
		}
	})
}

// TestLentFileKeepsConflicts: the user edits the file while the command runs, or
// after it. Their text is never overwritten.
func TestLentFileKeepsConflicts(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"p": "base\n"})
		b.run("echo draft > p")
		edit := &signal{word: "ready", then: func() { put(t, b.path("p"), "mine\n") }}
		if _, err := b.l.Run(context.Background(), Command{Line: "echo net >> p; echo ready; sleep 0.3", Network: true, Lend: b.lend("p"), Out: edit}); err != nil {
			t.Fatal(err)
		}
		if p := b.preview(); len(p.Conflicts) != 1 || len(p.Offers) != 0 {
			t.Errorf("conflicts %v, offers %v", p.Conflicts, p.Offers)
		}
		want(t, "project", b.read("p"), "mine\n")
	})
}

// TestWhatCannotBeLent: the question must show all of it.
func TestWhatCannotBeLent(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"real": "r\n", "moved": "m\n"})
		b.run(`ln -s real link; mkfifo pipe; printf 'a\0b' > binary; echo x > "$(printf 'a\342\200\256b')"; echo x > back; rm back; printf same > same; echo r > real; mkdir dir; echo x > dir/f; echo draft > moved`)
		put(t, b.path("moved"), "mine\n")
		for rel, why := range map[string]string{
			"link": "a link cannot be given", "pipe": "a pipe", "binary": "the question cannot show all of it", "a\u202eb": reasonName, "back": "does not wait",
			"real": "does not differ", "dir": "folder", "moved": reasonConflict, "none": "does not wait", ".git/config": reasonGit, "../x": reasonGit, ".": reasonGit, "/etc/passwd": reasonGit,
		} {
			list, err := b.l.Lend(context.Background(), []string{rel})
			if err != nil || len(list) != 1 || !strings.Contains(list[0].Refuse, why) || list[0].Approval != "" {
				t.Errorf("%s: %+v %v, want %q", VisibleName(rel), list, err, why)
			}
		}
	})
}

// TestWrittenOnline: only what a command with network wrote counts, and only
// where it wrote it.
func TestWrittenOnline(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"keep": "k\n"})
		b.run("mkdir evil; echo evil > evil/lock; echo evil > early; echo draft > given; echo draft > left")
		time.Sleep(20 * time.Millisecond)
		if _, err := b.online("echo net > lock; mkdir -p new/sub; echo net > new/lock; printf 'a\\0b' > bin; echo net >> given", "given", "left"); err != nil {
			t.Fatal(err)
		}
		b.stage("tool", "text\n")
		b.run("echo off > late; mv new old; mv evil new; cp lock copy; echo more >> given; touch -r lock late")
		for rel, wanted := range map[string]bool{"lock": true, "old/lock": false, "bin": true, "new/lock": false, "early": false, "late": false, "copy": false, "given": false, "left": false, "tool": false} {
			list, err := b.l.Lend(context.Background(), []string{rel})
			if err != nil || list[0].Refuse != "" || list[0].Online != wanted {
				t.Errorf("%s: %+v %v, want online %v", rel, list, err, wanted)
			}
		}
	})
}

// TestLendAfterTrouble: a timeout keeps the command's files, a cancel ends the
// layer, and a failed command is no reason to lose anything.
func TestLendAfterTrouble(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"p": "base\n"})
		b.run("echo draft > p; echo draft > q")
		late := newDeadline()
		written := &signal{word: "written", then: late.expire}
		if _, err := b.l.Run(late, Command{Line: "echo net >> p; echo written; sleep 20", Network: true, Lend: b.lend("p"), Out: written}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		if o, err := b.l.Run(context.Background(), Command{Line: "echo more >> p; exit 3", Network: true, Lend: b.lend("p")}); err != nil || o.ExitCode != 3 {
			t.Fatal(o, err)
		}
		out, _ := b.run("cat p q")
		want(t, "view", out, "draft\nnet\nmore\ndraft\n")
		if _, err := b.l.Run(context.Background(), Command{Line: "echo ro > p", Network: true, ReadOnly: true, Lend: b.lend("p")}); err != nil {
			t.Fatal(err)
		}
		out, _ = b.run("cat p")
		want(t, "after a look", out, "draft\nnet\nmore\n")
		seen := b.lend("p")
		cancelled, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(200 * time.Millisecond); cancel() }()
		if _, err := b.l.Run(cancelled, Command{Line: "echo late >> p; sleep 20", Network: true, Lend: seen}); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if _, err := b.l.Lend(context.Background(), []string{"p"}); !errors.Is(err, ErrLayerGone) {
			t.Errorf("after a cancel: %v", err)
		}
		want(t, "project", b.read("p"), "base\n")
	})
}

// TestLookWithLentFileChangesNothing: evidence about the waiting files stays
// valid when a command with network only read them.
func TestLookWithLentFileChangesNothing(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"p": "base\n"})
		b.run("echo draft > p")
		_, before := b.changed()
		if _, err := b.online("cat p", "p"); err != nil {
			t.Fatal(err)
		}
		if _, after := b.changed(); after != before {
			t.Error("the mark changed")
		}
	})
}

// TestUserEditsAreNoBase: a command stages a file, a folder or a deletion, the
// user then edits the project there, and any later command runs. The question
// must not offer to undo that edit.
func TestUserEditsAreNoBase(t *testing.T) {
	online := func(line string) func(*box) {
		return func(b *box) {
			if _, err := b.online(line); err != nil {
				b.t.Fatal(err)
			}
		}
	}
	offline := func(line string) func(*box) { return func(b *box) { b.run(line) } }
	for name, c := range map[string]struct {
		first, then func(*box)
		edited      string
	}{
		"written again":          {offline("sed -i s/nothing/x/ f"), offline("echo x > other"), "f"},
		"written again, chmod":   {offline("cat f > t; mv t f"), offline("chmod +x f"), "f"},
		"written again online":   {online("sed -i s/nothing/x/ f"), offline("echo x > other"), "f"},
		"new file in a new one":  {offline("rm -r gen; mkdir gen; echo n > gen/n"), offline("echo x > other"), "gen/users"},
		"new file in no folder":  {offline("rm -r gen"), offline("echo x > other"), "gen/users"},
		"replaced online":        {online("rm -r gen; mkdir gen; echo n > gen/n"), offline("echo x > other"), "gen/users"},
		"deleted, made again":    {offline("rm -r gen"), offline("mkdir gen; echo n > gen/n"), "gen/a"},
		"deleted, filled online": {offline("rm -r gen"), online("mkdir -p gen; echo n > gen/n"), "gen/a"},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"f": "v1\n", "gen/a": "a\n"})
				c.first(b)
				time.Sleep(20 * time.Millisecond)
				put(t, b.path(c.edited), "mine\n")
				time.Sleep(20 * time.Millisecond)
				c.then(b)
				p := b.preview()
				for _, o := range p.Offers {
					if o.Path == c.edited {
						t.Errorf("offered: %s", o.Diff)
					}
				}
				if len(p.Conflicts) == 0 {
					b.keepAll(b.all(p))
				}
				want(t, "the project's", b.read(c.edited), "mine\n")
			})
		})
	}
}

// TestNoFalseConflict: an edit that the command did see is no conflict.
func TestNoFalseConflict(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"f": "v1\n", "g": "v1\n"})
		b.run("true")
		put(t, b.path("f"), "mine\n")
		put(t, b.path("g"), "mine\n")
		time.Sleep(20 * time.Millisecond)
		b.run("sed -i s/nothing/x/ f")
		if _, err := b.online("sed -i s/nothing/x/ g"); err != nil {
			t.Fatal(err)
		}
		b.run("echo more >> f; echo more >> g")
		p := b.preview()
		if len(p.Conflicts) != 0 || offers(p) != "f g" {
			t.Errorf("conflicts %q, offers %s", p.Conflicts, offers(p))
		}
	})
}

// TestDraftsStayWork: what the turn wrote or deleted is no download, also when a
// command with network wrote the same, or a new file next to it.
func TestDraftsStayWork(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"vendor/p/a": "patch\n"})
		b.run("echo port=1 > conf; rm -r vendor/p")
		if _, err := b.online("echo port=1 > conf; mkdir -p vendor/p; echo net > vendor/p/new; ln -s v1 current"); err != nil {
			t.Fatal(err)
		}
		c, err := b.l.Changed(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, w := range c.List {
			got[w.Path] = fmt.Sprint(w.Online, w.Fetched)
		}
		for rel, wanted := range map[string]string{"conf": "false false", "vendor/p/a": "false false", "vendor/p/new": "true true", "current": "true true"} {
			if got[rel] != wanted {
				t.Errorf("%s: online, fetched %q, want %q", rel, got[rel], wanted)
			}
		}
		if _, err := b.online("echo port=2 > conf"); !errors.Is(err, ErrDrafts) {
			t.Errorf("the draft was replaced: %v", err)
		}
	})
}

// TestLargePackage: a program of 17 MiB in a package is lent like the rest.
func TestLargePackage(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		if _, err := b.online("mkdir -p node_modules/swc; truncate -s 17M node_modules/swc/bin; chmod 755 node_modules/swc/bin"); err != nil {
			t.Fatal(err)
		}
		out, err := b.online("stat -c '%s %a' node_modules/swc/bin", "node_modules/swc/bin")
		if err != nil {
			t.Fatal(err)
		}
		want(t, "size and mode", out, "17825792 755\n")
	})
}

// TestDeletedFolderOfTheUser: a command deletes a folder that came into the
// project during the turn. What it saw in there is a deletion, and what the user
// adds after that is not.
func TestDeletedFolderOfTheUser(t *testing.T) {
	for name, run := range map[string]func(*box, string){
		"offline": func(b *box, line string) { b.run(line) },
		"online": func(b *box, line string) {
			if _, err := b.online(line); err != nil {
				b.t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"n/old": "old\n"})
				b.run("echo 1 > one") // the index is made here
				put(t, b.path("n/new"), "new\n")
				put(t, b.path("n/old"), "edited\n")
				time.Sleep(20 * time.Millisecond)
				run(b, "cat n/new; rm -r n")
				time.Sleep(20 * time.Millisecond)
				put(t, b.path("n/later"), "later\n")
				b.run("echo 2 > two")
				p := b.preview()
				if offers(p) != "n/new n/old one two" || len(p.Conflicts) != 0 {
					t.Errorf("offers %q, conflicts %q", offers(p), p.Conflicts)
				}
				b.keepAll(b.all(p))
				want(t, "the project's", b.read("n/new")+b.read("n/old")+b.read("n/later"), "later\n")
			})
		})
	}
}

// TestDeletionsOfADownload: a command with network deletes a folder of packages.
// When the folder comes back, what is missing in it is still that command's work.
func TestDeletionsOfADownload(t *testing.T) {
	const again = "mkdir vendor/p; echo n > vendor/p/n"
	for name, second := range map[string]func(*box) error{
		"online":  func(b *box) error { _, err := b.online(again); return err },
		"offline": func(b *box) error { b.run(again); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			onEachParallel(t, func(t *testing.T, e *engine) {
				b := newBox(t, e, map[string]string{"vendor/p/a": "a\n", "vendor/q/a": "a\n"})
				b.run("rm -r vendor/q")
				if _, err := b.online("rm -r vendor/p"); err != nil {
					t.Fatal(err)
				}
				if err := second(b); err != nil {
					t.Fatal(err)
				}
				b.run("mkdir vendor/q; echo n > vendor/q/n")
				list, err := b.l.Lend(context.Background(), []string{"vendor/p/a", "vendor/q/a"})
				if err != nil {
					t.Fatal(err)
				}
				if !list[0].Online || !list[0].Package || list[1].Online {
					t.Errorf("%+v", list)
				}
			})
		})
	}
}
