package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// teamSessionCap is how many conversations of all teams the list has.
const teamSessionCap = 500

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/teams", s.listTeams)
		mux.HandleFunc("POST /api/teams", s.teamRoute(s.createTeam))
		mux.HandleFunc("/api/teams", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/teams/suggest", s.teamRoute(s.suggestTeam))
		mux.HandleFunc("GET /api/teams/{team}", s.teamRoute(s.showTeam))
		mux.HandleFunc("PATCH /api/teams/{team}", s.teamRoute(s.changeTeam))
		mux.HandleFunc("DELETE /api/teams/{team}", s.teamRoute(s.deleteTeam))
		mux.HandleFunc("/api/teams/{team}", fileMethodNotAllowed)
		mux.HandleFunc("POST /api/teams/{team}/copy", s.teamRoute(s.copyTeam))
		mux.HandleFunc("/api/teams/{team}/copy", fileMethodNotAllowed)
		mux.HandleFunc("GET /api/mcp", s.listMCP)
		mux.HandleFunc("/api/mcp", fileMethodNotAllowed)
		mux.HandleFunc("PATCH /api/mcp/{name}", s.changeMCP)
		mux.HandleFunc("/api/mcp/{name}", fileMethodNotAllowed)
	})
}

// teamRefused is an answer to the user that is no failure of the server.
type teamRefused struct {
	status     int
	code, text string
}

func (e teamRefused) Error() string { return e.text }

func badTeam(text string) error { return teamRefused{http.StatusBadRequest, "bad_request", text} }

// teamRoute gives a handler the teams and turns its error into the answer.
func (s *Server) teamRoute(do func(session.TeamsService, http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svc, err := session.Teams(s.opts.Sessions)
		if err != nil {
			writeError(w, http.StatusNotImplemented, "no_database", session.TeamErrorText(err))
			return
		}
		if err := do(svc, w, r); err != nil {
			s.writeTeamError(w, err)
		}
	}
}

func (s *Server) writeTeamError(w http.ResponseWriter, err error) {
	text := session.TeamErrorText(err)
	switch {
	case errors.Is(err, store.ErrNoTeam):
		writeError(w, http.StatusNotFound, "not_found", text)
	case errors.Is(err, store.ErrTeamNameTaken), errors.Is(err, store.ErrGeneralTaken), errors.Is(err, store.ErrTeamStarted):
		writeError(w, http.StatusConflict, "conflict", text)
	case errors.Is(err, store.ErrTeamChanged):
		writeError(w, http.StatusConflict, "changed", text)
	default:
		s.writeSharedError(w, err)
	}
}

func teamOf(svc session.TeamsService, s *Server, r *http.Request) (store.Team, error) {
	id, err := strconv.ParseInt(r.PathValue("team"), 10, 64)
	if err != nil {
		return store.Team{}, store.ErrNoTeam
	}
	return svc.Team(r.Context(), s.opts.Profile, id)
}

// teamJSON is a team with its card.
type teamJSON struct {
	ID int64 `json:"id"`
	// ProjectID is null for a team without a project.
	ProjectID *int64    `json:"project_id"`
	General   bool      `json:"general"`
	ToGeneral bool      `json:"to_general"`
	Name      string    `json:"name"`
	Card      team.Card `json:"card"`
	// UpdatedAt goes back with a change.
	UpdatedAt string `json:"updated_at"`
	// Conversations counts all, also those that the list does not have.
	Conversations int               `json:"conversations"`
	Sessions      []teamSessionJSON `json:"sessions,omitempty"`
}

func newTeam(t store.Team) (teamJSON, error) {
	card, err := turn.StoredCard(t)
	out := teamJSON{ID: t.ID, General: t.General, ToGeneral: t.ToGeneral, Name: t.Name, Card: card,
		UpdatedAt: t.UpdatedAt.UTC().Format(time.RFC3339Nano), Conversations: t.Sessions}
	if t.ProjectID != 0 {
		out.ProjectID = &t.ProjectID
	}
	if out.Card.Workers == nil {
		out.Card.Workers = []team.Member{}
	}
	return out, err
}

