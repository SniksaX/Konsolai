package interaction

import (
	"fmt"
	"strings"
)

// PlanCard is the plan of a ShowPlan question. Its texts are already safe to
// show: hidden characters in them are marked.
type PlanCard struct {
	Title string     `json:"title"`
	Steps []PlanStep `json:"steps"`
	// Why says in one sentence why it is done like this.
	Why          string `json:"why"`
	NeedsNetwork bool   `json:"needs_network"`
	// Because says why it is asked, when the model did not choose to: one of the
	// constants below, or "".
	Because string `json:"because"`
}

// PlanStep is one step: what is built, and with what.
type PlanStep struct {
	What string `json:"what"`
	How  string `json:"how"`
}

// The values of PlanCard.Because.
const (
	BecauseNewProject = "this is a new project"
	BecausePlanBefore = "the plan of the turn before"
)

// ShowPlanQuestion asks whether the user agrees with a plan before the first
// change. It is NEVER auto-answerable, and a yes allows no action.
func ShowPlanQuestion(p PlanCard) Question {
	return Question{Kind: ShowPlan, Title: "Build it like this?", Detail: p.text(), Plan: &p,
		Choices: []Choice{ChoiceApprove, ChoiceChange, ChoiceReject}, Default: ChoiceReject}
}

// NetworkNote is what a plan says that needs the network, or "".
func (p PlanCard) NetworkNote() string {
	if !p.NeedsNetwork {
		return ""
	}
	return "It needs the network. Konsolai still asks before a command gets it."
}

// Reason is Because as a sentence, or "".
func (p PlanCard) Reason() string {
	switch p.Because {
	case BecauseNewProject:
		return "Auto asks because this is a new project."
	case BecausePlanBefore:
		return "This is the plan of the turn before."
	}
	return ""
}

func (p PlanCard) text() string {
	var b strings.Builder
	b.WriteString(p.Title + "\n\n")
	for i, s := range p.Steps {
		fmt.Fprintf(&b, "%d. %s\n", i+1, s.What)
		if s.How != "" {
			b.WriteString("   " + s.How + "\n")
		}
	}
	for _, line := range []string{p.Why, p.NetworkNote(), p.Reason()} {
		if line != "" {
			b.WriteString("\n" + line + "\n")
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// Label is the label of one offered choice. Some questions have words of their
// own.
func (q Question) Label(c Choice) string {
	if q.Kind == ShowPlan {
		switch c {
		case ChoiceApprove:
			return "Build it"
		case ChoiceReject:
			return "Stop"
		}
	}
	if q.Kind == StartTeams {
		return q.Teams.label(c)
	}
	if q.Kind == StartApp {
		switch c {
		case ChoiceApprove:
			return "Start it"
		case ChoiceReject:
			return "Do not start"
		}
	}
	return c.Label()
}
