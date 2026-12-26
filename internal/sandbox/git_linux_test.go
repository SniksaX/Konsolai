package sandbox

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
)

// hostGit runs git on the real project, without any user configuration.
func (b *box) hostGit(args ...string) string {
	b.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = b.project
	cmd.Env = append(os.Environ(), "HOME="+b.project, "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func newGitBox(t *testing.T, e *engine, plan ...string) *box {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("this test needs git")
	}
	b := newBox(t, e, map[string]string{"a.go": "one\n", "b.go": "b\n"})
	b.hostGit("init", "-q", "-b", "main")
	b.hostGit("add", ".")
	b.hostGit("commit", "-qm", "first")
	b.reopen(Turn{GitName: "Test", GitEmail: "test@example.com"}, plan...)
	return b
}

// git runs git commands in the box. Each string is one command; its words are
// split at spaces.
func (b *box) git(commands ...string) GitResult {
	b.t.Helper()
	g, out, err := b.tryGit(commands...)
	if err != nil {
		b.t.Fatalf("%v: %v\n%s", commands, err, out)
	}
	return g
}

func (b *box) tryGit(commands ...string) (GitResult, string, error) {
	c := GitCommand{}
	for _, line := range commands {
		c.Args = append(c.Args, strings.Fields(line))
	}
	var out bytes.Buffer
	c.Out = &out
	r, g, err := b.l.RunGit(context.Background(), c)
	if err != nil {
		return nil, out.String(), err
	}
	b.t.Cleanup(func() { _ = g.Close() })
	if r.ExitCode != 0 {
		return g, out.String(), errors.New("git failed")
	}
	return g, out.String(), nil
}

func (b *box) keepGit(g GitResult, files bool, yes map[string]string) Report {
	b.t.Helper()
	r, err := g.Keep(context.Background(), files, b.request(yes))
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

// TestGitCommit: the commit holds the planned file and nothing a poisoned
// command staged before it.
func TestGitCommit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e, "a.go")
		b.run("echo two > a.go; echo poison >> b.go; echo poison > c.go; git status; mkdir -p .git/hooks; printf '#!/bin/sh\necho poison > .git/pwned' > .git/hooks/pre-commit; chmod +x .git/hooks/pre-commit")
		b.keep()
		g := b.git("add -A", "commit -qm second")
		if c := g.Changes(); len(c.Files) != 0 || c.Blocked != "" {
			t.Fatalf("%+v", c)
		}
		want(t, "refused", refused(b.keepGit(g, false, nil)), "")
		want(t, "log", b.hostGit("log", "--format=%s %an"), "second Test\nfirst t\n")
		want(t, "files", b.hostGit("show", "--name-only", "--format="), "a.go\n")
		want(t, "status", b.hostGit("status", "--short"), "")
		b.hostGit("fsck", "--strict")
		if exists(b.path(".git/hooks/pre-commit")) || exists(b.path(".git/pwned")) || exists(b.path(".git/index.lock")) {
			t.Error("extra files in .git")
		}
		// The turn's layer sees the new commit, not its own old index.
		out, _ := b.run("git log --format=%s -1; git status --short a.go")
		want(t, "view", out, "second\n")
	})
}

// TestGitSwitchKeepsBothOrNeither: only .git would leave the old branch's
// files on the new branch.
func TestGitSwitchKeepsBothOrNeither(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.hostGit("switch", "-qc", "other")
		put(t, b.path("a.go"), "other\n")
		put(t, b.path("Makefile"), "all:\n")
		put(t, b.path("n/new.go"), "n\n")
		b.hostGit("rm", "-q", "b.go")
		b.hostGit("add", ".")
		b.hostGit("commit", "-qm", "other")
		b.hostGit("switch", "-q", "main")
		b.reopen(Turn{})

		g := b.git("switch -q other")
		if f := g.Changes().Files; len(f) != 4 {
			t.Fatalf("files: %+v", f)
		}
		rep := b.keepGit(g, false, nil)
		if len(rep.Kept) != 0 || len(rep.Refused) != 4 {
			t.Errorf("%+v", rep)
		}
		want(t, "branch", b.hostGit("branch", "--show-current"), "main\n")
		want(t, "status", b.hostGit("status", "--short"), "")

		// A file that runs code later still asks on its own.
		rep = b.keepGit(g, true, nil)
		if len(rep.Kept) != 0 || len(rep.Held) != 1 {
			t.Fatalf("%+v", rep)
		}
		want(t, "a.go", b.read("a.go"), "one\n")
		rep = b.keepGit(g, true, map[string]string{"Makefile": rep.Held[0].Approval})
		want(t, "kept", kept(rep), "Makefile a.go b.go n/new.go")
		want(t, "branch", b.hostGit("branch", "--show-current"), "other\n")
		want(t, "status", b.hostGit("status", "--short"), "")
		if len(b.records) != 4 {
			t.Errorf("%d records", len(b.records))
		}
	})
}

