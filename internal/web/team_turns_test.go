package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// talkOf starts a conversation with a team and lets its first run end.
func (s sharedSite) talkOf(k *teamWork, id int64) (session string) {
	s.t.Helper()
	var made struct {
		Session string `json:"session_id"`
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"Begin.","team":%d}`, id), 201, &made)
	<-k.asked
	k.ends <- struct{}{}
	s.idle()
	return made.Session
}

// conversation is the first one of a team in the list.
func (s sharedSite) conversation(id int64) teamSessionJSON {
	s.t.Helper()
	for _, one := range s.teams().Teams {
		if one.ID == id && len(one.Sessions) > 0 {
			return one.Sessions[0]
		}
	}
	s.t.Fatal("the team has no conversation")
	return teamSessionJSON{}
}

// An element that the user picked in the app goes to the lead.
func TestPickForATeam(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	app := s.team(s.project("Shop", true), cardJSON("App", nil), "")
	id := s.talkOf(k, app.ID)
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"Make this bigger.","session_id":%q,"pick":{"tag":"button","name":"Buy"}}`, id), 201, nil)
	if req := <-k.asked; req.TeamRun == nil || !strings.Contains(req.Text, "Buy") {
		t.Errorf("%q", req.Text)
	}
	k.ends <- struct{}{}
	s.idle()
	free := s.team(0, cardJSON("Alone", nil), "")
	if raw := s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"This.","team":%d,"pick":{"tag":"button","name":"Buy"}}`, free.ID), 400, nil); !strings.Contains(raw, "no app to pick from") {
		t.Errorf("%s", raw)
	}
}

// A turn that only starts the app of a team belongs to the team too.
func TestStartAppOfATeam(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	app := s.team(s.project("Shop", true), cardJSON("App", nil), "")
	id := s.talkOf(k, app.ID)
	s.srv.opts.StartTurn = func(ctx context.Context, _ TurnRequest, _ event.Sink, ask interaction.Interactor) turn.Result {
		_, _ = ask.Ask(ctx, interaction.Question{Kind: interaction.StartApp, Title: "Start the app?", Choices: []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject}})
		return turn.Result{}
	}
	// As startApp does after it found the command.
	w := httptest.NewRecorder()
	s.srv.startTurn(w, httptest.NewRequest(http.MethodPost, "/", nil), TurnRequest{SessionID: id, StartApp: true, ReuseUserMessage: true})
	if w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for until := time.Now().Add(10 * time.Second); s.conversation(app.ID).Needs != needsYes; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("nothing waits for the user: %+v", s.conversation(app.ID))
		}
	}
	if raw := s.call("GET", "/api/turns/active", "", 200, nil); raw != `{"turns":[]}`+"\n" {
		t.Errorf("Now has %s", raw)
	}
	s.call("DELETE", fmt.Sprintf("/api/teams/%d", app.ID), "", 409, nil)
	s.call("POST", "/api/turns/active/cancel", "", 204, nil)
	s.idle()
}

// A team that waits for another one takes no place of a chat, and the line has an end.
func TestTeamsInTheLineLeaveRoom(t *testing.T) {
	s, _ := newTeamsSite(t, Options{MaxTurns: 2})
	app := s.team(s.project("Shop", true), cardJSON("App", nil), "")
	begun := make(chan struct{})
	s.srv.opts.StartTurn = func(ctx context.Context, req TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		if req.TeamRun != nil {
			b := team.EmptyBoard(req.TeamRun.Card, false)
			b.Line.State = team.RunQueued
			req.TeamRun.Board(b, "")
		}
		begun <- struct{}{}
		<-ctx.Done()
		return turn.Result{}
	}
	start := func(body string, want int) {
		t.Helper()
		s.call("POST", "/api/turns", body, want, nil)
		if want == 201 {
			<-begun
		}
	}
	job, chat := fmt.Sprintf(`{"text":"a","team":%d}`, app.ID), `{"text":"a","kind":"chat"}`
	start(job, 201)
	start(job, 201)
	start(job, 429)
	s.srv.turnMu.Lock()
	for _, lt := range s.srv.turns { // one of them gets its place
		lt.team.mu.Lock()
		lt.team.line.State = team.RunWorks
		lt.team.mu.Unlock()
		break
	}
	s.srv.turnMu.Unlock()
	start(chat, 201)
	start(chat, 429)
	s.call("POST", "/api/turns/active/cancel", "", 204, nil)
	s.idle()
}

// The choices of a general lead wait until one of the teams got a message, also under
// another name, or until none of these teams is there.
func TestDecisionIsOver(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	shop := s.project("Shop", true)
	app := s.team(shop, cardJSON("App", nil), "")
	general := s.team(shop, cardJSON("Over all", func(c *team.Card) { c.Workers = nil }), `,"general":true`)
	var made struct {
		Session string `json:"session_id"`
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"What next?","team":%d}`, general.ID), 201, &made)
	<-k.asked
	s.idle()
	offer := func(names string, ids ...int64) {
		t.Helper()
		now := time.Now()
		state, _ := json.Marshal(map[string]any{"line": team.Line{State: team.RunOver, Teams: []string{names}, TeamIDs: ids}})
		if err := s.svc.SetTeamRun(t.Context(), store.TeamRun{SessionID: made.Session, Turn: 1, Status: "over", State: state, StartedAt: now, EndedAt: &now}); err != nil {
			t.Fatal(err)
		}
	}
	needs := func(when, want string) {
		t.Helper()
		if got := s.conversation(general.ID).Needs; got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	offer("App", app.ID)
	needs("after the offer", needsDecision)
	s.call("PATCH", fmt.Sprintf("/api/teams/%d", app.ID), fmt.Sprintf(`{"updated_at":%q,"card":%s}`, app.UpdatedAt, cardJSON("Page", nil)), 200, nil)
	needs("with another name", needsDecision)
	s.talkOf(k, app.ID)
	needs("after the message", "")
	offer("Page") // of an older version
	needs("an offer without ids", needsDecision)
	s.call("DELETE", fmt.Sprintf("/api/teams/%d", app.ID), "", 200, nil)
	needs("without the team", "")
}

// Only the last run of a conversation can be at work.
func TestOnlyTheLastRunWorks(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	app := s.team(s.project("Shop", true), cardJSON("App", nil), "")
	id := s.talkOf(k, app.ID)
	for turn := 1; turn <= 2; turn++ {
		state, _ := json.Marshal(map[string]any{"line": team.Line{State: team.RunWorks, Working: 1}})
		if err := s.svc.SetTeamRun(t.Context(), store.TeamRun{SessionID: id, Turn: turn, Status: "works", State: state, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	dir := turn.TeamSessionDir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := team.LockFile(filepath.Join(dir, "lock")) // another Konsolai does the second run
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	var got struct {
		Runs []struct {
			Board struct{ Line team.Line }
		}
	}
	s.call("GET", "/api/sessions/"+id+"/team", "", 200, &got)
	if len(got.Runs) != 2 || got.Runs[0].Board.Line.State != team.RunPaused || got.Runs[0].Board.Line.Why != turn.WhyClosed || got.Runs[1].Board.Line.State != team.RunWorks {
		t.Errorf("%+v", got)
	}
}
