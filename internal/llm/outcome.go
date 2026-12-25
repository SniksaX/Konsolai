package llm

import "strings"

// outcomePrefix starts the system message that says what became of a turn's
// changes. A saved or shortened history keeps it, but no other system message
// except an AppNote: without it a later turn believes that dropped changes exist.
const outcomePrefix = "Changes of this turn: "

// Outcome is the message with this text.
func Outcome(text string) Message {
	return Message{Role: RoleSystem, Content: outcomePrefix + text}
}

// appPrefix starts the system message about an app that Konsolai started or did
// not start while the model did not see it. A history keeps it like an outcome.
const appPrefix = "App of this project: "

// AppNote is the message with this text.
func AppNote(text string) Message {
	return Message{Role: RoleSystem, Content: appPrefix + text}
}

// IsOutcome recognises a message of Outcome or AppNote.
func IsOutcome(m Message) bool {
	return m.Role == RoleSystem && (strings.HasPrefix(m.Content, outcomePrefix) || strings.HasPrefix(m.Content, appPrefix))
}
