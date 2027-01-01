package team

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// The lead lets the workers start together, unless one needs the real files of another.
func TestLeadStartsWorkersTogether(t *testing.T) {
	for name, project := range map[string]bool{"files": true, "words": false} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, sample, map[string][]step{leadName: {func(asked) llm.Message { return llm.Message{Role: llm.RoleAssistant, Content: "Nothing to do."} }}})
			if !project {
				b.opts.Project = ""
			}
			b.run(pageCard(Member{Title: "a", May: MayRead, Model: "test"}))
			text := b.model.calls(leadName)[0].Messages[0].Content
			for _, want := range []string{"Workers start together", "in needs only when this one must read", "What the user says about the order counts first"} {
				if !strings.Contains(text, want) {
					t.Errorf("the lead is not told %q", want)
				}
			}
		})
	}
	for _, tool := range (&Team{}).leadTools(Card{Fixed: true}) {
		if spec := tool.Spec(); spec.Function.Name == "team_give" && !strings.Contains(string(spec.Function.Parameters), "then both start at once") {
			t.Error("team_give does not say when to leave out needs")
		}
	}
}

// The lead and a worker that changes files are told how a page looks, and the worker to
// write file by file.
func TestHowFilesAreWritten(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), joins("true")},
		"a":      {func(asked) llm.Message { return llm.Message{Role: llm.RoleAssistant, Content: "Done."} }},
	})
	b.run(pageCard(Member{Title: "a", May: MayChange, Model: "test"}))
	for _, who := range []string{leadName, "a"} {
		calls := b.model.calls(who)
		if len(calls) == 0 {
			t.Fatalf("%s was not asked", who)
		}
		if !strings.Contains(calls[0].Messages[0].Content, pageRules) {
			t.Errorf("%s is not told how a page looks", who)
		}
		if who != leadName && !strings.Contains(calls[0].Messages[0].Content, stepRules) {
			t.Errorf("%s is not told to work in small steps", who)
		}
	}
}
