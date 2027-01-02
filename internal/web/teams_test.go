package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

const teamsConfig = `default_profile: home
profiles:
  home:
    roles:
      main: near
    models:
      near:
        endpoint: http://127.0.0.1:9/v1
        model: m-near
      far:
        endpoint: http://203.0.113.9/v1
        model: m-far
        price_in: 1
        price_out: 1
      free:
        endpoint: http://203.0.113.9/v1
        model: m-free
    mcp:
      servers:
        mail:
          transport: stdio
          command: x
          enabled: true
        testdata:
          transport: stdio
          command: x
          enabled: true
          strangers: false
        off:
          transport: stdio
          command: x
          enabled: false
`

// teamWork stands for the core: it shows and stores one run, and ends when it may.
type teamWork struct {
	svc   func() turnTeams
	asked chan TurnRequest
	ends  chan struct{}
}

type turnTeams interface {
	SetTeamRun(ctx context.Context, run store.TeamRun) error
}

func (k *teamWork) start(ctx context.Context, req TurnRequest, _ event.Sink, ask interaction.Interactor) turn.Result {
	k.asked <- req
	if req.TeamRun == nil {
		return turn.Result{}
	}
	b := team.EmptyBoard(req.TeamRun.Card, req.Kind == store.KindChat)
	run := store.TeamRun{SessionID: req.SessionID, Turn: 1, StartedAt: time.Now()}
	put := func(state team.RunState, report string, ended *time.Time) {
		b.Line.State, run.Status, run.Report, run.EndedAt = state, string(state), report, ended
		run.State, _ = json.Marshal(b)
		req.TeamRun.Board(b, report)
		if err := k.svc().SetTeamRun(context.WithoutCancel(ctx), run); err != nil {
			panic(err)
		}
	}
	for range 3 {
		b.Line.Working++
		put(team.RunWorks, "", nil)
	}
	if strings.Contains(req.Text, "keep") {
		_, _ = ask.Ask(ctx, interaction.ReviewQuestion("Keep these changes?", "", "", []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject}))
	}
	select {
	case <-k.ends:
		now := time.Now()
		put(team.RunOver, "It works now.", &now)
	case <-ctx.Done():
		// As after a kill: nobody stores the end.
	}
	return turn.Result{}
}

func newTeamsSite(t *testing.T, opts Options) (sharedSite, *teamWork) {
	t.Helper()
	k := &teamWork{asked: make(chan TurnRequest, 9), ends: make(chan struct{}, 9)}
	opts.StartTurn = k.start
	s := newSharedSite(t, opts)
	k.svc = func() turnTeams { return s.svc }
	path := os.Getenv("KONSOLAI_CONFIG")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(teamsConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	return s, k
}

func cardJSON(name string, change func(c *team.Card)) string {
	c := team.Card{Title: name, Goal: "All of it.", Lead: team.Member{Model: "near"}, Workers: []team.Member{{Title: "Weekly numbers", Role: "You count.", Model: "near", May: team.MayRead}}, Limits: team.DefaultLimits}
	if change != nil {
		change(&c)
	}
	raw, _ := json.Marshal(c)
	return string(raw)
}

type teamsList struct {
	On      bool              `json:"on"`
	Why     string            `json:"why"`
	Fix     string            `json:"fix"`
	Teams   []teamJSON        `json:"teams"`
	Servers []teamServerJSON  `json:"servers"`
	Hosts   map[string]string `json:"hosts"`
}

func (s sharedSite) project(name string, folder bool) int64 {
	s.t.Helper()
	body := map[string]any{"name": name}
	if folder {
		dir := filepath.Join(s.t.TempDir(), "work")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			s.t.Fatal(err)
		}
		body["folder"] = dir
	}
	raw, _ := json.Marshal(body)
	var p sharedProjectJSON
	s.call("POST", "/api/projects", string(raw), 201, &p)
	return p.ID
}

