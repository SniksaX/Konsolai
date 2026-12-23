package sandbox

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRandomGitCommands runs the same random commands with the user's git and
// in the box, on two copies of a repository, and compares everything git
// shows. The seed is in every failure; KONSOLAI_TEST_SEED repeats a run.
func TestRandomGitCommands(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	if s := os.Getenv("KONSOLAI_TEST_SEED"); s != "" {
		if _, err := fmt.Sscan(s, &seed); err != nil {
			t.Fatal(err)
		}
	}
	// With one date for all commits even the hashes must be the same.
	dates := []string{"GIT_AUTHOR_DATE=2026-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2026-01-02T03:04:05Z"}
	onEachParallel(t, func(t *testing.T, e *engine) {
		r := rand.New(rand.NewPCG(seed, uint64(len(e.methods[0]))))
		b := newGitBox(t, e)
		real := &box{t: t, e: e, project: filepath.Join(e.home, "real")}
		if out, err := exec.Command("cp", "-a", b.project, real.project).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
		changed, failed := 0, 0
		for step := range 60 {
			if r.IntN(2) == 0 {
				edit := randomEdit(r)
				for _, x := range []*box{b, real} {
					x.hostSh(edit)
				}
			}
			args := randomGit(r)
			line := strings.Join(args, " ")
			before := gitState(real)
			cmd := exec.Command("git", args...)
			cmd.Dir = real.project
			cmd.Env = append(append(os.Environ(), dates...), "HOME="+real.project, "GIT_CONFIG_NOSYSTEM=1", "GIT_EDITOR=true",
				"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
			realOut, realErr := cmd.CombinedOutput()

			var out strings.Builder
			// This is RunGit, with the dates.
			boxed, err := gitLine(systemTool("git"), [][]string{args})
			if err != nil {
				t.Fatal(err)
			}
			layer, err := b.l.openGit(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			g := &gitResult{main: b.l, sub: layer}
			o, err := g.run(context.Background(), "export "+strings.Join(dates, " ")+"; "+boxed, GitCommand{Out: &out})
			if err != nil {
				_ = g.Close()
				t.Fatalf("seed %d, step %d, git %s: %v", seed, step, line, err)
			}
			rep, err := g.Keep(context.Background(), true, b.request(nil))
			if err == nil && len(rep.Held) > 0 {
				yes := map[string]string{}
				for _, h := range rep.Held {
					yes[h.Path] = h.Approval
				}
				rep, err = g.Keep(context.Background(), true, b.request(yes))
			}
			_ = g.Close()
			if err != nil || len(rep.Refused) > 0 || len(rep.Held) > 0 {
				t.Fatalf("seed %d, step %d, git %s: not kept: %v %s %s", seed, step, line, err, refused(rep), held(rep))
			}
			if (o.ExitCode == 0) != (realErr == nil) {
				t.Fatalf("seed %d, step %d, git %s: exit code %d, the real one: %v\n%s\n%s", seed, step, line, o.ExitCode, realErr, out.String(), realOut)
			}
			after := gitState(real)
			if got := gitState(b); got != after {
				t.Fatalf("seed %d, step %d, git %s: the box left\n%s\nthe real git\n%s", seed, step, line, got, after)
			}
			if after != before {
				changed++
			}
			if realErr != nil {
				failed++
			}
		}
		b.hostGit("fsck", "--strict")
		t.Logf("seed %d: 60 commands, %d changed something, %d failed in both", seed, changed, failed)
		if changed < 10 {
			t.Errorf("seed %d: only %d commands changed something", seed, changed)
		}
	})
}

func (b *box) hostSh(line string) {
	b.t.Helper()
	cmd := exec.Command("bash", "-c", line)
	cmd.Dir = b.project
	if out, err := cmd.CombinedOutput(); err != nil {
		b.t.Fatalf("%s: %v\n%s", line, err, out)
	}
}

func randomFile(r *rand.Rand) string {
	return []string{"a.go", "b.go", "new.txt", "dir/c.go", "dir/sub/d.go", "Makefile", "with space.txt"}[r.IntN(7)]
}

func randomEdit(r *rand.Rand) string {
	f := "'" + randomFile(r) + "'"
	return []string{
		fmt.Sprintf("mkdir -p dir/sub; echo %d >> %s", r.IntN(1000), f),
		fmt.Sprintf("mkdir -p dir/sub; echo %d > %s", r.IntN(1000), f),
		"rm -f " + f,
		"test ! -e " + f + " || chmod +x " + f,
		"rm -rf dir",
	}[r.IntN(5)]
}

func randomGit(r *rand.Rand) []string {
	branch := []string{"main", "one", "two", "topic/x"}[r.IntN(4)]
	file := randomFile(r)
	message := fmt.Sprintf("message %d", r.IntN(1000))
	list := [][]string{
		{"add", "-A"}, {"add", "-A"}, {"add", file}, {"add", "-u"}, {"add", "-N", file},
		{"commit", "-m", message}, {"commit", "-am", message}, {"commit", "-am", message}, {"commit", "--allow-empty", "-m", message},
		{"commit", "--amend", "-m", message},
		{"rm", "--cached", file}, {"rm", "-f", file}, {"mv", file, "moved.go"},
		{"branch", branch}, {"branch", "-D", branch}, {"branch", "-m", branch, "renamed"}, {"branch", "-f", branch},
		{"tag", "v" + branch}, {"tag", "-f", "-m", message, "v2"}, {"tag", "-d", "v2"},
		{"switch", branch}, {"switch", "-c", branch}, {"switch", "-f", branch}, {"checkout", branch}, {"checkout", "-B", branch}, {"checkout", "--", file},
		{"restore", file}, {"restore", "--staged", "."}, {"restore", "--source", "HEAD~1", file},
		{"reset"}, {"reset", "--hard"}, {"reset", "--soft", "HEAD~1"}, {"reset", "--hard", "HEAD~1"},
		{"merge", "--no-edit", branch}, {"merge", "--no-edit", "-X", "ours", branch}, {"merge", "--abort"}, {"merge", "--squash", branch},
		{"cherry-pick", branch}, {"cherry-pick", "--abort"}, {"revert", "--no-edit", "HEAD"}, {"revert", "--abort"},
		{"stash"}, {"stash", "-u"}, {"stash", "pop"}, {"stash", "drop"},
	}
	return list[r.IntN(len(list))]
}

// gitState is everything git shows of a repository.
func gitState(b *box) string {
	b.t.Helper()
	var s strings.Builder
	for _, line := range []string{
		"cat .git/HEAD", "git status --porcelain=v2 --branch", "git ls-files --stage",
		"git for-each-ref", "git log --all --format='%H %T %P %an %s'", "git stash list",
		"find . -path ./.git -prune -o -type f -printf '%P %m\n' | sort", "find . -path ./.git -prune -o -type f -print0 | sort -z | xargs -0 tail -vn +1",
		"ls .git | grep -E '^(MERGE_|CHERRY|REVERT|SQUASH|sequencer|rebase)'",
	} {
		cmd := exec.Command("bash", "-c", line)
		cmd.Dir = b.project
		cmd.Env = append(os.Environ(), "HOME="+b.project, "GIT_CONFIG_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
		out, _ := cmd.Output()
		s.WriteString("$ " + line + "\n" + string(out))
	}
	return s.String()
}
