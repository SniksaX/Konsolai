package corestate

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestTwoRuntimesDoNotShareRemoteDecision(t *testing.T) {
	var promptsA, promptsB atomic.Int32
	a := New(Options{
		RemotePrompt:      func(string) (bool, error) { promptsA.Add(1); return false, nil },
		RemoteInteractive: func() bool { return true },
	})
	b := New(Options{
		RemotePrompt:      func(string) (bool, error) { promptsB.Add(1); return true, nil },
		RemoteInteractive: func() bool { return true },
	})

	// A declines: A remembers the refusal, B has not been asked.
	ok, err := a.Remote().Ask("api.example")
	if err != nil || ok {
		t.Fatalf("A ask = %v, %v", ok, err)
	}
	a.Remote().Remember("api.example", false)
	a.Remote().NoteTokens(50)

	asked, agreed, tokens := a.Remote().Snapshot("api.example")
	if !asked || agreed || tokens != 50 {
		t.Fatalf("A snapshot asked=%v agreed=%v tokens=%d", asked, agreed, tokens)
	}
	if asked, agreed, tokens := b.Remote().Snapshot("api.example"); asked || agreed || tokens != 0 {
		t.Fatalf("B leaked A's decision: asked=%v agreed=%v tokens=%d", asked, agreed, tokens)
	}

	// B still asks and allows, without prompting A.
	ok, err = b.Remote().Ask("api.example")
	if err != nil || !ok {
		t.Fatalf("B ask = %v, %v", ok, err)
	}
	b.Remote().Remember("api.example", true)
	if promptsA.Load() != 1 || promptsB.Load() != 1 {
		t.Fatalf("prompt counts A=%d B=%d", promptsA.Load(), promptsB.Load())
	}
	if _, agreed, _ := b.Remote().Snapshot("api.example"); !agreed {
		t.Fatal("B did not remember its allow")
	}
	if _, agreed, _ := a.Remote().Snapshot("api.example"); agreed {
		t.Fatal("A changed after B allowed")
	}
}

func TestRemotePromptHooksAndNilHook(t *testing.T) {
	var before, after, prompts atomic.Int32
	rt := New(Options{RemoteInteractive: func() bool { return true }})
	rt.Remote().SetPrompt(func(host string) (bool, error) {
		prompts.Add(1)
		if host != "h" {
			t.Fatalf("host %q", host)
		}
		return true, nil
	})
	rt.Remote().SetHooks(func() { before.Add(1) }, func() { after.Add(1) })
	if ok, err := rt.Remote().Ask("h"); err != nil || !ok {
		t.Fatalf("ask = %v, %v", ok, err)
	}
	if prompts.Load() != 1 || before.Load() != 1 || after.Load() != 1 {
		t.Fatalf("hooks prompts=%d before=%d after=%d", prompts.Load(), before.Load(), after.Load())
	}

	empty := New(Options{})
	if _, err := empty.Remote().Ask("h"); !errors.Is(err, ErrNoRemotePrompt) {
		t.Fatalf("nil prompt error %v", err)
	}
	if empty.Remote().Interactive() {
		t.Fatal("a nil interactive check must not report a terminal")
	}
}

func TestRemoteResetKeepsHooks(t *testing.T) {
	rt := New(Options{RemotePrompt: func(string) (bool, error) { return true, nil }})
	rt.Remote().Remember("api.example", false)
	rt.Remote().NoteTokens(9)
	rt.Remote().Reset()
	asked, agreed, tokens := rt.Remote().Snapshot("api.example")
	if asked || agreed || tokens != 0 {
		t.Fatalf("reset snapshot asked=%v agreed=%v tokens=%d", asked, agreed, tokens)
	}
	if ok, err := rt.Remote().Ask("h"); err != nil || !ok {
		t.Fatalf("reset must keep the prompt hook: %v, %v", ok, err)
	}
}