func (s sharedSite) team(project int64, card string, more string) teamJSON {
	s.t.Helper()
	var t teamJSON
	s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"card":%s%s}`, project, card, more), 201, &t)
	return t
}

func (s sharedSite) teams() teamsList {
	s.t.Helper()
	var l teamsList
	s.call("GET", "/api/teams", "", 200, &l)
	return l
}

func TestTeamCards(t *testing.T) {
	s, _ := newTeamsSite(t, Options{})
	shop, words := s.project("Shop", true), s.project("Words", false)
	app := s.team(shop, cardJSON("App", func(c *team.Card) { c.Workers[0].May = team.MayChange }), `,"to_general":true`)
	if app.Card.Workers[0].Name != "weekly-numbers" || app.ProjectID == nil || *app.ProjectID != shop || !app.ToGeneral {
		t.Fatalf("%+v", app)
	}
	if hosts := s.teams().Hosts; len(hosts) != 2 || hosts["far"] != "203.0.113.9" {
		t.Errorf("the hosts of the remote models: %v", hosts)
	}
	free := s.team(0, cardJSON("Alone", nil), "")
	if free.ProjectID != nil {
		t.Errorf("%+v", free)
	}
	refuse := func(what string, status int, project int64, card, part string) {
		t.Helper()
		if raw := s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"card":%s}`, project, card), status, nil); !strings.Contains(raw, part) {
			t.Errorf("%s: %s", what, raw)
		}
	}
	refuse("a taken name", 409, shop, cardJSON("app", nil), "has this name")
	refuse("files without a folder", 422, words, cardJSON("Texts", func(c *team.Card) { c.Workers[0].May = team.MayChange }), "folder")
	refuse("an unknown model", 422, shop, cardJSON("B", func(c *team.Card) { c.Lead.Model = "best" }), "not in the settings")
	refuse("a model without a price", 422, shop, cardJSON("B", func(c *team.Card) { c.Lead.Model = "free" }), "has no price")
	refuse("mail for one who sees the project", 422, shop, cardJSON("B", func(c *team.Card) { c.Workers[0].MCP = []string{"mail"} }), "mail")
	refuse("a server that is off", 422, shop, cardJSON("B", func(c *team.Card) { c.Workers[0].MCP = []string{"off"} }), "off")
	refuse("nine workers", 422, shop, cardJSON("B", func(c *team.Card) { c.Limits.Workers = 9 }), "1 to 8")
	refuse("a wrong field", 400, shop, `{"titel":"B"}`, "invalid team card")
	refuse("a project that is not there", 404, 99, cardJSON("B", nil), "project")
	s.team(shop, cardJSON("Data", func(c *team.Card) { c.Workers[0].MCP = []string{"testdata"} }), "")

	// A change names what the page saw.
	path := fmt.Sprintf("/api/teams/%d", app.ID)
	var next teamJSON
	change := fmt.Sprintf(`{"updated_at":%q,"to_general":false,"card":%s}`, app.UpdatedAt, cardJSON("App", func(c *team.Card) { c.Goal = "The page of the shop." }))
	s.call("PATCH", path, change, 200, &next)
	if next.Card.Goal != "The page of the shop." || next.ToGeneral || next.UpdatedAt == app.UpdatedAt {
		t.Errorf("%+v", next)
	}
	if raw := s.call("PATCH", path, change, 409, nil); !strings.Contains(raw, `"changed"`) {
		t.Errorf("%s", raw)
	}
	s.call("PATCH", path, `{"to_general":true}`, 400, nil)

	// Without a conversation it can go to another project, with a card that fits there.
	move := func(status int, project int64, more string) (got teamJSON) {
		s.call("PATCH", path, fmt.Sprintf(`{"updated_at":%q,"project_id":%d%s}`, next.UpdatedAt, project, more), status, &got)
		return got
	}
	writes := `,"card":` + cardJSON("App", func(c *team.Card) { c.Workers[0].May, c.Goal = team.MayChange, "The page of the shop." })
	move(422, words, writes)
	next = move(200, words, `,"card":`+cardJSON("App", nil))
	if *next.ProjectID != words {
		t.Errorf("%+v", next)
	}
	next = move(200, shop, writes)
	next = move(200, shop, `,"card":`+cardJSON("App", func(c *team.Card) { c.Goal = "The page of the shop." }))

	// The copy has the card and nothing else.
	var copied teamJSON
	s.call("POST", path+"/copy", fmt.Sprintf(`{"project_id":%d}`, words), 201, &copied)
	if *copied.ProjectID != words || copied.Card.Goal != next.Card.Goal || copied.Conversations != 0 {
		t.Errorf("%+v", copied)
	}
	s.call("POST", path+"/copy", fmt.Sprintf(`{"project_id":%d}`, shop), 400, nil)

	// One general lead for a project, without workers.
	general := cardJSON("Over all", func(c *team.Card) { c.Workers, c.Goal = nil, "" })
	if g := s.team(shop, general, `,"general":true`); !g.General || g.ToGeneral {
		t.Errorf("%+v", g)
	}
	s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"general":true,"card":%s}`, shop, strings.Replace(general, "Over all", "Second", 1)), 409, nil)
	s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"general":true,"card":%s}`, words, cardJSON("X", nil)), 422, nil)

	if raw := s.call("DELETE", fmt.Sprintf("/api/projects/%d", shop), "", 409, nil); !strings.Contains(raw, "Delete them first: Over all, App, Data") {
		t.Errorf("%s", raw)
	}
	l := s.teams()
	if !l.On || l.Why != "" || len(l.Teams) != 5 || !l.Teams[0].General {
		t.Errorf("%+v", l)
	}
	if !slices.Contains(l.Servers, teamServerJSON{"mail", true, true}) || !slices.Contains(l.Servers, teamServerJSON{"testdata", true, false}) {
		t.Errorf("%+v", l.Servers)
	}
}

