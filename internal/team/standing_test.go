package team

import (
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// The words say who does what, what is done, what waits and what went wrong.
func TestStanding(t *testing.T) {
	now := time.Now()
	b := Board{Line: Line{State: RunWorks}, Members: []BoardMember{{Name: "lead", Title: "The lead"}, {Name: "ada", Title: "Ada"}},
		Tasks: []BoardTask{{ID: "look", Title: "Research", Worker: "ada", Status: Joined},
			{ID: "page", Title: "The page", Worker: "ada", Status: Working, Spans: []Span{{From: now.Add(-4 * time.Minute)}}},
			{ID: "words", Title: "The words", Worker: "bob", Status: Waiting, Needs: []string{"look", "page"}},
			{ID: "old", Title: "The old page", Worker: "ada", Status: Stopped, Why: "the lead stopped it"}}}
	got := b.Standing(now, map[string]string{"ada": "Write the header"}, []string{"index.html"})
	for _, want := range []string{"Works now:\n- Ada: The page, for 4 minutes, last step: Write the header", "Done:\n- Ada: Research", "- bob: The words, after: The page", "The old page (the lead stopped it)", `"index.html"`} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in:\n%s", want, got)
		}
	}
	if got := (Board{Line: Line{State: RunWorks}}).Standing(now, map[string]string{"lead": "Make the plan"}, nil); !strings.Contains(got, "The lead itself is at work, last step: Make the plan") {
		t.Errorf("%s", got)
	}
}

func TestLastStep(t *testing.T) {
	call := func(name, args string) llm.Message {
		return llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{Function: llm.FunctionCall{Name: name, Arguments: args}}}}
	}
	for want, m := range map[string]llm.Message{"Read the docs": call("read_file", `{"path":"a","description":" Read\nthe docs "}`), "write_file a.html": call("write_file", `{"path":"a.html"}`), "finish": call("finish", `{`)} {
		if got := lastStep([]llm.Message{call("x", "{}"), m, {Role: llm.RoleTool, Content: "ok"}}); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
