package turn

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
)

// remoteSessionRig runs turns of stored sessions. "near" is a model on this
// machine and "far" one on another host; both are servers of the test.
type remoteSessionRig struct {
	t         *testing.T
	near, far remoteCounters
	nearURL   string
	farURL    string
	svc       session.Service
	asked     []interaction.Question
	answers   []bool // for the questions in their order; none left means yes
	errB      bytes.Buffer
}

func newRemoteSessionRig(t *testing.T) *remoteSessionRig {
	t.Helper()
	config.ResetRemoteState()
	config.SetRemoteInteractive(func() bool { return true })
	t.Cleanup(func() {
		config.ResetRemoteState()
		config.SetRemotePrompt(nil)
		config.SetRemoteInteractive(nil)
	})
	g := &remoteSessionRig{t: t, svc: session.NewMemory(session.MemoryOptions{})}
	g.nearURL = countingServerOf(t, &g.near, "near-id", 65536).URL + "/v1"
	g.farURL = countingServerOf(t, &g.far, "far-id", 65536).URL + "/v1"
	// The question of the process is answered: what is asked here is the
	// question of the session.
	config.Runtime().Remote().Remember("203.0.113.9", true)
	return g
}

// turn runs one turn with the given main and fast model.
func (g *remoteSessionRig) turn(id, main, fast string) (string, int) {
	g.t.Helper()
	c := config.Builtin()
	c.Models["near"] = config.Model{Endpoint: g.nearURL, Model: "near-id"}
	c.Models["far"] = config.Model{Endpoint: "http://203.0.113.9/v1", Model: "far-id"}
	c.Roles.Main, c.Roles.Fast = main, fast
	c.Privacy.AllowRemote = true
	c.RAG.Enabled = false
	url := map[string]string{"near": g.nearURL, "far": g.farURL}
	r := testRunner(g.t, llm.New(url[main], main+"-id"), autoConfirm{})
	r.Profile, r.Mem, r.Err = c, memory.NewGuardService(g.svc, nil), &g.errB
	if fast != "" {
		r.FastClient = llm.NewFast(url[fast], fast+"-id")
		r.applyRemote(r.FastClient, "fast", fast)
	}
	r.AskRemote = func(_ context.Context, q interaction.Question) (interaction.Answer, error) {
		g.asked = append(g.asked, q)
		if n := len(g.asked); n <= len(g.answers) && !g.answers[n-1] {
			return interaction.Answer{Choice: interaction.ChoiceNo}, nil
		}
		return interaction.Answer{Choice: interaction.ChoiceYes}, nil
	}
	g.errB.Reset()
	req := Request{Text: "explain this error in the log", Cwd: g.t.TempDir(), SessionID: id, New: id == ""}
	if fast == "" {
		req.Intent = "answer"
	}
	res := r.RunTurn(context.Background(), req)
	if id == "" {
		id = res.SessionID
	}
	return id, res.ExitCode
}

func TestLocalSessionAsksBeforeARemoteModel(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.answers = []bool{false}
	id, code := g.turn("", "near", "")
	if code != 0 || id == "" || len(g.asked) != 0 {
		t.Fatalf("local turn: session %q, exit %d, %d questions: %s", id, code, len(g.asked), g.errB.String())
	}
	if _, code = g.turn(id, "far", ""); code == 0 || g.far.hits.Load() != 0 {
		t.Fatalf("after a no: exit %d, %d requests left", code, g.far.hits.Load())
	}
	if len(g.asked) != 1 || g.asked[0].Title != "Send this session to far-id at 203.0.113.9?" || g.asked[0].Default != interaction.ChoiceNo {
		t.Fatalf("questions %+v", g.asked)
	}
	if text := g.errB.String(); !strings.Contains(text, "nothing was sent to 203.0.113.9") {
		t.Errorf("the turn does not say why it stopped: %s", text)
	}
	near := g.near.hits.Load()
	if _, code = g.turn(id, "far", ""); code != 0 || len(g.asked) != 2 || g.far.hits.Load() == 0 {
		t.Fatalf("after a yes: exit %d, %d questions, %d requests", code, len(g.asked), g.far.hits.Load())
	}
	if _, code = g.turn(id, "far", ""); code != 0 || len(g.asked) != 2 {
		t.Fatalf("the same session was asked again: exit %d, %d questions", code, len(g.asked))
	}
	if g.near.hits.Load() != near {
		t.Error("another model answered for the chosen one")
	}
	// A yes counts for its own session.
	other, _ := g.turn("", "near", "")
	if g.turn(other, "far", ""); len(g.asked) != 3 {
		t.Fatalf("the second session: %d questions", len(g.asked))
	}
}

func TestRemoteSessionHasNoQuestionOfItsOwn(t *testing.T) {
	g := newRemoteSessionRig(t)
	id, code := g.turn("", "far", "")
	if _, again := g.turn(id, "far", ""); code != 0 || again != 0 || len(g.asked) != 0 {
		t.Fatalf("exits %d and %d, questions %+v", code, again, g.asked)
	}
}

func TestLocalSessionAsksBeforeARemoteFastModel(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.answers = []bool{false}
	id, code := g.turn("", "near", "far")
	if len(g.asked) != 1 || g.asked[0].Title != "Send your messages to the fast model far-id at 203.0.113.9?" {
		t.Fatalf("questions %+v", g.asked)
	}
	if code != 0 || g.far.hits.Load() != 0 || g.near.hits.Load() == 0 {
		t.Fatalf("after a no the local model does the turn: exit %d, remote %d, local %d: %s", code, g.far.hits.Load(), g.near.hits.Load(), g.errB.String())
	}
	if _, code = g.turn(id, "near", "far"); code != 0 || len(g.asked) != 1 || g.far.hits.Load() != 0 {
		t.Fatalf("the no does not hold: exit %d, %d questions, %d requests", code, len(g.asked), g.far.hits.Load())
	}
}

func TestLocalSessionAsksBeforeRemoteSubAgents(t *testing.T) {
	g := newRemoteSessionRig(t)
	c := config.Builtin()
	c.Models["near"] = config.Model{Endpoint: g.nearURL, Model: "near-id"}
	c.Models["far"] = config.Model{Endpoint: "http://203.0.113.9/v1", Model: "far-id"}
	c.Roles.Main, c.Agents.Model, c.Privacy.AllowRemote = "near", "far", true
	r := testRunner(t, llm.New(g.nearURL, "near-id"), autoConfirm{})
	r.Profile = c
	r.AskRemote = func(_ context.Context, q interaction.Question) (interaction.Answer, error) {
		g.asked = append(g.asked, q)
		return interaction.Answer{Choice: interaction.ChoiceNo}, nil
	}
	if r.agentsMayGoRemote() || r.agentsMayGoRemote() || len(g.asked) != 1 {
		t.Fatalf("one no holds for the session: %+v", g.asked)
	}
	if !strings.HasPrefix(g.asked[0].Title, "Let sub-agents send files to far-id") {
		t.Errorf("title %q", g.asked[0].Title)
	}
	r.Profile.Agents.Model = "near"
	if !r.agentsMayGoRemote() || len(g.asked) != 1 {
		t.Error("local sub-agents need no question")
	}
}

// A run that cannot ask keeps the rule that it had: --allow-remote decides.
func TestRemoteSessionQuestionNeedsSomeoneToAsk(t *testing.T) {
	g := newRemoteSessionRig(t)
	id, _ := g.turn("", "near", "")
	config.SetRemoteInteractive(func() bool { return false })
	if g.turn(id, "far", ""); len(g.asked) != 0 {
		t.Fatalf("questions %+v", g.asked)
	}
}
