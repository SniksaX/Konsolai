package app

import (
	"context"
	"net/http"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// v071LabelFixture reproduces the maintainer's 0.7.1 config shape: roles.main
// is one model ("good"), and a separate config entry is literally NAMED
// "main" (a local GGUF that breaks on tool calls). The page lists the role
// labels "main" and "fast"; its default selection is "main".
type v071LabelFixture struct {
	o         WebStarterOptions
	good      *testsupport.ScriptedProvider
	namedMain *testsupport.ScriptedProvider
	fast      *testsupport.ScriptedProvider
	built     []string
}

func newV071LabelFixture(t *testing.T) *v071LabelFixture {
	t.Helper()
	f := newWebStarterFixture(t)
	goodClient, good, goodEndpoint := testsupport.NewProvider(t, webStarterAnswerDecision, testsupport.ContentMessage("from the main role"))
	_, namedMain, namedEndpoint := testsupport.NewProvider(t, webStarterAnswerDecision, testsupport.ContentMessage("from the model named main"))
	fastClient, fast, fastEndpoint := testsupport.NewProvider(t, webStarterAnswerDecision, testsupport.ContentMessage("from fast"))
	prof := f.prof
	prof.Models = map[string]config.Model{
		"good":  {Endpoint: goodEndpoint, Model: "test"},
		"main":  {Endpoint: namedEndpoint, Model: "test"},
		"quick": {Endpoint: fastEndpoint, Model: "test"},
	}
	prof.Roles.Main = "good"
	prof.Roles.Fast = "quick"
	fx := &v071LabelFixture{good: good, namedMain: namedMain, fast: fast}
	fx.o = f.o
	fx.o.Profile = prof
	fx.o.Client = goodClient
	fx.o.FastClient = fastClient
	fx.o.MCPRuntime = nil
	fx.o.Config = nil // the settings of this test are the profile above
	// The entry's ModelClient builds a client from a CONFIG MODEL NAME, exactly
	// like cmd/konsolai/web_cmd.go.
	fx.o.ModelClient = func(_ config.Profile, name string, _ bool) (*llm.Client, error) {
		fx.built = append(fx.built, name)
		m, ok := prof.Models[name]
		if !ok {
			return nil, http.ErrMissingFile
		}
		return llm.New(m.Endpoint, m.Model), nil
	}
	return fx
}

func runV071Label(t *testing.T, fx *v071LabelFixture, model string) {
	t.Helper()
	t.Cleanup(func() { config.SetRuntime(nil) })
	_, start := newWebStarter(fx.o)
	sink := &testsupport.RecordingSink{}
	ask := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceApprove})
	res := start(context.Background(), web.TurnRequest{Text: "explain what a mutex is", Intent: "answer", Model: model, CWD: t.TempDir()}, sink, ask)
	if res.ExitCode != 0 {
		t.Fatalf("turn with model %q exited %d", model, res.ExitCode)
	}
}

// A1: the page's default label "main" is the MAIN ROLE, never the config entry
// that happens to be named "main".
func TestV071PageLabelMainRunsTheMainRole(t *testing.T) {
	fx := newV071LabelFixture(t)
	runV071Label(t, fx, "main")
	if fx.namedMain.Calls() != 0 {
		t.Fatalf("the config model named main got %d calls; the main role must serve the turn", fx.namedMain.Calls())
	}
	if fx.good.Calls() == 0 {
		t.Fatal("the main role model got no call")
	}
}

// A1: an empty selection is the main role too.
func TestV071EmptyModelRunsTheMainRole(t *testing.T) {
	fx := newV071LabelFixture(t)
	runV071Label(t, fx, "")
	if fx.namedMain.Calls() != 0 || fx.good.Calls() == 0 {
		t.Fatalf("empty selection: named main %d calls, main role %d", fx.namedMain.Calls(), fx.good.Calls())
	}
}

// A1: the label "fast" resolves through roles.fast ("quick"), not a config
// entry named "fast".
func TestV071PageLabelFastResolvesTheFastRole(t *testing.T) {
	fx := newV071LabelFixture(t)
	runV071Label(t, fx, "fast")
	for _, name := range fx.built {
		if name == "fast" {
			t.Fatalf("the label fast was looked up as a config model name: %v", fx.built)
		}
	}
	if fx.fast.Calls() == 0 {
		t.Fatal("the fast role model got no call for an explicit fast selection")
	}
}

// A1: an explicit config model name still selects that model.
func TestV071ExplicitModelNameStillSelectsIt(t *testing.T) {
	fx := newV071LabelFixture(t)
	runV071Label(t, fx, "quick")
	if fx.fast.Calls() == 0 {
		t.Fatal("the explicitly named model got no call")
	}
	if fx.good.Calls() != 0 {
		t.Fatalf("the main role got %d calls for an explicit other model", fx.good.Calls())
	}
}

// A1: the turn_started event names the real main model for the label "main",
// so its remote flag is the main role's, never the colliding entry's.
func TestV071TurnStartedNamesTheMainRoleModel(t *testing.T) {
	fx := newV071LabelFixture(t)
	t.Cleanup(func() { config.SetRuntime(nil) })
	_, start := newWebStarter(fx.o)
	sink := &testsupport.RecordingSink{}
	ask := testsupport.NewScriptedInteractor(interaction.Answer{Choice: interaction.ChoiceApprove})
	start(context.Background(), web.TurnRequest{Text: "explain what a mutex is", Intent: "answer", Model: "main", CWD: t.TempDir()}, sink, ask)
	for _, ev := range sink.Snapshot() {
		if started, ok := ev.(event.TurnStarted); ok {
			if started.Model != "good" {
				t.Fatalf("turn_started model %q, want the main role model good", started.Model)
			}
			return
		}
	}
	t.Fatal("no turn_started event")
}
