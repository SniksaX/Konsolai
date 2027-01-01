package turn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/trace"
)

const (
	// boardEvery is how often the page hears about a run, and boardSaved how often its
	// state is stored while it works.
	boardEvery = 500 * time.Millisecond
	boardSaved = 5 * time.Second
	slotEvery  = 500 * time.Millisecond
)

// slotLine lets one run after the other look for a free place, in the order they came.
// Go wakes who waits longest first.
var slotLine = make(chan struct{}, 1)

// teamSlot waits until fewer than most team runs work, over all Konsolai of this user on
// this computer. waits is called once when there is a line.
func teamSlot(ctx context.Context, most int, waits func()) (free func(), err error) {
	dir := filepath.Join(teamsDir(), "slots")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	try := func() (func(), error) {
		for i := 1; i <= most; i++ {
			lock, err := team.LockFile(filepath.Join(dir, fmt.Sprintf("%d", i)))
			if err == nil {
				return func() { lock.Close() }, nil
			}
			if !errors.Is(err, team.ErrInUse) {
				return nil, err
			}
		}
		return nil, nil
	}
	select {
	case slotLine <- struct{}{}:
	default:
		waits()
		waits = func() {}
		select {
		case slotLine <- struct{}{}:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	defer func() { <-slotLine }()
	for {
		if free, err := try(); free != nil || err != nil {
			return free, err
		}
		waits()
		waits = func() {}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(slotEvery):
		}
	}
}

// teamLog tells the page about a run and stores it. Everything of it is best effort: the
// run itself lies on disk.
type teamLog struct {
	r     *Runner
	req   Request
	tt    teamTurn
	turn  int
	began time.Time
	ctx   context.Context

	news chan struct{}
	quit chan struct{}
	done sync.WaitGroup
	// sending keeps the last board from being older than one before.
	sending sync.Mutex
	saved   time.Time
	last    team.Board
	closed  bool
}

func (r *Runner) beginTeamLog(ctx context.Context, req Request, tt teamTurn) *teamLog {
	l := &teamLog{r: r, req: req, tt: tt, began: time.Now(), ctx: context.WithoutCancel(ctx), news: make(chan struct{}, 1), quit: make(chan struct{})}
	if req.Team.Stored {
		l.turn = r.nextTurn(ctx, tt.sessionID, req.ReuseUserMessage)
	}
	return l
}

// nextTurn is the number of the message that this turn answers. Turns are counted by the
// messages of the user, and this one is not stored yet. It is 0 when nobody can count
// them, such as after an error of the database: then the run is not stored, because a
// wrong number would write over an earlier run.
func (r *Runner) nextTurn(ctx context.Context, sessionID string, stored bool) int {
	svc := r.mem().Service()
	if svc == nil {
		return 0
	}
	msgs, err := svc.LoadMessages(ctx, sessionID)
	if err != nil {
		trace.Error("team", "a run is not stored", "session", sessionID, "error", err)
		return 0
	}
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			n++
		}
	}
	if !stored {
		n++
	}
	return max(n, 1)
}

// changed runs with the state of the team locked, so it only wakes the other side.
func (l *teamLog) changed() {
	select {
	case l.news <- struct{}{}:
	default:
	}
}

func (l *teamLog) queued(card team.Card) {
	b := team.EmptyBoard(card, l.tt.guard == nil)
	b.Line.State, b.Strangers = team.RunQueued, l.tt.strangers
	l.send(b, "", true)
}

// works follows a team until end.
func (l *teamLog) works(t *team.Team) {
	if l.req.Team.Turn != nil {
		l.req.Team.Turn(t)
	}
	l.send(t.Board(), "", true)
	l.done.Add(1)
	go func() {
		defer l.done.Done()
		for {
			select {
			case <-l.quit:
				return
			case <-l.news:
			}
			l.send(t.Board(), "", false)
			select {
			case <-l.quit:
				return
			case <-time.After(boardEvery):
			}
		}
	}()
}

