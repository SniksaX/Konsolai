package web_test

import (
	"encoding/json"
	"errors"
	"net/url"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// twoModelServer is one real web server with a second configured model whose
// client talks to its own scripted provider.
type twoModelServer struct {
	*approvalServer
	second         *testsupport.ScriptedProvider
	mainProvider   *testsupport.ScriptedProvider
	secondEndpoint string
}

// startTwoModelServer builds the server with main (provider.ts) and a second
// configured model. When remoteSecond is set the second model's configured
// endpoint is classified remote (0.0.0.0) while its client still dials the
// local provider, so a chosen remote model must ask the page.
func startTwoModelServer(t *testing.T, remoteSecond bool, mainReplies, secondReplies []llm.Message) *twoModelServer {
	t.Helper()
	secondClient, secondProvider, endpoint := testsupport.NewProvider(t, approvalAnswerDecision, secondReplies...)
	configured := endpoint
	if remoteSecond {
		u, err := url.Parse(endpoint)
		if err != nil {
			t.Fatal(err)
		}
		configured = "http://0.0.0.0:" + u.Port() + "/v1"
		if !config.URLIsRemote(configured) {
			t.Fatalf("test endpoint %q is not classified remote", configured)
		}
	}
	server := startApprovalSiteModels(t, "ask", approvalAnswerDecision,
		[]web.Model{{Name: "second", Model: "second-id", Remote: remoteSecond}},
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			profile.Models["second"] = config.Model{Endpoint: configured, Model: "second-id"}
			profile.UI.Stats = true
			var askMu sync.Mutex
			var activeAsk interaction.Interactor
			runtime := corestate.New(corestate.Options{
				RemotePrompt: func(host string) (bool, error) {
					askMu.Lock()
					ask := activeAsk
					askMu.Unlock()
					return web.RemotePrompt(ask)(host)
				},
				RemoteInteractive: func() bool { return true },
			})
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: runtime, Version: "test", CWD: projectDir,
				ModelClient: func(_ config.Profile, name string, _ bool) (*llm.Client, error) {
					if name == "main" || name == "default" {
						return client, nil
					}
					if name == "second" {
						return secondClient, nil
					}
					return nil, errors.New("unknown model " + name)
				},
				SetAsk: func(_ string, ask interaction.Interactor) {
					askMu.Lock()
					activeAsk = ask
					askMu.Unlock()
				},
			})
		}, mainReplies...)
	return &twoModelServer{approvalServer: server, second: secondProvider, mainProvider: server.provider, secondEndpoint: configured}
}

