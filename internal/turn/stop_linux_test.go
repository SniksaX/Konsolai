package turn

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

const stoppedTitle = "You stopped it. What about the work so far?"

// stoppable gives a turn the frontend of the web page: after a stop it goes on
// in a new context. The result is what the user presses to stop.
func (b *boxTurn) stoppable() (stop func()) {
	b.t.Cleanup(DropAllHeld)
	ctx, cancel := context.WithCancel(context.Background())
	b.t.Cleanup(func() { cancel() })
	b.ctx = ctx
	b.request = func(q *Request) {
		q.SessionID = b.res.SessionID
		q.AfterStop = func(bool) (context.Context, bool) {
			var next context.Context
			next, cancel = context.WithCancel(context.Background())
			return next, true
		}
	}
	return func() { cancel() }
}

// again is the next turn of the session on the web page: a new runner that gets
// the whole conversation and no intent.
func (b *boxTurn) again(text string, calls ...llm.Message) {
	b.t.Helper()
	before := b.request
	defer func() { b.request = before }()
	b.request = func(q *Request) {
		before(q)
		q.Text, q.Intent, q.FullHistory = text, "", true
		q.BringBack = text == ""
	}
	b.bodies, b.user.asked, b.ctx = nil, nil, context.Background()
	b.run(calls...)
}

func (b *boxTurn) outcomes() (out []string) {
	b.t.Helper()
	rows, err := b.mem.ListActions(context.Background(), b.res.SessionID)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, r := range rows {
		if r.Tool == store.FlowTool {
			out = append(out, r.Meta)
		}
	}
	return out
}

// stopIn stops the turn in its second command, which has written b.txt.
func (b *boxTurn) stopIn(answers ...func(interaction.Question) interaction.Answer) []llm.Message {
	b.events = &cancelOn{traceSink: b.sink, word: "written now", cancel: b.stoppable()}
	b.at(answers...)
	return []llm.Message{write("w", "a.txt", "two\n"), sh("t", "test -s a.txt"), sh("s", "echo x > b.txt; echo written now; sleep 30")}
}

// A stop ends the round. The user is asked about the work so far, and nothing
// is in the project before.
func TestStopAsks(t *testing.T) {
	e := boxEngine(t)
	first := func(t *testing.T, b *boxTurn) {
		t.Helper()
		q := b.last()[0]
		if q.Title != stoppedTitle || q.Review == nil || !q.Review.ByUser {
			t.Errorf("title %q, facts %+v", q.Title, q.Review)
		}
		want := []interaction.Choice{interaction.ChoiceContinue, interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceReject}
		for _, c := range want {
			if !slices.Contains(q.Choices, c) {
				t.Errorf("no choice %s in %v", c, q.Choices)
			}
		}
		has(t, "the question", b.question(0), "a.txt", "+two")
	}
	t.Run("keep", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.run(b.stopIn(pick(interaction.ChoiceApprove, ""))...)
		first(t, b)
		b.want("a.txt", "two\n")
		if b.res.ExitCode != 130 || b.res.Outcome != "kept" || len(b.last()) != 1 {
			t.Errorf("exit %d, outcome %q, asked %s", b.res.ExitCode, b.res.Outcome, b.user.kinds())
		}
		has(t, "the history", b.stored(), "kept")
	})
	t.Run("go on", func(t *testing.T) {
		b := newTryTurn(t, e)
		calls := append(b.stopIn(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, "")), write("c", "c.txt", "three\n"))
		b.run(calls...)
		first(t, b)
		b.want("a.txt", "two\n")
		b.want("c.txt", "three\n")
		has(t, "what the model was sent", b.model(), "The user stopped you and saw the work so far.")
		if b.res.ExitCode != 0 || b.last()[1].Title == stoppedTitle || b.last()[1].Review.ByUser {
			t.Errorf("exit %d, then %q", b.res.ExitCode, b.last()[1].Title)
		}
	})
	t.Run("change", func(t *testing.T) {
		b := newTryTurn(t, e)
		calls := append(b.stopIn(pick(interaction.ChoiceChange, "use c.txt"), pick(interaction.ChoiceApprove, "")), write("c", "c.txt", "three\n"))
		b.run(calls...)
		b.want("c.txt", "three\n")
		has(t, "what the model was sent", b.model(), "The user stopped you", "use c.txt")
	})
	t.Run("shutdown", func(t *testing.T) {
		b := newTryTurn(t, e)
		calls := b.stopIn(pick(interaction.ChoiceApprove, ""))
		b.request = func(q *Request) {
			q.AfterStop = func(bool) (context.Context, bool) { return nil, false }
		}
		b.run(calls...)
		b.want("a.txt", "one\n")
		if b.res.ExitCode != 130 || len(b.user.asked) != 0 || HasHeld(b.res.SessionID) {
			t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
		}
	})
	t.Run("nothing waits", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.events = &cancelOn{traceSink: b.sink, word: "written now", cancel: b.stoppable()}
		b.run(sh("s", "echo written now; sleep 30"))
		if b.res.ExitCode != 130 || len(b.user.asked) != 0 {
			t.Errorf("exit %d, asked %s", b.res.ExitCode, b.user.kinds())
		}
	})
}

