package sandbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

const madeUpToken = "tok3nMadeUp0123456789"

// spill prints every file below the project, also in base64, and what git says
// about its settings and its history.
const spill = `find . -type f -exec cat {} + ; find . -type f -exec base64 -w0 {} + ; git config --list --show-origin; git remote -v; git reflog --all; git log -g --format=%gs`

// noToken fails when text holds the token, plain or in base64.
func noToken(t testing.TB, what, text string) {
	t.Helper()
	found := strings.Contains(text, madeUpToken)
	for i := range 3 {
		enc := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", i) + madeUpToken))
		found = found || strings.Contains(text, enc[4:len(enc)-4])
	}
	if found {
		t.Errorf("%s shows the token", what)
	}
}

func tokenConfig() string {
	addr := "https://user:" + madeUpToken + "@example.com/x.git"
	return "[remote \"origin\"]\n\turl = " + addr + "\n[http \"https://example.com/\"]\n\textraheader = AUTHORIZATION: basic " + madeUpToken +
		"\n[credential]\n\thelper = \"!f() { echo password=" + madeUpToken + "; }; f\"\n; " + madeUpToken + "\n"
}

func add(t testing.TB, p, text string) {
	t.Helper()
	put(t, p, get(p)+text)
}

func TestNoTokenOfGitInTheBox(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		// A submodule, a linked worktree, a nested clone and a bare repository.
		other := filepath.Join(e.home, "lib")
		put(t, filepath.Join(other, "lib.txt"), "lib\n")
		for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-qm", "lib"}} {
			b.hostGit(append([]string{"-C", other}, args...)...)
		}
		b.hostGit("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", other, "lib")
		b.hostGit("commit", "-qm", "lib")
		b.hostGit("worktree", "add", "-q", "-b", "side", "side")
		b.hostGit("clone", "-q", other, "deep/er/clone")
		b.hostGit("clone", "-q", "--bare", other, "deep/bare")
		b.hostGit("config", "extensions.worktreeConfig", "true")
		b.hostGit("config", "http.version", "HTTP/1.1")
		line := strings.Repeat("0", 40) + " " + strings.TrimSpace(b.hostGit("rev-parse", "HEAD")) + " t <t@example.com> 1700000000 +0000\tpull https://" + madeUpToken + "@example.com/x.git main: Fast-forward\n"
		for _, dir := range []string{".git", ".git/modules/lib", "deep/er/clone/.git", "deep/bare", ".git/worktrees/side"} {
			if dir != ".git/worktrees/side" {
				add(t, b.path(dir+"/config"), tokenConfig())
				put(t, b.path(dir+"/config.bak"), tokenConfig())
			}
			put(t, b.path(dir+"/config.worktree"), tokenConfig())
			add(t, b.path(dir+"/logs/HEAD"), line)
			put(t, b.path(dir+"/FETCH_HEAD"), strings.Repeat("0", 40)+"\t\tbranch 'main' of https://example.com/x?token="+madeUpToken+"\n")
		}
		add(t, b.path(".git/logs/refs/heads/main"), line)
		put(t, b.path(".git/remotes/old"), "URL: https://user:"+madeUpToken+"@example.com/x.git\n")
		put(t, b.path(".git/objects/info/http-alternates"), "https://user:"+madeUpToken+"@example.com/x.git/objects\n")
		before := get(b.path(".git/config"))
		b.reopen(Turn{})

		out, _ := b.run(spill)
		noToken(t, "the box", out)
		if !strings.Contains(out, "pull https://example.com main: Fast-forward") {
			t.Error("the history is gone, not cleaned")
		}
		for _, line := range []string{
			"git status --short && git log --oneline && git diff HEAD~1 --stat && git submodule status", "cd lib && git status && git log --oneline",
			"cd side && git status && git log --oneline", "cd deep/er/clone && git status", "git -C deep/bare log --oneline", "git config core.hooksPath .husky && git config core.hooksPath",
		} {
			out, code := b.run(line)
			if code != 0 || strings.Contains(out, "fatal") {
				t.Errorf("%s: exit %d\n%s", line, code, out)
			}
		}

		// The user changes the settings, and gets another repository.
		add(t, b.path("deep/er/clone/.git/config"), "[x]\n\ty = "+madeUpToken+"\n")
		b.hostGit("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", "--name", "two", other, "two")
		add(t, b.path(".git/modules/two/config"), tokenConfig())
		out, _ = b.run(spill)
		noToken(t, "the next command", out)
		if get(b.path(".git/config")) == before+"x" || !strings.HasPrefix(get(b.path(".git/config")), before) {
			t.Error("the project's own settings changed")
		}

		// A check of the result and a command with network see no more.
		var buf bytes.Buffer
		if _, _, err := b.l.Recheck(context.Background(), Check{Line: spill, Out: &buf}); err != nil {
			t.Fatal(err)
		}
		noToken(t, "a check", buf.String())
		out, _ = b.runCmd(Command{Line: spill, Network: true})
		noToken(t, "a command with network", out)
		out, _ = b.run(spill)
		noToken(t, "a command after that", out)
	})
}

