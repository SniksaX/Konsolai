package agent

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// clarifyConfirm approves everything and answers the clarifying question with
// a preset answer or error, counting the questions.
type clarifyConfirm struct {
	stubConfirm
	mu      sync.Mutex
	asked   []string
	options [][]string
	ans     ClarifyAnswer
	err     error
}

func (c *clarifyConfirm) AskClarification(q string, opts []string) (ClarifyAnswer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, q)
	c.options = append(c.options, opts)
	return c.ans, c.err
}

// clarifyRecorder keeps the stored messages and actions.
type clarifyRecorder struct {
	mu       sync.Mutex
	messages []llm.Message
	actions  []ActionRecord
}

func (r *clarifyRecorder) Message(_ context.Context, m llm.Message) error {
	r.mu.Lock()
	r.messages = append(r.messages, m)
	r.mu.Unlock()
	return nil
}

func (r *clarifyRecorder) Action(_ context.Context, a ActionRecord) error {
	r.mu.Lock()
	r.actions = append(r.actions, a)
	r.mu.Unlock()
	return nil
}

// clarifyActions are the recorded ask_clarification calls.
func (r *clarifyRecorder) clarifyActions() []ActionRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ActionRecord
	for _, a := range r.actions {
		if a.Tool == ClarifyToolName {
			out = append(out, a)
		}
	}
	return out
}

func (r *clarifyRecorder) FileChange(context.Context, tools.FileChange) error { return nil }

// noticeSink records the events.
type noticeSink struct {
	mu     sync.Mutex
	events []event.Event
}

func (s *noticeSink) Emit(e event.Event) {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.mu.Unlock()
}

func (s *noticeSink) notices() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, e := range s.events {
		if n, ok := e.(event.Notice); ok && n.Level == event.LevelMuted {
			out = append(out, n.Text)
		}
	}
	return out
}

const clarifyArgsJSON = `{"question":"Which config format should the loader read?","options":["YAML","TOML","JSON"]}`

const planArgsJSON = `{"summary":"add the loader","steps":["write loader.go"],"files":["loader.go"],"commands":[]}`

func clarifyRun(t *testing.T, rec *offerRecorder, conf Confirmer, clarify bool, sink event.Sink) (*clarifyRecorder, error) {
	t.Helper()
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	store := &clarifyRecorder{}
	cfg := Config{
		Client: rec.client(t), Tools: tools.NewRegistry(g, io.Discard, nil, nil, nil),
		Confirmer: conf, Recorder: store, Out: io.Discard, Err: io.Discard,
		RequirePlan: true, MaxSteps: 8, Intent: "act", Clarify: clarify, Sink: sink,
	}
	err = testRun(context.Background(), cfg, "sys", "add a config loader")
	return store, err
}

func offered(names []string) bool {
	for _, n := range names {
		if n == ClarifyToolName {
			return true
		}
	}
	return false
}

// TestClarifyOfferedOnlyBeforeThePlan: the tool is offered on the first step
// of a Clarify turn and is gone once the plan was proposed; a turn without
// Clarify never offers it.
func TestClarifyOfferedOnlyBeforeThePlan(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("p1", "propose_plan", planArgsJSON),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	if _, err := clarifyRun(t, rec, &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}}, true, nil); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	seen := append([][]string(nil), rec.seen...)
	rec.mu.Unlock()
	if len(seen) < 2 || !offered(seen[0]) {
		t.Fatalf("first step tools %v, want ask_clarification", seen)
	}
	for i, names := range seen[1:] {
		if offered(names) {
			t.Fatalf("step %d after the plan still offers ask_clarification: %v", i+2, names)
		}
	}

	off := &offerRecorder{replies: []string{chatCall("f1", "finish", `{"summary":"done"}`)}}
	if _, err := clarifyRun(t, off, &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}}, false, nil); err != nil {
		t.Fatal(err)
	}
	if offered(off.firstTools()) {
		t.Fatalf("a turn without Clarify offers it: %v", off.firstTools())
	}
}

// TestClarifySecondCallIsRejected: one question per turn; the second call gets
// the fixed reply and never reaches the user.
func TestClarifySecondCallIsRejected(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("c1", ClarifyToolName, clarifyArgsJSON),
		chatCall("c2", ClarifyToolName, clarifyArgsJSON),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	conf := &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}, ans: ClarifyAnswer{Option: 1}}
	store, err := clarifyRun(t, rec, conf, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conf.asked) != 1 {
		t.Fatalf("%d questions reached the user, want 1", len(conf.asked))
	}
	rec.mu.Lock()
	third := rec.bodies[2]
	rec.mu.Unlock()
	if !strings.Contains(third, "already asked this turn, proceed") {
		t.Fatalf("the second call was not rejected with the fixed reply:\n%s", third)
	}
	if acts := store.clarifyActions(); len(acts) != 2 || acts[1].Decision != "invalid" {
		t.Fatalf("actions %+v", acts)
	}
}

