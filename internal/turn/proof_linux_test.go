package turn

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// The line of a check that passed says that it failed earlier in this turn,
// and only then. It comes from the recorded runs.
func TestTryFirstProof(t *testing.T) {
	e := boxEngine(t)
	const cmd, line = "sh t.sh", "it failed earlier in this turn"
	fix := write("w", "a.txt", "two\n")
	finish := finishWith("f", cmd)
	for name, c := range map[string]struct {
		calls []llm.Message
		at    []func(interaction.Question) interaction.Answer
		// proof is what each question at the end says.
		proof []bool
	}{
		"failed, then passed":    {[]llm.Message{sh("s1", cmd), fix, sh("s2", cmd), finish}, nil, []bool{true}},
		"passed only":            {[]llm.Message{fix, sh("s", cmd), finish}, nil, []bool{false}},
		"another command failed": {[]llm.Message{sh("s1", "sh t.sh x"), sh("s2", "sh none.sh"), fix, sh("s3", cmd), finish}, nil, []bool{false}},
		"in another folder":      {[]llm.Message{shIn("s1", cmd, "sub"), fix, sh("s2", cmd), finish}, nil, []bool{false}},
		"failed at the end":      {[]llm.Message{sh("s1", cmd), write("w", "a.txt", "three\n"), sh("s2", cmd), finish}, nil, []bool{false}},
		"only the model says it": {[]llm.Message{fix, sh("s", cmd), matrixCall("f", "finish", `{"summary":"`+line+`","check":"`+cmd+`"}`)}, nil, []bool{false}},
		// It failed in the round before.
		"after a change": {[]llm.Message{write("w1", "a.txt", "three\n"), sh("s1", cmd), finishWith("f1", cmd), write("w2", "a.txt", "two\n"), sh("s2", cmd), finish},
			[]func(interaction.Question) interaction.Answer{pick(interaction.ChoiceChange, "again"), pick(interaction.ChoiceApprove, "")}, []bool{false, true}},
	} {
		t.Run(name, func(t *testing.T) {
			b := newTryTurn(t, e)
			b.write("t.sh", "grep -q two a.txt\n", b.dir)
			b.write("sub/t.sh", "exit 1\n", b.dir)
			if c.at != nil {
				b.at(c.at...)
			}
			b.run(c.calls...)
			if len(b.last()) != len(c.proof) {
				t.Fatalf("%d questions at the end, want %d", len(b.last()), len(c.proof))
			}
			for i, want := range c.proof {
				q := b.last()[i]
				if q.Review.Check == nil || q.Review.Check.FailedBefore != want {
					t.Errorf("question %d: %+v", i, q.Review.Check)
				}
				if want {
					has(t, "the question", b.question(i), "  "+cmd+": passed in the sandbox, ", " s; "+line+"\n")
				} else {
					lacks(t, "the question", b.question(i), line)
				}
			}
			if name != "only the model says it" {
				lacks(t, "the model's messages", b.model(), line)
			}
		})
	}
}
