package team

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// planRule is when the lead shows a small plan first. A wrong guess at the start costs the
// user the whole run.
const planRule = `When the request leaves open what the result is, how much of it there is, or how it should look, call team_plan once before you give out work: two or three short lines with what you will make, such as the pages and what each one shows, and at most three short questions whose answers change the work. Ask nothing that the user said already and nothing small that you can decide well yourself. A clear request or a small change needs no plan.`

// planNote comes with the first agreement when the request was short and no plan was shown.
const planNote = "\nThe request is short. Does it say what the result is and how much of it there is? If not, call team_plan before team_give. If it does, go on."

// shortRequest is how many words leave much open.
const shortRequest = 40

// maxQuestions bounds the questions of one plan.
const maxQuestions = 3

type planQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

func (t *Team) planTool() tools.Tool {
	return tool("team_plan", "Show the user a small plan before the work starts, with one to three questions. At most once for a message of the user. The user clicks an answer, writes another one, or skips.",
		`{"type":"object","properties":{"plan":{"type":"string","description":"Two or three short lines in the language of the user: what you will make."},"questions":{"type":"array","minItems":1,"maxItems":3,"items":{"type":"object","properties":{"question":{"type":"string","description":"One short sentence."},"options":{"type":"array","items":{"type":"string"},"minItems":3,"maxItems":3,"description":"Three short answers that differ, the one that you propose first."}},"required":["question","options"],"additionalProperties":false}}},"required":["plan","questions"],"additionalProperties":false}`,
		func(ctx context.Context, a struct {
			Plan      string         `json:"plan"`
			Questions []planQuestion `json:"questions"`
		}) (string, error) {
			return t.showPlan(ctx, a.Plan, a.Questions)
		})
}

// showPlan asks the questions one after the other. The plan stands above the first one.
func (t *Team) showPlan(ctx context.Context, plan string, questions []planQuestion) (string, error) {
	plan = strings.TrimSpace(plan)
	if plan == "" || len(questions) == 0 || len(questions) > maxQuestions {
		return "", errors.New("write the plan and one to three questions")
	}
	for _, q := range questions {
		if strings.TrimSpace(q.Question) == "" || len(q.Options) != 3 {
			return "", errors.New("each question needs a text and exactly three options")
		}
		for _, o := range q.Options {
			if strings.TrimSpace(o) == "" {
				return "", errors.New("an option is empty")
			}
		}
	}
	t.mu.Lock()
	again := t.planned
	t.planned = true
	t.mu.Unlock()
	if again {
		return "", errors.New("the user saw a plan for this message already. Go on with your best guess")
	}
	if t.o.Ask == nil {
		return "Nobody can answer here. Go on with your best guess, and say in the report what you assumed.", nil
	}
	var b strings.Builder
	for i, q := range questions {
		ask := interaction.ClarifyQuestion(redact.String(strings.TrimSpace(q.Question)), q.Options)
		if i == 0 {
			ask.Detail = redact.String(short(plan, 1000))
		}
		a, err := t.ask(ctx, leadName, ask)
		if err != nil {
			return "", err
		}
		if a.Cancelled {
			t.mu.Lock()
			if t.halt != nil {
				t.halt(context.Canceled) // like Stop
			}
			t.mu.Unlock()
			return "", context.Canceled
		}
		said := ""
		switch a.Choice {
		case interaction.ChoiceOption1:
			said = q.Options[0]
		case interaction.ChoiceOption2:
			said = q.Options[1]
		case interaction.ChoiceOption3:
			said = q.Options[2]
		case interaction.ChoiceOption4:
			said = strings.TrimSpace(a.Text)
		}
		if said == "" {
			fmt.Fprintf(&b, "- %s The user gave no answer: take your best guess and name it in the report.\n", q.Question)
			continue
		}
		fmt.Fprintf(&b, "- %s %s\n", q.Question, said)
	}
	said := "The user saw your plan and answered:\n" + b.String()
	return said + "Work by these answers.", t.change(func(s *State) { s.asks("The plan: " + plan + "\n" + b.String()) })
}

// planOpen says that the first agreement came for a short request without a plan.
func (t *Team) planOpen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	words := len(strings.Fields(t.st.Card.Words))
	for _, said := range t.st.Asked {
		words += len(strings.Fields(said))
	}
	return !t.planned && t.o.Ask != nil && len(t.st.Tasks) == 0 && t.st.Agreement.Version == 1 && words < shortRequest
}
