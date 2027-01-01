package web

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// questionFrame builds the wire payload of a question frame: the same
// version-stamped envelope every event frame carries, so the browser's SSE
// parser (which rejects a frame without "version") accepts a pending question.
// The inner object is the question payload itself.
func questionFrame(payload []byte) []byte { return webFrame("question", payload) }

func webFrame(typ string, payload []byte) []byte {
	env, err := json.Marshal(map[string]any{
		"version": event.Version, "type": typ, "data": json.RawMessage(payload),
	})
	if err != nil {
		return payload
	}
	return env
}

type pendingQuestion struct {
	id string
	// frame is the question's place in the turn's frames.
	frame uint64
	q     interaction.Question
	ch    chan interaction.Answer
	since time.Time
}

// waits reports a question that the turn cannot go on without. The card of the
// last check only lets the user skip it: the turn works meanwhile.
func (p *pendingQuestion) waits() bool { return p.q.Kind != interaction.CheckRunning }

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
	p := &pendingQuestion{id: id, q: q, ch: ch, since: time.Now()}
	fields := questionFields(p)
	fields["started_at"] = frameTime()
	payload, _ := json.Marshal(fields)
	t.turn.mu.Lock()
	if t.turn.pending == nil {
		t.turn.pending = map[string]*pendingQuestion{}
	}
	t.turn.pending[id] = p
	subs := t.turn.appendLocked("question", questionFrame(payload))
	p.frame = t.turn.nextID
	t.turn.mu.Unlock()
	notifySubs(subs)

	select {
	case ans := <-ch:
		t.turn.dropQuestion(id) // before the turn goes on, and can end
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
	// Text is accepted only for a clarifying question's option_4 (typed), a
	// keep_files question's keep_some (group numbers) and change.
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

// goesOn reports a question after which the same turn can work for a long time.
// Every open page then hears that it ended.
func goesOn(q interaction.Question) bool {
	switch q.Kind {
	case interaction.CheckRunning, interaction.ShowPlan, interaction.StartTeams, interaction.RemoteConfirm, interaction.MCPPrivate:
		return true
	}
	return q.Kind == interaction.KeepFiles && len(q.Options) == 0
}

// dropQuestion ends a question. It shows the real text of files and commands,
// also of secrets, so the frame that stays for a replay loses it.
func (lt *liveTurn) dropQuestion(id string) {
	lt.mu.Lock()
	p := lt.pending[id]
	delete(lt.pending, id)
	if p == nil {
		lt.mu.Unlock()
		return
	}
	if p.waits() {
		lt.waited += time.Since(p.since)
	}
	defer func() {
		var subs []chan struct{}
		if goesOn(p.q) {
			payload, _ := json.Marshal(map[string]string{"question_id": id})
			subs = lt.appendLocked("question_ended", webFrame("question_ended", payload))
		}
		lt.mu.Unlock()
		notifySubs(subs)
	}()
	for i := range lt.frames {
		if lt.frames[i].id == p.frame {
			gone := *p
			gone.q.Title, gone.q.Detail, gone.q.Diff, gone.q.Options = redact.String(p.q.Title), "", "", nil
			gone.q.Review, gone.q.Access, gone.q.Plan, gone.q.App = nil, nil, nil, nil
			payload, _ := json.Marshal(questionFields(&gone))
			lt.frames[i].data = questionFrame(payload)
		}
	}
}

var _ interaction.Transport = (*webTransport)(nil)

var _ = sync.Mutex{}