func writeTeam(w http.ResponseWriter, status int, t store.Team) error {
	out, err := newTeam(t)
	if err == nil {
		writeJSON(w, status, out)
	}
	return err
}

// teamServerJSON is an MCP server as a card shows it.
type teamServerJSON struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
	// Strangers says that people the user does not know can write what it shows.
	Strangers bool `json:"strangers"`
}

func mcpServers(cfg config.Config) []teamServerJSON {
	out := []teamServerJSON{}
	for _, name := range cfg.MCPServerNames() {
		m := cfg.MCP.Servers[name]
		out = append(out, teamServerJSON{Name: name, On: m.Enabled, Strangers: m.Strangers()})
	}
	return out
}

// listTeams answers GET /api/teams: the teams of all projects with their conversations,
// and what a card can choose from.
func (s *Server) listTeams(w http.ResponseWriter, r *http.Request) {
	cfg, _, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	body := map[string]any{"on": cfg.Agent.Team, "teams": []teamJSON{}}
	if !cfg.Agent.Team {
		writeJSON(w, http.StatusOK, body)
		return
	}
	body["defaults"], body["max_workers"], body["servers"] = team.DefaultLimits, team.MaxWorkers, mcpServers(cfg)
	body["hosts"] = remoteModels(cfg)
	if days := s.limitsToday(r.Context(), cfg); len(days) > 0 {
		body["day_limits"] = days
	}
	if why, fix := s.teamsMissing(); why != "" {
		body["why"], body["fix"] = why, fix
	}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		body["why"] = session.TeamErrorText(err)
		writeJSON(w, http.StatusOK, body)
		return
	}
	all, err := svc.Teams(r.Context(), s.opts.Profile)
	if err != nil {
		s.writeTeamError(w, err)
		return
	}
	rows, err := svc.TeamSessions(r.Context(), s.opts.Profile, teamSessionCap)
	if err != nil {
		s.writeTeamError(w, err)
		return
	}
	of := s.teamSessions(all, rows)
	s.askThroughGeneral(r.Context(), svc, all, of)
	out := make([]teamJSON, 0, len(all))
	for _, t := range all {
		one, err := newTeam(t)
		if err != nil {
			s.logHistoryError("teams", err) // the others are still there
			continue
		}
		one.Sessions = of[t.ID]
		out = append(out, one)
	}
	body["teams"] = out
	writeJSON(w, http.StatusOK, body)
}

// dayLimitsFor is how long the page sees the same spending of today.
const dayLimitsFor = 10 * time.Second

// limitsToday are the daily limits of the models, so that the page can say before a run that
// one is nearly used up. Without an answer of the database it says nothing.
func (s *Server) limitsToday(ctx context.Context, cfg config.Config) map[string]turn.DayLimit {
	if s.opts.Sessions == nil {
		return nil
	}
	s.dayMu.Lock()
	defer s.dayMu.Unlock()
	same := len(s.dayLimits) > 0 && time.Since(s.dayRead) < dayLimitsFor
	for name, m := range cfg.Models {
		same = same && m.DayLimit == s.dayLimits[name].Limit // a new limit counts at once
	}
	if !same {
		days, err := turn.DayLimits(ctx, s.opts.Sessions, cfg, s.opts.Profile)
		if err != nil {
			return nil
		}
		s.dayLimits, s.dayRead = days, time.Now()
	}
	return s.dayLimits
}

// remoteModels are the hosts of the models that run elsewhere, by the name of the model
// in the settings. A card says with them where the project goes.
func remoteModels(cfg config.Config) map[string]string {
	hosts := map[string]string{}
	for name, m := range cfg.Models {
		if m.Remote() {
			hosts[name] = strings.ToLower(config.URLHost(m.Endpoint))
		}
	}
	return hosts
}