// The question about a server is the only thing that this route can change.
func TestStrangersOfAServer(t *testing.T) {
	s, _ := newTeamsSite(t, Options{})
	raw := s.call("PATCH", "/api/mcp/mail", `{"strangers":false}`, 200, nil)
	if !strings.Contains(raw, `{"name":"mail","on":true,"strangers":false}`) {
		t.Errorf("%s", raw)
	}
	if again := s.call("GET", "/api/mcp", "", 200, nil); again != raw {
		t.Errorf("%s, before %s", again, raw)
	}
	raw = s.call("PATCH", "/api/mcp/testdata", `{"strangers":true}`, 200, nil)
	if !strings.Contains(raw, `{"name":"testdata","on":true,"strangers":true}`) {
		t.Errorf("the yes is lost: %s", raw)
	}
	s.call("PATCH", "/api/mcp/mail", `{"strangers":true,"enabled":true}`, 400, nil)
	s.call("PATCH", "/api/mcp/mail", `{}`, 400, nil)
	s.call("PATCH", "/api/mcp/none", `{"strangers":true}`, 404, nil)
}

func TestTeamConversation(t *testing.T) {
	s, k := newTeamsSite(t, Options{MaxTurns: 9, StartAgentTurn: func(context.Context, AgentTurnRequest) (AgentTurn, error) { panic("a worker got a message") }})
	shop := s.project("Shop", true)
	app := s.team(shop, cardJSON("App", nil), "")
	other := s.team(shop, cardJSON("Other", nil), "")
	var made struct {
		Turn    string `json:"turn_id"`
		Session string `json:"session_id"`
	}
	for what, body := range map[string]string{
		"another folder": `{"text":"a","team":%d,"workspace":"/tmp"}`, "a project": `{"text":"a","team":%d,"project":1}`} {
		if raw := s.call("POST", "/api/turns", fmt.Sprintf(body, app.ID), 400, nil); !strings.Contains(raw, "folder of its project") {
			t.Errorf("%s: %s", what, raw)
		}
	}
	s.call("POST", "/api/turns", `{"text":"a","team":999}`, 404, nil)
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"Count the heron, and keep it.","team":%d,"model":"nobody"}`, app.ID), 201, &made)
	req := <-k.asked
	if req.TeamRun == nil || !req.TeamRun.Stored || req.TeamRun.Card.Name != "app" || req.Project != shop || req.Kind != store.KindCode || req.CWD == "" || req.Model != EntryPrefix+"near" {
		t.Fatalf("%+v", req)
	}
	at := "/api/sessions/" + made.Session

	// A builder that the user wants comes into the card, next to what the card had.
	if err := req.TeamRun.Keep(team.Member{Name: "builder", Title: "Builder", Role: "You build.", Model: "near", May: team.MayChange}); err != nil {
		t.Fatal(err)
	}
	for _, one := range s.teams().Teams {
		if w := one.Card.Workers; one.ID == app.ID && (len(w) != 2 || w[0].Title != "Weekly numbers" || w[1].Title != "Builder" || w[1].May != team.MayChange) || one.ID == other.ID && len(w) != 1 {
			t.Errorf("%s has %+v", one.Name, w)
		}
	}

	// The question shows in the list, and "Now" does not have the turn.
	line := func() teamSessionJSON {
		t.Helper()
		for _, one := range s.teams().Teams {
			if one.ID == app.ID && len(one.Sessions) == 1 {
				return one.Sessions[0]
			}
		}
		t.Fatal("the conversation is not in the list")
		return teamSessionJSON{}
	}
	for until := time.Now().Add(10 * time.Second); line().Needs != "keep"; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%+v", line())
		}
	}
	if raw := s.call("GET", "/api/turns/active", "", 200, nil); raw != `{"turns":[]}`+"\n" {
		t.Errorf("Now has %s", raw)
	}
	var detail struct {
		Team   map[string]any
		Active *activeTurnJSON `json:"active_turn"`
	}
	s.call("GET", at, "", 200, &detail)
	if detail.Team["name"] != "App" || detail.Active == nil || detail.Active.TurnID != made.Turn {
		t.Errorf("%+v", detail)
	}
	if raw := s.call("GET", "/api/sessions", "", 200, nil); strings.Contains(raw, made.Session) || strings.Contains(raw, "team_sessions") {
		t.Errorf("the lists have it: %s", raw)
	}
	for _, q := range []string{"heron", "app"} {
		if raw := s.call("GET", "/api/sessions?q="+q, "", 200, nil); !strings.Contains(raw, made.Session) || !strings.Contains(raw, `"team":"App"`) {
			t.Errorf("%s does not find it: %s", q, raw)
		}
	}

	// What is not for a team, and what waits until it is still.
	for _, one := range [][3]string{{"DELETE", fmt.Sprintf("/api/teams/%d", app.ID), ""}, {"DELETE", at, ""}, {"POST", at + "/team/message", `{"text":"More."}`}, {"POST", at + "/team/message", `{"text":"More.","worker":"weekly-numbers"}`}, {"POST", at + "/team/stop", `{"worker":"x"}`}, {"GET", at + "/team/pages/ab", ""},
		{"POST", at + "/regenerate", `{}`}} {
		s.call(one[0], one[1], one[2], 409, nil)
	}
	if raw := s.call("POST", at+"/agents/a1/messages", `{"text":"Do it."}`, 409, nil); !strings.Contains(raw, "to this worker under Work") {
		t.Errorf("a worker as a sub-agent: %s", raw)
	}
	s.call("PUT", at+"/project", `{"project":null}`, 400, nil)
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"a","session_id":%q,"team":%d}`, made.Session, other.ID), 400, nil)

	var runs struct {
		Runs []struct {
			teamRunJSON
			Board team.Board `json:"board"`
		}
	}
	s.call("GET", at+"/team", "", 200, &runs)
	if len(runs.Runs) != 1 || !runs.Runs[0].Live || runs.Runs[0].Board.Line.State != team.RunWorks || runs.Runs[0].UserSeq == 0 {
		t.Errorf("%+v", runs)
	}

	// The user answers, and the run ends with a report.
	id, _ := pendingID(t, detail.Active)
	s.call("POST", "/api/turns/"+made.Turn+"/answer", fmt.Sprintf(`{"question_id":%q,"decision":"approve"}`, id), 204, nil)
	k.ends <- struct{}{}
	s.idle()
	runs.Runs = nil
	s.call("GET", at+"/team", "", 200, &runs)
	if one := runs.Runs[0]; one.Live || one.Report != "It works now." || one.EndedAt == nil || one.Board.Line.State != team.RunOver {
		t.Errorf("%+v", one)
	}
	// The stream has only the last state.
	stream := s.call("GET", "/events?turn="+made.Turn, "", 200, nil)
	if strings.Count(stream, "event: team_run\n") != 1 || !strings.Contains(stream, "It works now.") || strings.Contains(stream, "context_reset") {
		t.Errorf("%s", stream)
	}
	if one := line(); one.Needs != "" || one.Line == nil || one.Line.State != team.RunOver {
		t.Errorf("%+v", one)
	}

	// Konsolai ends in the middle: the run can go on, and the user reads why.
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"Again.","session_id":%q}`, made.Session), 201, &made)
	<-k.asked
	for until := time.Now().Add(10 * time.Second); line().Line.Working != 3; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%+v", line())
		}
	}
	s.call("POST", "/api/turns/"+made.Turn+"/cancel", "", 204, nil)
	s.idle()
	if one := line(); one.Needs != "go_on" || one.Line.State != team.RunPaused || one.Line.Why != turn.WhyClosed || one.Line.Working != 0 {
		t.Errorf("%+v", one)
	}

	// The conversation with one worker has all its runs, and a run that went on only once.
	talk := func(texts ...string) (out []llm.Message) {
		for i, text := range texts {
			out = append(out, llm.Message{Role: []llm.Role{llm.RoleUser, llm.RoleAssistant}[i%2], Content: text})
		}
		return out
	}
	cut := append(talk("Your task", ""), llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "cut off"})
	cut[1].ToolCalls = []llm.ToolCall{{ID: "c1", Type: "function"}}
	wentOn := append(slices.Clone(cut[:2]), llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "ok"}, talk("", "Done.")[1])
	for i, one := range [][]llm.Message{cut, wentOn, talk("Your task", "Again.")} {
		raw, _ := json.Marshal(one)
		if _, err := s.svc.RecordAgentRun(t.Context(), made.Session, store.AgentRun{Turn: i + 1, Agent: "weekly-numbers", Status: "done", StartedAt: time.Now(), Transcript: raw}); err != nil {
			t.Fatal(err)
		}
	}
	var all struct{ Talks []agentRunJSON }
	s.call("GET", at+"/team/talk?worker=weekly-numbers", "", 200, &all)
	if len(all.Talks) != 2 || all.Talks[0].Turn != 2 || all.Talks[1].Turn != 3 || !strings.Contains(string(all.Talks[0].Transcript), "Done.") {
		t.Errorf("%+v", all.Talks)
	}
	if raw := s.call("GET", at+"/team/talk?worker=weekly-numbers&turn=1", "", 200, nil); !strings.Contains(raw, "cut off") {
		t.Errorf("%s", raw)
	}
	if raw := s.call("GET", at+"/team/talk?worker=nobody", "", 200, nil); raw != `{"talks":[]}`+"\n" {
		t.Errorf("%s", raw)
	}
	s.call("GET", at+"/team/talk?turn=1", "", 400, nil)

	var gone struct{ Conversations int }
	s.call("DELETE", fmt.Sprintf("/api/teams/%d", app.ID), "", 200, &gone)
	if gone.Conversations != 1 {
		t.Errorf("%+v", gone)
	}
	s.call("GET", at, "", 404, nil)
}

// pendingID is the id of the open question of a turn.
func pendingID(t *testing.T, lt *activeTurnJSON) (id, kind string) {
	t.Helper()
	var q struct {
		ID   string `json:"question_id"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(lt.PendingQuestion, &q); err != nil {
		t.Fatal(err)
	}
	return q.ID, q.Kind
}