func TestCleanedFilesAreNeverKept(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.hostGit("init", "-q", "--bare", "fixture")
		add(t, b.path("fixture/config"), tokenConfig())
		b.reopen(Turn{}, "fixture/config")
		b.run("echo '[a]' >> fixture/config; echo '[a]' >> .git/config")
		r := b.keep()
		if kept(r) != "" || !strings.Contains(refused(r), "fixture/config") {
			t.Errorf("kept %q, refused %q", kept(r), refused(r))
		}
		if !strings.Contains(b.read("fixture/config"), madeUpToken) || strings.Contains(b.read(".git/config"), "[a]") {
			t.Error("the settings of the user changed")
		}
	})
}

func TestSha256RepositoryInTheBox(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.txt": "a\n"})
		b.hostGit("init", "-q", "-b", "main", "--object-format=sha256")
		add(t, b.path(".git/config"), tokenConfig())
		b.hostGit("add", ".")
		b.hostGit("commit", "-qm", "first")
		b.reopen(Turn{GitName: "Test", GitEmail: "test@example.com"})
		out, code := b.run("git log --format=%H && git status --short && cat .git/config")
		if head, _, _ := strings.Cut(out, "\n"); code != 0 || len(head) != 64 {
			t.Errorf("exit %d: %s", code, out)
		}
		noToken(t, "the box", out)
	})
}

func TestGoBuildAsksGitForTheVersion(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not installed")
	}
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"go.mod": "module example.com/app\n\ngo 1.21\n", "main.go": "package main\n\nfunc main() {}\n"})
		b.hostGit("init", "-q", "-b", "main")
		add(t, b.path(".git/config"), tokenConfig())
		b.hostGit("add", ".")
		b.hostGit("commit", "-qm", "first")
		head := strings.TrimSpace(b.hostGit("rev-parse", "HEAD"))
		b.reopen(Turn{})
		out, code := b.run("go build -buildvcs=true -o /tmp/app . && go version -m /tmp/app")
		if code != 0 || !strings.Contains(out, "vcs.revision="+head) || !strings.Contains(out, "vcs.modified=false") {
			t.Errorf("exit %d: %s", code, out)
		}
	})
}

func TestGitAloneShowsNoSettings(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		b.hostGit("remote", "add", "origin", "https://user:"+madeUpToken+"@example.com/x.git")
		if err := os.Symlink(".git/config", b.path("notes")); err != nil {
			t.Fatal(err)
		}
		put(t, b.path("a.go"), "two\n")
		for _, args := range [][]string{
			{"commit", "-a", "-F", ".git/config"}, {"commit", "-aF.git/config"}, {"commit", "-a", "--file=.git/config"}, {"commit", "-a", "-F", "notes"},
			{"add", "--pathspec-from-file=.git/config"}, {"tag", "x", "-F", ".git/logs/HEAD"}, {"commit", "-a", "-t", b.path(".git/config")},
		} {
			var out bytes.Buffer
			_, g, err := b.l.RunGit(context.Background(), GitCommand{Args: [][]string{args}, Out: &out})
			if g != nil {
				_ = g.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "may not use a file of the git folder") {
				t.Errorf("%v ran: %v", args, err)
			}
			noToken(t, strings.Join(args, " "), out.String())
		}
		r := b.keepGit(b.git("add a.go", "commit -m second"), true, nil)
		if len(r.Refused) > 0 || !strings.Contains(b.hostGit("log", "--oneline"), "second") || !strings.Contains(b.hostGit("remote", "-v"), madeUpToken) {
			t.Errorf("the commit did not work: %s", refused(r))
		}
		b.hostGit("config", "filter.x.https://user:"+madeUpToken+"@example.com/.smudge", "cat")
		_, _, err := b.tryGit("add a.go")
		if !errors.Is(err, ErrGitNeedsHost) {
			t.Errorf("a filter in the settings: %v", err)
		} else {
			noToken(t, "the reason", err.Error())
		}
	})
}

