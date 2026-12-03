package web

// WEB-25 Track T: the G1 switch-before-policy race. A session mode switch can
// reach the server after the turn row is registered but before runTurn installs
// the turn policy; liveTurn.modeBeforeStart must make the turn start in the
// switched mode. The race window is far too small to hit reliably over HTTP, so
// the test drives the documented internal path directly: register the mode
// switch on a fresh liveTurn, then run the turn with a StartTurn that asks the
// policy one ordinary question. The question is auto-answered only when the
// pre-installed mode is all_safe; with ask it reaches the transport (the stub
// sees the deadline instead of an answer).

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// w25RaceQuestionResult is what the stub StartTurn observed for one question.
type w25RaceQuestionResult struct {
	autoAnswered bool
	answer       interaction.Answer
}

// w25RaceStart runs the stub and records the answer to one outside-plan question.
func w25RaceStart(t *testing.T, seen *[]w25RaceQuestionResult) StartTurn {
	t.Helper()
	return func(ctx context.Context, req TurnRequest, sink event.Sink, ask interaction.Interactor) turn.Result {
		sink.Emit(event.TurnStarted{Session: req.SessionID})
		askCtx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
		defer cancel()
		answer, err := ask.Ask(askCtx, interaction.OutsidePlanQuestion("outside call", "echo hi"))
		if err != nil {
			*seen = append(*seen, w25RaceQuestionResult{autoAnswered: false})
			return turn.Result{ExitCode: 0}
		}
		*seen = append(*seen, w25RaceQuestionResult{autoAnswered: true, answer: answer})
		return turn.Result{ExitCode: 0}
	}
}

// w25RaceServer builds the smallest server whose turn goroutine can be driven
// directly: no session service, the throwaway cwd and the stub starter.
func w25RaceServer(t *testing.T, start StartTurn) *Server {
	t.Helper()
	srv, err := New(Options{
		CWD: t.TempDir(), Profile: "r24-race", Version: "test", Approval: "ask",
		StartTurn: start, LogWriter: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// TestW25G1SwitchBeforePolicyAllSafe runs a turn whose mode was switched to
// all_safe before runTurn installed the policy: the first ordinary question must
// be auto-answered (the policy starts all_safe, not ask).
func TestW25G1SwitchBeforePolicyAllSafe(t *testing.T) {
	var seen []w25RaceQuestionResult
	srv := w25RaceServer(t, w25RaceStart(t, &seen))
	req := TurnRequest{Text: "run it", Intent: "act"}
	lt, tctx := srv.newTurn(context.Background(), "", t.TempDir(), req)
	// The switch arrives before the goroutine installs the policy.
	srv.setTurnApprovalMode(lt, true)
	srv.runTurn(tctx, req, lt)

	if len(seen) != 1 {
		t.Fatalf("the starter asked %d questions, want one", len(seen))
	}
	if !seen[0].autoAnswered {
		t.Fatal("a mode switched to all_safe before the policy existed was ignored: the first question reached the transport")
	}
	if seen[0].answer.Choice != interaction.ChoiceApprove {
		t.Fatalf("auto answer %v, want approve", seen[0].answer.Choice)
	}
}

// TestW25G1SwitchBeforePolicyAsk runs the same path with the switch to ask: the
// pre-installed ask mode must make the ordinary question reach the transport (it
// blocks, so the stub's deadline is the observable, not an auto answer).
func TestW25G1SwitchBeforePolicyAsk(t *testing.T) {
	var seen []w25RaceQuestionResult
	srv := w25RaceServer(t, w25RaceStart(t, &seen))
	// The process default is all_safe so an ignored pre-install switch would
	// auto-answer; the test proves the explicit ask wins.
	srv.opts.Approval = "all_safe"
	req := TurnRequest{Text: "run it", Intent: "act"}
	lt, tctx := srv.newTurn(context.Background(), "", t.TempDir(), req)
	srv.setTurnApprovalMode(lt, false)
	srv.runTurn(tctx, req, lt)

	if len(seen) != 1 {
		t.Fatalf("the starter asked %d questions, want one", len(seen))
	}
	if seen[0].autoAnswered {
		t.Fatal("a mode switched to ask before the policy existed was overridden by the process default")
	}
}