// teamsMissing says why no team can start here and what helps, or "".
func (s *Server) teamsMissing() (why, fix string) {
	if s.sandboxLabel() == "" {
		return "", ""
	}
	why = "Teams need the sandbox, and it does not work here."
	if s.opts.SandboxWhy != nil {
		_, fix = s.opts.SandboxWhy()
	}
	if strings.HasPrefix(fix, "/") {
		return "Teams need the sandbox, and it is off.", "Write " + fix + " as a message to turn it on."
	}
	return why, fix
}

// teamBody is a new team or a change of one. A missing field of a change stays.
type teamBody struct {
	Project   *int64          `json:"project_id"`
	General   bool            `json:"general"`
	ToGeneral *bool           `json:"to_general"`
	Card      json.RawMessage `json:"card"`
	UpdatedAt string          `json:"updated_at"`
}

// checkedCard is the one way of a card from the page into the database.
func (s *Server) checkedCard(raw []byte, general, noFolder bool) (name string, card []byte, c team.Card, err error) {
	cfg, _, err := s.loadConfig()
	if err != nil {
		return "", nil, c, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if len(raw) == 0 || dec.Decode(&c) != nil {
		return "", nil, c, badTeam("invalid team card")
	}
	if general {
		c, err = turn.CheckGeneralCard(cfg, c)
	} else {
		c, err = turn.CheckTeamCard(cfg, c, turn.TeamKnown(cfg, noFolder))
	}
	if err != nil {
		return "", nil, c, teamRefused{http.StatusUnprocessableEntity, "card", err.Error()}
	}
	card, err = json.Marshal(c)
	return c.Title, card, c, err
}

// noFolder says that the teams of a project have no folder. 0 is no project.
func (s *Server) noFolder(ctx context.Context, project int64) (bool, error) {
	if project == 0 {
		return true, nil
	}
	svc, err := session.Projects(s.opts.Sessions)
	if err != nil {
		return false, err
	}
	p, err := svc.SharedProject(ctx, s.opts.Profile, project)
	return p.Folder == "", err
}

func (s *Server) createTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body teamBody
	if decodeProjectPrefsBody(r, &body) != nil || body.UpdatedAt != "" {
		return badTeam("invalid team request")
	}
	if body.Project == nil {
		body.Project = new(int64)
	}
	paper, err := s.noFolder(r.Context(), *body.Project)
	if err != nil {
		return err
	}
	name, card, _, err := s.checkedCard(body.Card, body.General, paper)
	if err != nil {
		return err
	}
	t, err := svc.CreateTeam(r.Context(), store.Team{Profile: s.opts.Profile, ProjectID: *body.Project, General: body.General,
		ToGeneral: body.ToGeneral != nil && *body.ToGeneral && !body.General, Name: name, Card: card})
	if err != nil {
		return err
	}
	return writeTeam(w, http.StatusCreated, t)
}

func (s *Server) showTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	t, err := teamOf(svc, s, r)
	if err != nil {
		return err
	}
	return writeTeam(w, http.StatusOK, t)
}

// changeTeam writes a card. While the team works it counts from the next run on, except
// more money. A team without a conversation can go to another project.
func (s *Server) changeTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body teamBody
	if decodeProjectPrefsBody(r, &body) != nil || body.General {
		return badTeam("invalid team request")
	}
	saw, err := time.Parse(time.RFC3339Nano, body.UpdatedAt)
	if err != nil {
		return badTeam("updated_at is missing")
	}
	t, err := teamOf(svc, s, r)
	if err != nil {
		return err
	}
	money := 0.0
	if body.Project != nil && *body.Project != t.ProjectID {
		if t.General {
			return badTeam("a general lead stays in its project")
		}
		t.ProjectID = *body.Project
		if len(body.Card) == 0 {
			body.Card = t.Card // it is checked against the new folder
		}
	}
	if len(body.Card) > 0 {
		paper, err := s.noFolder(r.Context(), t.ProjectID)
		if err != nil {
			return err
		}
		var c team.Card
		if t.Name, t.Card, c, err = s.checkedCard(body.Card, t.General, paper); err != nil {
			return err
		}
		money = c.Limits.Money
	}
	if body.ToGeneral != nil {
		t.ToGeneral = *body.ToGeneral && !t.General
	}
	if t, err = svc.UpdateTeam(r.Context(), t, saw); err != nil {
		return err
	}
	for _, lt := range s.turnsOfTeam(t.ID) {
		lt.team.moreMoney(money)
	}
	return writeTeam(w, http.StatusOK, t)
}

