package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

func said(text string) llm.Message { return llm.Message{Role: llm.RoleAssistant, Content: text} }

// A check ends with exit 0 although the work is wrong, and the model asks for it
// again and again. The user reads that it goes round in circles, the model what
// it repeated, and a kept turn ends with an answer and is not failed.
func TestTurnGoesRoundInCircles(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo 'the page answers 500'\n", b.dir)
	b.at(pick(interaction.ChoiceContinue, ""), pick(interaction.ChoiceApprove, ""))
	check := func(id string) llm.Message { return sh(id, "sh t.sh") }
	b.run(write("w", "a.txt", "two\n"), check("c1"), check("c2"), check("c3"),
		check("c4"), check("c5"), said("The page is there. It still answers 500. Nobody tested the mail."))
	qs := b.last()
	if len(qs) != 2 {
		t.Fatalf("exit %d %s, asked %s\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), b.model())
	}
	for i, q := range qs {
		has(t, "the title", q.Title, "Stopped: it goes round in circles: the model asked 2 more times for a command that had already run while nothing changed, `sh t.sh`.")
		if again := i == 1; q.Review.SameAgain != again || !q.ChoiceAllowed(interaction.ChoiceContinue) {
			t.Errorf("question %d: again %v, choices %v", i, q.Review.SameAgain, q.Choices)
		}
		if !strings.Contains(q.Review.NotWhole, "nobody checked the whole") {
			t.Errorf("question %d: %q", i, q.Review.NotWhole)
		}
	}
	has(t, "the model's messages", b.model(), "is not run again while nothing changed.", "The last lines of its output then:", "the page answers 500",
		"You went round in circles. You asked again and again for this command, although it had already run with exit 0 and nothing changed: sh t.sh", "take another way",
		"The user kept the changes, and they are in the project now. You have no tools any more.")
	b.stoppedKept("it goes round in circles")
	b.want("a.txt", "two\n")
	has(t, "the history", b.stored(), "assistant: The page is there. It still answers 500. Nobody tested the mail.")
	last := b.bodies[len(b.bodies)-1]
	lacks(t, "the last request", last, `"tools":`)
	if len(b.bodies) != 7 {
		t.Errorf("%d requests", len(b.bodies))
	}
	rows, err := b.mem.ListActions(t.Context(), b.res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	repeated := 0
	for _, r := range rows {
		if r.Meta == store.RepeatedMeta {
			repeated++
		}
	}
	if repeated != 4 {
		t.Errorf("%d rows are marked as repeated, want 4", repeated)
	}
}

// After something else happened, a stop of the same kind is a new one. A turn
// whose changes the user does not keep gets no closing answer.
func TestTurnCircleAfterAChange(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo ok\n", b.dir)
	b.at(pick(interaction.ChoiceChange, "make it blue"), pick(interaction.ChoiceReject, ""))
	b.run(write("w", "a.txt", "two\n"), sh("c1", "sh t.sh"), sh("c2", "sh t.sh"), sh("c3", "sh t.sh"),
		sh("d1", "sh t.sh"), sh("d2", "sh t.sh"), sh("d3", "sh t.sh"), said("never asked for"))
	qs := b.last()
	if len(qs) != 2 || qs[1].Review.SameAgain || len(b.bodies) != 7 || b.res.ExitCode != 6 {
		t.Fatalf("exit %d %s, asked %s, %d requests", b.res.ExitCode, b.res.Reason, b.user.kinds(), len(b.bodies))
	}
	lacks(t, "the model's messages", b.model(), "You went round in circles")
	b.want("a.txt", "one\n")
}

// After a changed file the same command runs again, whether a tool or another
// command changed it.
func TestTurnRunsACommandAgainAfterAChange(t *testing.T) {
	b := newTryTurn(t, boxEngine(t))
	b.write("t.sh", "echo first answer\n", b.dir)
	b.at(pick(interaction.ChoiceApprove, ""))
	b.run(sh("c1", "sh t.sh"), sh("c2", "sh t.sh"), write("w", "t.sh", "echo second answer\n"), sh("c3", "sh t.sh"),
		sh("s", "echo echo third answer > t.sh"), sh("c4", "sh t.sh"), finishCall("The answer changed."))
	has(t, "the model's messages", b.model(), `is not run again while nothing changed.\nThe last lines of its output then:\nfirst answer`,
		`exit_code: 0\nsecond answer`, `exit_code: 0\nthird answer`)
	b.want("t.sh", "echo third answer\n")
}
