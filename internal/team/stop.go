package team

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// stopRule is for the one answer of the lead after a stop of the user.
const stopRule = `The user pressed Stop. Every worker stands still, and nothing is lost: each can go on where it was. You have no tools now and cannot start anything. Write to the user, in the language of the user, at most five short lines: what is ready, where each worker stopped, and the one thing that you propose now, with the reason: to go on as before, to change something, or to finish with what is joined. Nothing goes on before the user answers, so do not say that it does. Say only what stands in the state below, and end with one question.`

// afterStopNote begins the next turn of the lead.
const afterStopNote = `The user had stopped the team, and this message is the answer. The workers stand still until your first step is over. If the user wants something else now, stop or change the tasks first, with team_stop and team_give. If the user wants to end with what is ready, stop what is open and finish. To let everybody go on as before, call team_wait.`

// stopTime bounds the answer after a stop. Nobody waits longer for a proposal.
const stopTime = time.Minute

// propose lets the lead say where everybody is after a stop, and what it would do next. It
// starts nothing. Another stop ends it, and without an answer the run is paused as before.
func (t *Team) propose(ctx context.Context, cfg agent.Config, text string) {
	ctx, done := context.WithTimeout(ctx, stopTime)
	defer done()
	msgs := []llm.Message{
		{Role: llm.RoleSystem, Content: cfg.Prompt + "\n\n" + stopRule},
		{Role: llm.RoleUser, Content: "What the user wrote last:\n" + text + "\n\n" + t.standing()},
	}
	said, _, err := cfg.Client.Complete(ctx, msgs, nil, llm.ChatOptions{})
	answer := strings.TrimSpace(said.Content)
	if err != nil || ctx.Err() != nil || answer == "" {
		return
	}
	answer = redact.String(answer)
	if cfg.Sink != nil {
		cfg.Sink.Emit(event.AnswerEnded{Text: answer, Kind: event.AnswerFinal})
	}
	keep := context.WithoutCancel(ctx)
	// A tool that the stop cut off has no answer yet, and the talk goes on after it.
	for _, m := range llm.MissingToolReplies(talkLines(t.o.Dir, leadName)) {
		_ = cfg.Recorder.Message(keep, m)
	}
	_ = cfg.Recorder.Message(keep, llm.Message{Role: llm.RoleAssistant, Content: answer})
}

// standing is the state of the run for the answer after a stop. The words of a worker that
// read text of strangers are not in it.
func (t *Team) standing() string {
	table := t.table()
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	b.WriteString("The state of the team:\n" + table)
	for _, k := range t.st.Tasks {
		if k.Status == Joined || k.Status.ended() {
			continue
		}
		fmt.Fprintf(&b, "\n%s, %s: %s\n", k.ID, t.shown(k.Worker), clip(cmp.Or(k.Title, k.Goal), 200))
		if t.strange(k) {
			continue
		}
		if last := lastWords(talkLines(t.o.Dir, k.Worker)); last != "" {
			b.WriteString(fence(k.Worker, "Its last words: "+short(last, 400)) + "\n")
		}
	}
	if t.st.Report == "" && len(t.st.Tasks) == 0 {
		b.WriteString("No task was given yet.\n")
	}
	return b.String()
}

// lastWords are the last ones of a model in a talk.
func lastWords(talk []llm.Message) string {
	for i := len(talk) - 1; i >= 0; i-- {
		if m := talk[i]; m.Role == llm.RoleAssistant && strings.TrimSpace(m.Content) != "" {
			return strings.TrimSpace(m.Content)
		}
	}
	return ""
}
