package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

const answerDecision = `{"intent":"answer","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// choiceCore is a web core on a real config file with two models. "first" is
// the main one when the server starts.
func choiceCore(t *testing.T) (svc *configsvc.Service, run func(model string) (turn.Result, *testsupport.RecordingSink), first, second *testsupport.ScriptedProvider) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(func() { config.SetRuntime(nil) })
	replies := testsupport.ContentMessage("a mutex is a lock")
	_, first, firstURL := testsupport.NewProvider(t, answerDecision, replies, replies)
	_, second, secondURL := testsupport.NewProvider(t, answerDecision, replies, replies)
	path := filepath.Join(t.TempDir(), "config.yaml")
	// The second one has no id, as a server with one model does not need it.
	body := "defaults:\n  models:\n    first: {endpoint: \"" + firstURL + "\", model: test}\n    second: {endpoint: \"" + secondURL + "\"}\n" +
		"  roles: {main: first}\n  rag: {enabled: false}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	svc = configsvc.New(configsvc.Options{Path: path})
	profile, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	core := newWebCore(app.WebStarterOptions{
		Profile: profile, Config: svc, Mem: memory.NewGuard(nil, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: t.TempDir(),
	})
	run = func(model string) (turn.Result, *testsupport.RecordingSink) {
		sink := &testsupport.RecordingSink{}
		ask := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceNo})
		return core.startTurn(context.Background(), web.TurnRequest{Text: "explain what a mutex is", Intent: "answer", Model: model, CWD: t.TempDir()},
			sink, ask), sink
	}
	return svc, run, first, second
}

// The main model was changed in Settings while the server ran. The page and the
// session row named the new one, and every request still went to the old one.
func TestAnotherMainModelInSettingsGetsTheNextTurn(t *testing.T) {
	svc, run, first, second := choiceCore(t)
	if res, _ := run(""); res.ExitCode != 0 || first.Calls() == 0 {
		t.Fatalf("first turn: exit %d, %d calls", res.ExitCode, first.Calls())
	}
	before := first.Calls()
	if _, _, err := svc.Apply(configsvc.Change{Key: "roles.main", Value: "second"}); err != nil {
		t.Fatal(err)
	}
	if res, _ := run(""); res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	if got := first.Calls() - before; got != 0 || second.Calls() == 0 {
		t.Fatalf("after the change the old model got %d requests and the new one %d", got, second.Calls())
	}
}

// The chosen model fails: the turn stops and says which server it was. No other
// model gets the request, neither from the main role nor from the fast one.
func TestChosenModelThatFailsStopsTheTurn(t *testing.T) {
	svc, run, first, second := choiceCore(t)
	second.FailNextReply(http.StatusUnauthorized)
	if res, _ := run("entry:second"); res.ExitCode == 0 {
		t.Fatal("the turn went on without an answer of the chosen model")
	}
	if first.Calls() != 0 {
		t.Fatalf("the main model got %d requests of the chosen one", first.Calls())
	}
	// The same as the main model: the fast one does not write the answer.
	if _, _, err := svc.Apply(configsvc.Change{Key: "roles.fast", Value: "second"}); err != nil {
		t.Fatal(err)
	}
	first.FailNextReply(http.StatusUnauthorized)
	answers := len(second.ChatRequests())
	if res, _ := run("entry:first"); res.ExitCode == 0 {
		t.Fatal("the turn went on after its model failed")
	}
	if got := len(second.ChatRequests()) - answers; got != 0 {
		t.Fatalf("the fast model got %d requests for an answer", got)
	}
}

func TestModelThatIsNotInTheSettingsStopsTheTurn(t *testing.T) {
	_, run, first, second := choiceCore(t)
	for _, model := range []string{"entry:gone", "gone", "fast"} {
		if res, _ := run(model); res.ExitCode == 0 || res.Reason == "" {
			t.Errorf("%s: exit %d, reason %q", model, res.ExitCode, res.Reason)
		}
	}
	if n := first.Calls() + second.Calls(); n != 0 {
		t.Fatalf("%d requests to other models", n)
	}
}

// The turn frame names the model that serves the turn.
func TestTurnNamesTheModelThatServesIt(t *testing.T) {
	_, run, _, second := choiceCore(t)
	res, sink := run("entry:second")
	if res.ExitCode != 0 || second.Calls() == 0 {
		t.Fatalf("exit %d, %d calls: %s", res.ExitCode, second.Calls(), res.Reason)
	}
	for _, ev := range sink.Snapshot() {
		if started, ok := ev.(event.TurnStarted); ok && started.Model != "second" {
			t.Errorf("turn_started names %q", started.Model)
		}
	}
}