// keepWorker puts a worker into the card of a team that works. What the user changed in
// the card meanwhile stays.
func (s *Server) keepWorker(svc session.TeamsService, id int64, m team.Member) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for try := 1; ; try++ {
		t, err := svc.Team(ctx, s.opts.Profile, id)
		if err != nil {
			return err
		}
		c, err := turn.StoredCard(t)
		if err != nil {
			return err
		}
		paper, err := s.noFolder(ctx, t.ProjectID)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(c.WithWorker(m))
		if err != nil {
			return err
		}
		if t.Name, t.Card, _, err = s.checkedCard(raw, t.General, paper); err != nil {
			return err
		}
		if _, err = svc.UpdateTeam(ctx, t, t.UpdatedAt); !errors.Is(err, store.ErrTeamChanged) || try == 3 {
			return err
		}
	}
}

func (s *Server) deleteTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	t, err := teamOf(svc, s, r)
	if err != nil {
		return err
	}
	works := teamRefused{http.StatusConflict, "busy", "This team works. Stop it before you delete it."}
	busy, err := turn.TeamsAtWork(r.Context(), s.opts.Sessions)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(busy, func(one store.Session) bool { return one.TeamID != nil && *one.TeamID == t.ID }) {
		return works
	}
	// No turn starts while the lock is held, and its session is made under it too.
	s.turnMu.Lock()
	for _, lt := range s.turns {
		if lt.teamID == t.ID {
			s.turnMu.Unlock()
			return works
		}
	}
	gone, err := svc.DeleteTeam(r.Context(), s.opts.Profile, t.ID)
	s.turnMu.Unlock()
	if err != nil {
		return err
	}
	for _, id := range gone {
		s.forgetSession(id)
	}
	_ = memory.ClearLast()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "conversations": len(gone)})
	return nil
}

// forgetSession removes what lies outside the database of a session that is deleted.
func (s *Server) forgetSession(id string) {
	turn.DropHeld(id)
	if err := turn.DropTeamSession(id); err != nil {
		s.logHistoryError("the files of a team", err)
	}
}

// copyTeam puts the card into another project. Its conversations stay where they are.
func (s *Server) copyTeam(svc session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Project *int64 `json:"project_id"`
	}
	if err := decodeProjectPrefsBody(r, &body); err != nil && !errors.Is(err, io.EOF) {
		return badTeam("invalid team request")
	}
	t, err := teamOf(svc, s, r)
	if err != nil {
		return err
	}
	if body.Project == nil {
		body.Project = new(int64)
	}
	if *body.Project == t.ProjectID {
		return badTeam("the team is in this project already")
	}
	paper, err := s.noFolder(r.Context(), *body.Project)
	if err != nil {
		return err
	}
	if t.Name, t.Card, _, err = s.checkedCard(t.Card, t.General, paper); err != nil {
		return err
	}
	t.ProjectID = *body.Project
	if t, err = svc.CreateTeam(r.Context(), t); err != nil {
		return err
	}
	return writeTeam(w, http.StatusCreated, t)
}

