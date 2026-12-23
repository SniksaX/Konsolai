package headless_test

import (
	"bytes"
	"context"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func TestHeadlessRuntimePolicyIsolation(t *testing.T) {
	a := corestate.New(corestate.Options{RemotePrompt: func(string) (bool, error) { return true, nil }, RemoteInteractive: func() bool { return true }})
	b := corestate.New(corestate.Options{RemotePrompt: func(string) (bool, error) { return false, nil }, RemoteInteractive: func() bool { return true }})

	okA, err := a.Remote().Ask("example.test")
	if err != nil || !okA {
		t.Fatalf("runtime A ask %v %v", okA, err)
	}
	a.Remote().Remember("example.test", true)
	okB, err := b.Remote().Ask("example.test")
	if err != nil || okB {
		t.Fatalf("runtime B ask %v %v", okB, err)
	}
	b.Remote().Remember("example.test", false)
	if asked, agreed, _ := a.Remote().Snapshot("example.test"); !asked || !agreed {
		t.Fatalf("runtime A snapshot asked=%v agreed=%v", asked, agreed)
	}
	if asked, agreed, _ := b.Remote().Snapshot("example.test"); !asked || agreed {
		t.Fatalf("runtime B snapshot asked=%v agreed=%v", asked, agreed)
	}

	if !a.LLM().DisableForcedToolChoice("k") || b.LLM().ForcedToolChoiceOff("k") {
		t.Fatal("forced-tool-choice downgrade leaked between runtimes")
	}
	if !a.LLM().MarkRateLimited("k") || b.LLM().RateLimited("k") {
		t.Fatal("rate-limit memory leaked between runtimes")
	}
	if _, ok := b.LLM().ReasoningFallback("k"); ok {
		t.Fatal("reasoning fallback leaked between runtimes")
	}
	if !a.LLM().SetReasoningFallback("k", "low") {
		t.Fatal("runtime A did not record its reasoning fallback")
	}
	if v, ok := b.LLM().ReasoningFallback("k"); ok || v != "" {
		t.Fatalf("runtime B sees reasoning fallback %q", v)
	}

	if !a.MCP().PrivateAllowed("srv", true, false, func(string) (bool, error) { return true, nil }) {
		t.Fatal("runtime A did not allow its private server")
	}
	if b.MCP().PrivateAllowed("srv", true, false, func(string) (bool, error) { return false, nil }) {
		t.Fatal("runtime B shared runtime A's private answer")
	}
	if !a.MCP().PrivateConfirmed("srv") || b.MCP().PrivateConfirmed("srv") {
		t.Fatal("private-server confirmation leaked between runtimes")
	}
}

func TestHeadlessTwoTurnsTwoSinks(t *testing.T) {
	newRun := func(text string) (*turn.Runner, *testsupport.RecordingSink, *bytes.Buffer, *bytes.Buffer) {
		client, _, endpoint := testsupport.NewProvider(t, decisionJSON("answer", "low", false), testsupport.ContentMessage("reply "+text))
		runtime := corestate.New(corestate.Options{})
		fake := testsupport.NewScriptedInteractor()
		sink := &testsupport.RecordingSink{}
		var out, errb bytes.Buffer
		runner := &turn.Runner{
			Profile: headlessProfile(endpoint), Client: client, Mem: memory.NewGuard(nil, nil),
			Out: &out, Err: &errb, Sink: sink, Runtime: runtime, Version: "headless",
			OpenConfirm: func(bool) (agent.Confirmer, func(), error) {
				return testsupport.NewConfirmerAdapter(fake), func() {}, nil
			},
		}
		client.SetRuntime(runtime)
		return runner, sink, &out, &errb
	}
	ra, sa, outa, erra := newRun("alpha")
	rb, sb, outb, errb := newRun("beta")
	var wg sync.WaitGroup
	wg.Add(2)
	run := func(r *turn.Runner, text string) {
		defer wg.Done()
		res := r.RunTurn(context.Background(), turn.Request{Text: text, Cwd: t.TempDir(), Plain: true})
		if res.ExitCode != 0 {
			t.Errorf("%s exit %d", text, res.ExitCode)
		}
	}
	go run(ra, "alpha")
	go run(rb, "beta")
	wg.Wait()

	for name, s := range map[string]*testsupport.RecordingSink{"alpha": sa, "beta": sb} {
		events := s.Snapshot()
		if len(events) == 0 {
			t.Fatalf("%s: no events", name)
		}
		if got := event.Type(events[len(events)-1]); got != "turn_ended" {
			t.Fatalf("%s: last event %q", name, got)
		}
	}
	if outa.Len() != 0 || erra.Len() != 0 {
		t.Fatalf("alpha writers out=%q err=%q", outa.String(), erra.String())
	}
	if outb.Len() != 0 || errb.Len() != 0 {
		t.Fatalf("beta writers out=%q err=%q", outb.String(), errb.String())
	}
	// The two streams are independent: each sink contains only its own answer.
	for name, s := range map[string]*testsupport.RecordingSink{"alpha": sa, "beta": sb} {
		other := "reply beta"
		if name == "beta" {
			other = "reply alpha"
		}
		for _, e := range s.Snapshot() {
			if ended, ok := e.(event.AnswerEnded); ok && strings.Contains(ended.Text, other) {
				t.Fatalf("%s sink saw the other turn's answer %q", name, ended.Text)
			}
		}
	}
	alphaText := answerText(sa)
	betaText := answerText(sb)
	if !strings.Contains(alphaText, "reply alpha") || !strings.Contains(betaText, "reply beta") {
		t.Fatalf("answers alpha=%q beta=%q", alphaText, betaText)
	}

}

func answerText(s *testsupport.RecordingSink) string {
	var b strings.Builder
	for _, e := range s.Snapshot() {
		if ended, ok := e.(event.AnswerEnded); ok {
			b.WriteString(ended.Text)
		}
	}
	return b.String()
}
