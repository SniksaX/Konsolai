package team

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv"
)

// These tests run a whole team in the real sandbox with a scripted model. With
// KONSOLAI_TEST_SANDBOX set, as in CI, a machine without one fails.

func boxEngine(t *testing.T, dir string) sandbox.Engine {
	t.Helper()
	e := sandbox.New(sandbox.Options{Dir: dir})
	if s := e.Status(context.Background()); s.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatalf("the sandbox must work here: %s (fix: %s)", s.Reason, s.Fix)
		}
		t.Skipf("no sandbox here: %s", s.Reason)
	}
	return e
}

// tempDir is t.TempDir for folders whose content can be without rights.
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "team-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		_ = os.RemoveAll(dir)
	})
	return dir
}

// asked is one model request.
type asked struct {
	Who      string
	Messages []llm.Message
	Tools    []string
	// Pictures is how many the request carries.
	Pictures int
	// gone is closed when the other side does not wait for the answer any more.
	gone <-chan struct{}
}

// last is the newest message that is not of the system.
func (a asked) last() llm.Message {
	for i := len(a.Messages) - 1; i >= 0; i-- {
		if a.Messages[i].Role != llm.RoleSystem {
			return a.Messages[i]
		}
	}
	return llm.Message{}
}

// lastCall is the newest tool the model called.
func (a asked) lastCall() string {
	for i := len(a.Messages) - 1; i >= 0; i-- {
		if c := a.Messages[i].ToolCalls; len(c) > 0 {
			return c[len(c)-1].Function.Name
		}
	}
	return ""
}

type step func(a asked) llm.Message

// model answers each member from its script. The last step repeats.
type model struct {
	mu      sync.Mutex
	scripts map[string][]step
	at      map[string]int
	log     []asked
	url     string
	// stops are the requests for an answer after a stop, and proposal gives it.
	stops    []asked
	proposal step
	// judged are the looks of the strict customer, and judge is what it says one after the other.
	judged []asked
	judge  []string
}

var workerName = regexp.MustCompile(`You are ([a-z0-9-]+), a worker in a team`)

func newModel(t *testing.T, scripts map[string][]step) *model {
	t.Helper()
	m := &model{scripts: scripts, at: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 65536}}})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		raw, pictures := withoutPictures(raw)
		var req struct {
			Messages []llm.Message `json:"messages"`
			Tools    []llm.ToolSpec
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Errorf("a strange request: %v", err)
		}
		a := asked{Who: leadName, Messages: req.Messages, Pictures: pictures, gone: r.Context().Done()}
		for _, s := range req.Tools {
			a.Tools = append(a.Tools, s.Function.Name)
		}
		if n := workerName.FindStringSubmatch(req.Messages[0].Content); n != nil {
			a.Who = n[1]
		}
		if strings.Contains(req.Messages[0].Content, stopRule) {
			m.mu.Lock()
			m.stops = append(m.stops, a)
			say := m.proposal
			m.mu.Unlock()
			if say == nil {
				say = func(asked) llm.Message {
					return llm.Message{Role: llm.RoleAssistant, Content: "All stand still. Go on?"}
				}
			}
			msg := say(a)
			if r.Context().Err() == nil {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": msg}}, "usage": map[string]int{"prompt_tokens": 90, "completion_tokens": 10}})
			}
			return
		}
		if strings.Contains(req.Messages[0].Content, judgeRule) {
			m.mu.Lock()
			m.judged = append(m.judged, a)
			said := "Nothing."
			if n := len(m.judged); n <= len(m.judge) {
				said = m.judge[n-1]
			}
			m.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": llm.Message{Role: llm.RoleAssistant, Content: said}}}, "usage": map[string]int{"prompt_tokens": 90, "completion_tokens": 10}})
			return
		}
		m.mu.Lock()
		m.log = append(m.log, a)
		steps := m.scripts[a.Who]
		i := min(m.at[a.Who], len(steps)-1)
		m.at[a.Who]++
		m.mu.Unlock()
		if i < 0 {
			t.Errorf("%s has no script and called the model", a.Who)
			http.Error(w, "no script", http.StatusBadRequest)
			return
		}
		msg := steps[i](a)
		if r.Context().Err() != nil {
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": msg}},
			"usage":   map[string]int{"prompt_tokens": 90, "completion_tokens": 10},
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	m.url = srv.URL + "/v1"
	return m
}

