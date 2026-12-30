package team

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// hang keeps a call open until the other side is gone. at is closed when it begins.
func hang(at chan struct{}) step {
	return func(a asked) llm.Message {
		close(at)
		<-a.gone
		return llm.Message{}
	}
}

// waitFor polls, for things that another process does.
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s did not happen", what)
}

// TestChildRun is the other Konsolai: a process that TestKilled ends hard.
func TestChildRun(t *testing.T) {
	args := strings.Split(os.Getenv("KONSOLAI_TEAM_CHILD"), "\n")
	if len(args) != 4 {
		t.Skip("only for TestKilled")
	}
	o := options(args[0], args[1], args[2], boxEngine(t, args[3]))
	o.Ask = (&user{}).ask
	team, err := New(context.Background(), o, card("api", "page", "tests"))
	if err != nil {
		t.Fatal(err)
	}
	t.Fatalf("the run ended with %v", team.Run(context.Background(), "Make it.", nil))
}

// running reports a process with this word in its command line.
func running(word string) bool {
	list, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, p := range list {
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), word) {
			return true
		}
	}
	return false
}

// ownSeconds is a time that only this test process sleeps, so that running finds no
// command of another one.
func ownSeconds(whole int) string { return fmt.Sprintf("%d.%d", whole, os.Getpid()) }

// Point e: Konsolai is killed in the middle and started again. Once two workers are
// at work, one in a model call and one in a command, and once a join runs its check.
func TestKilled(t *testing.T) {
	for _, when := range []string{"at work", "in a join"} {
		t.Run(when, func(t *testing.T) {
			atWork, check := make(chan struct{}), unittest
			slow := "sleep " + ownSeconds(31) + map[string]string{"at work": "1", "in a join": "2"}[when]
			b := newBench(t, sample, nil)
			lead := []step{write("README.md", "Notes\n"), agree(check, nil),
				give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}, order{"id": "tests-1", "worker": "tests", "goal": "Test the title."}, order{"id": "page-1", "worker": "page", "goal": "Make the page.", "needs": []string{"api-1"}}),
				joins(check)}
			api := []step{write("app/api.py", apiPy), hang(atWork)}
			tests := []step{write("tests/test_more.py", strings.ReplaceAll(sample["tests/test_base.py"], "Base", "More")), shell(slow)}
			if when == "in a join" {
				api = []step{write("app/api.py", apiPy)}
			}
			api = append(api, func(a asked) llm.Message {
				if a.lastCall() != "read_file" {
					return call("read_file", obj{"path": "app/api.py"})
				}
				if !strings.Contains(a.last().Content, "def notes") {
					t.Errorf("the file from before is not in the new copy: %s", a.last().Content)
				}
				return call("finish", obj{"summary": "notes() is there."})
			})
			b.model.mu.Lock()
			b.model.scripts = map[string][]step{leadName: lead, "api": api, "tests": append(tests, done("One more test.")),
				"page": {write("app/page.py", pagePy), write("tests/test_page.py", seePy), done("The page is there.")}}
			b.model.mu.Unlock()
			child := exec.Command(os.Args[0], "-test.run=^TestChildRun$")
			child.Env = append(os.Environ(), "KONSOLAI_TEAM_CHILD="+strings.Join([]string{b.project, b.opts.Dir, b.model.url, tempDir(t)}, "\n"))
			var out strings.Builder
			child.Stdout, child.Stderr = &out, &out
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			var once sync.Once
			kill := func() { once.Do(func() { _ = child.Process.Signal(syscall.SIGKILL); _ = child.Wait() }) }
			defer kill()
			waitFor(t, "the command of the worker", func() bool { return running(slow) })
			if when == "at work" {
				<-atWork
			} else {
				waitFor(t, "the join", func() bool {
					_, err := os.Stat(filepath.Join(b.opts.Dir, "work.git", "refs", "heads", "try", "api-1"))
					return err == nil
				})
			}
			if _, err := Reopen(context.Background(), b.opts); err != ErrInUse {
				t.Errorf("a second Konsolai must not open the run, and got %v", err)
			}
			kill()
			waitFor(t, "the end of the command", func() bool { return !running(slow) })
			if _, err := os.Stat(filepath.Join(b.project, "README.md")); err == nil {
				t.Error("something reached the project without the user")
			}
			team, err := Reopen(context.Background(), b.opts)
			if err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			defer team.Close()
			s := team.Snapshot()
			if k := s.task("tests-1"); k.Status != Paused {
				t.Errorf("tests-1 must be paused, and is %+v", k)
			}
			if k := s.task("page-1"); k.Status != Waiting {
				t.Errorf("page-1 must still wait, and is %+v", k)
			}
			if k := s.task("api-1"); when == "in a join" && k.Status != Done {
				t.Errorf("api-1 must still be done, and is %+v", k)
			}
			calls := len(b.model.calls("page"))
			b.goOn(team)
			b.status(team, map[string]Status{"api-1": Joined, "tests-1": Joined, "page-1": Joined})
			if calls != 0 {
				t.Errorf("page called the model %d times while it waited", calls)
			}
			for rel, want := range map[string]string{"README.md": "Notes\n", "app/api.py": apiPy, "app/page.py": pagePy} {
				if got := readFile(t, b.project, rel); got != want {
					t.Errorf("%s is %q", rel, got)
				}
			}
			told := false
			for _, a := range b.model.calls("tests") {
				told = told || strings.Contains(a.last().Content, "Konsolai was closed while you worked")
			}
			if !told {
				t.Error("the worker was not told that Konsolai was closed")
			}
			if b.user.kinds() != "lead:keep_files" {
				t.Errorf("the user was asked %q", b.user.kinds())
			}
		})
	}
}

