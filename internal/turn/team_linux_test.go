package turn

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
)

// No member of a team gets the text or the files of the project yet. So its turn
// asks nothing about them, and the next turn of one agent still hears that the
// project is new to it.
func TestTeamLeavesTheProjectAlone(t *testing.T) {
	config.ResetRemoteState()
	t.Cleanup(config.ResetRemoteState)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	svc := newSharedService(map[string]string{"code.md": "The code word is heron."})
	svc.project.Rules = shopText
	r, model, folder := chatRunner(t, svc)
	near := r.Client.Endpoint()
	r.Sandbox, r.Tools = boxEngine(t), nil
	r.Profile.Agent.Team, r.Profile.Agents.Mode = true, config.AgentsOff
	r.Profile.Privacy.AllowRemote = true
	r.Profile.Models = map[string]config.Model{
		"far": {Endpoint: "http://203.0.113.9/v1", Model: "m", PriceIn: 1, PriceOut: 1}, "near": {Endpoint: near, Model: "m", Context: 32768}}
	main := r.Client
	r.Profile.Roles.Main, r.Client = "far", nil
	user, shared := &boxUser{t: t}, &sharedAsk{choice: interaction.ChoiceNo}
	r.OpenConfirm = func(bool) (agent.Confirmer, func(), error) { return user, func() {}, nil }
	r.AskRemote = shared.ask

	id := svc.code(t)
	card := team.Card{Name: "shop", Goal: "A shop.", Lead: team.Member{Model: "near"}, Workers: []team.Member{{Name: "a", Role: "You help.", Model: "near"}}, Limits: team.Limits{Money: 1, Workers: 1, Tries: 1}}
	res := r.RunTurn(context.Background(), Request{Text: "Say what you would do.", SessionID: id, Cwd: folder, Team: &TeamRun{Card: card}, Attended: true, NoBadge: true})
	if res.ExitCode != 0 || res.Answer == "" {
		t.Fatalf("the team did not answer: %+v", res)
	}
	if len(shared.asked) != 0 {
		t.Errorf("asked about files that nobody gets: %+v", shared.asked)
	}
	if row := sharedRowOf(t, svc, id); row != nil {
		t.Errorf("the turn says that it had the project: %+v", row)
	}
	rows, err := svc.ListActions(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(rows, func(a store.ActionRow) bool { return a.Tool == store.KnownTool }) {
		t.Error("the turn says that the model knows the project")
	}

	r.Profile.Roles.Main, r.Client = "near", main
	n := len(model.bodies)
	r.RunTurn(context.Background(), Request{Text: "What does the app do?", SessionID: id, Cwd: folder, Intent: "answer", NoBadge: true, FullHistory: true})
	raw, _ := json.Marshal(messagesOf(t, model, n))
	if !strings.Contains(string(raw), "changed since your last answer") {
		t.Errorf("the next turn has no note: %s", raw)
	}
}
