package team

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// Gone is a worker that is not in the team any more. The user still sees what it did.
type Gone struct {
	Member
	// Why is what the lead said, or "".
	Why string `json:"why,omitempty"`
}

// retireRule is for a lead that may change the team.
func retireRule(c Card) string {
	if c.Fixed || len(c.Workers) < 2 {
		return ""
	}
	return "\nWhen this job does not need one of the workers, take it out with team_retire and say why in one short sentence. Do not give it work only to keep it busy."
}

// Retire takes a worker out of the team for this run. The card of the user keeps it, and
// what it made stays. It gives nobody more than before, so it asks nobody.
func (t *Team) Retire(worker, why string) (string, error) {
	t.mu.Lock()
	card := t.st.Card
	t.mu.Unlock()
	if card.Fixed {
		return "", errors.New("the user does not want this card changed")
	}
	if _, there := card.member(worker); !there || worker == leadName {
		return "", fmt.Errorf("%s is no worker of the team", worker)
	}
	if len(card.Workers) == 1 {
		return "", fmt.Errorf("%s is the only worker. Leave it, it costs nothing without a task", worker)
	}
	var open string
	err := t.change(func(s *State) {
		for _, k := range s.Tasks {
			if k.Worker == worker && k.Status != Joined && !k.Status.ended() {
				open = k.ID
				return
			}
		}
		next := s.Card
		next.Workers = slices.DeleteFunc(slices.Clone(next.Workers), func(m Member) bool { return m.Name == worker })
		s.leave(next, clip(sandbox.Visible(redact.String(strings.TrimSpace(why))), boardText))
		s.Card = next
	})
	if open != "" {
		return "", fmt.Errorf("%s still has the task %s. Join it or stop it first", worker, open)
	}
	if err != nil {
		return "", err
	}
	return worker + " is not in the team any more. What it made stays. The team: " + t.who(), nil
}

// leave remembers who is not in the next card. It runs with mu held, before the card is
// the one of the run.
func (s *State) leave(next Card, why string) {
	for _, m := range s.Card.Workers {
		if _, there := next.member(m.Name); !there {
			s.Gone = append(slices.DeleteFunc(s.Gone, func(g Gone) bool { return g.Name == m.Name }), Gone{m, why})
		}
	}
	s.Gone = slices.DeleteFunc(s.Gone, func(g Gone) bool { _, back := next.member(g.Name); return back })
}
