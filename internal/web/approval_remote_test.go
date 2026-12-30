package web_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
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
		runtime := corestate.New(corestate.Options{PerChat: true, RemoteInteractive: func() bool { return true }})
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
			Runtime: runtime, Version: "test", CWD: projectDir,
		})
	}, replies...)
}

// remoteHosts calls a route that answers with the hosts that need no question.
func (a *approvalServer) remoteHosts(method, path string) []string {
	a.t.Helper()
	req, err := http.NewRequest(method, a.base+path, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	resp, err := a.browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct{ Hosts []string }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
		a.t.Fatalf("%s %s: %d %v", method, path, resp.StatusCode, err)
	}
	return out.Hosts
}

// TestRemoteModelConfirmation covers the page-routed remote-model question: a
// yes proceeds and counts for its chat, a no refuses the turn and counts for its
// chat, and privacy.allow_remote=false refuses before any question.
func TestRemoteModelConfirmation(t *testing.T) {
	t.Run("yes proceeds and the next turn of the chat does not ask", func(t *testing.T) {
		server := startRemoteApprovalServer(t, true,
			testsupport.ContentMessage("remote answer one"),
			testsupport.ContentMessage("remote answer two"),
		)
		turnID, sessionID := e2ePostTurn(t, server, "hello", "", "")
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

		// The yes counts for the chat: this turn asks nothing.
		e2ePostTurn(t, server, "again", "", sessionID)
		stream2 := server.openEvents()
		defer stream2.close()
		tail2 := stream2.collectUntilClosed()
		assertNoQuestion(t, tail2)
		assertTurnEnd(t, tail2, 0, "finished")
	})

	t.Run("always counts for a new chat until it is taken back", func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		server := startRemoteApprovalServer(t, true,
			testsupport.ContentMessage("one"), testsupport.ContentMessage("two"), testsupport.ContentMessage("three"))
		turnID, _ := e2ePostTurn(t, server, "hello", "", "")
		stream := server.openEvents()
		defer stream.close()
		question, _ := nextQuestion(t, stream, "remote_confirm")
		if !question.choiceDecision("always") {
			t.Fatalf("choices %+v", question.Choices)
		}
		server.answerQuestion(turnID, question.QuestionID, "always")
		assertTurnEnd(t, stream.collectUntilClosed(), 0, "finished")

		e2ePostTurn(t, server, "another chat", "", "")
		second := server.openEvents()
		defer second.close()
		tail := second.collectUntilClosed()
		assertNoQuestion(t, tail)
		assertTurnEnd(t, tail, 0, "finished")

		hosts := server.remoteHosts("GET", "/api/remote-hosts")
		if len(hosts) != 1 || !strings.HasPrefix(hosts[0], "0.0.0.0:") {
			t.Fatalf("hosts %v", hosts)
		}
		if got := server.remoteHosts("DELETE", "/api/remote-hosts/"+url.PathEscape(hosts[0])); got == nil || len(got) != 0 {
			t.Fatalf("hosts after taking it back %v", got)
		}
		turnID, _ = e2ePostTurn(t, server, "a third chat", "", "")
		third := server.openEvents()
		defer third.close()
		question, _ = nextQuestion(t, third, "remote_confirm")
		server.answerQuestion(turnID, question.QuestionID, "yes")
		assertTurnEnd(t, third.collectUntilClosed(), 0, "finished")
	})

	t.Run("no refuses the turn and the next one of the chat", func(t *testing.T) {
		server := startRemoteApprovalServer(t, true)
		turnID, sessionID := e2ePostTurn(t, server, "hello", "", "")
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

		// The no counts for the chat: this turn is refused without asking.
		e2ePostTurn(t, server, "again", "", sessionID)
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
