package web

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

// questionFrame builds the wire payload of a question frame: the same
// version-stamped envelope every event frame carries, so the browser's SSE
// parser (which rejects a frame without "version") accepts a pending question.
// The inner object is the question payload itself.
func questionFrame(payload []byte) []byte {
	env, err := json.Marshal(map[string]any{
		"version": event.Version, "type": "question", "data": json.RawMessage(payload),
	})
	if err != nil {
		return payload
	}
	return env
}

type pendingQuestion struct {
	id string
	q  interaction.Question
	ch chan interaction.Answer
}

// webTransport publishes a question as an SSE frame and blocks for the answer.
type webTransport struct {
	turn *liveTurn
}

// NewInteractor builds the neutral interactor one live web turn uses: the page
// approval-mode policy over a transport. initialAllSafe is the mode the turn
// starts under; the returned policy stays mutable (SetMode), so the server can
// follow the session mode changing while the turn runs (G1). The page's
// all_safe mode auto-answers the ordinary plan and per-action questions, but the
// consent questions (the remote confirmation and the private MCP server) and the
// never-auto code-running writes still reach the page; the terminal /yes policy
// is unchanged.
//
// The generic parameter keeps the historical predicate call sites compiling
// (they pass func() bool, a fixed mode predicate, and never call SetMode); the
// live web entry always passes the bool.
func NewInteractor[T bool | func() bool](initial T, transport interaction.Transport) *interaction.Policy {
	return interaction.NewApprovalModePolicy(initial, transport)
}

func (t *webTransport) Ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	id := fmt.Sprintf("q%d-%d", time.Now().UnixNano(), len(q.Choices))
	ch := make(chan interaction.Answer, 1)
	p := &pendingQuestion{id: id, q: q, ch: ch}
	t.turn.mu.Lock()
	if t.turn.pending == nil {
		t.turn.pending = map[string]*pendingQuestion{}
	}
	t.turn.pending[id] = p
	t.turn.mu.Unlock()

	choices := make([]map[string]string, 0, len(q.Choices))
	for _, c := range q.Choices {
		choices = append(choices, map[string]string{"label": c.Label(), "decision": string(c)})
	}
	fields := map[string]any{
		"question_id": id, "kind": q.Kind.String(), "title": q.Title, "detail": q.Detail,
		"choices": choices, "default": string(q.Default), "started_at": frameTime(),
	}
	if len(q.Options) > 0 {
		// v0.8.2: the clarifying question's three option texts (option_1 to
		// option_3); absent for every other kind.
		fields["options"] = q.Options
	}
	payload, _ := json.Marshal(fields)
	t.turn.publish("question", questionFrame(payload))

	select {
	case ans := <-ch:
		return ans, nil
	case <-ctx.Done():
		t.turn.dropQuestion(id)
		return interaction.Answer{}, ctx.Err()
	case <-t.turn.cancelC:
		t.turn.dropQuestion(id)
		return interaction.Answer{Cancelled: true}, nil
	}
}

// answer validates and delivers one browser answer.
func (lt *liveTurn) answer(questionID string, ans interaction.Answer) (int, string) {
	lt.mu.Lock()
	p := lt.pending[questionID]
	lt.mu.Unlock()
	if p == nil {
		return 400, "question is not pending"
	}
	ok := false
	for _, c := range p.q.Choices {
		if c == ans.Choice {
			ok = true
			break
		}
	}
	if !ok {
		return 400, "choice is not offered"
	}
	// Typed text is accepted only for a clarifying question's option_4, where
	// it is trimmed, capped and must not be empty.
	text, err := p.q.ValidateText(ans.Choice, ans.Text)
	if err != nil {
		return 400, err.Error()
	}
	ans.Text = text
	select {
	case p.ch <- ans:
	default:
		return 400, "already answered"
	}
	lt.dropQuestion(questionID)
	return 204, ""
}

func (lt *liveTurn) dropQuestion(id string) {
	lt.mu.Lock()
	delete(lt.pending, id)
	lt.mu.Unlock()
}

var _ interaction.Transport = (*webTransport)(nil)

var _ = sync.Mutex{}
