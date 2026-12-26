package llm

import (
	"fmt"
	"strings"
	"unicode"
)

// NotServedError says that the server does not serve the configured model id.
type NotServedError struct {
	// Entry is the model's name in the settings, or "".
	Entry    string
	Model    string
	Endpoint string
	Served   []string
}

func (e *NotServedError) Error() string {
	return fmt.Sprintf("llm: model %q is not served at %s; server serves: %s", e.Model, e.Endpoint, servedIDList(e.Served))
}

// maxOfferedID is the longest id that is offered as the right one.
const maxOfferedID = 256

// Only is the one model that the server offers, or "" when it offers several.
// The name comes from the server, so one that cannot be shown as it is counts
// as none.
func (e *NotServedError) Only() string {
	if e == nil || e.Entry == "" || len(e.Served) != 1 {
		return ""
	}
	id := e.Served[0]
	if id == "" || len(id) > maxOfferedID || id != strings.TrimSpace(id) || strings.ContainsFunc(id, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	return id
}
