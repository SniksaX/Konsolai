package turn

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/team"
)

// The lead and a worker that sees the project get its notes and files, each remote model
// after one question; a web worker gets neither.
func TestTeamGetsTheProject(t *testing.T) {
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
		t.Errorf("asked about a model that is no member: %+v", shared.asked)
	}
	raw, _ := json.Marshal(messagesOf(t, model, 0))
	has(t, "the lead", string(raw), "code word is heron", "second-hand books")
	if row := sharedRowOf(t, svc, id); row == nil || len(row.Read) != 1 {
		t.Errorf("the turn does not say what the lead had: %+v", row)
	}

	r.Profile.Roles.Main, r.Client = "near", main
	n := len(model.bodies)
	r.RunTurn(context.Background(), Request{Text: "What does the app do?", SessionID: id, Cwd: folder, Intent: "answer", NoBadge: true, FullHistory: true})
	raw, _ = json.Marshal(messagesOf(t, model, n))
	lacks(t, "the next turn", string(raw), "changed since your last answer", "is not in the project any more")
}

// yesUser says yes to each question of a team.
type yesUser struct{ *boxUser }

func (yesUser) AskQuestion(context.Context, interaction.Question) (interaction.Answer, error) {
	return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
}

// The question about the shared files is time that the lead waits for the user, so it is no
// time of work.
func TestTheFilesQuestionIsNoWork(t *testing.T) {
	config.ResetRemoteState()
	t.Cleanup(config.ResetRemoteState)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	svc := newSharedService(map[string]string{"code.md": "The code word is heron."})
	r, _, folder := chatRunner(t, svc)
	near := r.Client.Endpoint()
	r.Sandbox, r.Tools = boxEngine(t), nil
	r.Profile.Agent.Team, r.Profile.Agents.Mode = true, config.AgentsOff
	r.Profile.Privacy.AllowRemote = true
	r.Profile.Models = map[string]config.Model{
		"far": {Endpoint: "http://203.0.113.9/v1", Model: "m", Context: 32768, PriceIn: 1, PriceOut: 1}, "near": {Endpoint: near, Model: "m", Context: 32768}}
	r.Profile.Roles.Main = "near"
	r.OpenConfirm = func(bool) (agent.Confirmer, func(), error) { return yesUser{&boxUser{t: t}}, func() {}, nil }
	const thinks = 300 * time.Millisecond
	r.AskRemote = func(context.Context, interaction.Question) (interaction.Answer, error) {
		time.Sleep(thinks)
		return interaction.Answer{Choice: interaction.ChoiceNo}, nil
	}
	var last team.Board
	card := team.Card{Name: "shop", Goal: "A shop.", Lead: team.Member{Model: "near"}, Workers: []team.Member{{Name: "a", Role: "You help.", Model: "far"}}, Limits: team.Limits{Money: 1, Workers: 1, Tries: 1}}
	res := r.RunTurn(context.Background(), Request{Text: "Say what you would do.", SessionID: svc.code(t), Cwd: folder, Attended: true, NoBadge: true,
		Team: &TeamRun{Card: card, Board: func(b team.Board, _ string) { last = b }}})
	if res.ExitCode != 0 {
		t.Fatalf("the team did not answer: %+v", res)
	}
	if len(last.Waits) != 2 {
		t.Fatalf("want the questions about the provider and about the files: %+v", last.Waits)
	}
	if one := last.Waits[1]; one.What != team.LeadName || one.To.Sub(one.From) < thinks {
		t.Errorf("the wait for the files is %+v", one)
	}
}

// Every member gets what its own model may see: the notes always, and the files after a
// yes for its computer. A web worker sees the project never.
func TestShareOfTheMembers(t *testing.T) {
	config.ResetRemoteState()
	t.Cleanup(config.ResetRemoteState)
	svc := newSharedService(map[string]string{"code.md": "The code word is heron."})
	svc.project.Rules = shopText
	r, _, _ := chatRunner(t, svc)
	r.Profile.Privacy.AllowRemote = true
	r.Profile.Models = map[string]config.Model{
		"near": {Endpoint: r.Client.Endpoint(), Model: "m", Context: 32768},
		"far":  {Endpoint: "http://203.0.113.9/v1", Model: "m", Context: 32768, PriceIn: 1, PriceOut: 1},
		"web":  {Endpoint: "http://198.51.100.7/v1", Model: "m", Context: 32768, PriceIn: 1, PriceOut: 1}}
	r.Profile.Roles.Main = "near"
	shared := &sharedAsk{choice: interaction.ChoiceNo}
	r.AskRemote = shared.ask
	id := svc.code(t)
	tt := teamTurn{mem: r.mem(), sessionID: id, lead: &leadShared{}}
	card := team.Card{Name: "shop", Goal: "g", Lead: team.Member{Model: "near"}, Workers: []team.Member{
		{Name: "a", Model: "far", May: team.MayRead}, {Name: "b", Model: "web", May: team.MayWeb}}, Limits: team.DefaultLimits}
	ctx := context.Background()
	r.askTeamShared(ctx, tt, card)
	if len(shared.asked) != 1 || !strings.Contains(shared.asked[0].Title+shared.asked[0].Detail, "203.0.113.9") {
		t.Fatalf("not one question about the model that sees the project: %+v", shared.asked)
	}
	client, err := r.freshClient("far")
	if err != nil {
		t.Fatal(err)
	}
	give := r.teamShare(tt)
	got := give(ctx, team.Member{Name: "a", Model: "far"}, client, "do it")
	raw, _ := json.Marshal(got.Before)
	has(t, "the notes", got.System, "second-hand books")
	lacks(t, "a worker after a no", got.System+string(raw), "heron")
	if got.Files != nil || len(got.Tools) != 0 {
		t.Error("there are files after a no")
	}
}

// The yes to web search counts for the conversation of the team, so a search knows it.
// Without that each search of each worker asked again.
func TestSearchOfATeamKnowsItsConversation(t *testing.T) {
	r, _, _ := chatRunner(t, newSharedService(nil))
	r.Profile.Tools.Web.Search, r.Profile.Privacy.AllowRemote = config.SearchExa, true
	r.beginRemoteSession(context.Background(), "conversation")
	o := r.teamOptions(context.Background(), Request{}, teamTurn{mem: r.mem(), lead: &leadShared{}}, t.TempDir(), &agent.Config{})
	if s := o.Tools.Search; s == nil || s.Chat == nil || s.Chat() != "conversation" {
		t.Fatalf("the search of a team does not know its conversation: %+v", s)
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