// gitServer serves one bare repository to who sends the token.
func gitServer(t *testing.T) (dir, url string) {
	t.Helper()
	root := tempDir(t)
	run := func(args ...string) {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	dir = filepath.Join(root, "x.git")
	run("init", "-q", "--bare", "-b", "main", dir)
	run("-C", dir, "config", "http.receivepack", "true")
	h := &cgi.Handler{Path: systemTool("git"), Args: []string{"http-backend"}, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pass, _ := r.BasicAuth(); pass != madeUpToken {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return dir, strings.Replace(srv.URL, "http://", "http://user:"+madeUpToken+"@", 1) + "/x.git"
}

func TestRemoteGitUsesTheRealSettings(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		server, url := gitServer(t)
		b.hostGit("remote", "add", "origin", url)
		b.hostGit("push", "-q", "-u", "origin", "main")
		b.reopen(Turn{GitName: "Test", GitEmail: "test@example.com"})
		remote := func(line string) (string, int) {
			t.Helper()
			git, ok := safety.PlainGit(line)
			if !ok || !safety.RemoteGit(git) {
				t.Fatalf("%s is no plain remote command", line)
			}
			out, code := b.runCmd(Command{Line: line, Network: true, Git: git})
			noToken(t, line, out)
			seen, _ := b.run(spill)
			noToken(t, "a command after "+line, seen)
			return out, code
		}
		for _, line := range []string{"git fetch origin", "git ls-remote origin", "git pull origin main", "git push -u origin main:other"} {
			if out, code := remote(line); code != 0 {
				t.Errorf("%s: exit %d\n%s", line, code, out)
			}
		}
		if out, err := exec.Command("git", "-C", server, "branch").CombinedOutput(); err != nil || !strings.Contains(string(out), "other") {
			t.Errorf("the push did not arrive: %v %s", err, out)
		}
		// Without the server, git prints the address in its error.
		b.hostGit("remote", "set-url", "origin", "http://user:"+madeUpToken+"@127.0.0.1:1/x.git")
		if out, code := remote("git fetch origin"); code == 0 || !strings.Contains(out, "127.0.0.1:1") {
			t.Errorf("exit %d: %s", code, out)
		}
		// A hook would see the settings, so a push that has one goes to the user.
		put(t, b.path(".git/hooks/pre-push"), "#!/bin/sh\ncat .git/config\n")
		if err := os.Chmod(b.path(".git/hooks/pre-push"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := b.l.Run(context.Background(), Command{Line: "git push", Network: true, Git: [][]string{{"push"}}})
		if !errors.Is(err, ErrGitNeedsHost) {
			t.Errorf("a push with a hook: %v", err)
		}
		// The same command in a shell sees the cleaned settings.
		out, code := b.runCmd(Command{Line: "git fetch origin; cat .git/config", Network: true})
		if !strings.Contains(out, "does not appear to be a git repository") {
			t.Errorf("exit %d: %s", code, out)
		}
		noToken(t, "a shell", out)
	})
}

func TestFindGitFolders(t *testing.T) {
	root := tempDir(t)
	for _, p := range []string{".git/HEAD", ".git/modules/a/HEAD", "x/y/.git/HEAD", "bare/HEAD", "bare/objects/x", "bare/refs/x", "node_modules/p/.git/config", "src/HEAD", "file/.git"} {
		put(t, filepath.Join(root, p), "")
	}
	if got, want := findGitFolders(root), []string{".git", "bare", "node_modules/p/.git", "x/y/.git"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestSealedGitShowsNoToken: SealGit mounts the real .git above everything, and
// the cleaned files must still be what a command sees.
func TestSealedGitShowsNoToken(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newGitBox(t, e)
		add(t, b.path(".git/config"), tokenConfig())
		put(t, b.path(".git/config.bak"), tokenConfig())
		put(t, b.path(".git/config.worktree"), tokenConfig())
		_ = b.l.Close()
		b.reopen(Turn{SealGit: true})
		out, _ := b.run(spill + "; echo x > .git/config || echo no; git status --short && git log --oneline")
		noToken(t, "the sealed folder", out)
		if !strings.Contains(out, "no\n") || strings.Contains(out, "fatal") {
			t.Errorf("got %q", out)
		}
		// The user adds one while the layer is open.
		add(t, b.path(".git/logs/HEAD"), strings.Repeat("0", 40)+" "+strings.Repeat("0", 40)+" t <t@example.com> 1700000000 +0000\tpull https://"+madeUpToken+"@example.com/x.git\n")
		out, _ = b.run(spill)
		noToken(t, "the next command", out)
	})
}
