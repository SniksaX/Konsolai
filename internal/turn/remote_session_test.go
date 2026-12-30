package turn

import (
	"bytes"
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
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
	always    bool   // where a question offers it
	conf      agent.Confirmer
	errB      bytes.Buffer
	ctx       context.Context // of the turn; nil is one without an end
	onAsk     func()          // or nil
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
	g := &remoteSessionRig{t: t, svc: session.NewMemory(session.MemoryOptions{}), conf: autoConfirm{}}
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
	r := testRunner(g.t, llm.New(url[main], main+"-id"), g.conf)
	r.Profile, r.Mem, r.Err = c, memory.NewGuardService(g.svc, nil), &g.errB
	if fast != "" {
		r.FastClient = llm.NewFast(url[fast], fast+"-id")
		r.applyRemote(r.FastClient, "fast", fast)
	}
	r.AskRemote = g.ask
	if p, ok := g.conf.(watchedConfirm); ok {
		r.AskRemote = p.policy.Ask
	}
	g.errB.Reset()
	req := Request{Text: "explain this error in the log", Cwd: g.t.TempDir(), SessionID: id, New: id == ""}
	if fast == "" {
		req.Intent = "answer"
	}
	res := r.RunTurn(cmp.Or(g.ctx, context.Background()), req)
	if id == "" {
		id = res.SessionID
	}
	return id, res.ExitCode
}

func (g *remoteSessionRig) ask(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	g.asked = append(g.asked, q)
	if g.onAsk != nil {
		g.onAsk()
	}
	if n := len(g.asked); n <= len(g.answers) && !g.answers[n-1] {
		return interaction.Answer{Choice: interaction.ChoiceNo}, nil
	}
	if g.always && slices.Contains(q.Choices, interaction.ChoiceAlways) {
		return interaction.Answer{Choice: interaction.ChoiceAlways}, nil
	}
	return interaction.Answer{Choice: interaction.ChoiceYes}, nil
}

// Ask implements interaction.Transport.
func (g *remoteSessionRig) Ask(ctx context.Context, q interaction.Question) (interaction.Answer, error) {
	return g.ask(ctx, q)
}

// watchedConfirm asks through a policy, like the page and the terminal.
type watchedConfirm struct {
	autoConfirm
	policy *interaction.Policy
}

func (c watchedConfirm) OnAsked(fn func(interaction.Asked)) { c.policy.OnAsked(fn) }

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

