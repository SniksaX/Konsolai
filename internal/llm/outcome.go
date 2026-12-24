package llm

import "strings"

// outcomePrefix starts the system message that says what became of a turn's
// changes. It is the one system message that a saved or shortened history
// keeps: without it a later turn believes that dropped changes exist.
const outcomePrefix = "Changes of this turn: "

// Outcome is the message with this text.
func Outcome(text string) Message {
	return Message{Role: RoleSystem, Content: outcomePrefix + text}
}

// IsOutcome recognises a message of Outcome.
func IsOutcome(m Message) bool {
	return m.Role == RoleSystem && strings.HasPrefix(m.Content, outcomePrefix)
}