// suggestTeam asks the main model for a card. It saves nothing and starts nothing.
func (s *Server) suggestTeam(_ session.TeamsService, w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Project int64  `json:"project_id"`
		Text    string `json:"text"`
		// RemoteOK is the host that the user allowed to get the words.
		RemoteOK string `json:"remote_ok"`
	}
	if decodeProjectPrefsBody(r, &body) != nil {
		return badTeam("invalid team request")
	}
	if s.opts.SuggestTeam == nil {
		writeError(w, http.StatusNotImplemented, "internal", "a team from words is not wired in this adapter yet")
		return nil
	}
	cfg, _, err := s.loadConfig()
	if err != nil {
		return err
	}
	if !cfg.Agent.Team {
		return teamRefused{http.StatusConflict, "off", "Teams are off in the settings."}
	}
	paper, err := s.noFolder(r.Context(), body.Project)
	if err != nil {
		return err
	}
	if m := cfg.Models[cfg.Roles.Main]; m.Remote() {
		host := strings.ToLower(config.URLHost(m.Endpoint))
		if cfg.Privacy.AllowRemote && !strings.EqualFold(body.RemoteOK, host) && !slices.Contains(config.AlwaysHosts(s.opts.Profile), host) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": map[string]string{"code": "ask_remote", "host": host,
				"message": "What you wrote goes to " + host + ", with the names and prices of your models and the names of your MCP servers. Nothing of the project does."}})
			return nil
		}
	}
	got, err := s.opts.SuggestTeam(r.Context(), body.Text, paper, s.offlineModels())
	switch {
	case r.Context().Err() != nil:
		return nil // nobody waits for it
	case config.IsRemoteRefusal(err):
		return teamRefused{http.StatusConflict, "refused", err.Error()}
	case err != nil:
		return badTeam(err.Error())
	}
	if got.Card.Workers == nil {
		got.Card.Workers = []team.Member{}
	}
	writeJSON(w, http.StatusOK, got)
	return nil
}

// listMCP answers GET /api/mcp: the servers of the settings with one question about each.
func (s *Server) listMCP(w http.ResponseWriter, _ *http.Request) {
	cfg, _, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": mcpServers(cfg)})
}

// changeMCP answers PATCH /api/mcp/{name} with {"strangers": bool} and nothing else.
func (s *Server) changeMCP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Strangers *bool `json:"strangers"`
	}
	if decodeProjectPrefsBody(r, &body) != nil || body.Strangers == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "strangers must be true or false")
		return
	}
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	name := r.PathValue("name")
	server, ok := cfg.MCP.Servers[name]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "there is no such server in the settings")
		return
	}
	server.Known = !*body.Strangers
	if cfg, err = svc.ApplyMCPServer(name, server, false); err != nil {
		s.logHistoryError("strangers of a server", err)
		writeError(w, http.StatusInternalServerError, "internal", "the settings could not be saved")
		return
	}
	s.logConfigChange("mcp.servers." + name + ".strangers")
	writeJSON(w, http.StatusOK, map[string]any{"servers": mcpServers(cfg)})
}