// The question of the session is stored like every other one, with its answer.
func TestRemoteSessionQuestionIsStored(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.conf = watchedConfirm{policy: interaction.NewPolicy(nil, g)}
	g.answers = []bool{false, true}
	id, _ := g.turn("", "near", "")
	g.turn(id, "far", "")
	g.turn(id, "far", "")
	rows, err := g.svc.ListActions(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range rows {
		if a.Tool == store.QuestionTool {
			got = append(got, a.Decision)
			if !strings.Contains(string(a.Args), "203.0.113.9") {
				t.Errorf("the text of the question is missing: %s", a.Args)
			}
		}
	}
	if len(g.asked) != 2 || strings.Join(got, " ") != "rejected approved" {
		t.Errorf("asked %d times, stored %q", len(g.asked), got)
	}
}

// perChat makes the rig run like the web page. No chat has an answer yet.
func (g *remoteSessionRig) perChat() {
	config.SetRuntime(corestate.New(corestate.Options{PerChat: true, RemoteInteractive: func() bool { return true }}))
	g.t.Cleanup(func() { config.SetRuntime(nil) })
}

func TestAnAnswerCountsForOneChat(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.perChat()
	g.answers = []bool{true, false, true}
	a, code := g.turn("", "far", "")
	if code != 0 || len(g.asked) != 1 || g.asked[0].Title != "Allow remote model host 203.0.113.9?" {
		t.Fatalf("the first chat: exit %d, questions %+v: %s", code, g.asked, g.errB.String())
	}
	sent := g.far.hits.Load()
	b, code := g.turn("", "far", "")
	if code == 0 || len(g.asked) != 2 || g.far.hits.Load() != sent {
		t.Fatalf("a no in the second chat: exit %d, %d questions, %d more requests", code, len(g.asked), g.far.hits.Load()-sent)
	}
	if !strings.Contains(g.errB.String(), "is refused for this chat; a new chat asks again") {
		t.Errorf("the refusal says %q", g.errB.String())
	}
	if _, code = g.turn(a, "far", ""); code != 0 || len(g.asked) != 2 {
		t.Fatalf("the first chat goes on: exit %d, %d questions", code, len(g.asked))
	}
	sent = g.far.hits.Load()
	if _, code = g.turn(b, "far", ""); code == 0 || len(g.asked) != 2 || g.far.hits.Load() != sent {
		t.Fatalf("the second chat goes on: exit %d, %d questions", code, len(g.asked))
	}
	if _, code = g.turn("", "far", ""); code != 0 || len(g.asked) != 3 {
		t.Fatalf("the third chat: exit %d, %d questions", code, len(g.asked))
	}
}

// "Always for this host" counts for every chat until it is taken back, and never
// for a session that ran on this machine, shared files or a private MCP server.
func TestAlwaysForThisHost(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const host = "203.0.113.9"
	g := newRemoteSessionRig(t)
	g.perChat()
	g.always = true
	a, code := g.turn("", "far", "")
	if code != 0 || len(g.asked) != 1 || !slices.Equal(config.AlwaysHosts(config.Builtin().Name), []string{host}) {
		t.Fatalf("exit %d, questions %+v, hosts %v", code, g.asked, config.AlwaysHosts(config.Builtin().Name))
	}
	g.perChat() // as after a new start
	if _, code = g.turn("", "far", ""); code != 0 || len(g.asked) != 1 {
		t.Fatalf("a new chat after a new start: exit %d, %d questions", code, len(g.asked))
	}
	here, _ := g.turn("", "near", "")
	if _, code = g.turn(here, "far", ""); code != 0 || len(g.asked) != 2 || slices.Contains(g.asked[1].Choices, interaction.ChoiceAlways) || !strings.HasPrefix(g.asked[1].Title, "Send this session to") {
		t.Fatalf("a session that ran here: exit %d, questions %+v", code, g.asked)
	}
	if err := config.TakeBackAlways(config.Builtin().Name, host); err != nil {
		t.Fatal(err)
	}
	g.always, g.answers = false, []bool{true, true, false}
	sent := g.far.hits.Load()
	if _, code = g.turn(a, "far", ""); code == 0 || len(g.asked) != 3 || g.far.hits.Load() != sent {
		t.Fatalf("after taking it back: exit %d, %d questions", code, len(g.asked))
	}
}

func TestAlwaysLeavesTheOtherQuestions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const host = "203.0.113.9"
	g := newRemoteSessionRig(t)
	g.perChat()
	if err := config.AllowAlways(config.Builtin().Name, host); err != nil {
		t.Fatal(err)
	}
	// Shared files of a project.
	svc := newSharedService(map[string]string{"code.md": "The code word is heron."})
	r, model, _ := chatRunner(t, svc)
	r.Profile.Privacy.AllowRemote = true
	r.Profile.Models = map[string]config.Model{"far": {Endpoint: "http://" + host + "/v1", Model: "m"}}
	r.Profile.Roles.Main = "far"
	ask := &sharedAsk{choice: interaction.ChoiceNo}
	r.AskRemote = ask.ask
	r.applyRemote(r.Client, "main", "far")
	r.RunTurn(context.Background(), Request{Text: "hello", SessionID: svc.chat(t), Kind: store.KindChat, NoBadge: true, FullHistory: true})
	if len(ask.asked) != 1 || ask.asked[0].Title != "May 203.0.113.9 read the files of Shop?" || slices.Contains(ask.asked[0].Choices, interaction.ChoiceAlways) {
		t.Fatalf("questions %+v", ask.asked)
	}
	if len(model.bodies) != 1 || strings.Contains(model.bodies[0], "heron") {
		t.Fatalf("%d requests with %v", len(model.bodies), model.bodies)
	}
	// The results of a private MCP server.
	profile := privateProfile()
	caller, prompts := &countingMCP{lists: map[string]int{}}, 0
	rt := &MCPRuntime{Profile: profile, Bridge: tools.NewMCPBridge(caller, profile), MaxInline: 15}
	if _, err := rt.ToolsFor(context.Background(), "build", true, false, func(string) (bool, error) { prompts++; return false, nil }); err != nil {
		t.Fatal(err)
	}
	if prompts != 1 || caller.lists["priv"] != 0 {
		t.Fatalf("%d questions, lists %v", prompts, caller.lists)
	}
	if q := interaction.MCPPrivateQuestion("priv"); slices.Contains(q.Choices, interaction.ChoiceAlways) {
		t.Fatal("the question about a private server offers it")
	}
	if q := interaction.RemoteQuestion(host, false); slices.Contains(q.Choices, interaction.ChoiceAlways) {
		t.Fatal("the terminal offers it")
	}
}

