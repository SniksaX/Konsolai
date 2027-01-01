package web

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/look"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// teamRunFrame is the type of the event with the state of a run. The stream keeps only
// the last one, which has all of it.
const teamRunFrame = "team_run"

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/sessions/{id}/team", s.teamRoute(s.showTeamRuns))
		mux.HandleFunc("/api/sessions/{id}/team", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/sessions/{id}/team/talk", s.teamRoute(s.teamTalk))
		mux.HandleFunc("/api/sessions/{id}/team/talk", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/sessions/{id}/team/pages/{hash}", s.teamRoute(s.teamPage))
		mux.HandleFunc("/api/sessions/{id}/team/pages/{hash}", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/sessions/{id}/team/pages/{hash}/parts", s.teamRoute(s.teamPageParts))
		mux.HandleFunc("/api/sessions/{id}/team/pages/{hash}/parts", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/sessions/{id}/team/message", s.teamRoute(s.tellTeam))
		mux.HandleFunc("/api/sessions/{id}/team/message", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/sessions/{id}/team/stop", s.teamRoute(s.stopWorker))
		mux.HandleFunc("/api/sessions/{id}/team/stop", fileMethodNotAllowed)
	})
}

// liveTeam is the team, or the general lead, of a running turn.
type liveTeam struct {
	id int64
	lt *liveTurn // set before the turn starts

	mu   sync.Mutex
	t    *team.Team // nil while nobody works
	line team.Line
	// money is a higher limit that came before the team began.
	money float64
	// most is what the plan of a general lead gives the run, or 0. A change of the card
	// does not raise it.
	most float64
}

func (l *liveTeam) works(t *team.Team) {
	l.mu.Lock()
	l.t = t
	money := l.money
	l.mu.Unlock()
	if t != nil && money > 0 {
		_ = t.MoreMoney(money)
	}
}

func (l *liveTeam) team() *team.Team {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.t
}

// moreMoney raises the limit of the run at once. A lower one counts from the next run on.
func (l *liveTeam) moreMoney(limit float64) {
	l.mu.Lock()
	if l.most > 0 {
		limit = min(limit, l.most)
	}
	l.money = max(l.money, limit)
	t := l.t
	l.mu.Unlock()
	if t != nil && limit > 0 {
		_ = t.MoreMoney(limit)
	}
}

func (l *liveTeam) lineNow() team.Line {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.line
}

func (l *liveTeam) board(b team.Board, report string) { l.publish(b.Line, b, report) }

func (l *liveTeam) general(b turn.GeneralBoard) { l.publish(b.Line, b, "") }

func (l *liveTeam) publish(line team.Line, board any, report string) {
	l.mu.Lock()
	l.line = line
	l.mu.Unlock()
	raw, err := json.Marshal(board)
	if err != nil {
		return
	}
	data, err := json.Marshal(map[string]any{"version": event.Version, "type": teamRunFrame,
		"data": map[string]any{"board": json.RawMessage(redact.JSON(raw)), "report": redact.String(report)}})
	if err == nil {
		l.lt.publish(teamRunFrame, data)
	}
}

// turnsOfTeam are the turns that this team does now.
func (s *Server) turnsOfTeam(id int64) []*liveTurn {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	return slices.DeleteFunc(s.activeTurnsLocked(), func(lt *liveTurn) bool { return lt.team == nil || lt.team.id != id })
}

// asks is the kind of the question that is open, or "".
func (lt *liveTurn) asks() string {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for _, p := range lt.pending {
		if p.waits() {
			return p.q.Kind.String()
		}
	}
	return ""
}

// What a conversation of a team needs from the user.
const (
	needsKeep     = "keep"     // the question about the work is open
	needsYes      = "yes"      // another question is open
	needsDecision = "decision" // the general lead offers choices
	needsGoOn     = "go_on"    // the run stopped, but not because the user stopped it
)

// needsOf is the need behind an open question. asks is its kind, or "".
func needsOf(asks string) string {
	switch asks {
	case "":
		return ""
	case interaction.KeepFiles.String():
		return needsKeep
	}
	return needsYes
}

// teamSessionJSON is a conversation of a team in the list.
type teamSessionJSON struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updated_at"`
	// Line is the last run in one line, or null.
	Line  *team.Line `json:"line"`
	Needs string     `json:"needs,omitempty"`
	// AsksFor are the conversations of its teams whose question the general lead shows.
	AsksFor []string `json:"asks_for,omitempty"`
}

// teamSessions puts the conversations under their teams, with what each run does now.
func (s *Server) teamSessions(teams []store.Team, rows []store.TeamSession) map[int64][]teamSessionJSON {
	out := map[int64][]teamSessionJSON{}
	byID := map[int64]store.Team{}
	for _, t := range teams {
		byID[t.ID] = t
	}
	for _, row := range rows {
		one := teamSessionJSON{ID: row.ID, Title: row.Title, UpdatedAt: row.LastActivity.UTC().Format(time.RFC3339)}
		t := byID[*row.TeamID]
		lt := s.runningTurnForSession(row.ID)
		var line team.Line
		if len(row.Line) > 0 && json.Unmarshal(row.Line, &line) == nil {
			one.Line = &line
		}
		switch {
		case lt != nil && lt.team == nil:
			// No team does this turn: it starts the app, or asks about the files again.
			stands(&line, false)
			one.Needs = needsOf(lt.asks())
		case lt != nil:
			line = lt.team.lineNow()
			if line.State == "" {
				line.State = team.RunWorks // it is about to begin
			}
			one.Line = &line
			line.Asks = lt.asks()
			one.Needs = needsOf(line.Asks)
		case one.Line == nil:
		default:
			stands(&line, team.InUse(turn.TeamSessionDir(row.ID)))
			if line.State == team.RunPaused && line.Why != "" {
				one.Needs = needsGoOn
			}
			if t.General && line.State == team.RunOver && len(line.Teams) > 0 && !followed(t, line, row, teams, rows) {
				one.Needs = needsDecision
			}
		}
		out[t.ID] = append(out[t.ID], one)
	}
	return out
}

// followed says that a team of the choices got a message after they were offered, or that
// none of these teams is there any more.
func followed(general store.Team, line team.Line, offered store.TeamSession, teams []store.Team, rows []store.TeamSession) bool {
	if offered.Run.EndedAt == nil {
		return false
	}
	left := false
	for _, t := range teams {
		// A team can get another name. Only an older line has no ids.
		of := slices.Contains(line.TeamIDs, t.ID) || len(line.TeamIDs) == 0 && slices.Contains(line.Teams, t.Name)
		if t.ProjectID != general.ProjectID || !of {
			continue
		}
		left = true
		if slices.ContainsFunc(rows, func(r store.TeamSession) bool {
			return *r.TeamID == t.ID && r.Run.Turn > 0 && r.Run.StartedAt.After(*offered.Run.EndedAt)
		}) {
			return true
		}
	}
	return !left
}

// stands corrects the stored state of a run that no turn of this process does. elsewhere
// says that another Konsolai works on it.
func stands(line *team.Line, elsewhere bool) {
	if elsewhere || line.State != team.RunWorks && line.State != team.RunQueued {
		return
	}
	line.State, line.Working = team.RunPaused, 0
	if line.Why == "" {
		line.Why = turn.WhyClosed
	}
}

// teamSession is the conversation of the path and its team.
func (s *Server) teamSession(svc session.TeamsService, r *http.Request) (store.Session, store.Team, error) {
	sess, err := s.opts.Sessions.SessionByID(r.Context(), r.PathValue("id"))
	if err != nil || sess.TeamID == nil || sess.Profile != s.opts.Profile {
		return sess, store.Team{}, store.ErrSessionNotFound
	}
	t, err := svc.Team(r.Context(), s.opts.Profile, *sess.TeamID)
	return sess, t, err
}

// teamRunJSON is what the team did for one message.
type teamRunJSON struct {
	Turn int `json:"turn"`
	// UserSeq is the seq of that message, or 0.
	UserSeq int            `json:"user_seq"`
	Live    bool           `json:"live"`
	Board   map[string]any `json:"board"`
	Report  string         `json:"report"`
	// StartedAt and EndedAt are the real times. EndedAt is null while it works.
	StartedAt string  `json:"started_at"`
	EndedAt   *string `json:"ended_at"`
}

// showTeamRuns answers GET /api/sessions/{id}/team with all runs of a conversation.
func (s *Server) showTeamRuns(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	sess, t, err := s.teamSession(svc, r)
	if err != nil {
		return err
	}
	// The turn first: a run that ends meanwhile is then stored already.
	lt := s.runningTurnForSession(sess.ID)
	runs, err := svc.TeamRuns(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	msgs, err := s.opts.Sessions.LoadMessages(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	var seqs []int
	for _, m := range msgs {
		if m.Role == "user" {
			seqs = append(seqs, m.Seq)
		}
	}
	out := []teamRunJSON{}
	for i, run := range runs {
		one := teamRunJSON{Turn: run.Turn, Report: run.Report, StartedAt: run.StartedAt.UTC().Format(time.RFC3339),
			Live: lt != nil && lt.team != nil && i == len(runs)-1 && run.EndedAt == nil}
		if run.EndedAt != nil {
			ended := run.EndedAt.UTC().Format(time.RFC3339)
			one.EndedAt = &ended
		}
		if run.Turn <= len(seqs) {
			one.UserSeq = seqs[run.Turn-1]
		}
		var head struct {
			Line team.Line `json:"line"`
		}
		if json.Unmarshal(run.State, &one.Board) != nil || json.Unmarshal(run.State, &head) != nil {
			continue
		}
		if !one.Live {
			was := head.Line.State
			// Who works now does the last run. One before it was cut off.
			stands(&head.Line, i == len(runs)-1 && team.InUse(turn.TeamSessionDir(sess.ID)))
			one.Board["line"] = head.Line
			if was != head.Line.State {
				settleBoard(one.Board)
				settlePlan(one.Board)
			}
		}
		out = append(out, one)
	}
	body := map[string]any{"team": teamHead(t), "runs": out}
	// The lead hears a message only at work. The page asks before it offers that.
	body["hears"] = false
	if lt != nil && lt.team != nil {
		t := lt.team.team()
		body["hears"] = t != nil && t.Hears()
	}
	writeJSON(w, http.StatusOK, body)
	return nil
}

// teamHead names a team in the answers about its conversations.
func teamHead(t store.Team) map[string]any {
	return map[string]any{"id": t.ID, "name": t.Name, "general": t.General, "project_id": orNoProject(t.ProjectID)}
}

// teamOfSession is the team as the detail of a session names it, or nil.
func (s *Server) teamOfSession(ctx context.Context, id int64) any {
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return nil
	}
	t, err := svc.Team(ctx, s.opts.Profile, id)
	if err != nil {
		s.logHistoryError("team of a session", err)
		return nil
	}
	return teamHead(t)
}

func orNoProject(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// settleBoard says of nobody that he works, in a board that was stored in the middle.
func settleBoard(board map[string]any) {
	for _, key := range []string{"members", "tasks"} {
		rows, _ := board[key].([]any)
		for _, one := range rows {
			row, _ := one.(map[string]any)
			for _, field := range []string{"state", "status"} {
				if row[field] == "working" {
					row[field] = "paused"
				}
			}
		}
	}
}

// teamTalk answers GET /api/sessions/{id}/team/talk?worker=api&turn=2: what one member said
// and did. While the run lies on disk it is read there, and later with the session. Without
// turn the answer has the runs of the whole conversation.
func (s *Server) teamTalk(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	sess, _, err := s.teamSession(svc, r)
	if err != nil {
		return err
	}
	worker, turnText := r.URL.Query().Get("worker"), r.URL.Query().Get("turn")
	no, err := strconv.Atoi(turnText)
	if worker == "" || turnText != "" && err != nil {
		return badTeam("worker is missing, or turn is no number")
	}
	runs, err := svc.TeamRuns(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	talks, err := s.opts.Sessions.ListAgentRuns(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	talks = slices.DeleteFunc(talks, func(one store.AgentRun) bool { return one.Agent != worker })
	if len(runs) > 0 {
		last := runs[len(runs)-1]
		if talk := team.Talk(turn.TeamSessionDir(sess.ID), worker); len(talk) > 0 {
			raw, err := json.Marshal(talk)
			if err != nil {
				return err
			}
			talks = slices.DeleteFunc(talks, func(one store.AgentRun) bool { return one.Turn == last.Turn })
			talks = append(talks, store.AgentRun{Turn: last.Turn, Agent: worker, StartedAt: last.StartedAt, EndedAt: last.EndedAt, Transcript: raw})
		}
	}
	if turnText == "" {
		writeJSON(w, http.StatusOK, map[string]any{"talks": agentRunRows(wholeTalks(talks), nil, sess.CWD)})
		return nil
	}
	if talks = slices.DeleteFunc(talks, func(one store.AgentRun) bool { return one.Turn != no }); len(talks) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"talk": nil})
		return nil
	}
	writeJSON(w, http.StatusOK, map[string]any{"talk": agentRunRows(talks[len(talks)-1:], nil, sess.CWD)[0]})
	return nil
}

// wholeTalks leaves out the talk of a run that was paused and went on: the later one has
// all of it.
func wholeTalks(talks []store.AgentRun) []store.AgentRun {
	var out []store.AgentRun
	var before []llm.Message
	for _, one := range talks {
		var now []llm.Message
		if json.Unmarshal(one.Transcript, &now) != nil || len(now) == 0 {
			continue
		}
		// A call that the pause cut off got an answer that the file does not have.
		had := len(before)
		for had > 0 && before[had-1].Role == llm.RoleTool {
			had--
		}
		if had > 0 && len(now) >= had && slices.EqualFunc(before[:had], now[:had], func(a, b llm.Message) bool { return reflect.DeepEqual(a, b) }) {
			out = out[:len(out)-1]
		}
		out, before = append(out, one), now
	}
	return out
}

var errNoTeamWorks = teamRefused{http.StatusConflict, "idle", "The team does not work now."}

// tellTeam gives a message to the lead at work, which reads it before its next step. With
// worker it is for this member, and the answer says how it stands in the conversation.
func (s *Server) tellTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Text   string `json:"text"`
		Worker string `json:"worker"`
		// Pick is the element of a picture that the words are about.
		Pick *design.Picked `json:"pick"`
		// FromGeneral is TurnRequest.FromGeneral.
		FromGeneral string `json:"from_general"`
	}
	if decodeProjectPrefsBody(r, &body) != nil || strings.TrimSpace(body.Text) == "" {
		return badTeam("text is missing")
	}
	text := strings.TrimSpace(body.Text)
	if body.Pick != nil {
		// A picture does not say from which file an element comes.
		picked, err := design.Project{}.Check(design.Picked{Element: body.Pick.Element, Text: body.Pick.Text, Selector: body.Pick.Selector})
		if err != nil {
			return err
		}
		text += picked.Block()
	}
	t, err := s.teamAtWork(svc, r)
	if err != nil {
		return err
	}
	idle := teamRefused{http.StatusConflict, "idle", "The lead does not read messages now. Answer the open question, or write when the turn is over."}
	if body.Worker != "" {
		said, ok := t.TellWorker(body.Worker, text)
		if !ok {
			return idle
		}
		said, _, _ = design.Split(said)
		writeJSON(w, http.StatusOK, map[string]string{"said": said})
		return nil
	}
	if !t.Tell(text) {
		return idle
	}
	if sess, of, err := s.teamSession(svc, r); err == nil {
		s.follow(r.Context(), sess.ID, of.ID, body.FromGeneral)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) teamAtWork(svc session.TeamsService, r *http.Request) (*team.Team, error) {
	sess, _, err := s.teamSession(svc, r)
	if err != nil {
		return nil, err
	}
	if lt := s.runningTurnForSession(sess.ID); lt != nil && lt.team != nil {
		if t := lt.team.team(); t != nil {
			return t, nil
		}
	}
	return nil, errNoTeamWorks
}

// teamPage answers with a picture of a page that a worker of this team looked at. It is in
// memory alone: a pause and the end keep the newest one until Konsolai starts again.
func (s *Server) teamPage(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	data, _, err := s.pagePicture(svc, r)
	if err != nil {
		return err
	}
	writeLookPicture(w, data)
	return nil
}

// teamPageParts answers with the elements that such a picture shows.
func (s *Server) teamPageParts(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	_, parts, err := s.pagePicture(svc, r)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"parts": append([]look.Part{}, parts...)})
	return nil
}

func (s *Server) pagePicture(svc session.TeamsService, r *http.Request) ([]byte, []look.Part, error) {
	sess, _, err := s.teamSession(svc, r)
	if err != nil {
		return nil, nil, err
	}
	if lt := s.runningTurnForSession(sess.ID); lt != nil && lt.team != nil {
		if t := lt.team.team(); t != nil {
			data, parts := t.PagePicture(r.PathValue("hash"))
			return data, parts, nil
		}
	}
	data, parts := team.PausedPicture(turn.TeamSessionDir(sess.ID), r.PathValue("hash"))
	if data == nil {
		return nil, nil, errNoTeamWorks
	}
	return data, parts, nil
}

// stopWorker ends what one worker does. The others go on, and the lead hears it.
func (s *Server) stopWorker(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Worker string `json:"worker"`
	}
	if decodeProjectPrefsBody(r, &body) != nil || body.Worker == "" {
		return badTeam("worker is missing")
	}
	t, err := s.teamAtWork(svc, r)
	if err != nil {
		return err
	}
	if !t.StopWorker(body.Worker) {
		return teamRefused{http.StatusConflict, "idle", "This worker has nothing to do now."}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
