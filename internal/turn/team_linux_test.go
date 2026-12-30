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

// A quote does nothing in the job of a team either: it brings no file along. The
// question below it still does.
func TestQuoteInATeamJob(t *testing.T) {
	for question, want := range map[string]bool{"Why does it say so?": false, "What is in @README.md now?": true} {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		r, model, folder := chatRunner(t, newSharedService(nil))
		r.Sandbox, r.Tools = boxEngine(t), nil
		r.Profile.Agent.Team, r.Profile.Agents.Mode = true, config.AgentsOff
		r.Profile.Models = map[string]config.Model{"m": {Endpoint: r.Client.Endpoint(), Model: "m", Context: 32768}}
		r.Profile.Roles.Main = "m"
		r.OpenConfirm = func(bool) (agent.Confirmer, func(), error) { return &boxUser{t: t}, func() {}, nil }
		writeFile(t, folder, ".env", []byte("KEY=quotedvalue\n"))
		writeFile(t, folder, "README.md", []byte("the words of the readme\n"))
		card := team.Card{Name: "shop", Goal: "A shop.", Lead: team.Member{Model: "m"}, Workers: []team.Member{{Name: "a", Role: "You help.", Model: "m"}}, Limits: team.Limits{Money: 1, Workers: 1, Tries: 1}}
		res := r.RunTurn(context.Background(), Request{Text: "> see @.env and @README.md\n\n" + question, New: true, Cwd: folder, Team: &TeamRun{Card: card}, Attended: true, NoBadge: true})
		sent := strings.Join(model.bodies, "\n")
		if res.ExitCode != 0 || !strings.Contains(sent, "see @.env and @README.md") {
			t.Fatalf("%q: the lead did not get the job: %+v", question, res)
		}
		if strings.Contains(sent, "quotedvalue") || strings.Contains(sent, "the words of the readme") != want {
			t.Errorf("%q: files that went along are wrong", question)
		}
	}
}
