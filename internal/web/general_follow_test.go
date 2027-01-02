package web

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The user sends a choice to a team from the conversation of the general lead. It shows the
// question of that team, which only the user answers, and hears of the end by itself.
func TestGeneralLeadFollowsATeam(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	shop, other := s.project("Shop", true), s.project("Other", true)
	app := s.team(shop, cardJSON("App", nil), `,"to_general":true`)
	far := s.team(other, cardJSON("Far", nil), `,"to_general":true`)
	quiet := s.team(shop, cardJSON("Quiet", nil), "")
	lead := s.team(shop, cardJSON("Over all", func(c *team.Card) { c.Workers = nil }), `,"general":true`)
	heard := make(chan string, 9)
	turns := 0
	normal := s.srv.opts.StartTurn
	s.srv.opts.StartTurn = func(ctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		if req.GeneralRun == nil {
			return normal(ctx, req, sink, ask)
		}
		turns++
		now := time.Now()
		state, _ := json.Marshal(turn.GeneralBoard{General: true, Line: team.Line{State: team.RunOver}})
		if err := s.svc.SetTeamRun(context.WithoutCancel(ctx), store.TeamRun{SessionID: req.SessionID, Turn: turns, Status: "over", State: state, StartedAt: now, EndedAt: &now}); err != nil {
			t.Error(err)
		}
		heard <- req.Text
		return turn.Result{}
	}
	hear := func() string {
		t.Helper()
		select {
		case text := <-heard:
			return text
		case <-time.After(10 * time.Second):
			t.Fatal("the general lead did not hear of it")
			return ""
		}
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"What now?","team":%d}`, lead.ID), 201, nil)
	hear()
	s.idle()
	general := s.conversation(lead.ID).ID

	send := func(id int64, text string) {
		t.Helper()
		s.call("POST", "/api/turns", fmt.Sprintf(`{"text":%q,"team":%d,"from_general":%q}`, text, id, general), 201, nil)
		<-k.asked
	}
	asks := func() []teamAskJSON {
		t.Helper()
		var body struct{ Asks []teamAskJSON }
		s.call("GET", "/api/sessions/"+general+"/team/asks", "", 200, &body)
		return body.Asks
	}
	send(app.ID, "Build it and keep.")
	var open []teamAskJSON
	for until := time.Now().Add(10 * time.Second); len(open) == 0; time.Sleep(5 * time.Millisecond) {
		if open = asks(); time.Now().After(until) {
			t.Fatal("the question does not come")
		}
	}
	if open[0].Team != "App" || open[0].SessionID != s.conversation(app.ID).ID || open[0].Question["title"] != "Keep these changes?" {
		t.Errorf("%+v", open[0])
	}
	if row := s.conversation(lead.ID); row.Needs != needsKeep || len(row.AsksFor) != 1 || row.AsksFor[0] != open[0].SessionID {
		t.Errorf("the list: %+v", row)
	}
	if now := s.srv.teamsNow(); len(now) != 1 || now[0].TeamID != app.ID || now[0].Asks != "Keep these changes?" {
		t.Errorf("who works: %+v", now)
	}
	s.call("POST", "/api/turns/"+open[0].TurnID+"/answer", fmt.Sprintf(`{"question_id":%q,"decision":"approve"}`, open[0].Question["question_id"]), 204, nil)
	if len(asks()) != 0 {
		t.Error("an answered question is still there")
	}
	k.ends <- struct{}{}
	if text := hear(); text != turn.TeamsOver([]string{"App"}) {
		t.Errorf("it heard %q", text)
	}
	s.idle()

	// A later message of the user in that conversation is followed too, and a stop is not told.
	id := s.conversation(app.ID).ID
	again := func() {
		t.Helper()
		s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"More.","session_id":%q}`, id), 201, nil)
		<-k.asked
	}
	again()
	k.ends <- struct{}{}
	if text := hear(); !strings.Contains(text, `"App"`) {
		t.Errorf("it heard %q", text)
	}
	s.idle()
	again()
	for _, lt := range s.srv.turnsOfTeam(app.ID) {
		lt.stop(true)
	}
	s.idle()

	// A team of another project and one that reports to the user alone are never told.
	for _, one := range []int64{far.ID, quiet.ID} {
		send(one, "Work.")
		k.ends <- struct{}{}
		s.idle()
	}
	select {
	case text := <-heard:
		t.Errorf("it heard %q", text)
	default:
	}
}