func (s sharedSite) idle() {
	s.t.Helper()
	for until := time.Now().Add(10 * time.Second); s.srv.activeTurnCount() > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			s.t.Fatal("a turn still runs")
		}
	}
}

// Without the sandbox nothing starts, and the tab says why. A team that is off is not
// there at all.
func TestTeamsNeedTheSandbox(t *testing.T) {
	s, _ := newTeamsSite(t, Options{Sandbox: func() string { return "no sandbox" }, SandboxWhy: func() (string, string) { return "bwrap is missing", "Install bubblewrap." }})
	app := s.team(0, cardJSON("App", nil), "")
	if l := s.teams(); l.Why == "" || l.Fix != "Install bubblewrap." {
		t.Errorf("%+v", l)
	}
	if raw := s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"a","team":%d}`, app.ID), 409, nil); !strings.Contains(raw, "Install bubblewrap.") {
		t.Errorf("%s", raw)
	}
	s.srv.opts.SandboxWhy = func() (string, string) { return "it is off", "/set sandbox auto" }
	if l := s.teams(); !strings.Contains(l.Why, "it is off") || l.Fix != "Write /set sandbox auto as a message to turn it on." {
		t.Errorf("%+v", l)
	}
	path := os.Getenv("KONSOLAI_CONFIG")
	if err := os.WriteFile(path, []byte(teamsConfig+"    agent:\n      team: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l := s.teams(); l.On || len(l.Teams) != 0 {
		t.Errorf("%+v", l)
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"a","team":%d}`, app.ID), 409, nil)
}

