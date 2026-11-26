package agent

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/ui"
)

type planCapSink struct {
	*event.Recorder
	wants bool
}

func (s *planCapSink) WantsPlanEvents() bool { return s.wants }

type planPromptRec struct {
	summaries []string
	details   []string
	d         interaction.Decision
}

func (p *planPromptRec) Confirm(summary, preview string) (interaction.Decision, string, error) {
	p.summaries = append(p.summaries, summary)
	p.details = append(p.details, preview)
	return p.d, "", nil
}
func (p *planPromptRec) ConfirmForced(summary, preview string) (interaction.Decision, string, error) {
	return p.Confirm(summary, preview)
}

func planTestRun(t *testing.T, sink event.Sink, prompt *planPromptRec) (string, *replay, error) {
	t.Helper()
	return setupCfg(t, []llm.Message{
		assistant(call("p1", "propose_plan", `{"summary":"add docs","steps":["write docs"],"files":["docs/a.md"],"commands":["go test ./..."],"tools":["srv:write"]}`)),
		assistant(call("f1", "finish", `{"summary":"done"}`)),
	}, prompt, Config{RequirePlan: true, Sink: sink})
}

func TestPlanShownOnlyWhenTheSinkWantsIt(t *testing.T) {
	// capability off: a plain Recorder has no WantsPlanEvents method.
	off := &event.Recorder{}
	prompt := &planPromptRec{d: interaction.Approve}
	if _, _, err := planTestRun(t, off, prompt); err != nil {
		t.Fatal(err)
	}
	for _, e := range off.Events() {
		if _, ok := e.(event.PlanShown); ok {
			t.Fatal("PlanShown emitted to a sink that did not ask for it")
		}
		if _, ok := e.(event.ConfirmRequired); ok {
			t.Fatal("ConfirmRequired emitted to a sink that did not ask for it")
		}
	}

	// capability on: exactly one PlanShown and one ConfirmRequired per plan.
	on := &planCapSink{Recorder: &event.Recorder{}, wants: true}
	prompt = &planPromptRec{d: interaction.Approve}
	if _, _, err := planTestRun(t, on, prompt); err != nil {
		t.Fatal(err)
	}
	shown, required := 0, 0
	var got event.Plan
	var question interaction.Question
	for _, e := range on.Events() {
		switch v := e.(type) {
		case event.PlanShown:
			shown++
			got = v.Plan
		case event.ConfirmRequired:
			required++
			question = v.Question
		}
	}
	if shown != 1 || required != 1 {
		t.Fatalf("PlanShown=%d ConfirmRequired=%d", shown, required)
	}
	if len(prompt.summaries) == 0 || len(prompt.details) == 0 {
		t.Fatal("the confirmer was never asked")
	}
	if got.Summary != prompt.summaries[0] {
		t.Fatalf("summary %q want %q", got.Summary, prompt.summaries[0])
	}
	if got.Preview != prompt.details[0] {
		t.Fatalf("preview %q want %q", got.Preview, prompt.details[0])
	}
	if question.Detail != prompt.details[0] || question.Title != prompt.summaries[0] {
		t.Fatalf("ConfirmRequired question %+v does not carry the prompt bytes", question)
	}
	if strings.Join(got.Steps, ",") != "write docs" || strings.Join(got.Files, ",") != "docs/a.md" ||
		strings.Join(got.Commands, ",") != "go test ./..." || strings.Join(got.MCPTools, ",") != "srv:write" {
		t.Fatalf("plan fields %+v", got)
	}
}

func TestTerminalSinkDoesNotWantPlanEvents(t *testing.T) {
	sink := ui.NewEventSink(ui.EventSinkOptions{})
	if sink.WantsPlanEvents() {
		t.Fatal("the terminal sink must never want PlanShown")
	}
}
