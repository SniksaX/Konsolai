package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// A general lead follows the teams that report to it: it shows their questions, which only
// the user answers, and it writes what came out when a run is over. What the user began from
// one of its conversations comes back there, and everything else in its newest one.

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions/{id}/team/asks", s.teamRoute(s.teamAsks))
		mux.HandleFunc("/api/sessions/{id}/team/asks", fileMethodNotAllowed)
	})
}

// follow books that the user sent this message from the conversation of a general lead. When
// it cannot, the team works all the same.
func (s *Server) follow(ctx context.Context, sessionID string, teamID int64, general string) {
	if general == "" || teamID == 0 || general == sessionID {
		return
	}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return
	}
	t, err := svc.Team(ctx, s.opts.Profile, teamID)
	if err != nil || t.General || !t.ToGeneral {
		return
	}
	from, err := s.opts.Sessions.SessionByID(ctx, general)
	if err != nil || from.TeamID == nil || from.Profile != s.opts.Profile {
		return
	}
	if lead, err := svc.Team(ctx, s.opts.Profile, *from.TeamID); err != nil || !lead.General || lead.ProjectID != t.ProjectID {
		return
	}
	runs, err := svc.TeamRuns(ctx, from.ID)
	if err != nil {
		return
	}
	for _, run := range slices.Backward(runs) {
		if run.EndedAt == nil {
			continue // it still writes its own state
		}
		state, added, err := turn.AddSent(run.State, turn.GeneralSent{Team: t.Name, TeamID: t.ID, SessionID: sessionID})
		if err == nil && added {
			run.State = state
			err = svc.SetTeamRun(ctx, run)
		}
		if err != nil {
			trace.Error("team", "a general lead does not follow", "session", sessionID, "error", err)
		}
		return
	}
}

// tellGeneral begins a turn of the general lead that follows this conversation, when a run
// of a team is over. A run that the user stopped or that a limit paused has no result to
// tell, and a plan hears of its teams itself.
func (s *Server) tellGeneral(ctx context.Context, lt *liveTurn, req TurnRequest, stopped bool) {
	if lt.team != nil && req.TeamRun != nil && req.over == nil && !stopped && lt.team.lineNow().State == team.RunOver {
		if svc, err := session.Teams(s.opts.Sessions); err == nil {
			general, err := svc.GeneralOf(ctx, s.opts.Profile, lt.session)
			t, teamErr := svc.Team(ctx, s.opts.Profile, lt.team.id)
			if err == nil && teamErr == nil && general != "" && t.ToGeneral {
				s.newsMu.Lock()
				if s.news == nil {
					s.news = map[string][]string{}
				}
				if !slices.Contains(s.news[general], t.Name) {
					s.news[general] = append(s.news[general], t.Name)
				}
				s.newsMu.Unlock()
			}
		}
	}
	s.sendNews(ctx)
}

// sendNews tells every general lead that is free. One that works hears it after its turn,
// because each turn comes here at its end.
func (s *Server) sendNews(ctx context.Context) {
	s.newsMu.Lock()
	defer s.newsMu.Unlock()
	for id, names := range s.news {
		if s.isClosing() {
			return
		}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/api/turns", http.NoBody)
		if err != nil {
			return
		}
		w := &keptAnswer{header: http.Header{}}
		s.startTurn(w, r, TurnRequest{SessionID: id, Text: turn.TeamsOver(names)})
		if s.runningTurnForSession(id) != nil && w.status != http.StatusCreated || w.status == http.StatusTooManyRequests {
			continue // busy: the end of that turn comes here again
		}
		delete(s.news, id)
		if w.status != http.StatusCreated {
			trace.Error("team", "a general lead did not hear of its teams", "session", id, "error", w.why())
		}
	}
}

