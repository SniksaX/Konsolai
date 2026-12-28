package llm

import "strings"

// outcomePrefix starts the system message that says what became of a turn's
// changes. A saved or shortened history keeps it, but no other system message
// except an AppNote or a LookNote: without it a later turn believes that dropped changes exist.
const outcomePrefix = "Changes of this turn: "

// Outcome is the message with this text.
func Outcome(text string) Message {
	return Message{Role: RoleSystem, Content: outcomePrefix + text}
}

// appPrefix starts the system message about an app that Konsolai started or did
// not start while the model did not see it. A history keeps it like an outcome.
const appPrefix = "App of this project: "

// lookPrefix starts the system message that says that Konsolai looked at a page.
// It holds Konsolai's words only, and a history keeps it like an outcome.
const lookPrefix = "Look at the page: "

// LookNote is the message with this text.
func LookNote(text string) Message {
	return Message{Role: RoleSystem, Content: lookPrefix + text}
}

// AppNote is the message with this text.
func AppNote(text string) Message {
	return Message{Role: RoleSystem, Content: appPrefix + text}
}

// IsOutcome recognises a message of Outcome, AppNote or LookNote.
func IsOutcome(m Message) bool {
	return m.Role == RoleSystem && (strings.HasPrefix(m.Content, outcomePrefix) || strings.HasPrefix(m.Content, appPrefix) || strings.HasPrefix(m.Content, lookPrefix))
}