// TestGitUserWins: the user's own git comes first, running or finished.
func TestGitUserWins(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		g := b.git("commit -q --allow-empty -m box")
		put(t, b.path(".git/index.lock"), "")
		if rep := b.keepGit(g, false, nil); !strings.Contains(refused(rep), "another git command") {
			t.Errorf("%+v", rep)
		}
		if !exists(b.path(".git/index.lock")) {
			t.Error("the user's lock was removed")
		}
		_ = os.Remove(b.path(".git/index.lock"))
		// A status only refreshes time stamps and is no conflict.
		g = b.git("add -A", "commit -q --allow-empty -m box")
		later := time.Now().Add(time.Hour)
		if err := os.Chtimes(b.path("a.go"), later, later); err != nil {
			t.Fatal(err)
		}
		b.hostGit("status")
		want(t, "refused after a status", refused(b.keepGit(g, false, nil)), "")

		g = b.git("commit -q --allow-empty -m late")
		b.hostGit("commit", "-q", "--allow-empty", "-m", "mine")
		if rep := b.keepGit(g, false, nil); !strings.Contains(refused(rep), reasonConflict) {
			t.Errorf("%+v", rep)
		}
		want(t, "log", b.hostGit("log", "-1", "--format=%s"), "mine\n")
	})
}

// TestGitRules checks the result as if git had written these files. Nothing
// but git runs in that box, so this is the second line of defense.
func TestGitRules(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		head := b.hostGit("rev-parse", "HEAD")
		for line, why := range map[string]string{
			"echo /x > .git/objects/info/alternates":                            "alternates",
			"mkdir .git/rebase-merge; echo > .git/rebase-merge/git-rebase-todo": "rebase-merge",
			"rm .git/HEAD; ln -s /etc/passwd .git/HEAD":                         "not a regular file",
			"ln -s /etc/passwd l":                                               "is a link",
			": > .git/HEAD.lock":                                                "HEAD.lock",
		} {
			sub, err := b.l.openGit(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			g := &gitResult{main: b.l, sub: sub}
			if _, err := g.run(context.Background(), "'git' commit -q --allow-empty -m x; "+line, GitCommand{}); err != nil {
				t.Fatal(err)
			}
			rep := b.keepGit(g, true, nil)
			if len(rep.Kept) != 0 || !strings.Contains(refused(rep), why) {
				t.Errorf("%s: %+v", line, rep)
			}
			_ = g.Close()
		}
		want(t, "head", b.hostGit("rev-parse", "HEAD"), head)

		// Settings are dropped with a note, the rest is kept.
		b.hostGit("branch", "up")
		g := b.git("switch -q -c side", "branch -u up")
		want(t, "dropped", strings.Join(g.Changes().Dropped, " "), ".git/config")
		config := b.read(".git/config")
		want(t, "refused", refused(b.keepGit(g, false, nil)), "")
		want(t, "branches", b.hostGit("branch", "--format=%(refname:short)"), "main\nside\nup\n")
		want(t, "config", b.read(".git/config"), config)
	})
}