func TestSuggestRoute(t *testing.T) {
	said := ""
	s, _ := newTeamsSite(t, Options{SuggestTeam: func(_ context.Context, words string, noFolder bool, _ []string) (turn.Suggestion, error) {
		said = fmt.Sprint(words, noFolder)
		return turn.Suggestion{Card: team.Card{Goal: words}, Why: "No model."}, nil
	}})
	if raw := s.call("POST", "/api/teams/suggest", `{"project_id":0,"text":"A shop."}`, 200, nil); said != "A shop.true" || !strings.Contains(raw, `"workers":[]`) {
		t.Errorf("%s: %s", said, raw)
	}
	path := os.Getenv("KONSOLAI_CONFIG")
	if err := os.WriteFile(path, []byte(strings.Replace(teamsConfig, "main: near", "main: far", 1)+"    privacy:\n      allow_remote: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	said = ""
	if raw := s.call("POST", "/api/teams/suggest", `{"text":"A shop."}`, 409, nil); said != "" || !strings.Contains(raw, `"host":"203.0.113.9"`) || !strings.Contains(raw, "prices of your models and the names of your MCP servers") {
		t.Errorf("%s: %s", said, raw)
	}
	s.call("POST", "/api/teams/suggest", `{"text":"A shop.","remote_ok":"203.0.113.9"}`, 200, nil)
	if len(s.teams().Teams) != 0 {
		t.Error("a suggestion was saved")
	}
}

// Every route needs the key and, to change something, the page as its origin.
func TestTeamRoutesNeedTheKey(t *testing.T) {
	s, _ := newTeamsSite(t, Options{})
	for _, one := range [][2]string{{"GET", "/api/teams"}, {"POST", "/api/teams"}, {"POST", "/api/teams/suggest"}, {"GET", "/api/teams/1"}, {"PATCH", "/api/teams/1"}, {"DELETE", "/api/teams/1"},
		{"POST", "/api/teams/1/copy"}, {"GET", "/api/mcp"}, {"PATCH", "/api/mcp/mail"}, {"GET", "/api/sessions/x/team"}, {"GET", "/api/sessions/x/team/talk"}, {"GET", "/api/sessions/x/team/pages/ab"}, {"GET", "/api/sessions/x/team/pages/ab/parts"}, {"POST", "/api/sessions/x/team/message"}, {"POST", "/api/sessions/x/team/stop"}} {
		req, err := http.NewRequest(one[0], s.base+one[1], strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", s.base)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s without the key: %d", one[0], one[1], resp.StatusCode)
		}
		if one[0] != "GET" {
			if resp, raw := s.r5Do(one[0], one[1], []byte("{}"), false); resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s without the origin: %d %s", one[0], one[1], resp.StatusCode, raw)
			}
			if resp, _ := s.r5Do(one[0], one[1], []byte(`{"text":"`+strings.Repeat("a", maxBodyBytes+1)+`"}`), true); resp.StatusCode < 400 {
				t.Errorf("%s %s takes a body over the limit: %d", one[0], one[1], resp.StatusCode)
			}
		}
	}
	s.call("PUT", "/api/teams", "{}", 405, nil)
}

