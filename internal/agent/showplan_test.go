package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

const cardArgs = `{"title":"A to-do page","steps":[{"what":"Server","how":"Go"},{"what":"Page","how":"plain\u202e HTML"}],"why":"It is small.","needs_network":true}`

type planLayer struct{ emptyLayer }

func (planLayer) Sync(...string) error { return nil }

// planUser answers the questions one after the other. The last answer repeats.
type planUser struct {
	stubConfirm
	answers []interaction.Answer
	err     error
	asked   []interaction.Question
}

func (u *planUser) AskQuestion(_ context.Context, q interaction.Question) (interaction.Answer, error) {
	u.asked = append(u.asked, q)
	return u.answers[min(len(u.asked), len(u.answers))-1], u.err
}

func answer(c interaction.Choice, text string) interaction.Answer {
	return interaction.Answer{Choice: c, Text: text}
}

// autoRun is an Auto turn in a folder of its own.
func autoRun(t *testing.T, u *planUser, change func(*Config), replies ...llm.Message) (*replay, *collectRec, *Stats, error) {
	t.Helper()
	u.d = interaction.Approve
	rec, st := &collectRec{}, &Stats{}
	cfg := Config{Recorder: rec, Stats: st, Intent: "build", TryFirst: true, Auto: true, Sink: &event.Recorder{},
		Box: staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) { return planLayer{}, nil }})}
	if change != nil {
		change(&cfg)
	}
	_, rep, err := setupCfg(t, replies, u, cfg)
	return rep, rec, st, err
}

func newProject(c *Config) { c.NewProject = true }

func showPlan(id string) llm.Message { return assistant(call(id, ShowPlanToolName, cardArgs)) }

var done = assistant(call("f", "finish", `{"summary":"done"}`))

func offers(specs []llm.ToolSpec, name string) bool {
	return slices.ContainsFunc(specs, func(s llm.ToolSpec) bool { return s.Function.Name == name })
}

func planActs(rec *collectRec) (out []string) {
	for _, a := range rec.acts {
		if a.Tool == ShowPlanToolName {
			out = append(out, a.Decision)
		}
	}
	return out
}

func TestShowPlanIsOffered(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Config)
		want   bool
	}{
		"auto":           {nil, true},
		"try first":      {func(c *Config) { c.Auto = false }, false},
		"plan first":     {func(c *Config) { c.TryFirst = false }, false},
		"nobody answers": {func(c *Config) { c.Yes = true }, false},
	} {
		t.Run(name, func(t *testing.T) {
			rep, _, _, err := autoRun(t, &planUser{}, c.change, done)
			if err != nil {
				t.Fatal(err)
			}
			if got := offers(rep.tools[0], ShowPlanToolName); got != c.want {
				t.Errorf("offered: %v", got)
			}
			if !offers(rep.tools[0], "write_file") {
				t.Error("the other tools are gone")
			}
		})
	}
	t.Run("until the first change", func(t *testing.T) {
		u := &planUser{}
		rep, rec, _, err := autoRun(t, u, nil, assistant(call("r", "list_dir", `{"path":"."}`)),
			assistant(call("w", "write_file", `{"path":"a.txt","content":"x"}`)), showPlan("p"), done)
		if err != nil {
			t.Fatal(err)
		}
		if !offers(rep.tools[1], ShowPlanToolName) || offers(rep.tools[2], ShowPlanToolName) {
			t.Error("not offered after a look, or still after a change")
		}
		if len(u.asked) != 0 || strings.Join(planActs(rec), " ") != "invalid" {
			t.Errorf("asked %d, stored %v", len(u.asked), planActs(rec))
		}
	})
}

// In a new project the first request offers nothing else. Everything goes on
// without a plan when the model does not call it twice.
func TestShowPlanIsForced(t *testing.T) {
	t.Run("first call", func(t *testing.T) {
		u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceApprove, "")}}
		rep, rec, st, err := autoRun(t, u, newProject, showPlan("p"), done)
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.tools[0]) != 1 || !offers(rep.tools[0], ShowPlanToolName) || !strings.Contains(string(rep.toolChoices[0]), ShowPlanToolName) {
			t.Errorf("first request: %v, tool_choice %s", rep.tools[0], rep.toolChoices[0])
		}
		if offers(rep.tools[1], ShowPlanToolName) || !offers(rep.tools[1], "write_file") {
			t.Error("the second request offers a plan again, or no tools")
		}
		q := u.asked[0]
		if q.Kind != interaction.ShowPlan || q.Plan.Because != interaction.BecauseNewProject || q.Plan.Steps[1].How != "plain<U+202E> HTML" {
			t.Errorf("question %+v, plan %+v", q, q.Plan)
		}
		// The yes is about the direction only.
		for _, want := range []string{"it allows no file, no command and no network", "sandbox copy"} {
			if got := rep.lastTool().Content; !strings.Contains(got, want) {
				t.Errorf("the reply lacks %q: %s", want, got)
			}
		}
		if st.Plans != 1 || st.Plan != "approved" || strings.Join(planActs(rec), " ") != "approved" || st.Questions != 1 {
			t.Errorf("stats %+v, stored %v", st, planActs(rec))
		}
	})
	t.Run("never called", func(t *testing.T) {
		u := &planUser{}
		rep, _, st, err := autoRun(t, u, newProject, llm.Message{Role: llm.RoleAssistant, Content: "I will build it."},
			assistant(call("w", "write_file", `{"path":"a.txt","content":"x"}`)), done)
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.tools[1]) != 1 || len(rep.tools[2]) < 3 || len(u.asked) != 0 || st.Plans != 0 {
			t.Errorf("offered %d then %d, asked %d", len(rep.tools[1]), len(rep.tools[2]), len(u.asked))
		}
		last := rep.reqs[2]
		if m := last[len(last)-2]; m.Content != planFirstOne {
			t.Errorf("the call that was not offered: %q", m.Content)
		}
	})
	t.Run("wrong arguments", func(t *testing.T) {
		u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceApprove, "")}}
		rep, _, _, err := autoRun(t, u, newProject, assistant(call("p", ShowPlanToolName, `{"title":"x","steps":[{"what":"one"}]}`)), showPlan("q"), done)
		if err != nil {
			t.Fatal(err)
		}
		if len(rep.tools[1]) != 1 || len(u.asked) != 1 {
			t.Errorf("offered %d, asked %d", len(rep.tools[1]), len(u.asked))
		}
	})
}