// teamsNow are the teams that work in this process, with what everybody does.
func (s *Server) teamsNow() []turn.TeamNow {
	var out []turn.TeamNow
	for _, lt := range s.activeTurns() {
		if lt.team == nil {
			continue
		}
		line := lt.team.lineNow()
		now := turn.TeamNow{TeamID: lt.team.id, SessionID: lt.session, Since: lt.startedAt, Spent: line.Spent, Money: line.Money}
		if q, _, ok := lt.openQuestion(); ok {
			now.Asks = q.Title
		}
		if t := lt.team.team(); t != nil {
			board, doing, strangers := t.Now()
			now.Stands, now.Strangers = board.Standing(time.Now(), doing, team.Held(turn.TeamSessionDir(lt.session))), strangers
		} else if line.State == team.RunQueued {
			now.Stands = s.queuedWords()
		}
		out = append(out, now)
	}
	return out
}

// queuedWords is why a team in the line has not begun. It is no matter of files or of a yes.
func (s *Server) queuedWords() string {
	most := ""
	if cfg, _, err := s.loadConfig(); err == nil {
		most = fmt.Sprintf(" At most %d work at the same time (the setting team_runs).", cfg.TeamRuns())
	}
	return "It has not begun: it waits for a free place, and starts by itself when another team ends." + most + " It does not wait for files or for an answer of the user."
}

// activeTurns are the turns that run now. What is asked of them must not hold turnMu.
func (s *Server) activeTurns() []*liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return s.activeTurnsLocked()
}

// openQuestion is the question that the turn cannot go on without, and its fields for the page.
func (lt *liveTurn) openQuestion() (interaction.Question, map[string]any, bool) {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for _, p := range lt.pending {
		if p.waits() {
			return p.q, questionFields(p), true
		}
	}
	return interaction.Question{}, nil, false
}

// askThroughGeneral marks the conversation of a general lead whose teams wait for the user.
func (s *Server) askThroughGeneral(ctx context.Context, svc session.TeamsService, teams []store.Team, of map[int64][]teamSessionJSON) {
	for _, t := range teams {
		if t.General || !t.ToGeneral {
			continue
		}
		for _, one := range of[t.ID] {
			if one.Needs != needsKeep && one.Needs != needsYes {
				continue
			}
			id, err := svc.GeneralOf(ctx, s.opts.Profile, one.ID)
			if err != nil || id == "" {
				continue
			}
			for _, rows := range of {
				for i := range rows {
					if rows[i].ID == id {
						rows[i].AsksFor = append(rows[i].AsksFor, one.ID)
						if rows[i].Needs == "" || rows[i].Needs == needsDecision {
							rows[i].Needs = one.Needs
						}
					}
				}
			}
		}
	}
}

// teamAskJSON is the open question of a team. Its answer goes to the turn of the team, as
// from its own conversation.
type teamAskJSON struct {
	Team      string          `json:"team"`
	SessionID string          `json:"session_id"`
	TurnID    string          `json:"turn_id"`
	Question  map[string]any  `json:"question"`
	Board     json.RawMessage `json:"board,omitempty"`
}

// teamAsks answers GET /api/sessions/{id}/team/asks: the questions of the teams that this
// general lead follows.
func (s *Server) teamAsks(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	sess, t, err := s.teamSession(svc, r)
	if err != nil {
		return err
	}
	out := []teamAskJSON{}
	if !t.General {
		writeJSON(w, http.StatusOK, map[string]any{"asks": out})
		return nil
	}
	for _, lt := range s.activeTurns() {
		_, fields, ok := lt.openQuestion()
		if lt.team == nil || !ok {
			continue
		}
		of, err := svc.Team(r.Context(), s.opts.Profile, lt.team.id)
		if err != nil || of.General || !of.ToGeneral {
			continue
		}
		if id, err := svc.GeneralOf(r.Context(), s.opts.Profile, lt.session); err != nil || id != sess.ID {
			continue
		}
		out = append(out, teamAskJSON{Team: of.Name, SessionID: lt.session, TurnID: lt.id, Question: fields, Board: lastBoard(r.Context(), svc, lt.session)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"asks": out})
	return nil
}

// lastBoard is the newest state of a team, for the card of its question.
func lastBoard(ctx context.Context, svc session.TeamsService, id string) json.RawMessage {
	runs, err := svc.TeamRuns(ctx, id)
	if err != nil || len(runs) == 0 {
		return nil
	}
	return json.RawMessage(runs[len(runs)-1].State)
}