// A stop of the user stops the whole team. When something waits, the question comes,
// and "Go on" lets everybody go on where they were. When nothing waits yet, the turn
// ends as today, and the next message goes on with the team.
func TestStopAndGoOn(t *testing.T) {
	for _, waits := range []bool{true, false} {
		atWork := make(chan struct{})
		b := newBench(t, sample, map[string][]step{
			leadName: {agree(unittest, nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}, order{"id": "page-1", "worker": "page", "goal": "Make the page.", "needs": []string{"api-1"}}), joins(unittest)},
			"api":    {write("app/api.py", apiPy), hang(atWork), done("notes() is there.")},
			"page":   {write("app/page.py", pagePy), done("The page is there.")},
		})
		want := "lead:keep_files"
		if waits {
			b.model.scripts[leadName] = append([]step{write("README.md", "Notes\n")}, b.model.scripts[leadName]...)
			want = "lead:keep_files lead:keep_files"
		}
		b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
			if len(b.user.asked) == 1 && waits {
				return interaction.Answer{Choice: interaction.ChoiceContinue}
			}
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		team := b.start(card("api", "page"))
		ctx, stop := context.WithCancel(context.Background())
		go func() { <-atWork; stop() }()
		var paused Status
		err := team.Run(ctx, "Make it.", func(bool) (context.Context, bool) {
			paused = team.Snapshot().task("api-1").Status
			return context.Background(), true
		})
		if !waits {
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("the turn ended with %v", err)
			}
			paused = team.Snapshot().task("api-1").Status
			b.goOn(team)
		} else if err != nil {
			t.Fatal(err)
		}
		if paused != Paused {
			t.Errorf("after the stop api-1 was %s", paused)
		}
		b.status(team, map[string]Status{"api-1": Joined, "page-1": Joined})
		if readFile(t, b.project, "app/page.py") != pagePy {
			t.Error("the work is not in the project")
		}
		if got := b.user.kinds(); got != want {
			t.Errorf("the user was asked %s", got)
		}
	}
}
