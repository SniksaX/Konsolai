package team

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// builderRole is the job of a builder. It is always the same text: the lead can have
// read what strangers wrote, and the card keeps what stands in it.
const builderRole = "Builds what the lead asks for and designs its pages: code, pages and other files. Runs it and repairs what fails."

// builderRules are for a lead without a worker that changes files, which can ask for one.
const builderRules = `
Nobody in this team may change files yet. When the job makes more than one small file, such as an app, a page or code, call team_builder before you give the first task: it asks the user for a worker that builds. After a yes, give it the files to build. After a no, write them yourself. A single small file you write yourself, without asking.`

// aloneRules are for a lead without such a worker that cannot ask.
const aloneRules = `
Nobody in this team may change files, so you write all files yourself. ` + stepRules

// builds reports whether a worker of the card changes files.
func (t *Team) builds(c Card) bool {
	return slices.ContainsFunc(c.Workers, func(w Member) bool { return w.changes(t.o.Reach) })
}

// canAskBuilder reports whether the lead may ask for a worker that changes files.
func (t *Team) canAskBuilder(c Card) bool {
	return t.o.Project != "" && t.o.Ask != nil && !t.o.NoBuilder && !c.Fixed && !t.builds(c)
}

// fileRules say who writes the files when no worker of the card does.
func (t *Team) fileRules(c Card) string {
	switch {
	case t.o.Project == "" || t.builds(c):
		return ""
	case t.canAskBuilder(c):
		return builderRules
	}
	return aloneRules
}

func (t *Team) builderTool() tools.Tool {
	return tool("team_builder", "Ask the user to add a worker that changes files. Only for a team that has none.", `{"type":"object","properties":{},"additionalProperties":false}`,
		func(ctx context.Context, _ struct{}) (string, error) { return t.addBuilder(ctx) })
}

// newBuilder is a worker that changes files in its own copy, on the model of the lead.
func newBuilder(c Card) Member {
	m := Member{Role: builderRole, Model: c.Lead.Model, Effort: c.Lead.Effort, May: MayChange}
	for n := 1; ; n++ {
		m.Name, m.Title = "builder", "Builder"
		if n > 1 {
			m.Name, m.Title = fmt.Sprintf("builder-%d", n), fmt.Sprintf("Builder %d", n)
		}
		if !slices.ContainsFunc(c.Workers, func(w Member) bool { return w.Name == m.Name || strings.EqualFold(strings.TrimSpace(w.Title), m.Title) }) {
			return m
		}
	}
}

// WithWorker is the card with one worker more, and with room for it.
func (c Card) WithWorker(m Member) Card {
	c.Workers = append(slices.Clone(c.Workers), m)
	c.Limits.Workers = max(c.Limits.Workers, len(c.Workers))
	return c
}

// addBuilder asks the user for a worker that changes files and takes it into the team.
// Without a yes the card stays as it is.
func (t *Team) addBuilder(ctx context.Context) (string, error) {
	t.mu.Lock()
	card, refused := t.st.Card, t.noBuilder
	t.mu.Unlock()
	const alone = "Do not ask again. Write the files yourself."
	if refused {
		return "The user said no to a worker that builds. " + alone, nil
	}
	if !t.canAskBuilder(card) {
		return "", errors.New("the team has a worker that changes files already, or the user does not want this card changed")
	}
	m := newBuilder(card)
	next := card.WithWorker(m)
	if err := errors.Join(next.Check(t.o.known()), t.checkMembers(next)); err != nil {
		return "", fmt.Errorf("%w. Write the files yourself", err)
	}
	lines := []string{
		"It builds in a sealed copy of its own. Nothing reaches your project before your yes.",
		"It works with " + m.Model + ", the model of the lead.",
	}
	if t.o.Tools.Look {
		lines = append(lines, "It opens the pages that it makes in a browser in the sandbox, and you see them too.")
	}
	if next.Limits.Workers > card.Limits.Workers {
		lines = append(lines, fmt.Sprintf("The team may then have %d workers, not %d.", next.Limits.Workers, card.Limits.Workers))
	}
	if t.o.Builder != nil {
		lines = append(lines, "It stays in the team. You can change it in the team card.")
	} else {
		lines = append(lines, "It is there for this run only.")
	}
	lines = append(lines, "With a no, the lead writes the files itself.")
	title := fmt.Sprintf("The team %s has no worker that may change files. Add a builder?", card.Shown())
	a, err := t.ask(ctx, leadName, interaction.HostCommandQuestion(title, strings.Join(lines, "\n")))
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil || a.Cancelled || a.Choice != interaction.ChoiceApprove {
		t.mu.Lock()
		t.noBuilder = true
		t.mu.Unlock()
		if err != nil || a.Cancelled {
			return "Nobody answered. " + alone, nil // only a real no counts for the conversation
		}
		if t.o.Builder != nil {
			t.o.Builder(nil)
		}
		return "The user said no. " + alone, nil
	}
	// The user can have raised the money while the question stood there.
	if err := t.change(func(s *State) { s.Card = s.Card.WithWorker(m) }); err != nil {
		return "", err
	}
	if t.o.Builder != nil {
		t.o.Builder(&m)
	}
	return m.Name + " is in the team now and changes files. The team: " + t.who(), nil
}
