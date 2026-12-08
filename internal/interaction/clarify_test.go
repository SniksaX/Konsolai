package interaction

import (
	"context"
	"strings"
	"testing"
)

// TestClarifyTextOnlyForSomethingElse: typed text is accepted only for a
// Clarify question's option_4, trimmed and capped; any other kind or option
// with text is refused, and option_4 needs a non-empty text.
func TestClarifyTextOnlyForSomethingElse(t *testing.T) {
	clarify := ClarifyQuestion("Which format?", []string{"YAML", "TOML", "JSON"})
	if got, err := clarify.ValidateText(ChoiceOption4, "  INI files  "); err != nil || got != "INI files" {
		t.Fatalf("option_4 text %q err=%v", got, err)
	}
	long := strings.Repeat("é", ClarifyTextMax+50)
	if got, err := clarify.ValidateText(ChoiceOption4, long); err != nil || len([]rune(got)) != ClarifyTextMax {
		t.Fatalf("capped text has %d characters err=%v", len([]rune(got)), err)
	}
	for _, empty := range []string{"", "   "} {
		if _, err := clarify.ValidateText(ChoiceOption4, empty); err == nil {
			t.Fatalf("empty text %q accepted for option_4", empty)
		}
	}
	for _, c := range []Choice{ChoiceOption1, ChoiceOption2, ChoiceOption3, ChoiceSkip} {
		if _, err := clarify.ValidateText(c, "text"); err == nil {
			t.Fatalf("text accepted with %s", c)
		}
		if got, err := clarify.ValidateText(c, ""); err != nil || got != "" {
			t.Fatalf("%s without text refused: %v", c, err)
		}
	}
	plan := PlanApprovalQuestion("plan", "preview")
	if _, err := plan.ValidateText(ChoiceApprove, "text"); err == nil {
		t.Fatal("text accepted on a plan question")
	}
	if got, err := plan.ValidateText(ChoiceApprove, ""); err != nil || got != "" {
		t.Fatalf("a plan answer without text refused: %v", err)
	}
}

// TestClarifyIsNeverAutoAnswered: --yes, approve-all and the page's all_safe
// never pick an option. Without a user the question is skipped.
func TestClarifyIsNeverAutoAnswered(t *testing.T) {
	q := ClarifyQuestion("Which format?", []string{"YAML", "TOML", "JSON"})
	ctx := context.Background()
	for _, yes := range []bool{true, false} {
		ans, err := NewNonInteractive(yes).Ask(ctx, q)
		if err != nil || ans.Choice != ChoiceSkip || ans.Cancelled {
			t.Fatalf("non-interactive yes=%v answered %+v err=%v, want skip", yes, ans, err)
		}
	}
	asked := 0
	transport := transportFunc(func(context.Context, Question) (Answer, error) {
		asked++
		return Answer{Choice: ChoiceOption2}, nil
	})
	if ans, _ := NewPolicy(func() bool { return true }, transport).Ask(ctx, q); ans.Choice != ChoiceOption2 {
		t.Fatalf("approve-all answered the clarify question: %+v", ans)
	}
	if ans, _ := NewApprovalModePolicy(true, transport).Ask(ctx, q); ans.Choice != ChoiceOption2 {
		t.Fatalf("all_safe answered the clarify question: %+v", ans)
	}
	if asked != 2 {
		t.Fatalf("the user was asked %d times, want 2", asked)
	}
	if ans, _ := NewPolicy(nil, nil).Ask(ctx, q); ans.Choice != ChoiceSkip {
		t.Fatalf("no transport answered %+v, want skip", ans)
	}
}

type transportFunc func(context.Context, Question) (Answer, error)

func (f transportFunc) Ask(ctx context.Context, q Question) (Answer, error) { return f(ctx, q) }
