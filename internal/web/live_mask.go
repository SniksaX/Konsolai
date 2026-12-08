package web

import (
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// maskLiveEvent returns the event with the free text a tool or the model
// produced run through the same redaction the stored messages get, so a key a
// command printed or a call carried never reaches the page. File diffs are not
// masked: they show the user's own file. Other events pass unchanged. Model calls are masked where they are built
// (turn.modelCallEvent), so a stored llm_calls row and the live frame agree.
func maskLiveEvent(e event.Event) event.Event {
	switch typed := e.(type) {
	case event.ToolStarted:
		typed.Args = redact.String(typed.Args)
		typed.Summary = redact.String(typed.Summary)
		return typed
	case event.ToolRejected:
		typed.Args = redact.String(typed.Args)
		return typed
	case event.ToolOutput:
		typed.Delta = redact.String(typed.Delta)
		return typed
	}
	return e
}