// withoutPictures makes plain text of the messages with pictures, and counts those.
func withoutPictures(raw []byte) ([]byte, int) {
	var req map[string]any
	if json.Unmarshal(raw, &req) != nil {
		return raw, 0
	}
	n := 0
	list, _ := req["messages"].([]any)
	for _, one := range list {
		msg, _ := one.(map[string]any)
		parts, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		var text []string
		for _, part := range parts {
			p, _ := part.(map[string]any)
			if said, ok := p["text"].(string); ok {
				text = append(text, said)
			} else {
				n++
			}
		}
		msg["content"] = strings.Join(text, "\n")
	}
	out, err := json.Marshal(req)
	if n == 0 || err != nil {
		return raw, n
	}
	return out, n
}

// calls returns the requests of a member, or of all with "".
func (m *model) calls(who string) (out []asked) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.log {
		if who == "" || a.Who == who {
			out = append(out, a)
		}
	}
	return out
}

// results are the texts of all tool results that a member saw, in order.
func (m *model) results(who string) (out []string) {
	calls := m.calls(who)
	if len(calls) == 0 {
		return nil
	}
	for _, msg := range calls[len(calls)-1].Messages {
		if msg.Role == llm.RoleTool {
			out = append(out, msg.Content)
		}
	}
	return out
}

var callID struct {
	sync.Mutex
	n int
}

func do(name string, args any) step {
	return func(asked) llm.Message { return call(name, args) }
}

func call(name string, args any) llm.Message {
	raw, _ := json.Marshal(args)
	callID.Lock()
	callID.n++
	c := llm.ToolCall{ID: fmt.Sprintf("c%d", callID.n), Type: "function"}
	callID.Unlock()
	c.Function.Name, c.Function.Arguments = name, string(raw)
	return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{c}}
}

type obj = map[string]any

func write(path, text string) step { return do("write_file", obj{"path": path, "content": text}) }
func shell(cmd string) step        { return do("run_shell", obj{"command": cmd}) }
func done(text string) step        { return do("finish", obj{"summary": text}) }

// then runs fn before the step.
func then(fn func(), s step) step {
	return func(a asked) llm.Message { fn(); return s(a) }
}

var doneTask = regexp.MustCompile(`(?m)^- (\S+) \(\S+\): done`)

// joins is a lead that waits, joins what is done, runs the check at the end and
// finishes. It looks only at the last message, so it also works after a restart.
func joins(check string) step {
	return func(a asked) llm.Message {
		last, name := a.last().Content, a.lastCall()
		if d := doneTask.FindStringSubmatch(last); d != nil {
			return call("team_join", obj{"task": d[1]})
		}
		open := strings.Contains(last, "): working") || strings.Contains(last, "): waiting") || strings.Contains(last, "): paused")
		switch {
		case name == "run_shell" || name == "finish":
			return call("finish", obj{"summary": "All is joined, and the check passes.", "check": check})
		case strings.Contains(last, "\nUsed $") && !open || strings.HasPrefix(last, "Used $") && !open:
			return call("run_shell", obj{"command": check})
		}
		return call("team_wait", obj{})
	}
}

func agree(check string, owners map[string]string) step {
	return do("team_agree", obj{"sections": []obj{{"name": "API", "text": "app/api.py has notes(), which returns a list of texts."}}, "owners": owners, "check": check})
}

type order = obj

func give(orders ...order) step { return do("team_give", obj{"tasks": orders}) }

// user answers the questions and remembers them.
type user struct {
	mu     sync.Mutex
	asked  []interaction.Question
	who    []string
	answer func(who string, q interaction.Question) interaction.Answer
}