// createTurnBody POSTs a turn body and returns its turn id.
func (a *approvalServer) createTurnBody(body string) string {
	a.t.Helper()
	status, raw := a.postTurnJSON(body)
	if status != 201 {
		a.t.Fatalf("POST /api/turns: status %d body %s", status, raw)
	}
	var out struct {
		TurnID string `json:"turn_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.TurnID == "" {
		a.t.Fatalf("POST /api/turns: decode %s: %v", raw, err)
	}
	return out.TurnID
}

// collectTurn reads a whole turn stream and returns its frames.
func collectTurn(t *testing.T, server *approvalServer) []approvalFrame {
	t.Helper()
	stream := server.openEvents()
	defer stream.close()
	return stream.collectUntilClosed()
}

// TestTurnModelSelection covers the per-turn model field: the chosen configured
// model serves the turn, its name is on turn_started and stats, and the default
// turn stays on the configured main role.
func TestTurnModelSelection(t *testing.T) {
	server := startTwoModelServer(t, false,
		[]llm.Message{testsupport.ContentMessage("main answer"), testsupport.ContentMessage("main answer two")},
		[]llm.Message{testsupport.ContentMessage("second answer")},
	)

	server.createTurnBody(`{"text":"hello","model":"second"}`)
	frames := collectTurn(t, server.approvalServer)
	if len(frames) == 0 || frames[0].Type != "turn_started" {
		t.Fatalf("first frame %v", frameTypes(frames))
	}
	started, ok := frames[0].wire(t).(event.TurnStarted)
	if !ok {
		t.Fatalf("turn_started payload %s", frames[0].Data)
	}
	if started.Model != "second" {
		t.Fatalf("turn_started model %q, want %q", started.Model, "second")
	}
	if server.second.Calls() == 0 {
		t.Fatal("the chosen model's endpoint received no request")
	}
	if server.mainProvider.Calls() != 0 {
		t.Fatalf("main endpoint received %d requests on a chosen-model turn", server.mainProvider.Calls())
	}
	if got := statsServingName(t, frames); got != "second" {
		t.Fatalf("stats serving model %q, want %q", got, "second")
	}

	// A turn without a model stays on the configured main role.
	server.createTurnBody(`{"text":"hello"}`)
	frames = collectTurn(t, server.approvalServer)
	if server.mainProvider.Calls() == 0 {
		t.Fatal("the main endpoint received no request on a default turn")
	}
	if got := statsServingName(t, frames); got != "default" {
		t.Fatalf("default turn stats serving model %q, want %q", got, "default")
	}

	// An unknown model is the contract 400.
	status, raw := server.postTurnJSON(`{"text":"hello","model":"nope"}`)
	if status != 400 {
		t.Fatalf("unknown model: status %d body %s", status, raw)
	}
	var apiErr struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "bad_request" {
		t.Fatalf("unknown model body %s: %v", raw, err)
	}
}

// statsServingName returns the serving model name of the last stats_ready.
func statsServingName(t *testing.T, frames []approvalFrame) string {
	t.Helper()
	for i := len(frames) - 1; i >= 0; i-- {
		if frames[i].Type != "stats_ready" {
			continue
		}
		stats, ok := frames[i].wire(t).(event.StatsReady)
		if !ok {
			t.Fatalf("stats_ready payload %s", frames[i].Data)
		}
		return stats.Stats.Serving.Name
	}
	t.Fatalf("no stats_ready frame in %v", frameTypes(frames))
	return ""
}

// TestTurnApprovalSelection covers the per-turn approval field: all_safe
// auto-answers an ordinary plan question but never the code-running write, ask
// asks the plan question, and an invalid value is the contract 400.
func TestTurnApprovalSelection(t *testing.T) {
	t.Run("all_safe auto-answers the plan but asks the sensitive write", func(t *testing.T) {
		server := startApprovalServer(t, writeMakefileTurn()...)
		turnID := server.createTurnBody(`{"text":"write a Makefile","approval":"all_safe"}`)
		stream := server.openEvents()
		defer stream.close()
		sensitive, before := nextQuestion(t, stream, "sensitive_write")
		for _, f := range before[:len(before)-1] {
			if f.Type == "question" {
				t.Fatalf("all_safe asked an ordinary plan question: %v", frameTypes(before))
			}
		}
		if sensitive.choiceDecision("approve_all") {
			t.Fatalf("sensitive_write choices %+v must not offer approve_all", sensitive.Choices)
		}
		server.answerQuestion(turnID, sensitive.QuestionID, "reject")
		tail := stream.collectUntilClosed()
		assertNoQuestion(t, tail)
		assertTurnEnd(t, tail, 6, "refused")
		assertNoFile(t, server, "Makefile")
	})

	t.Run("ask asks the plan question", func(t *testing.T) {
		server := startApprovalServer(t, writeMakefileTurn()...)
		turnID := server.createTurnBody(`{"text":"write a Makefile","approval":"ask"}`)
		stream := server.openEvents()
		defer stream.close()
		question, _ := nextQuestion(t, stream, "plan_approval")
		server.answerQuestion(turnID, question.QuestionID, "reject")
		tail := stream.collectUntilClosed()
		assertNoFile(t, server, "Makefile")
		_ = tail
	})

	t.Run("invalid approval is a 400", func(t *testing.T) {
		server := startApprovalServer(t)
		status, raw := server.postTurnJSON(`{"text":"x","approval":"sometimes"}`)
		if status != 400 {
			t.Fatalf("invalid approval: status %d body %s", status, raw)
		}
		var apiErr struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &apiErr); err != nil || apiErr.Error.Code != "bad_request" {
			t.Fatalf("invalid approval body %s: %v", raw, err)
		}
	})
}

// TestTurnRemoteModelSelection asks the page once for a chosen remote model.
func TestTurnRemoteModelSelection(t *testing.T) {
	server := startTwoModelServer(t, true,
		[]llm.Message{testsupport.ContentMessage("main answer")},
		[]llm.Message{testsupport.ContentMessage("remote answer")},
	)
	turnID := server.createTurnBody(`{"text":"hello","model":"second"}`)
	stream := server.openEvents()
	defer stream.close()
	question, frames := nextQuestion(t, stream, "remote_confirm")
	if !question.choiceDecision("yes") {
		t.Fatalf("remote_confirm choices %+v", question.Choices)
	}
	if frames[0].Type != "turn_started" {
		t.Fatalf("first frame %q", frames[0].Type)
	}
	server.answerQuestion(turnID, question.QuestionID, "yes")
	tail := stream.collectUntilClosed()
	assertTurnEnd(t, tail, 0, "finished")
	if server.second.Calls() == 0 {
		t.Fatal("the chosen remote model's endpoint received no request after consent")
	}
	if server.mainProvider.Calls() != 0 {
		t.Fatalf("main endpoint received %d requests on a chosen-model turn", server.mainProvider.Calls())
	}
}
