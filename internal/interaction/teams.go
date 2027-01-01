package interaction

import (
	"fmt"
	"strings"
)

// TeamsPlan is what a general lead wants to start. Its texts have no hidden characters.
type TeamsPlan struct {
	Parts []TeamsPart `json:"parts"`
	// Teams is the most that the teams can use together, and Lead what the general lead
	// itself can use for this answer, in dollars.
	Teams float64 `json:"teams"`
	Lead  float64 `json:"lead"`
	// Back says that one team works already, and gets a new message.
	Back bool `json:"back,omitempty"`
}

// TeamsPart is one team of the plan.
type TeamsPart struct {
	Team    string `json:"team"`
	Message string `json:"message"`
	// After are the teams whose files must be kept before this one starts.
	After []string `json:"after,omitempty"`
	// Money is the most that this run can use.
	Money float64 `json:"money"`
}

// StartTeamsQuestion asks for the one yes before a general lead starts anything. It is
// NEVER auto-answerable.
func StartTeamsQuestion(p TeamsPlan) Question {
	title := fmt.Sprintf("Start %d teams?", len(p.Parts))
	if len(p.Parts) == 1 {
		title = "Start " + p.Parts[0].Team + "?"
	}
	choices := []Choice{ChoiceApprove, ChoiceChange, ChoiceReject}
	if p.Back {
		title, choices = "Send "+p.Parts[0].Team+" back with this message?", []Choice{ChoiceApprove, ChoiceReject}
	}
	return Question{Kind: StartTeams, Title: title, Detail: p.text(), Teams: &p, Choices: choices, Default: ChoiceReject}
}

func (p *TeamsPlan) label(c Choice) string {
	switch {
	case p == nil:
	case c == ChoiceApprove && p.Back:
		return "Send it"
	case c == ChoiceApprove:
		return "Start"
	case c == ChoiceReject && p.Back:
		return "Don't send"
	case c == ChoiceReject:
		return "Don't start"
	}
	return c.Label()
}

// Cost is the limit in one sentence.
func (p TeamsPlan) Cost() string {
	who := "The teams"
	if len(p.Parts) == 1 {
		who = "The team"
	}
	return fmt.Sprintf("%s can use at most $%.2f, and the general lead at most $%.2f for this answer.", who, p.Teams, p.Lead)
}

func (p TeamsPlan) text() string {
	var b strings.Builder
	for _, one := range p.Parts {
		b.WriteString(one.Team)
		if len(one.After) > 0 {
			b.WriteString(", after the files of " + strings.Join(one.After, " and ") + " were kept")
		}
		b.WriteString(":\n" + one.Message + "\n\n")
	}
	b.WriteString(p.Cost())
	return b.String()
}
