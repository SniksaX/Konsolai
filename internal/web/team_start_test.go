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

// A general lead starts a team by the way of every message: with its own conversation, its
// own questions and never more money than the plan gives. A stop reaches the team.
func TestGeneralLeadStartsATeam(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	shop := s.project("Shop", true)
	app := s.team(shop, cardJSON("App", nil), "")
	general := func(name string, starts bool) teamJSON {
		return s.team(shop, cardJSON(name, func(c *team.Card) {
			c.Workers = nil
			if c.Starts = starts; starts {
				c.Limits.AllTeams = 9
			}
		}), `,"general":true`)
	}
	lead := general("Over all", true)
	news := make(chan turn.TeamNews, 99)
	var done turn.TeamDone
	var failed error
	order := turn.TeamOrder{TeamID: app.ID, Message: "Build it and keep.", Money: 2}
	normal := s.srv.opts.StartTurn
	s.srv.opts.StartTurn = func(ctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		if req.GeneralRun == nil {
			return normal(ctx, req, sink, ask)
		}
		if req.GeneralRun.Start == nil {
			t.Error("the card allows it, and nothing can be started")
			return turn.Result{}
		}
		done, failed = req.GeneralRun.Start(ctx, order, func(n turn.TeamNews) { news <- n })
		return turn.Result{}
	}
	begin := func() {
		t.Helper()
		s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"A goal.","team":%d}`, lead.ID), 201, nil)
	}
	begin()
	if req := <-k.asked; req.TeamRun == nil || req.TeamRun.Card.Limits.Money != 2 || req.Text != order.Message || req.Kind != store.KindCode {
		t.Fatalf("started: %+v", req)
	}
	// Its question stands in its conversation, and nobody answers it for the user.
	for until := time.Now().Add(10 * time.Second); s.conversation(app.ID).Needs != needsKeep; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("no question: %+v", s.conversation(app.ID))
		}
	}
	for heard := false; !heard; {
		select {
		case n := <-news:
			heard = n.Line.Asks != ""
		case <-time.After(10 * time.Second):
			t.Fatal("the general lead did not hear of the question")
		}
	}
	for _, lt := range s.srv.turnsOfTeam(app.ID) {
		if lt.team.moreMoney(100); lt.team.money != 2 {
			t.Errorf("a card raised the money of the plan to %v", lt.team.money)
		}
		var open []string
		lt.mu.Lock()
		for id := range lt.pending {
			open = append(open, id)
		}
		lt.mu.Unlock()
		for _, id := range open {
			s.call("POST", "/api/turns/"+lt.id+"/answer", fmt.Sprintf(`{"question_id":%q,"decision":"approve"}`, id), 204, nil)
		}
	}
	k.ends <- struct{}{}
	s.idle()
	if failed != nil || done.Line.State != team.RunOver || done.Report != "It works now." || done.Strangers || done.SessionID != s.conversation(app.ID).ID || done.Turn != 1 {
		t.Errorf("the end: %+v %v", done, failed)
	}

	// The same conversation again, and then a stop of the general lead.
	order.SessionID, order.Message = done.SessionID, "Once more."
	begin()
	if req := <-k.asked; req.SessionID != done.SessionID {
		t.Errorf("another conversation: %+v", req)
	}
	for _, lt := range s.srv.turnsOfTeam(lead.ID) {
		lt.stop(true)
	}
	s.idle()
	if failed != nil || done.Line.State != team.RunPaused {
		t.Errorf("after a stop: %+v %v", done, failed)
	}

	// What the page would be told, the general lead is told.
	order = turn.TeamOrder{TeamID: 999, Message: "x"}
	begin()
	s.idle()
	if failed == nil || strings.Contains(failed.Error(), "could not be started") {
		t.Errorf("a team that is not there: %v", failed)
	}
}

// Without the switch on the card nothing can be started, and only a general lead has it.
func TestCardThatStartsTeams(t *testing.T) {
	s, k := newTeamsSite(t, Options{})
	shop := s.project("Shop", true)
	starts := func(c *team.Card) { c.Starts, c.Limits.AllTeams = true, 9 }
	s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"card":%s}`, shop, cardJSON("App", starts)), 422, nil)
	none := cardJSON("Over all", func(c *team.Card) { c.Workers = nil; c.Starts = true })
	s.call("POST", "/api/teams", fmt.Sprintf(`{"project_id":%d,"general":true,"card":%s}`, shop, none), 422, nil)
	lead := s.team(shop, cardJSON("Over all", func(c *team.Card) { c.Workers = nil }), `,"general":true`)
	if strings.Contains(string(mustRaw(t, lead.Card)), "starts") {
		t.Error("a card of v1.2.0 has a new key")
	}
	s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"A goal.","team":%d}`, lead.ID), 201, nil)
	if req := <-k.asked; req.GeneralRun == nil || req.GeneralRun.Start != nil {
		t.Errorf("%+v", req.GeneralRun)
	}
	s.idle()
}

func mustRaw(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A plan that Konsolai left in the middle does not look like work.
func TestPlanAfterARestart(t *testing.T) {
	var board map[string]any
	if err := json.Unmarshal([]byte(`{"plan":{"rows":[{"state":"kept"},{"state":"asks"},{"state":"works"},{"state":"waits"}]}}`), &board); err != nil {
		t.Fatal(err)
	}
	settlePlan(board)
	got := string(mustRaw(t, board))
	want := `{"plan":{"rows":[{"state":"kept"},{"state":"paused","why":"Konsolai was closed."},{"state":"paused","why":"Konsolai was closed."},{"state":"never","why":"Konsolai was closed."}]}}`
	if got != want {
		t.Errorf("%s", got)
	}
	settlePlan(map[string]any{})
}