// A stop while a question is open brings the question back as the stopped one.
func TestStopAtAQuestion(t *testing.T) {
	e := boxEngine(t)
	t.Run("last", func(t *testing.T) {
		b := newTryTurn(t, e)
		stop := b.stoppable()
		stopped := func(interaction.Question) interaction.Answer { stop(); return interaction.Answer{Cancelled: true} }
		b.at(stopped, stopped, pick(interaction.ChoiceApprove, ""))
		b.run(write("w", "a.txt", "two\n"))
		b.question(2)
		for i, q := range b.last() {
			if (q.Title == stoppedTitle) != (i > 0) {
				t.Errorf("question %d: %q", i, q.Title)
			}
		}
		b.want("a.txt", "two\n")
	})
	t.Run("one file", func(t *testing.T) {
		b := newTryTurn(t, e)
		stop, n := b.stoppable(), 0
		b.user.answer = func(q interaction.Question) interaction.Answer {
			if q.Kind == interaction.SensitiveWrite {
				if n++; n == 1 {
					stop()
					return interaction.Answer{Cancelled: true}
				}
				return interaction.Answer{Choice: interaction.ChoiceReject}
			}
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		b.run(write("w", "a.txt", "two\n"), sh("s", "printf 'pre-push:\\n' > lefthook.yml"))
		if got := b.user.kinds(); got != "sensitive_write keep_files sensitive_write" {
			t.Fatalf("asked %s", got)
		}
		has(t, "the question", b.question(0), stoppedTitle, "lefthook.yml")
		b.want("a.txt", "two\n")
		b.want("lefthook.yml", "(none)")
	})
	t.Run("check", func(t *testing.T) {
		b := newTryTurn(t, e)
		stop := b.stoppable()
		b.at(pick(interaction.ChoiceApprove, ""))
		b.user.watch = func(ctx context.Context, _ string) bool { stop(); <-ctx.Done(); return false }
		b.write(".gitignore", "again\n", b.dir)
		b.git("init", "-q")
		b.run(write("w", "a.txt", "two\n"), write("t", "t.sh", "test ! -e again && { touch again; exit 0; }\nsleep 30\n"), sh("s", "sh t.sh"), finishWith("f", "sh t.sh"))
		q := b.last()[0]
		if q.Title != stoppedTitle || q.Review.Check == nil || q.Review.Check.Again || q.Review.Check.Command != "sh t.sh" {
			t.Errorf("%q: %+v", q.Title, q.Review.Check)
		}
		b.want("a.txt", "two\n")
	})
}

// checkTime is how long the last check ran. Every turn runs it again, so it is
// the one part of a question that can differ.
var checkTime = regexp.MustCompile(`(: passed in the sandbox), [0-9]+\.[0-9] s\n`)

// timeless is a question about work whose check passed, without that time.
func timeless(t *testing.T, question string) string {
	t.Helper()
	if n := len(checkTime.FindAllString(question, -1)); n != 1 {
		t.Fatalf("%d times of a check, not 1:\n%s", n, question)
	}
	return checkTime.ReplaceAllString(question, "$1\n")
}

// What the user did not keep can come back with the same question, as often as
// he likes, and the model is not asked.
func TestBringBack(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.stoppable()
	b.at(pick(interaction.ChoiceReject, ""), pick(interaction.ChoiceReject, ""), pick(interaction.ChoiceApprove, ""))
	b.write("t.sh", testScript, b.dir)
	b.run(write("w", "a.txt", "two\n"), write("n", "add.txt", "4\n"), sh("t", "sh t.sh"), finishWith("f", "sh t.sh"))
	if b.res.ExitCode != 6 || !HasHeld(b.res.SessionID) {
		t.Fatalf("exit %d, held %v", b.res.ExitCode, HasHeld(b.res.SessionID))
	}
	before := timeless(t, b.question(0))
	b.write("add.txt", "mine\n", b.dir) // the project changed meanwhile
	b.again("")
	if len(b.bodies) != 0 {
		t.Errorf("%d model calls", len(b.bodies))
	}
	has(t, "the question", b.question(0), "add.txt also changed in your project")
	if b.res.ExitCode != 6 || !HasHeld(b.res.SessionID) {
		t.Fatalf("exit %d, held %v", b.res.ExitCode, HasHeld(b.res.SessionID))
	}
	if err := os.Remove(filepath.Join(b.dir, "add.txt")); err != nil {
		t.Fatal(err)
	}
	b.again("")
	if got := timeless(t, b.question(0)); got != before {
		t.Errorf("another question:\n%s\nwas\n%s", got, before)
	}
	b.want("a.txt", "two\n")
	b.want("add.txt", "4\n")
	if HasHeld(b.res.SessionID) || b.outcomes()[0] != "dropped" || b.outcomes()[len(b.outcomes())-1] != "kept" {
		t.Errorf("held %v, outcomes %v", HasHeld(b.res.SessionID), b.outcomes())
	}
	b.again("")
	if b.res.ExitCode != 1 || b.res.Reason == "" || len(b.user.asked) != 0 {
		t.Errorf("nothing held: exit %d, %q, asked %s", b.res.ExitCode, b.res.Reason, b.user.kinds())
	}
}

// A message that says to go on takes the held work back into the same sandbox.
func TestContinueHeldWork(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	calls := b.stopIn(pick(interaction.ChoiceReject, ""), pick(interaction.ChoiceApprove, ""))
	b.run(calls...)
	b.events = nil
	b.again("continue sorry", sh("r", "cat a.txt"), write("c", "c.txt", "three\n"))
	if b.res.ExitCode != 0 || b.res.Intent != "act" {
		t.Fatalf("exit %d, intent %q", b.res.ExitCode, b.res.Intent)
	}
	b.want("a.txt", "two\n")
	b.want("c.txt", "three\n")
	has(t, "the first request", b.bodies[0], "do the work", "continue sorry", `"write_file"`)
	has(t, "the history", b.stored(), "user: continue sorry")
	if strings.Count(b.stored(), "user: continue sorry") != 1 {
		t.Error("the message is stored twice")
	}
	if HasHeld(b.res.SessionID) {
		t.Error("the work is still held")
	}
}

// Held work ends with any other message, with its session and with its time.
func TestHeldWorkEnds(t *testing.T) {
	e := boxEngine(t)
	held := func(t *testing.T) *boxTurn {
		t.Helper()
		b := newTryTurn(t, e)
		b.stoppable()
		b.at(pick(interaction.ChoiceReject, ""))
		b.run(write("w", "a.txt", "two\n"))
		return b
	}
	t.Run("message", func(t *testing.T) {
		b := held(t)
		b.request = func(q *Request) { q.SessionID, q.Intent, q.Text = b.res.SessionID, "lookup", "what is here" }
		b.run()
		if HasHeld(b.res.SessionID) {
			t.Error("another message left the work")
		}
	})
	t.Run("session", func(t *testing.T) {
		b := held(t)
		DropHeld("another")
		if !HasHeld(b.res.SessionID) || HasHeld("") || !slices.Contains(HeldSessions(), b.res.SessionID) {
			t.Fatal("not held")
		}
		DropHeld(b.res.SessionID)
		if HasHeld(b.res.SessionID) {
			t.Error("still held")
		}
	})
	t.Run("time", func(t *testing.T) {
		old := HeldFor
		HeldFor = 50 * time.Millisecond
		defer func() { HeldFor = old }()
		b := held(t)
		for end := time.Now().Add(5 * time.Second); HasHeld(b.res.SessionID); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("still held")
			}
		}
	})
	t.Run("nobody answered", func(t *testing.T) {
		b := newTryTurn(t, e)
		b.at(pick(interaction.ChoiceReject, ""))
		b.run(write("w", "a.txt", "two\n")) // no AfterStop: one request
		if HasHeld(b.res.SessionID) {
			t.Error("held without a frontend that can bring it back")
		}
	})
}

// Without held work the message takes the intent of the turn before from the
// stored session, when that turn did not finish.
func TestContinueTakesTheStoredIntent(t *testing.T) {
	e := boxEngine(t)
	for _, tc := range []struct {
		name, text, want string
		stop             bool
	}{
		{"stopped", "continue sorry", "act", true},
		{"other", "continue the report about cats", "", true},
		{"finished", "continue", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.at(pick(interaction.ChoiceApprove, ""))
			var calls []llm.Message
			if tc.stop {
				calls = b.stopIn(pick(interaction.ChoiceApprove, ""))
				b.request = func(q *Request) { q.SessionID = b.res.SessionID }
			} else {
				b.stoppable()
				calls = []llm.Message{write("w", "a.txt", "two\n")}
			}
			b.run(calls...)
			b.events = nil
			b.again(tc.text)
			routed := strings.Contains(b.bodies[0], "Classify the user's request")
			if routed != (tc.want == "") || tc.want != "" && b.res.Intent != tc.want {
				t.Errorf("routed %v, intent %q", routed, b.res.Intent)
			}
		})
	}
}
