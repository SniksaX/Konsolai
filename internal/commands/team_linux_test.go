package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// These tests type /team as a user does. The models are scripted servers, and the
// sandbox is the real one.

const teamCard = `name: shop
goal: A small shop
lead: {model: big, money: 1}
workers:
  - {name: api, role: You write the API., model: small}
  - {name: page, role: You write the page., model: far}
limits: {money: 2, workers: 2, tries: 2}
`

var teamWorker = regexp.MustCompile(`You are ([a-z0-9-]+), a worker in a team`)

// teamHost is one provider. It answers each member from its script; the last step
// repeats.
type teamHost struct {
	mu      sync.Mutex
	scripts map[string][]llm.Message
	at      map[string]int
	calls   map[string]int
	models  map[string]bool
	hits    int // requests of any kind
	tokens  int // of the prompt of each call
	// before runs before each answer, or is nil.
	before func(who string)
}

func (h *teamHost) serve(t *testing.T) string {
	h.at, h.calls, h.models = map[string]int{}, map[string]int{}, map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.hits++
		h.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[{"id":"big-1","max_model_len":65536},{"id":"small-1","max_model_len":65536},{"id":"far-1","max_model_len":65536}]}`)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Model    string
			Messages []llm.Message
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		who := "lead"
		if n := teamWorker.FindStringSubmatch(req.Messages[0].Content); n != nil {
			who = n[1]
		}
		if h.before != nil {
			h.before(who)
		}
		if r.Context().Err() != nil {
			return // nobody waits for this answer any more
		}
		h.mu.Lock()
		steps, i := h.scripts[who], h.at[who]
		h.at[who]++
		h.calls[who]++
		h.models[who+" "+req.Model] = true
		h.mu.Unlock()
		if len(steps) == 0 {
			t.Errorf("%s has no script and called the model", who)
			http.Error(w, "no script", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": steps[min(i, len(steps)-1)]}},
			"usage":   map[string]int{"prompt_tokens": max(h.tokens, 100), "completion_tokens": 10},
		})
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func say(tool string, args any) llm.Message {
	b, _ := json.Marshal(args)
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: fmt.Sprintf("%s-%x", tool, len(b)), Type: "function", Function: llm.FunctionCall{Name: tool, Arguments: string(b)}}}}
}

type m = map[string]any

func shopLead() []llm.Message {
	return []llm.Message{
		say("team_agree", m{"sections": []m{{"name": "API", "text": "items() returns a list"}}, "check": "test -f api.txt"}),
		say("team_give", m{"tasks": []m{{"id": "t-api", "worker": "api", "goal": "write api.txt"}, {"id": "t-page", "worker": "page", "goal": "write page.txt", "needs": []string{"t-api"}}}}),
		say("team_wait", m{}),
		say("team_join", m{"task": "t-api"}),
		say("team_wait", m{}),
		say("team_join", m{"task": "t-page"}),
		say("finish", m{"summary": "The shop is there.", "check": "test -f api.txt && test -f page.txt"}),
	}
}

func shopWorker(file string) []llm.Message {
	return []llm.Message{say("write_file", m{"path": file, "content": file + "\n"}), say("finish", m{"summary": "wrote " + file})}
}

// teamUser answers the questions and remembers them.
type teamUser struct {
	mu     sync.Mutex
	asked  []interaction.Question
	answer func(q interaction.Question) interaction.Choice
}

func (u *teamUser) AskQuestion(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.asked = append(u.asked, q)
	c := interaction.ChoiceApprove
	if u.answer != nil {
		c = u.answer(q)
	}
	return interaction.Answer{Choice: c}, nil
}

func (u *teamUser) no() (interaction.Decision, string, error)                          { return interaction.Reject, "", nil }
func (u *teamUser) Confirm(string, string) (interaction.Decision, string, error)       { return u.no() }
func (u *teamUser) ConfirmPlan(string, string) (interaction.Decision, string, error)   { return u.no() }
func (u *teamUser) ConfirmForced(string, string) (interaction.Decision, string, error) { return u.no() }
func (u *teamUser) ConfirmSensitive(string, string) (interaction.Decision, string, error) {
	return u.no()
}
func (u *teamUser) ConfirmRunWritten(string, string) (interaction.Decision, string, error) {
	return u.no()
}

// of counts the questions of a kind.
func (u *teamUser) of(k interaction.Kind) (n int) {
	for _, q := range u.asked {
		if q.Kind == k {
			n++
		}
	}
	return n
}

func (u *teamUser) titles() string {
	var out []string
	for _, q := range u.asked {
		out = append(out, q.Kind.String()+": "+q.Title+"\n"+q.Detail)
	}
	return strings.Join(out, "\n")
}

type teamEvents struct {
	mu   sync.Mutex
	list []event.Event
}

func (s *teamEvents) WantsLiveEvents() bool { return true }
func (s *teamEvents) Emit(e event.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, e)
}

type teamBench struct {
	t         *testing.T
	env       *Env
	dir       string
	near, far *teamHost
	user      *teamUser
	events    *teamEvents
	mem       *session.Memory
	out, err  bytes.Buffer
}

func newTeamBench(t *testing.T) *teamBench {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	t.Setenv("KONSOLAI_CONFIG", "")
	config.ResetRemoteState()
	t.Cleanup(config.ResetRemoteState)
	e := sandbox.New(sandbox.Options{Dir: t.TempDir()})
	if s := e.Status(context.Background()); s.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatalf("the sandbox must work here: %s", s.Reason)
		}
		t.Skipf("no sandbox here: %s", s.Reason)
	}
	b := &teamBench{t: t, dir: t.TempDir(), user: &teamUser{}, events: &teamEvents{}, mem: session.NewMemory(session.MemoryOptions{}),
		near: &teamHost{scripts: map[string][]llm.Message{"lead": shopLead(), "api": shopWorker("api.txt")}},
		far:  &teamHost{scripts: map[string][]llm.Message{"page": shopWorker("page.txt")}}}
	b.write(filepath.Join(b.dir, "readme.txt"), "a shop\n")
	b.card(teamCard)

	// Two providers and one model on this computer. Nothing leaves it: a proxy
	// function sends what is for the providers to the servers of the test.
	near, far := b.near.serve(t), b.far.serve(t)
	providers := map[string]string{"203.0.113.9": near, "198.51.100.7": far}
	tr := http.DefaultTransport.(*http.Transport)
	old := tr.Proxy
	tr.Proxy = func(r *http.Request) (*url.URL, error) {
		if to := providers[r.URL.Hostname()]; to != "" {
			return url.Parse(to)
		}
		return nil, nil
	}
	t.Cleanup(func() { tr.Proxy = old })
	prof := config.Builtin()
	prof.Privacy.AllowRemote = true
	prof.Models = map[string]config.Model{
		"big":   {Endpoint: "http://203.0.113.9/v1", Model: "big-1", Context: 65536, PriceIn: 1, PriceOut: 1},
		"small": {Endpoint: near, Model: "small-1", Context: 65536},
		"far":   {Endpoint: "http://198.51.100.7/v1", Model: "far-1", Context: 65536, PriceIn: 1, PriceOut: 1},
	}
	prof.Roles.Main, prof.Roles.Fast = "big", ""
	prof.Agent.Team = true
	r := &turn.Runner{Profile: prof, Client: llm.New(prof.Models["big"].Endpoint, "big-1"), Mem: memory.NewGuardService(b.mem, nil), Out: io.Discard, Err: &b.err, Sandbox: e, Sink: b.events,
		OpenConfirm: func(bool) (agent.Confirmer, func(), error) { return b.user, func() {}, nil }}
	b.env = &Env{Runner: r, Profile: prof, Cwd: b.dir, InRepl: true, Out: &b.out, Err: &b.err}
	return b
}

func (b *teamBench) write(file, text string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b *teamBench) card(text string) {
	b.write(filepath.Join(config.TeamCardsDir(), "shop.yaml"), text)
}

func (b *teamBench) run(args ...string) int {
	b.t.Helper()
	b.out.Reset()
	b.err.Reset()
	return Default().Dispatch(context.Background(), b.env, "team", args)
}

func (b *teamBench) runs() []team.Left { return team.Runs(turn.TeamRunsDir(projectRoot(b.dir))) }

func (b *teamBench) has(names ...string) string {
	var out []string
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(b.dir, n)); err == nil {
			out = append(out, n)
		}
	}
	return strings.Join(out, " ")
}

func TestTeamInTheTerminal(t *testing.T) {
	b := newTeamBench(t)
	session := ""
	b.env.OnSession = func(id string) { session = id }
	if code := b.run("shop", "build", "the shop"); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, b.err.String(), b.user.titles())
	}
	if got := b.has("api.txt", "page.txt"); got != "api.txt page.txt" {
		t.Fatalf("the project has %q", got)
	}
	if b.user.of(interaction.KeepFiles) != 1 || b.user.of(interaction.HostCommand) != 2 || len(b.user.asked) != 3 {
		t.Errorf("not one question for each provider and one at the end:\n%s", b.user.titles())
	}
	if !b.near.models["lead big-1"] || !b.near.models["api small-1"] || !b.far.models["page far-1"] {
		t.Errorf("wrong models: %v %v", b.near.models, b.far.models)
	}
	var seen []string
	for _, e := range b.events.list {
		switch e := e.(type) {
		case event.AgentStarted:
			seen = append(seen, "+"+e.Agent)
		case event.AgentEnded:
			seen = append(seen, "-"+e.Agent+" "+e.Status)
		case event.Notice:
			if strings.HasPrefix(e.Text, "team shop: $") {
				seen = append(seen, "money")
			}
		}
	}
	if got := strings.Join(seen, ", "); got != "+api, -api done, +page, -page done, money" {
		t.Errorf("shown: %s", got)
	}
	msgs, err := b.mem.LoadMessages(context.Background(), session)
	if err != nil || len(msgs) == 0 || msgs[0].Content != "build the shop" {
		t.Errorf("the session does not start with the request: %v %+v", err, msgs)
	}
	if len(b.runs()) != 0 {
		t.Error("a run that is over is still there")
	}
}

func TestTeamIsOff(t *testing.T) {
	b := newTeamBench(t)
	b.env.Profile.Agent.Team, b.env.Runner.Profile.Agent.Team = false, false
	if code := b.run("shop", "build it"); code != 1 || !strings.Contains(b.err.String(), "/set team on") {
		t.Errorf("exit %d: %s", code, b.err.String())
	}
	// Not through the turn either.
	res := b.env.Runner.RunTurn(context.Background(), turn.Request{Text: "x", New: true, Cwd: b.dir, Attended: true, Team: &turn.TeamRun{Card: team.Card{Name: "shop"}}})
	if res.ExitCode == 0 || b.near.hits+b.far.hits != 0 {
		t.Errorf("exit %d, %d and %d requests", res.ExitCode, b.near.hits, b.far.hits)
	}
	if !config.Builtin().Agent.Team {
		t.Error("teams are off by default")
	}
}

// A run that was stopped by the money limit goes on when the user raises it in the
// card, with what is joined already.
func TestTeamMoneyInTheTerminal(t *testing.T) {
	b := newTeamBench(t)
	price := 1000.0 // a call of 100 tokens is 11 cents
	big := b.env.Runner.Profile.Models["big"]
	big.PriceIn, big.PriceOut = price, price
	b.env.Runner.Profile.Models["big"] = big
	b.card(strings.Replace(teamCard, "money: 1}", "money: 0.40}", 1))
	if code := b.run("shop", "build it"); code != 4 {
		t.Fatalf("exit %d\n%s", code, b.err.String())
	}
	if !strings.Contains(b.err.String(), "the money limit was reached") || b.has("api.txt") != "" {
		t.Errorf("said %q, project has %q", b.err.String(), b.has("api.txt"))
	}
	if b.run(); !strings.Contains(b.out.String(), "open run of shop here: paused") {
		t.Errorf("/team says:\n%s", b.out.String())
	}
	b.card(strings.Replace(teamCard, "money: 1}", "money: 1.90}", 1))
	b.near.at["lead"]-- // the call that was refused never came
	b.near.scripts["lead"] = append([]llm.Message{say("team_wait", m{})}, shopLead()[3:]...)
	b.near.at["lead"] = 0
	if code := b.run("shop", "go on"); code != 0 || b.has("api.txt", "page.txt") != "api.txt page.txt" {
		t.Fatalf("exit %d, project has %q\n%s", code, b.has("api.txt", "page.txt"), b.err.String())
	}
	if b.near.calls["api"] != 2 {
		t.Errorf("the finished worker was called again: %v", b.near.calls)
	}
}

func TestTeamCardFiles(t *testing.T) {
	b := newTeamBench(t)
	inside := filepath.Join(b.dir, "shop.yaml")
	b.write(inside, teamCard)
	card := filepath.Join(config.TeamCardsDir(), "shop.yaml")
	if err := os.Remove(card); err != nil {
		t.Fatal(err)
	}
	if code := b.run("shop", "go"); code != 1 || !strings.Contains(b.err.String(), "there is no team card shop") {
		t.Errorf("a card in the project counted: %d %s", code, b.err.String())
	}
	if err := os.Symlink(inside, card); err != nil {
		t.Fatal(err)
	}
	if code := b.run("shop", "go"); code != 1 || !strings.Contains(b.err.String(), "lies in the project") {
		t.Errorf("a link into the project counted: %d %s", code, b.err.String())
	}
	if err := os.Remove(card); err != nil {
		t.Fatal(err)
	}
	b.write(filepath.Join(config.TeamCardsDir(), "other.yaml"), teamCard)
	if code := b.run("other", "go"); code != 1 || !strings.Contains(b.err.String(), "the name in it is shop") {
		t.Errorf("another name: %d %s", code, b.err.String())
	}
	for _, name := range []string{"../shop", ".", "..", "a/b"} {
		if code := b.run(name, "go"); code != 1 {
			t.Errorf("%s: exit %d", name, code)
		}
		if code := b.run("drop", name); code != 2 {
			t.Errorf("drop %s: exit %d", name, code)
		}
	}
	if b.near.hits+b.far.hits != 0 {
		t.Error("a model was called")
	}
}

// A no to one provider starts nothing and leaves nothing, and a no in the settings
// counts before any question.
func TestTeamProviderRefused(t *testing.T) {
	b := newTeamBench(t)
	b.user.answer = func(q interaction.Question) interaction.Choice {
		if strings.Contains(q.Title, "198.51.100.7") {
			return interaction.ChoiceReject
		}
		return interaction.ChoiceApprove
	}
	if code := b.run("shop", "build it"); code != 1 || !strings.Contains(b.err.String(), "did not agree to this provider") {
		t.Errorf("exit %d: %s", code, b.err.String())
	}
	b.env.Runner.Profile.Privacy.AllowRemote = false
	b.user.asked = nil
	if code := b.run("shop", "build it"); code != 6 || !strings.Contains(b.err.String(), "privacy.allow_remote is false") || len(b.user.asked) != 0 {
		t.Errorf("exit %d: %s\n%s", code, b.err.String(), b.user.titles())
	}
	if b.near.hits+b.far.hits != 0 || len(b.runs()) != 0 {
		t.Errorf("%d and %d requests, %d runs", b.near.hits, b.far.hits, len(b.runs()))
	}
}

// What the user does not keep stays in the run, and drop throws it away.
func TestTeamNotKept(t *testing.T) {
	b := newTeamBench(t)
	b.user.answer = func(q interaction.Question) interaction.Choice {
		if q.Kind == interaction.KeepFiles {
			return interaction.ChoiceReject
		}
		return interaction.ChoiceApprove
	}
	if code := b.run("shop", "build it"); code != 6 || b.has("api.txt", "page.txt") != "" {
		t.Errorf("exit %d, project has %q\n%s", code, b.has("api.txt", "page.txt"), b.err.String())
	}
	if len(b.runs()) != 1 {
		t.Fatalf("%d open runs", len(b.runs()))
	}
	if code := b.run("drop", "shop"); code != 0 || len(b.runs()) != 0 {
		t.Errorf("exit %d, %d open runs: %s", code, len(b.runs()), b.err.String())
	}
	if code := b.run("drop", "shop"); code != 1 {
		t.Errorf("nothing to drop: exit %d", code)
	}
}

// Ctrl+C asks about the work so far. What was joined is in the question, and the run
// goes on later with the worker that was stopped.
func TestTeamStoppedInTheTerminal(t *testing.T) {
	b := newTeamBench(t)
	stopped := false
	b.far.before = func(string) {
		b.far.mu.Lock()
		defer b.far.mu.Unlock()
		if !stopped {
			stopped = true
			_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
			time.Sleep(200 * time.Millisecond)
		}
	}
	b.user.answer = func(q interaction.Question) interaction.Choice {
		if q.Kind == interaction.KeepFiles {
			return interaction.ChoiceReject
		}
		return interaction.ChoiceApprove
	}
	b.run("shop", "build it")
	if b.user.of(interaction.KeepFiles) != 1 || !strings.Contains(b.user.titles(), "api.txt") {
		t.Fatalf("the user was not asked about the work so far:\n%s\n%s", b.user.titles(), b.err.String())
	}
	runs := b.runs()
	if len(runs) != 1 || runs[0].Open || b.has("api.txt", "page.txt") != "" {
		t.Fatalf("%d open runs, the project has %q", len(runs), b.has("api.txt", "page.txt"))
	}
	b.user.answer = nil
	b.near.scripts["lead"], b.near.at["lead"] = append([]llm.Message{say("team_wait", m{})}, shopLead()[5:]...), 0
	if code := b.run("shop", "go on"); code != 0 || b.has("api.txt", "page.txt") != "api.txt page.txt" {
		t.Fatalf("exit %d, the project has %q\n%s\n%s", code, b.has("api.txt", "page.txt"), b.err.String(), b.user.titles())
	}
	if n := b.user.of(interaction.HostCommand); n != 2 {
		t.Errorf("%d questions about providers, the run had both yeses", n)
	}
	if b.near.calls["api"] != 2 {
		t.Errorf("the finished worker was called again: %v", b.near.calls)
	}
}
