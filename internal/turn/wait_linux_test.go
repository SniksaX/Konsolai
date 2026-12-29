package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
)

const (
	clubTask = "Build the members app of our chess club: Node only, no packages, with login, logout and a page that lists all members. " +
		"Passwords are stored with scrypt. First list what is open and propose the files. "
	waitRule = "Then wait for my confirmation before writing code. "
	clubEnd  = "Write tests for each rule."
)

func newWaitTurn(t *testing.T) *boxTurn {
	b := newAutoTurn(t, boxEngine(t))
	b.text = clubTask + waitRule + clubEnd
	b.at(pick(interaction.ChoiceApprove, ""))
	return b
}

// next is another message in the same session on the page, where each turn has
// its own runner.
func (b *boxTurn) next(text string) {
	id := b.res.SessionID
	b.text, b.intent, b.bodies, b.user.asked = text, "", nil, nil
	b.request = func(q *Request) { q.SessionID, q.FullHistory = id, true }
}

const waitAnswer = "Two files, server.mjs and store.mjs. I wait for your yes."

// The user's rule counts more than to work first: the turn answers, it has no
// tool that changes something, and nobody is asked. The yes starts the work.
func TestTurnWaitsForTheYes(t *testing.T) {
	b := newWaitTurn(t)
	b.run(write("w", "server.mjs", "x\n"), sh("s", "touch b.txt"), finishCall(waitAnswer))
	if b.res.ExitCode != 0 || b.user.kinds() != "" || b.res.Intent != "build" || b.res.Outcome != "" {
		t.Fatalf("exit %d %s, asked %q, %s %q\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), b.res.Intent, b.res.Outcome, b.warnings())
	}
	b.want("server.mjs", "(none)")
	b.want("b.txt", "(none)")
	lacks(t, "the first request", b.bodies[0], `"name":"write_file"`, `"name":"edit_file"`, `"name":"run_shell"`, `"name":"show_plan"`, `"name":"propose_plan"`, "start at once")
	has(t, "the first request", b.bodies[0], "The user asked you to wait for a yes before any code is written", `"name":"read_file"`, `"name":"finish"`)
	has(t, "the model's messages", b.model(), "write_file is not available: the user wants to say yes before anything changes.")
	has(t, "the history", b.stored(), waitAnswer)
	if len(b.changed()) != 0 {
		t.Errorf("changes %v", b.changed())
	}

	b.next("Yes, go")
	b.run(write("w", "server.mjs", "x\n"), finishCall("done"))
	if b.res.ExitCode != 0 || b.user.kinds() != "keep_files" || b.res.Intent != "build" {
		t.Fatalf("exit %d %s, asked %q, %s\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), b.res.Intent, b.warnings())
	}
	b.want("server.mjs", "x\n")
	has(t, "the first request", b.bodies[0], "I wait for your yes.", "Yes, go", "says yes to it", `"name":"write_file"`)
}

// Without the rule the same message builds as before.
func TestTurnBuildsWithoutTheRule(t *testing.T) {
	b := newWaitTurn(t)
	b.text = clubTask + clubEnd
	b.run(showPlan("p"), write("w", "server.mjs", "x\n"), finishCall("done"))
	if b.res.ExitCode != 0 || b.user.kinds() != "show_plan keep_files" {
		t.Fatalf("exit %d %s, asked %q", b.res.ExitCode, b.res.Reason, b.user.kinds())
	}
	b.want("server.mjs", "x\n")
	has(t, "the first request", b.bodies[0], "The rules in the user's messages come before the rules here.")
}

// A message that the router calls a question or a lookup has the same rule.
func TestTurnWaitsWhateverTheRouterSays(t *testing.T) {
	for _, kind := range []string{"answer", "lookup"} {
		b := newWaitTurn(t)
		b.intent = ""
		b.run(said(`{"intent":"`+kind+`","language":"en","reason":"x","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`),
			finishCall(waitAnswer))
		if b.res.ExitCode != 0 || b.res.Intent != "build" || b.user.kinds() != "" || len(b.bodies) != 2 {
			t.Fatalf("%s: exit %d %s, asked %q, %s, %d requests", kind, b.res.ExitCode, b.res.Reason, b.user.kinds(), b.res.Intent, len(b.bodies))
		}
		has(t, "the request", b.bodies[1], "The user asked you to wait for a yes")
	}
}

// The turn that waits fails on its way. "continue" goes on with the same rule,
// also twice, and only the yes ends it.
func TestTurnStillWaitsAfterItWentOn(t *testing.T) {
	b := newWaitTurn(t)
	b.flaky(broken)
	b.run()
	if b.res.ExitCode != 1 || !b.res.GoOn {
		t.Fatalf("exit %d %s, go on %v", b.res.ExitCode, b.res.Reason, b.res.GoOn)
	}
	b.next("continue")
	b.run()
	if b.res.ExitCode != 1 {
		t.Fatalf("exit %d %s", b.res.ExitCode, b.res.Reason)
	}
	b.setup = nil
	b.next("continue")
	b.run(write("w", "server.mjs", "x\n"), finishCall(waitAnswer))
	if b.res.ExitCode != 0 || b.user.kinds() != "" {
		t.Fatalf("exit %d %s, asked %q", b.res.ExitCode, b.res.Reason, b.user.kinds())
	}
	b.want("server.mjs", "(none)")
	b.next("go ahead")
	b.run(write("w", "server.mjs", "x\n"), finishCall("done"))
	b.want("server.mjs", "x\n")
}

// In the terminal one runner has all the turns, and the history can be off.
func TestTurnWaitsInTheTerminal(t *testing.T) {
	for _, off := range []bool{false, true} {
		b := newWaitTurn(t)
		var bodies []string
		r := testRunner(t, scriptModelBodies(t, []llm.Message{finishCall(waitAnswer), write("w", "server.mjs", "x\n"), finishCall("done")}, &bodies), b.user)
		b.run(finishCall("the setup of the runner")) // gives b a memory
		if !off {
			r.Mem = memory.NewGuardService(b.mem, nil)
		}
		r.Sandbox, r.Sink = b.engine, b.sink
		setFlow(t, &r.Profile, "auto")
		b.user.asked = nil
		first := r.RunTurn(t.Context(), Request{Text: b.text, Intent: "build", Cwd: b.dir, New: true})
		if first.ExitCode != 0 || b.user.kinds() != "" {
			t.Fatalf("off %v: exit %d %s, asked %q", off, first.ExitCode, first.Reason, b.user.kinds())
		}
		then := r.RunTurn(t.Context(), Request{Text: "ok, but on port 4000", Cwd: b.dir, SessionID: first.SessionID})
		if then.ExitCode != 0 || then.Intent != "build" || b.user.kinds() != "keep_files" || len(bodies) != 3 {
			t.Fatalf("off %v: exit %d %s, asked %q, %d requests", off, then.ExitCode, then.Reason, b.user.kinds(), len(bodies))
		}
		if !strings.Contains(bodies[1], "ok, but on port 4000") {
			t.Error("the addition is gone")
		}
	}
}

// A plan-first turn asks before it writes anyway, so it stays as it is.
func TestPlanFirstAsksAsBefore(t *testing.T) {
	b := newWaitTurn(t)
	b.flow = "plan_first"
	b.run(finishCall(waitAnswer))
	has(t, "the first request", b.bodies[0], `"name":"propose_plan"`)
	lacks(t, "the first request", b.bodies[0], "The user asked you to wait for a yes")
}