// startTeam fills in a turn that a team does. The team of a session is the one that it
// was made with. It is false when the answer is written.
func (s *Server) startTeam(w http.ResponseWriter, r *http.Request, req *TurnRequest) bool {
	if req.BringBack || req.StartApp || s.opts.Sessions == nil {
		return true
	}
	fail := func(err error) bool {
		s.writeTeamError(w, err)
		return false
	}
	id, paper := req.Team, false
	if req.SessionID != "" {
		sess, err := s.opts.Sessions.SessionByID(r.Context(), req.SessionID)
		if err != nil {
			return true // the way of every turn says it
		}
		if sess.TeamID == nil {
			if id != 0 {
				return fail(badTeam("a conversation without a team stays without one"))
			}
			return true
		}
		if id != 0 && id != *sess.TeamID {
			return fail(badTeam("this conversation belongs to another team"))
		}
		id, paper = *sess.TeamID, sess.Kind == store.KindChat
		if req.ReuseUserMessage {
			return fail(teamRefused{http.StatusConflict, "team", "A team does not answer a message again. Write a new one."})
		}
	}
	if id == 0 {
		return true
	}
	if req.Workspace != "" || req.Project != 0 {
		return fail(badTeam("a team works in the folder of its project"))
	}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return fail(teamRefused{http.StatusNotImplemented, "no_database", session.TeamErrorText(err)})
	}
	t, err := svc.Team(r.Context(), s.opts.Profile, id)
	if err != nil {
		return fail(err)
	}
	cfg, _, err := s.loadConfig()
	if err != nil {
		return fail(err)
	}
	if !cfg.Agent.Team {
		return fail(teamRefused{http.StatusConflict, "off", "Teams are off in the settings."})
	}
	if why, fix := s.teamsMissing(); why != "" && !t.General {
		return fail(teamRefused{http.StatusConflict, "no_sandbox", strings.TrimSpace(why + " " + fix)})
	}
	if req.SessionID == "" {
		if paper, err = s.noFolder(r.Context(), t.ProjectID); err != nil {
			return fail(err)
		}
		req.Project = t.ProjectID
	}
	_, _, card, err := s.checkedCard(t.Card, t.General, paper)
	if err != nil {
		return fail(err)
	}
	if t.General && len(req.Pictures) > 0 {
		return fail(badTeam("The general lead reads only the reports of the teams, no pictures."))
	}
	req.Team, req.Kind = t.ID, store.KindCode
	if t.General || paper {
		req.Kind = store.KindChat
	}
	// The lead is the agent of the turn. Nothing else of the message box counts.
	req.Model, req.Intent, req.Effort, req.SubAgents, req.Approval = EntryPrefix+card.Lead.Model, "", "", "", ""
	live := &liveTeam{id: t.ID, most: req.money}
	if req.money > 0 {
		card.Limits.Money = min(card.Limits.Money, req.money)
	}
	if t.General {
		req.GeneralRun = &turn.GeneralRun{Card: card, Project: t.ProjectID, Board: live.general, Now: s.teamsNow}
		if card.Starts {
			req.GeneralRun.Start = s.startOrdered
		}
	} else {
		req.TeamRun = &turn.TeamRun{Card: card, Stored: true, Turn: live.works, Board: live.board, Closing: s.isClosing,
			Keep: func(m team.Member) error { return s.keepWorker(svc, t.ID, m) }}
	}
	req.live = live
	return true
}

// teamNames are the names of the teams by their id.
func (s *Server) teamNames(ctx context.Context) map[int64]store.Team {
	out := map[int64]store.Team{}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return out
	}
	all, err := svc.Teams(ctx, s.opts.Profile)
	if err != nil {
		s.logHistoryError("teams", err)
	}
	for _, t := range all {
		out[t.ID] = t
	}
	return out
}

// foundTeamSession is a conversation of a team in the search.
type foundTeamSession struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Team      string `json:"team"`
	TeamID    int64  `json:"team_id"`
	ProjectID int64  `json:"project_id"`
	UpdatedAt string `json:"updated_at"`
}

// findTeamSessions searches the titles and the names of the teams. The lists of Chat and
// Code do not have them.
func (s *Server) findTeamSessions(ctx context.Context, q string) []foundTeamSession {
	out := []foundTeamSession{}
	svc, err := session.Teams(s.opts.Sessions)
	if err != nil {
		return out
	}
	rows, err := svc.TeamSessions(ctx, s.opts.Profile, teamSessionCap)
	if err != nil {
		s.logHistoryError("search in the teams", err)
		return out
	}
	names := s.teamNames(ctx)
	for _, row := range rows {
		t := names[*row.TeamID]
		if strings.Contains(strings.ToLower(row.Title+" "+t.Name), q) {
			out = append(out, foundTeamSession{ID: row.ID, Title: row.Title, Team: t.Name, TeamID: t.ID, ProjectID: t.ProjectID,
				UpdatedAt: row.LastActivity.UTC().Format(time.RFC3339)})
		}
	}
	return out
}
