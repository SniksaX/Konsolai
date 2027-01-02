package agent

import (
	"context"
	"errors"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// A turn with work for a long time can ask about a part of it that is ready, and go on. It
// is the same question as at the end, over what waits now, and the user alone answers it.
// Without a yes nothing is copied, and what waits is asked about at the end.

// errShowNow ends the steps for the question about a part. carry.part says what is ready.
var errShowNow = errors.New("agent: a part of the work is ready")

const (
	partKept  = "The user kept this part of the work: it is in the project now. Do not make it again. Go on with what is open."
	partWaits = "The user saw this part of the work and decides later: it still waits in the sandbox, and the question at the end covers it. Go on with what is open."
	partLater = "Nobody was asked about this part of the work now. It still waits in the sandbox, and the question at the end covers it. Go on with what is open."
)

// goesOn closes the question about a part. note tells the model what came of it.
func (cfg Config) goesOn(ctx context.Context, rec Recorder, c *carry, note string) {
	c.part, c.looks = "", 0
	cfg.Box.GoOn()
	m := llm.Message{Role: llm.RoleSystem, Content: note}
	c.msgs = append(c.msgs, m)
	_ = rec.Message(ctx, m)
}

// partQuestion is the last question for a part: there is no answer that throws work away.
func partQuestion(q interaction.Question, part string) interaction.Question {
	q.Title = part + " " + q.Title
	q.Choices = []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceContinue}
	q.Default = interaction.ChoiceContinue
	q.Review.Part = part
	return q
}

// noneOf says what is not in the project after a no or a stop.
func (c *carry) noneOf() string {
	if c.keptPart {
		return "What the user kept earlier in this turn is in the project. None of the other changes is."
	}
	return "None of the changes of this turn is in the project."
}

// outcome is the one of the end, unless a part of the turn is in the project.
func (c *carry) outcome(end string) string {
	if c.keptPart {
		return "kept"
	}
	return end
}