// A change starts nothing: the other calls of the same message do not run, and
// three plans are the most.
func TestShowPlanChange(t *testing.T) {
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceChange, "use React")}}
	both := assistant(call("p1", ShowPlanToolName, cardArgs), call("w", "write_file", `{"path":"a.txt","content":"x"}`))
	rep, rec, st, err := autoRun(t, u, nil, both, showPlan("p2"), showPlan("p3"), showPlan("p4"), done)
	if err != nil {
		t.Fatal(err)
	}
	reqs := rep.reqs[1]
	if text := reqs[len(reqs)-2].Content; !strings.Contains(text, "one new plan") || !strings.HasSuffix(text, "use React") || reqs[len(reqs)-1].Content != planNotNow {
		t.Errorf("replies %q, %q", text, reqs[len(reqs)-1].Content)
	}
	if len(u.asked) != 3 || offers(rep.tools[3], ShowPlanToolName) || st.Plans != 3 || st.Plan != "changed" {
		t.Errorf("asked %d, stats %+v", len(u.asked), st)
	}
	if got := strings.Join(planActs(rec), " "); got != "rejected rejected rejected invalid" {
		t.Errorf("stored %s", got)
	}
	if len(rec.files) != 0 {
		t.Error("a file was written")
	}
	// A plan that the model chose to show names no reason.
	if u.asked[0].Plan.Because != "" {
		t.Errorf("because %q", u.asked[0].Plan.Because)
	}
}

func TestShowPlanStop(t *testing.T) {
	for name, a := range map[string]interaction.Answer{"stop": answer(interaction.ChoiceReject, ""), "dismissed": {Cancelled: true}} {
		t.Run(name, func(t *testing.T) {
			u := &planUser{answers: []interaction.Answer{a}}
			rep, rec, st, err := autoRun(t, u, func(c *Config) {
				newProject(c)
				c.AfterStop = func(bool) (context.Context, bool) { t.Error("asked about work that is not there"); return nil, false }
				c.Hold = func(*Held) { t.Error("something is held") }
			}, showPlan("p"), done)
			if !errors.Is(err, context.Canceled) || len(rep.reqs) != 1 || len(u.asked) != 1 {
				t.Fatalf("%v after %d requests, asked %d", err, len(rep.reqs), len(u.asked))
			}
			if st.Plan != "stopped" || st.Outcome != "stopped" || strings.Join(planActs(rec), " ") != "rejected" {
				t.Errorf("stats %+v, stored %v", st, planActs(rec))
			}
			replies := 0
			for _, m := range rec.msgs {
				if m.Role == llm.RoleTool {
					replies++
				}
			}
			if replies != 1 {
				t.Errorf("%d stored replies to one call", replies)
			}
			if args, ok := StoppedPlan(rec.msgs); !ok || args != cardArgs {
				t.Errorf("the plan is lost: %q", args)
			}
			if _, ok := StoppedPlan(append(rec.msgs, llm.Message{Role: llm.RoleUser, Content: "something else"})); ok {
				t.Error("a plan of an older turn counts")
			}
		})
	}
}

// The plan of the turn before comes back before any request.
func TestShowPlanAgain(t *testing.T) {
	u := &planUser{answers: []interaction.Answer{answer(interaction.ChoiceApprove, "")}}
	rep, rec, st, err := autoRun(t, u, func(c *Config) {
		newProject(c)
		c.PlanAgain = cardArgs
		c.History = StoppedAtPlan("build it", cardArgs)
	}, done)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.reqs) != 1 || len(u.asked) != 1 || u.asked[0].Plan.Because != interaction.BecausePlanBefore || u.asked[0].Plan.Title != "A to-do page" {
		t.Fatalf("%d requests, asked %+v", len(rep.reqs), u.asked)
	}
	first := rep.reqs[0]
	if got := first[len(first)-1].Content; got != planAgreed || st.Plan != "approved" || !AgreedPlan(rec.msgs) {
		t.Errorf("reply %q, stats %+v", got, st)
	}
	if len(rep.tools[0]) == 1 {
		t.Error("another plan is forced")
	}
}

func TestShowPlanSchemaAndRule(t *testing.T) {
	if !json.Valid(showPlanSpec().Function.Parameters) {
		t.Error("the schema is no JSON")
	}
	auto, try := AutoPrompt(TryFirstPrompt(CodePrompt)), TryFirstPrompt(CodePrompt)
	if !strings.Contains(auto, showPlanRule) || strings.Contains(auto, "There is no plan to approve") || strings.Contains(try, ShowPlanToolName) {
		t.Errorf("auto:\n%s", auto)
	}
}
