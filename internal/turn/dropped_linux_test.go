package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

func (b *boxTurn) flaky(answers ...string) *flakyModel {
	m := &flakyModel{answers: answers}
	b.setup = func(r *Runner) { r.Client = m.client(b.t) }
	return m
}

func (b *boxTurn) ran(tool string) (n int) {
	for _, e := range b.sink.snapshot() {
		if s, ok := e.(event.ToolStarted); ok && s.Tool == tool {
			n++
		}
	}
	return n
}

// The connection drops before an answer, in a tool call and behind one. The half
// call never runs, and the whole ones run once.
func TestWorkWithDroppedConnections(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceApprove, ""))
	whole := call(write("w", "a.txt", "two\n"))
	m := b.flaky(cutHere,
		callStart(write("bad", "bad.txt", "half\n"))+cutHere,
		strings.TrimSuffix(whole, "data: [DONE]\n\n")+cutHere, // complete: the reason of its end was sent
		half("I will now"),
		call(finishWith("f", "")))
	b.run()
	if b.res.ExitCode != 0 || b.user.kinds() != "keep_files" || len(m.bodies) != 5 {
		t.Fatalf("exit %d %s, asked %s, %d calls\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), len(m.bodies), b.warnings())
	}
	b.want("a.txt", "two\n")
	b.want("bad.txt", "(none)")
	if n := b.ran("write_file"); n != 1 {
		t.Errorf("write_file ran %d times", n)
	}
	if got := len(b.sink.retries()); got != 3 {
		t.Errorf("retries %q", b.sink.retries())
	}
	lacks(t, "the history", b.stored(), "bad.txt", "I will now")
}

// The connection stays away: the last question says so, and one answer goes on
// from there.
func TestWorkGoesOnAfterTheConnection(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, ""))
	m := b.flaky(call(write("w", "a.txt", "two\n")), cutHere, cutHere, cutHere, cutHere,
		call(write("w2", "b.txt", "new\n")), call(finishWith("f", "")))
	b.run()
	if b.res.ExitCode != 0 || len(b.last()) != 2 || len(m.bodies) != 7 {
		t.Fatalf("exit %d %s, asked %s, %d calls\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), len(m.bodies), b.warnings())
	}
	q := b.last()[0]
	has(t, "the question", q.Title+q.Detail, "Stopped: the connection to the provider dropped and did not come back")
	if !q.ChoiceAllowed(interaction.ChoiceContinue) {
		t.Errorf("choices %v", q.Choices)
	}
	b.want("a.txt", "two\n")
	b.want("b.txt", "new\n")
}

// The same with a server that answers with an error at every try: no raw text,
// and one answer goes on from there.
func TestWorkGoesOnAfterAServerError(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, ""))
	m := b.flaky(call(write("w", "a.txt", "two\n")), broken, overloaded, broken, broken,
		call(write("w2", "b.txt", "new\n")), overloaded, call(finishWith("f", "")))
	b.run()
	if b.res.ExitCode != 0 || len(b.last()) != 2 || len(m.bodies) != 8 {
		t.Fatalf("exit %d %s, asked %s, %d calls\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), len(m.bodies), b.warnings())
	}
	q := b.last()[0]
	has(t, "the question", q.Title, "Stopped: the model server is not available right now. Keep the changes so far?")
	lacks(t, "the question", q.Title+q.Detail, "500", "Internal error", "{\"error")
	if !q.ChoiceAllowed(interaction.ChoiceContinue) {
		t.Errorf("choices %v", q.Choices)
	}
	b.want("a.txt", "two\n")
	b.want("b.txt", "new\n")
}

func TestWorkStaysAfterAServerError(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceApprove, ""))
	b.flaky(call(write("w", "a.txt", "two\n")), broken)
	b.run()
	b.want("a.txt", "two\n")
	if b.res.ExitCode != ExitDoneWithWarnings || !b.res.GoOn || b.res.Reason != "stopped early, and the changes were kept: the model server is not available right now · nobody checked the whole" {
		t.Errorf("exit %d %s, go on %v", b.res.ExitCode, b.res.Reason, b.res.GoOn)
	}
}

func TestWorkStaysAfterTheConnection(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.at(pick(interaction.ChoiceApprove, ""))
	b.flaky(call(write("w", "a.txt", "two\n")), cutHere)
	b.run()
	b.want("a.txt", "two\n")
	if b.res.ExitCode != ExitDoneWithWarnings || !b.res.GoOn || !strings.HasPrefix(b.res.Reason, "stopped early, and the changes were kept: the connection to the provider dropped") {
		t.Errorf("exit %d %s, go on %v", b.res.ExitCode, b.res.Reason, b.res.GoOn)
	}
}
