package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The most that is stored of the text of a question and of a typed answer.
const (
	maxQuestionText = 4 << 10
	maxAnswerText   = 500
)

// questionLog stores the questions of one turn with their answers. A question
// can come before the session and the message of the user are stored. It waits
// then for the next question, or for the end of the turn.
type questionLog struct {
	mu   sync.Mutex
	ctx  context.Context
	rec  agent.Recorder
	wait []agent.ActionRecord
}

// watchQuestions starts the log of a turn. stop ends it.
func (r *Runner) watchQuestions(ctx context.Context, conf agent.Confirmer) (stop func()) {
	log := &questionLog{ctx: context.WithoutCancel(ctx)}
	r.asked = log
	var all []interaction.Watched
	if w, ok := conf.(interaction.Watched); ok {
		all = append(all, w)
	}
	if r.AlsoAsks != nil {
		all = append(all, r.AlsoAsks)
	}
	for _, w := range all {
		w.OnAsked(log.add)
	}
	return func() {
		for _, w := range all {
			w.OnAsked(nil)
		}
	}
}

func (l *questionLog) add(a interaction.Asked) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wait = append(l.wait, questionRow(a))
	if l.rec != nil {
		l.flush()
	}
}

// to names the recorder of the turn's session.
func (l *questionLog) to(rec agent.Recorder) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rec = rec
}

// end stores what still waits. rec is used when the turn ended before it had a
// recorder.
func (l *questionLog) end(rec agent.Recorder) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rec == nil {
		l.rec = rec
	}
	l.flush()
}

func (l *questionLog) flush() {
	for _, row := range l.wait {
		_ = l.rec.Action(l.ctx, row)
	}
	l.wait = nil
}

// questionRow is what is stored of a question: its kind, its words and the
// answer, never a diff or the content of a file.
func questionRow(a interaction.Asked) agent.ActionRecord {
	q := a.Question
	answer, decision := string(a.Answer.Choice), "rejected"
	switch {
	case errors.Is(a.Err, context.Canceled):
		answer = "stopped"
	case a.Err != nil:
		answer = "no answer"
	case a.Answer.Cancelled:
		answer = "cancelled"
	}
	if a.Err == nil && !a.Answer.Cancelled {
		switch a.Answer.Choice {
		case interaction.ChoiceApproveAll:
			decision = "approved_all"
		case interaction.ChoiceApprove, interaction.ChoiceYes, interaction.ChoiceAlways, interaction.ChoiceKeepSome, interaction.ChoiceContinue,
			interaction.ChoiceOption1, interaction.ChoiceOption2, interaction.ChoiceOption3, interaction.ChoiceOption4:
			decision = "approved"
		}
	}
	row := map[string]any{"kind": q.Kind.String(), "text": clipText(redact.String(questionText(q)), maxQuestionText), "answer": answer}
	if a.Answer.Text != "" {
		row["answer_text"] = clipText(redact.String(a.Answer.Text), maxAnswerText)
	}
	args, _ := json.Marshal(row)
	return agent.ActionRecord{Tool: store.QuestionTool, Args: args, Kind: tools.ReadOnly, Decision: decision,
		Meta: q.Kind.String(), Duration: a.Took, StartedAt: a.Start}
}

// questionText is what the user read, without what belongs to a file or to a
// command's output.
func questionText(q interaction.Question) string {
	lines := []string{q.Title}
	switch q.Kind {
	case interaction.ConfirmAction, interaction.OutsidePlan, interaction.SensitiveWrite, interaction.RunWrittenFile:
		// The detail is a diff, a whole file or a command.
	case interaction.KeepFiles:
		for _, l := range strings.Split(q.Detail, "\n") {
			if !strings.HasPrefix(l, "  | ") { // the output of the check
				lines = append(lines, l)
			}
		}
	default:
		if q.Detail != "" {
			lines = append(lines, q.Detail)
		}
	}
	for i, o := range q.Options {
		lines = append(lines, fmt.Sprintf("%d) %s", i+1, o))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// clipText cuts s at most bytes. The database takes no zero byte.
func clipText(s string, most int) string {
	const more = " ..."
	s = strings.ReplaceAll(s, "\x00", "")
	if len(s) > most {
		s = s[:most-len(more)] + more
	}
	return strings.ToValidUTF8(s, "")
}