func (l *teamLog) stop() {
	if !l.closed {
		l.closed = true
		close(l.quit)
		l.done.Wait()
		if l.req.Team.Turn != nil {
			l.req.Team.Turn(nil)
		}
	}
}

// over stores how the run stands at the end of the turn, and what the workers said. why
// is what ended the turn when it was not the user, or "".
func (l *teamLog) over(t *team.Team, dir, why string) {
	l.stop()
	b, report := t.Board(), ""
	if b.Line.State == team.RunOver {
		report = t.Report()
	} else {
		b.Line.State = team.RunPaused
		if b.Line.Why == "" {
			b.Line.Why = redact.String(why)
		}
	}
	l.end()
	l.finish(b, report)
	l.storeTalks(b, dir, t.Snapshot().Used)
}

// end closes the row of a run that did not start.
func (l *teamLog) end() {
	l.stop()
	l.sending.Lock()
	b := l.last
	l.sending.Unlock()
	if b.Line.State == team.RunQueued {
		b.Line.State = team.RunPaused
		if l.req.Team.Closing != nil && l.req.Team.Closing() {
			b.Line.Why = WhyClosed
		}
		l.finish(b, "")
	}
}

func (l *teamLog) finish(b team.Board, report string) {
	l.sending.Lock()
	defer l.sending.Unlock()
	l.last = b
	if l.req.Team.Board != nil {
		l.req.Team.Board(b, report)
	}
	now := time.Now()
	l.store(b, report, &now)
}

func (l *teamLog) send(b team.Board, report string, now bool) {
	l.sending.Lock()
	defer l.sending.Unlock()
	if l.req.Team.Board != nil {
		l.req.Team.Board(b, report)
	}
	// What the lists show is stored at once, the rest now and then.
	if now || b.Line.Working != l.last.Line.Working || len(b.Tasks) != len(l.last.Tasks) || time.Since(l.saved) >= boardSaved {
		l.saved = time.Now()
		l.store(b, report, nil)
	}
	l.last = b
}

func (l *teamLog) store(b team.Board, report string, ended *time.Time) {
	if !l.req.Team.Stored || l.tt.sessionID == "" || l.turn == 0 {
		return
	}
	teams, err := session.Teams(l.r.mem().Service())
	if err != nil {
		return
	}
	state, err := json.Marshal(b)
	if err != nil {
		return
	}
	ctx, cancel := l.r.mem().Isolated(l.ctx)
	defer cancel()
	if err := teams.SetTeamRun(ctx, store.TeamRun{SessionID: l.tt.sessionID, Turn: l.turn, Status: string(b.Line.State), State: redact.JSON(state), Report: report, StartedAt: l.began, EndedAt: ended}); err != nil {
		l.r.mem().Fail(err)
	}
}

// storeTalks keeps what each worker said and did with the session, as for a sub-agent.
// The files of the run go when it is over.
func (l *teamLog) storeTalks(b team.Board, dir string, used map[string]team.Tokens) {
	svc := l.r.mem().Service()
	if !l.req.Team.Stored || svc == nil || l.turn == 0 {
		return
	}
	for _, m := range b.Members[min(1, len(b.Members)):] {
		talk := team.Talk(dir, m.Name)
		raw, err := json.Marshal(talk)
		if len(talk) == 0 || err != nil {
			continue
		}
		now := time.Now()
		ctx, cancel := l.r.mem().Isolated(l.ctx)
		_, err = svc.RecordAgentRun(ctx, l.tt.sessionID, store.AgentRun{Turn: l.turn, Agent: m.Name, Name: m.Title, Effort: m.Effort, Task: m.Role, Status: "done",
			Model: m.Model, TokensIn: used[m.Name].In, TokensOut: used[m.Name].Out, StartedAt: l.began, EndedAt: &now, Transcript: raw})
		cancel()
		if err != nil {
			l.r.mem().Fail(err)
		}
	}
}
