package interaction

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type planTransport struct{ asked int }

func (p *planTransport) Ask(context.Context, Question) (Answer, error) {
	p.asked++
	return Answer{Choice: ChoiceReject}, nil
}

func testCard() PlanCard {
	return PlanCard{Title: "A to-do page", Steps: []PlanStep{{"Server", "Go"}, {"Page", ""}}, Why: "It is small.", NeedsNetwork: true, Because: BecauseNewProject}
}

// Only the user says yes to a plan: not --yes, not the page's all_safe mode, and
// not a yes for all.
func TestShowPlanIsNeverAutoAnswered(t *testing.T) {
	q := ShowPlanQuestion(testCard())
	yes := func() bool { return true }
	tr := &planTransport{}
	for _, p := range []*Policy{NewPolicy(yes, tr), NewApprovalModePolicy(true, tr)} {
		p.markApproved(ShowPlan)
		if a, err := p.Ask(context.Background(), q); err != nil || a.Choice != ChoiceReject {
			t.Errorf("%+v, %v", a, err)
		}
	}
	if tr.asked != 2 {
		t.Errorf("asked %d times", tr.asked)
	}
	if a, _ := NewNonInteractive(true).Ask(context.Background(), q); a.Choice != ChoiceReject {
		t.Errorf("--yes: %+v", a)
	}
}

func TestShowPlanQuestion(t *testing.T) {
	q := ShowPlanQuestion(testCard())
	want := "A to-do page\n\n1. Server\n   Go\n2. Page\n\nIt is small.\n\nIt needs the network. Konsolai still asks before a command gets it.\n\nAuto asks because this is a new project."
	if q.Detail != want {
		t.Errorf("detail:\n%s", q.Detail)
	}
	var labels []string
	for _, c := range q.Choices {
		labels = append(labels, string(c)+" "+q.Label(c))
	}
	if got := strings.Join(labels, ", "); got != "approve Build it, change Change something, reject Stop" || q.Default != ChoiceReject {
		t.Errorf("choices %s, default %s", got, q.Default)
	}
	if ConfirmActionQuestion("t", "").Label(ChoiceApprove) != "Yes" {
		t.Error("another question has the words of a plan")
	}
	if _, err := q.ValidateText(ChoiceChange, " "); err == nil {
		t.Error("a change without a text")
	}
	if text, err := q.ValidateText(ChoiceChange, strings.Repeat("a", ChangeTextMax+1)); err != nil || len(text) != ChangeTextMax {
		t.Errorf("%d characters, %v", len(text), err)
	}
	if _, err := q.ValidateText(ChoiceApprove, "text"); err == nil {
		t.Error("a yes with a text")
	}
	b, _ := json.Marshal(q.Plan)
	if got := string(b); got != `{"title":"A to-do page","steps":[{"what":"Server","how":"Go"},{"what":"Page","how":""}],"why":"It is small.","needs_network":true,"because":"this is a new project"}` {
		t.Errorf("wire %s", got)
	}
}