func (u *user) ask(_ context.Context, who string, q interaction.Question) (interaction.Answer, error) {
	u.mu.Lock()
	u.asked, u.who = append(u.asked, q), append(u.who, who)
	u.mu.Unlock()
	if u.answer != nil {
		return u.answer(who, q), nil
	}
	return interaction.Answer{Choice: interaction.ChoiceApprove}, nil
}

func (u *user) kinds() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	var out []string
	for i, q := range u.asked {
		out = append(out, u.who[i]+":"+q.Kind.String())
	}
	return strings.Join(out, " ")
}

const unittest = "python3 -m unittest discover -q -s tests -t ."

// sample is a small app with a test that passes.
var sample = map[string]string{
	"app/__init__.py":    "",
	"app/names.py":       "TITLE = 'Notes'\n",
	"tests/__init__.py":  "",
	"tests/test_base.py": "import unittest\nfrom app import names\n\nclass Base(unittest.TestCase):\n    def test_title(self):\n        self.assertTrue(names.TITLE)\n",
}

func writeFiles(t *testing.T, root string, fs map[string]string) {
	t.Helper()
	for rel, text := range fs {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Error(err)
	}
	return string(b)
}

func card(workers ...string) Card {
	c := Card{Name: "sample-team", Goal: "Make the notes app.", Lead: Member{Model: "test"}, Limits: Limits{Money: 100, Workers: 4, Tries: 3}}
	for _, w := range workers {
		c.Workers = append(c.Workers, Member{Name: w, Role: "You make the part " + w + ".", Model: "test"})
	}
	return c
}

// bench is a project, a state folder, a scripted model and a user.
type bench struct {
	t       *testing.T
	project string
	model   *model
	user    *user
	opts    Options
}

func newBench(t *testing.T, files map[string]string, scripts map[string][]step) *bench {
	t.Helper()
	b := &bench{t: t, project: t.TempDir(), model: newModel(t, scripts), user: &user{}}
	writeFiles(t, b.project, files)
	b.opts = options(b.project, filepath.Join(tempDir(t), "run"), b.model.url, boxEngine(t, tempDir(t)))
	b.opts.Ask = b.user.ask
	return b
}

func options(project, dir, url string, engine sandbox.Engine) Options {
	return Options{Dir: dir, Project: project, Engine: engine,
		Provider: func(string) string { return "" },
		Model: func(name, _ string) (Model, error) {
			c := llm.New(url, name)
			c.SetRetry(0, 0)
			return Model{Client: c}, nil
		}}
}

func (b *bench) start(c Card) *Team {
	b.t.Helper()
	team, err := New(context.Background(), b.opts, c)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() {
		if b.t.Failed() {
			b.t.Logf("the state at the end:\n%s", team.table())
			for _, who := range append([]string{leadName}, workerNames(c)...) {
				for i, r := range b.model.results(who) {
					b.t.Logf("%s saw %d: %s", who, i, short(r, 600))
				}
			}
		}
		team.Close()
	})
	return team
}

func workerNames(c Card) (out []string) {
	for _, w := range c.Workers {
		out = append(out, w.Name)
	}
	return out
}

func (b *bench) run(c Card) *Team {
	b.t.Helper()
	team := b.start(c)
	b.goOn(team)
	return team
}

func (b *bench) goOn(team *Team) {
	b.t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	defer stop()
	if err := team.Run(ctx, "Make it.", nil); err != nil {
		b.t.Fatalf("the run ended with %v", err)
	}
}

func (b *bench) status(team *Team, want map[string]Status) {
	b.t.Helper()
	s := team.Snapshot()
	for id, st := range want {
		if k := s.task(id); k == nil || k.Status != st {
			b.t.Errorf("%s is %+v, want %s", id, k, st)
		}
	}
}

func priced(o *Options, provider string, price float64) {
	model := o.Model
	o.Provider = func(string) string { return provider }
	o.Model = func(name, effort string) (Model, error) {
		m, err := model(name, effort)
		m.Provider, m.Price = provider, event.Pricing{Remote: true, PriceIn: price, PriceOut: price}
		return m, err
	}
}