// TestClarifyAnswersReachTheModelAndAreRecorded: each answer goes back as the
// tool result, and the question, options and choice are stored as the call's
// arguments and result.
func TestClarifyAnswersReachTheModelAndAreRecorded(t *testing.T) {
	cases := []struct {
		name string
		ans  ClarifyAnswer
		want string
	}{
		{"option 1", ClarifyAnswer{Option: 1}, "The user chose option 1: YAML"},
		{"option 2", ClarifyAnswer{Option: 2}, "The user chose option 2: TOML"},
		{"option 3", ClarifyAnswer{Option: 3}, "The user chose option 3: JSON"},
		{"something else", ClarifyAnswer{Option: 4, Text: "INI files"}, "The user answered: INI files"},
		{"skip", ClarifyAnswer{Skipped: true}, "state the assumption you made on the first line of your answer"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &offerRecorder{replies: []string{
				chatCall("c1", ClarifyToolName, clarifyArgsJSON),
				chatCall("f1", "finish", `{"summary":"done"}`),
			}}
			conf := &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}, ans: tc.ans}
			store, err := clarifyRun(t, rec, conf, true, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(conf.options) != 1 || strings.Join(conf.options[0], ",") != "YAML,TOML,JSON" {
				t.Fatalf("options shown %v", conf.options)
			}
			rec.mu.Lock()
			second := rec.bodies[1]
			rec.mu.Unlock()
			if !strings.Contains(second, tc.want) {
				t.Fatalf("the model did not get %q:\n%s", tc.want, second)
			}
			acts := store.clarifyActions()
			if len(acts) != 1 {
				t.Fatalf("actions %+v", acts)
			}
			a := acts[0]
			if a.Tool != ClarifyToolName || !strings.Contains(string(a.Args), "Which config format") ||
				!strings.Contains(string(a.Args), "TOML") || !strings.Contains(a.Output, tc.want) || a.IsError {
				t.Fatalf("recorded action %+v", a)
			}
		})
	}
}

// TestClarifyCancelEndsTheTurnLikeStop: a cancelled question ends the turn with
// context.Canceled, the error Stop produces.
func TestClarifyCancelEndsTheTurnLikeStop(t *testing.T) {
	rec := &offerRecorder{replies: []string{
		chatCall("c1", ClarifyToolName, clarifyArgsJSON),
		chatCall("f1", "finish", `{"summary":"done"}`),
	}}
	conf := &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}, err: context.Canceled}
	_, err := clarifyRun(t, rec, conf, true, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v, want context.Canceled", err)
	}
	rec.mu.Lock()
	n := len(rec.bodies)
	rec.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d model requests after cancel, want none after the question", n)
	}
}

// TestClarifyNonInteractiveSkipsWithOneMutedLine: a confirmer that cannot ask
// (or answers non-interactive) skips the question and shows one muted line.
func TestClarifyNonInteractiveSkipsWithOneMutedLine(t *testing.T) {
	for name, conf := range map[string]Confirmer{
		"no clarifier":    stubConfirm{d: interaction.Approve},
		"non-interactive": &clarifyConfirm{stubConfirm: stubConfirm{d: interaction.Approve}, ans: ClarifyAnswer{NonInteractive: true}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &offerRecorder{replies: []string{
				chatCall("c1", ClarifyToolName, clarifyArgsJSON),
				chatCall("f1", "finish", `{"summary":"done"}`),
			}}
			sink := &noticeSink{}
			if _, err := clarifyRun(t, rec, conf, true, sink); err != nil {
				t.Fatal(err)
			}
			lines := sink.notices()
			if len(lines) != 1 || lines[0] != "question skipped (non-interactive): Which config format should the loader read?" {
				t.Fatalf("muted lines %q", lines)
			}
			rec.mu.Lock()
			second := rec.bodies[1]
			rec.mu.Unlock()
			if !strings.Contains(second, "Proceed with your best guess") {
				t.Fatalf("the model was not told to proceed:\n%s", second)
			}
		})
	}
}
