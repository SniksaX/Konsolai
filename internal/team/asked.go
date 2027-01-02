package team

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// maxAsked and maxAskedText bound what is kept of the words of the user.
const (
	maxAsked     = 12
	maxAskedText = 3000
)

// asks keeps what the user wrote. The first text stays, as it says what the job is, and the
// newest ones. It runs with mu held.
func (s *State) asks(text string) {
	text = strings.TrimSpace(text)
	if text == "" || slices.Contains(s.Asked, text) || len(s.Asked) > 0 && len(strings.Fields(text)) < 3 {
		return // "continue" asks for nothing new
	}
	s.Asked = append(s.Asked, short(redact.String(text), maxAskedText))
	if len(s.Asked) > maxAsked {
		s.Asked = slices.Delete(s.Asked, 1, 2)
	}
}

// compare asks the lead to hold the result against all that the user asked for, once
// nothing is open any more. Else it is "". A talk can be long, and what was asked at its
// start is then out of sight.
func (t *Team) compare() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.st.Tasks) == 0 || slices.ContainsFunc(t.st.Tasks, func(k *Task) bool { return k.Status != Joined && !k.Status.ended() }) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nNothing is open any more. Before you end, go through all that the user asked for, one point after the other, and look in the files whether it is there:\n")
	if t.st.Card.Words != "" && !slices.Contains(t.st.Asked, t.st.Card.Words) {
		fmt.Fprintf(&b, "- %s\n", short(t.st.Card.Words, maxAskedText))
	}
	for _, said := range t.st.Asked {
		fmt.Fprintf(&b, "- %s\n", said)
	}
	b.WriteString("What is missing, do it or give it as a task. What cannot be done, say it in your report, in plain words. Never leave a point out in silence.")
	return b.String()
}
