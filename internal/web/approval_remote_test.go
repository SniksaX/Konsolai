package web_test

import (
	"net/url"
	"strings"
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

// approvalAnswerDecision is the scripted router reply for a plain answer turn.
const approvalAnswerDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// startRemoteApprovalServer is the real web server whose configured model is a
// REMOTE one. The configured endpoint uses 0.0.0.0, which the production host
// classifier treats as a public address while the kernel still dials the local
// test listener; the client itself talks to the reachable 127.0.0.1 listener.
func startRemoteApprovalServer(t *testing.T, allowRemote bool, replies ...llm.Message) *approvalServer {
	t.Helper()
	return startApprovalSite(t, "ask", approvalAnswerDecision, func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
		u, err := url.Parse(profile.MainEndpoint())
		if err != nil {
			t.Fatal(err)
		}
		remote := "http://0.0.0.0:" + u.Port() + "/v1"
		if !config.URLIsRemote(remote) {
			t.Fatalf("test endpoint %q is not classified remote", remote)
		}
		profile.SetMain(remote, "test", false)
		profile.Privacy.AllowRemote = allowRemote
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
			SetAsk: func(_ string, ask interaction.Interactor) {
				askMu.Lock()
				activeAsk = ask
				askMu.Unlock()
			},
		})
	}, replies...)
}

// TestRemoteModelConfirmation covers the page-routed remote-model question: a
// yes proceeds and is remembered for the process, a no refuses the turn and is
// remembered, and privacy.allow_remote=false refuses before any question.
func TestRemoteModelConfirmation(t *testing.T) {
	t.Run("yes proceeds and the next turn does not ask", func(t *testing.T) {
		server := startRemoteApprovalServer(t, true,
			testsupport.ContentMessage("remote answer one"),
			testsupport.ContentMessage("remote answer two"),
		)
		turnID := server.postTurn("hello", "")
		stream := server.openEvents()
		defer stream.close()
		question, frames := nextQuestion(t, stream, "remote_confirm")
		if !question.choiceDecision("yes") || !question.choiceDecision("no") {
			t.Fatalf("remote_confirm choices %+v, want yes and no", question.Choices)
		}
		if !strings.Contains(question.Title, "0.0.0.0") {
			t.Fatalf("remote_confirm title %q", question.Title)
		}
		server.answerQuestion(turnID, question.QuestionID, "yes")
		tail := stream.collectUntilClosed()
		assertTurnOrder(t, append(frames, tail...), 1)
		assertTurnEnd(t, tail, 0, "finished")
		if server.provider.Calls() == 0 {
			t.Fatal("approving the remote model sent no model request")
		}

		// The process remembered the yes: this turn asks nothing.
		server.postTurn("again", "")
		stream2 := server.openEvents()
		defer stream2.close()
		tail2 := stream2.collectUntilClosed()
		assertNoQuestion(t, tail2)
		assertTurnEnd(t, tail2, 0, "finished")
	})

	t.Run("no refuses the turn and is remembered", func(t *testing.T) {
		server := startRemoteApprovalServer(t, true)
		turnID := server.postTurn("hello", "")
		stream := server.openEvents()
		defer stream.close()
		question, _ := nextQuestion(t, stream, "remote_confirm")
		server.answerQuestion(turnID, question.QuestionID, "no")
		tail := stream.collectUntilClosed()
		if code := lastExit(t, tail); code == 0 {
			t.Fatalf("declining the remote model finished the turn (exit 0)")
		}
		if server.provider.Calls() != 0 {
			t.Fatalf("declined remote turn sent %d model requests", server.provider.Calls())
		}

		// The process remembered the no: this turn is refused without asking.
		server.postTurn("again", "")
		stream2 := server.openEvents()
		defer stream2.close()
		tail2 := stream2.collectUntilClosed()
		assertNoQuestion(t, tail2)
		if code := lastExit(t, tail2); code == 0 {
			t.Fatalf("remembered remote decline finished the turn (exit 0)")
		}
		if server.provider.Calls() != 0 {
			t.Fatalf("remembered decline sent %d model requests", server.provider.Calls())
		}
	})

	t.Run("allow_remote false refuses without a question", func(t *testing.T) {
		server := startRemoteApprovalServer(t, false)
		server.postTurn("hello", "")
		stream := server.openEvents()
		defer stream.close()
		tail := stream.collectUntilClosed()
		assertNoQuestion(t, tail)
		if code := lastExit(t, tail); code == 0 {
			t.Fatalf("allow_remote=false finished the turn (exit 0)")
		}
		if server.provider.Calls() != 0 {
			t.Fatalf("allow_remote=false sent %d model requests", server.provider.Calls())
		}
	})
}

// lastExit reads the exit code from the last turn_ended frame of a stream.
func lastExit(t *testing.T, frames []approvalFrame) int {
	t.Helper()
	for i := len(frames) - 1; i >= 0; i-- {
		if frames[i].Type != "turn_ended" {
			continue
		}
		ended, ok := frames[i].wire(t).(event.TurnEnded)
		if !ok {
			t.Fatalf("frame is not turn_ended: %s", frames[i].Data)
		}
		return ended.ExitCode
	}
	t.Fatalf("no turn_ended frame in %v", frameTypes(frames))
	return 0
}