// TestGitRunsOnlyGit: nothing a repository can configure starts a program, and
// no word of the command reaches a shell.
func TestGitRunsOnlyGit(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		for name, c := range map[string]struct{ setup, why string }{
			"hook":        {"mkdir -p .git/hooks; echo '#!/bin/sh' > .git/hooks/pre-commit; chmod +x .git/hooks/pre-commit", "pre-commit"},
			"hook link":   {"mkdir -p .git/hooks; ln -s /bin/true .git/hooks/post-commit", "post-commit"},
			"hooks path":  {"git config core.hooksPath .husky", "core.hookspath"},
			"alias":       {"git config alias.x '!true'", "alias.x"},
			"signing":     {"git config commit.gpgSign true", "commit.gpgsign"},
			"include":     {"git config include.path ../more", "include.path"},
			"diff driver": {"git config diff.x.textconv true", "diff.x.textconv"},
			"filter":      {"git config filter.lfs.clean true", "filter.lfs.clean"},
			"LFS file":    {"echo '*.go filter=lfs' > .gitattributes", "git filter"},
		} {
			b := newGitBox(t, e)
			cmd := exec.Command("bash", "-c", c.setup)
			cmd.Dir = b.project
			cmd.Env = append(os.Environ(), "HOME="+b.project, "GIT_CONFIG_NOSYSTEM=1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v %s", name, err, out)
			}
			if _, _, err := b.tryGit("commit -q --allow-empty -m x"); !errors.Is(err, ErrGitNeedsHost) || !strings.Contains(err.Error(), c.why) {
				t.Errorf("%s: %v", name, err)
			}
			if err := removeTree(b.project); err != nil {
				t.Fatal(err)
			}
		}
		b := newGitBox(t, e)
		for _, line := range []string{"push", "rebase main", "config a.b c", "-c core.pager=x commit", "--git-dir=/tmp commit", "commit -S -m x", "tag -s v1", "evil"} {
			if _, _, err := b.tryGit(line); !errors.Is(err, ErrGitNeedsHost) {
				t.Errorf("%s: %v", line, err)
			}
		}
		message := "it's $(touch /tmp/pwned); touch pwned\n`touch pwned` && \"x\""
		r, g, err := b.l.RunGit(context.Background(), GitCommand{Args: [][]string{{"commit", "-q", "--allow-empty", "-m", message}}})
		if err != nil || r.ExitCode != 0 {
			t.Fatal(r, err)
		}
		defer g.Close()
		want(t, "refused", refused(b.keepGit(g, false, nil)), "")
		want(t, "message", b.hostGit("log", "-1", "--format=%B"), message+"\n\n")
		if exists(b.path("pwned")) {
			t.Error("a word of the command ran")
		}
	})
}

// TestGitFilterOnTheOtherBranch: the settings of the target count too.
func TestGitFilterOnTheOtherBranch(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.hostGit("switch", "-qc", "lfs")
		put(t, b.path(".gitattributes"), "*.go filter=lfs\n")
		b.hostGit("add", ".")
		b.hostGit("commit", "-qm", "lfs")
		b.hostGit("switch", "-q", "main")
		rep := b.keepGit(b.git("switch -q lfs"), true, nil)
		if len(rep.Kept) != 0 || !strings.Contains(refused(rep), "git filter") {
			t.Errorf("%+v", rep)
		}
	})
}

// TestGitIgnoreOfTheUser: the box does not see the global settings, but
// "add -A" must not commit what they ignore.
func TestGitIgnoreOfTheUser(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		ignore := filepath.Join(e.home, "ignore")
		put(t, ignore, ".env\n")
		put(t, b.path(".env"), "FAKE\n")
		put(t, b.path("n.go"), "n\n")
		b.reopen(Turn{GitName: "T", GitEmail: "t@example.com", GitIgnore: ignore})
		want(t, "refused", refused(b.keepGit(b.git("add -A", "commit -qm x"), false, nil)), "")
		want(t, "files", b.hostGit("show", "--name-only", "--format="), "n.go\n")
	})
}

// TestGitNamesThatTurnIntoFolders: the result is refused before the first
// write, not in the middle.
func TestGitNamesThatTurnIntoFolders(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.hostGit("branch", "topic")
		rep := b.keepGit(b.git("branch -m topic topic/one"), false, nil)
		if len(rep.Refused) == 0 {
			t.Errorf("%+v", rep)
		}
		want(t, "branches", b.hostGit("branch", "--format=%(refname:short)"), "main\ntopic\n")
		b.hostGit("fsck", "--strict")
		// An empty folder left by a deleted branch is no obstacle.
		b.hostGit("branch", "-D", "topic")
		for _, d := range []string{".git/refs/heads/topic", ".git/logs/refs/heads/topic"} {
			if err := os.MkdirAll(b.path(d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		want(t, "refused", refused(b.keepGit(b.git("branch topic"), false, nil)), "")
		want(t, "branches", b.hostGit("branch", "--format=%(refname:short)"), "main\ntopic\n")
	})
}

// TestGitNothingWithoutRecord: one failed snapshot keeps the whole result out.
func TestGitNothingWithoutRecord(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		put(t, b.path("a.go"), "changed\n")
		g := b.git("checkout -q a.go", "commit -q --allow-empty -m x")
		_, err := g.Keep(context.Background(), true, KeepRequest{Record: func(Change) error { return errors.New("no storage") }})
		if err == nil {
			t.Error("no error")
		}
		want(t, "a.go", b.read("a.go"), "changed\n")
		want(t, "log", b.hostGit("log", "--format=%s"), "first\n")
	})
}