// The yes to send a session that ran here counts for that session only.
func TestASessionQuestionLeavesNoAnswerForOthers(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.perChat()
	a, _ := g.turn("", "near", "")
	if _, code := g.turn(a, "far", ""); code != 0 || len(g.asked) != 1 || !strings.HasPrefix(g.asked[0].Title, "Send this session to") {
		t.Fatalf("exit %d, questions %+v", code, g.asked)
	}
	if _, code := g.turn("", "far", ""); code != 0 || len(g.asked) != 2 {
		t.Fatalf("another chat: exit %d, %d questions", code, len(g.asked))
	}
}

// A stop at a question ends the turn, sends nothing, and is no answer.
func TestAStopAtARemoteQuestionIsNoAnswer(t *testing.T) {
	for _, test := range []struct{ name, main, fast string }{{"main", "far", ""}, {"fast", "near", "far"}} {
		t.Run(test.name, func(t *testing.T) {
			g := newRemoteSessionRig(t)
			g.perChat()
			ctx, cancel := context.WithCancel(context.Background())
			g.ctx, g.onAsk = ctx, cancel
			id, code := g.turn("", test.main, test.fast)
			if code == 0 || g.far.hits.Load()+g.near.hits.Load() != 0 || len(g.asked) != 1 {
				t.Fatalf("exit %d, sent %d and %d, %d questions", code, g.far.hits.Load(), g.near.hits.Load(), len(g.asked))
			}
			g.ctx, g.onAsk = nil, nil
			if _, code = g.turn(id, test.main, test.fast); code != 0 || len(g.asked) != 2 || g.far.hits.Load() == 0 {
				t.Fatalf("the next message: exit %d, %d questions, %d requests: %s", code, len(g.asked), g.far.hits.Load(), g.errB.String())
			}
		})
	}
}

// The words of a search and the pictures of a chat belong to that chat too.
func TestSearchAndPicturesOfAnotherChat(t *testing.T) {
	g := newRemoteSessionRig(t)
	g.perChat()
	state := config.Runtime().Remote()
	runner := func(id string) *Runner {
		r := testRunner(t, nil, autoConfirm{})
		r.Profile = config.Builtin()
		r.Profile.Tools.Web.Search, r.Profile.Privacy.AllowRemote = config.SearchExa, true
		r.beginRemoteSession(context.Background(), id)
		r.AskRemote = g.ask
		return r
	}
	a, b := runner("a"), runner("b")
	if a.webSearch().Chat() != "a" || b.webSearch().Chat() != "b" {
		t.Fatal("a search does not know its chat")
	}
	state.RememberChat("a", "search exa.ai", true)
	if _, yes, _ := state.ChatSnapshot("b", "search exa.ai"); yes {
		t.Fatal("the yes to a search counts in another chat")
	}
	done := state.SendsPictures("far.example")
	defer done()
	a.session.pictures = "far.example"
	a.askHost("far.example")
	b.askHost("far.example")
	if len(g.asked) != 2 || !strings.Contains(g.asked[0].Detail, "pictures") || strings.Contains(g.asked[1].Detail, "pictures") {
		t.Fatalf("questions %+v", g.asked)
	}
}
