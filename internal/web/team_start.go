package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// lookAtTeam is how often a general lead hears how its teams stand.
const lookAtTeam = 500 * time.Millisecond

// startOrdered does one run of a team for the general lead. The turn starts like one from
// the page, with the same checks, and it shows its questions in its own conversation.
func (s *Server) startOrdered(ctx context.Context, o turn.TeamOrder, news func(turn.TeamNews)) (turn.TeamDone, error) {
	var done turn.TeamDone
	if err := ctx.Err(); err != nil {
		return done, err
	}
	var lt *liveTurn
	over := make(chan turn.Result, 1)
	r, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, "/api/turns", http.NoBody)
	if err != nil {
		return done, err
	}
	w := &keptAnswer{header: http.Header{}}
	s.startTurn(w, r, TurnRequest{Team: o.TeamID, SessionID: o.SessionID, Text: o.Message, money: o.Money, began: func(l *liveTurn) { lt = l }, over: over})
	if lt == nil {
		return done, errors.New(w.why())
	}
	tick := time.NewTicker(lookAtTeam)
	defer tick.Stop()
	stop := ctx.Done()
	var before turn.TeamNews
	for {
		now := turn.TeamNews{SessionID: lt.session, Line: lt.team.lineNow()}
		now.Line.Asks = lt.asks()
		if now.Line.State != before.Line.State || now.Line.Asks != before.Line.Asks || now.Line.Spent != before.Line.Spent || before.SessionID == "" {
			before = now
			news(now)
		}
		select {
		case res := <-over:
			return s.orderedRun(context.WithoutCancel(ctx), lt.session, res), nil
		case <-stop:
			lt.stop(true)
			stop = nil
		case <-tick.C:
		}
	}
}

// orderedRun reads how the newest run of a conversation ended.
func (s *Server) orderedRun(ctx context.Context, id string, res turn.Result) turn.TeamDone {
	done := turn.TeamDone{TeamNews: turn.TeamNews{SessionID: id, Line: team.Line{State: team.RunPaused, Why: res.Reason}}, Outcome: res.Outcome, Strangers: true, EndedAt: time.Now()}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return done
	}
	runs, err := svc.TeamRuns(ctx, id)
	if err != nil || len(runs) == 0 {
		return done
	}
	run := runs[len(runs)-1]
	var board struct {
		Line      team.Line `json:"line"`
		Strangers *bool     `json:"strangers"`
	}
	if json.Unmarshal(run.State, &board) != nil {
		return done
	}
	stands(&board.Line, false)
	done.Line, done.Turn, done.Report = board.Line, run.Turn, run.Report
	done.Strangers = board.Strangers == nil || *board.Strangers
	if run.EndedAt != nil {
		done.EndedAt = *run.EndedAt
	}
	return done
}

// settlePlan says of no team that it works, in the plan of a general lead that was stored
// in the middle.
func settlePlan(board map[string]any) {
	plan, _ := board["plan"].(map[string]any)
	rows, _ := plan["rows"].([]any)
	for _, one := range rows {
		row, _ := one.(map[string]any)
		switch row["state"] {
		case string(turn.RowWaits):
			row["state"], row["why"] = string(turn.RowNever), turn.WhyClosed
		case string(turn.RowWorks), string(turn.RowQueued), string(turn.RowAsks):
			row["state"], row["why"] = string(turn.RowPaused), turn.WhyClosed
		}
	}
}

// keptAnswer holds the answer of a handler that no browser waits for.
type keptAnswer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *keptAnswer) Header() http.Header         { return w.header }
func (w *keptAnswer) WriteHeader(status int)      { w.status = status }
func (w *keptAnswer) Write(p []byte) (int, error) { return w.body.Write(p) }

func (w *keptAnswer) why() string {
	var said struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(w.body.Bytes(), &said) == nil && said.Error.Message != "" {
		return said.Error.Message
	}
	return "the team could not be started"
}