func TestTwoRuntimesDoNotShareMCPPrivateAnswers(t *testing.T) {
	a := New(Options{})
	b := New(Options{})
	aConfirm := func(string) (bool, error) { return true, nil }
	bConfirm := func(string) (bool, error) { return false, nil }

	if !a.MCP().PrivateAllowed("srv", true, false, aConfirm) {
		t.Fatal("A did not allow the private server")
	}
	if a.MCP().PrivateConfirmed("srv") != true {
		t.Fatal("A did not remember the allow")
	}
	// B must ask on its own and refuse; A's allow must not leak.
	if b.MCP().PrivateAllowed("srv", true, false, bConfirm) {
		t.Fatal("B allowed without its own confirmation")
	}
	if a.MCP().PrivateConfirmed("other") {
		t.Fatal("A confirmed an unrelated server")
	}
	if b.MCP().PrivateConfirmed("srv") {
		t.Fatal("B remembered a refusal as an allow")
	}
	// Local main needs no confirmation and no state.
	if !b.MCP().PrivateAllowed("srv", false, false, nil) {
		t.Fatal("a local main must not need a confirmation")
	}
	// yes skips the prompt.
	if !b.MCP().PrivateAllowed("yes-srv", true, true, nil) {
		t.Fatal("yes must allow without a prompt")
	}
	// A refusal is remembered: the next call refuses without prompting.
	calls := 0
	refuse := func(string) (bool, error) { calls++; return false, nil }
	if b.MCP().PrivateAllowed("r", true, false, refuse) {
		t.Fatal("first refusal allowed")
	}
	if b.MCP().PrivateAllowed("r", true, false, refuse) {
		t.Fatal("second call allowed after a refusal")
	}
	if calls != 1 {
		t.Fatalf("refusal asked %d times, want once", calls)
	}
}

func TestMCPResetForgetsAnswers(t *testing.T) {
	rt := New(Options{})
	if !rt.MCP().PrivateAllowed("srv", true, true, nil) {
		t.Fatal("yes did not allow")
	}
	rt.MCP().Reset()
	if rt.MCP().PrivateConfirmed("srv") {
		t.Fatal("reset kept the allow")
	}
	if rt.MCP().PrivateAllowed("srv", true, false, nil) {
		t.Fatal("after reset, no prompt hook must refuse")
	}
}

func TestTwoRuntimesDoNotShareLLMPolicy(t *testing.T) {
	a := New(Options{})
	b := New(Options{})
	key := "http://x\x00model"
	if a.LLM().ForcedToolChoiceOff(key) {
		t.Fatal("A started downgraded")
	}
	if !a.LLM().DisableForcedToolChoice(key) {
		t.Fatal("A did not apply the downgrade")
	}
	if a.LLM().DisableForcedToolChoice(key) {
		t.Fatal("the downgrade applied twice")
	}
	if !a.LLM().ForcedToolChoiceOff(key) {
		t.Fatal("A lost the downgrade")
	}
	if b.LLM().ForcedToolChoiceOff(key) {
		t.Fatal("B leaked A's tool_choice downgrade")
	}

	if !a.LLM().SetReasoningFallback(key, "none") {
		t.Fatal("A did not set the reasoning fallback")
	}
	if a.LLM().SetReasoningFallback(key, "low") {
		t.Fatal("the reasoning fallback was overwritten")
	}
	if v, ok := a.LLM().ReasoningFallback(key); !ok || v != "none" {
		t.Fatalf("A fallback %q %v", v, ok)
	}
	if v, ok := b.LLM().ReasoningFallback(key); ok || v != "" {
		t.Fatalf("B leaked A's reasoning fallback: %q %v", v, ok)
	}

	if a.LLM().RateLimited(key) {
		t.Fatal("A started rate limited")
	}
	if !a.LLM().MarkRateLimited(key) {
		t.Fatal("A did not record the rate limit wait")
	}
	if a.LLM().MarkRateLimited(key) {
		t.Fatal("the rate limit wait recorded twice")
	}
	if b.LLM().RateLimited(key) {
		t.Fatal("B leaked A's rate limit memory")
	}
	a.LLM().Reset()
	if a.LLM().ForcedToolChoiceOff(key) || a.LLM().RateLimited(key) {
		t.Fatal("reset kept llm policy memory")
	}
	if _, ok := a.LLM().ReasoningFallback(key); ok {
		t.Fatal("reset kept the reasoning fallback")
	}
}

func TestSessionSharesItsRuntimePolicy(t *testing.T) {
	rt := New(Options{})
	s := rt.NewSession()
	if s.Runtime() != rt {
		t.Fatal("session does not point at its runtime")
	}
	if s.Remote() != rt.Remote() || s.MCP() != rt.MCP() || s.LLM() != rt.LLM() {
		t.Fatal("session does not share the runtime state")
	}
	// A second runtime keeps its own state even through a session handle.
	other := New(Options{}).NewSession()
	if other.LLM() == s.LLM() {
		t.Fatal("two sessions share an llm policy without a shared runtime")
	}
}

func TestNilRuntimeAccessors(t *testing.T) {
	var rt *Runtime
	if rt.Remote() != nil || rt.MCP() != nil || rt.LLM() != nil {
		t.Fatal("nil runtime returned state")
	}
	var s *SessionState
	if s.Runtime() != nil || s.Remote() != nil || s.MCP() != nil || s.LLM() != nil {
		t.Fatal("nil session returned state")
	}
}
