package web_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/web"
)

// postEmpty POSTs one path with no body and returns the status.
func postEmpty(t *testing.T, server *approvalServer, target string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, server.base+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

// assertSingleAbort checks the stream ended with exactly one turn_ended
// (aborted, 130) immediately followed by stream_closed.
func assertSingleAbort(t *testing.T, frames []approvalFrame) {
	t.Helper()
	ends := 0
	for _, f := range frames {
		if f.Type == "turn_ended" {
			ends++
		}
	}
	if ends != 1 {
		t.Fatalf("%d turn_ended frames, want exactly 1: %v", ends, frameTypes(frames))
	}
	assertTurnEnd(t, frames, 130, "aborted")
}

// TestCancelActiveTurn covers POST /api/turns/active/cancel: it stops the
// running turn with one aborted end frame, is 204 when idle, and frees the slot
// so the next turn is accepted instead of a stale 409.
func TestCancelActiveTurn(t *testing.T) {
	server, ctrl := startControlledServer(t)
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel with no active turn: status %d, want 204", status)
	}
	if status := postEmpty(t, server, "/api/turns/not-a-turn/cancel"); status != http.StatusNotFound {
		t.Fatalf("cancel an unknown turn: status %d, want 404", status)
	}

	turnID, _ := server.postTurnIDs("hello", "")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("active cancel: status %d, want 204", status)
	}
	tail := stream.collectUntilClosed()
	assertSingleAbort(t, tail)
	server.requireNoActiveTurns()
	// The convenience route is idempotent: stopping an idle process is 204.
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("second active cancel: status %d, want 204", status)
	}

	// The slot is free: a new turn starts (not 409) and can be stopped again.
	next, _ := server.postTurnIDs("again", "")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the second turn never started")
	}
	nextStream := server.openEventsForTurn(next)
	defer nextStream.close()
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel the second turn: status %d, want 204", status)
	}
	assertSingleAbort(t, nextStream.collectUntilClosed())
}

// TestCancelDuringSilentModel cancels while the model call is in flight: the
// turn context cancels the HTTP call, the stream ends aborted(130) within the
// test deadline, and the next turn runs normally.
func TestCancelDuringSilentModel(t *testing.T) {
	never := make(chan struct{}) // the model reply stays silent until cancelled
	server := startApprovalSiteTuned(t, "ask", approvalAnswerDecision, nil, nil, nil,
		testsupport.ContentMessage("the slow answer"),
		testsupport.ContentMessage("the quick answer"),
	)
	server.provider.HoldNextReply(never)
	turnID, _ := server.postTurnIDs("say hello", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	// Wait for the answer call to be in flight (the core publishes the answer
	// busy frame just before it calls the model).
	var frames []approvalFrame
	for {
		f, ok := stream.next()
		if !ok {
			t.Fatalf("stream ended before the answer call; frames %v", frameTypes(frames))
		}
		frames = append(frames, f)
		if f.Type == "busy" && strings.Contains(string(f.Data), `"id":"answer"`) && strings.Contains(string(f.Data), `"on":true`) {
			break
		}
	}

	// The busy frame comes just before the HTTP call, so wait until the provider
	// holds the request. Cancelling earlier stops the call before it is sent,
	// the armed hold is never used, and the next turn's request inherits it and
	// waits for a reply that never comes (seen on a loaded CI runner).
	awaitModelRequest(t, server.provider)
	if status := postEmpty(t, server, "/api/turns/"+turnID+"/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel during the model call: status %d, want 204", status)
	}
	tail := stream.collectUntilClosed()
	assertSingleAbort(t, tail)
	server.requireNoActiveTurns()

	// A following turn is accepted and finishes: no stale active slot or
	// cancellation leak.
	next, _ := server.postTurnIDs("say hello again", "")
	nextStream := server.openEventsForTurn(next)
	defer nextStream.close()
	nextTail := nextStream.collectUntilClosed()
	assertTurnEnd(t, nextTail, 0, "finished")
}

// awaitModelRequest waits until the scripted provider has taken one chat
// request, which is also when it takes the reply control armed for it.
func awaitModelRequest(t *testing.T, provider *testsupport.ScriptedProvider) {
	t.Helper()
	deadline := time.Now().Add(approvalDeadline)
	for len(provider.ChatRequests()) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the model request never reached the provider within %s", approvalDeadline)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// blockingTool is a tool whose action blocks until the turn context is
// cancelled, which is the shape of a long-running tool step.
type blockingTool struct {
	started chan struct{}
}

func (b blockingTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: "slow_tool", Description: "blocks until cancelled",
		Parameters: jsonRaw(`{"type":"object","properties":{}}`),
	}}
}

func (b blockingTool) Prepare(string) (tools.Action, error) { return blockingAction{b}, nil }

type blockingAction struct{ tool blockingTool }

func (a blockingAction) Summary() string        { return "slow_tool" }
func (a blockingAction) Preview() string        { return "slow_tool" }
func (a blockingAction) Kind() tools.ActionKind { return tools.ReadOnly }
func (a blockingAction) Run(ctx context.Context) (tools.Result, error) {
	select {
	case a.tool.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return tools.Result{}, ctx.Err()
}

// jsonRaw is a tiny helper so the fake tool spec stays readable.
func jsonRaw(s string) []byte { return []byte(s) }

// TestCancelDuringTool cancels while a tool action runs: the tool context is
// cancelled, the turn ends aborted(130) with one terminal pair, and the active
// slot is free again.
func TestCancelDuringTool(t *testing.T) {
	started := make(chan struct{}, 1)
	tool := blockingTool{started: started}
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, nil,
		func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, projectDir string) web.StartTurn {
			guard, err := safety.NewAt(projectDir, projectDir)
			if err != nil {
				t.Fatal(err)
			}
			registry := tools.NewRegistry(guard, io.Discard, nil, nil, nil).Add(tool)
			return app.WebStarter(app.WebStarterOptions{
				Profile: profile, Client: client, Mem: memory.NewGuard(nil, nil),
				Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
				Tools: registry,
			})
		},
		approvalPlan("run the slow tool", []string{"a.txt"}, nil),
		approvalToolCall("t1", "slow_tool", map[string]any{}),
		testsupport.FinishCall(),
	)
	turnID, _ := server.postTurnIDs("run the slow tool", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, questionFrame := stream.collectUntilQuestion()
	question := questionFrame.question(t)
	server.answerQuestion(turnID, question.QuestionID, "approve")

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the tool never started")
	}
	if status := postEmpty(t, server, "/api/turns/"+turnID+"/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel during the tool: status %d, want 204", status)
	}
	tail := stream.collectUntilClosed()
	assertSingleAbort(t, tail)
	server.requireNoActiveTurns()
}

// TestCancelKeepsQuestionAnswerable checks that a cancelled pending question is
// released and its late answer is refused, not silently accepted.
func TestCancelKeepsQuestionAnswerable(t *testing.T) {
	server := startApprovalServer(t, actWriteTurn()...)
	turnID, _ := server.postTurnIDs("write a file", "")
	stream := server.openEventsForTurn(turnID)
	defer stream.close()
	_, frame := stream.collectUntilQuestion()
	question := frame.question(t)
	if status := postEmpty(t, server, "/api/turns/"+turnID+"/cancel"); status != http.StatusNoContent {
		t.Fatalf("cancel with a pending question: status %d, want 204", status)
	}
	assertSingleAbort(t, stream.collectUntilClosed())
	status, _ := server.postAnswer(turnID, `{"question_id":"`+question.QuestionID+`","decision":"approve"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("answer after cancel: status %d, want 400", status)
	}
}