// A NUL cannot be stored. The page hears it as a fault of the card.
func TestCardWithNul(t *testing.T) {
	s, _ := newTeamsSite(t, Options{})
	shop := s.project("Shop", true)
	for what, card := range map[string]string{
		"goal":                 `"card":` + cardJSON("A", func(c *team.Card) { c.Goal = "a\x00b" }),
		"job":                  `"card":` + cardJSON("B", func(c *team.Card) { c.Workers[0].Role = "a\x00b" }),
		"tool":                 `"card":` + cardJSON("B", func(c *team.Card) { c.Workers[0].May, c.Workers[0].Tools = "", []string{"a\x00b"} }),
		"name of the general":  `"general":true,"card":` + cardJSON("C\x00", func(c *team.Card) { c.Workers = nil }),
		"escape in its name":   `"general":true,"card":` + cardJSON("D\x1b", func(c *team.Card) { c.Workers = nil }),
		"goal of the general":  `"general":true,"card":` + cardJSON("E", func(c *team.Card) { c.Workers, c.Goal = nil, "a\x00b" }),
		"money of the general": `"general":true,"card":` + cardJSON("F", func(c *team.Card) { c.Workers, c.Limits.Money = nil, 0 }),
	} {
		resp, raw := s.r5Do("POST", "/api/teams", []byte(fmt.Sprintf(`{"project_id":%d,%s}`, shop, card)), true)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", what, resp.StatusCode, raw)
		}
	}
}

// A team that another Konsolai works with keeps its conversation, its team and the
// history of all sessions.
func TestDeletingWhileATeamWorksElsewhere(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	app := s.team(s.project("Shop", true), cardJSON("App", nil), "")
	var made struct {
		Session string `json:"session_id"`
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"a","team":%d}`, app.ID), 201, &made)
	<-k.asked
	k.ends <- struct{}{}
	s.idle()
	dir := turn.TeamSessionDir(made.Session)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := team.LockFile(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	clearAll := `{"scope":"all","confirm":"clear all history"}`
	s.call("POST", "/api/sessions/clear", clearAll, http.StatusConflict, nil)
	s.call("DELETE", fmt.Sprintf("/api/teams/%d", app.ID), "", http.StatusConflict, nil)
	if _, err := s.svc.SessionByID(t.Context(), made.Session); err != nil {
		t.Fatal(err)
	}
	lock.Close()
	s.call("POST", "/api/sessions/clear", clearAll, http.StatusOK, nil)
	if _, err := os.Stat(dir); err == nil {
		t.Error("the run of a deleted conversation is still there")
	}
}
