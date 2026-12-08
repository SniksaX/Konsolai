package tools

import (
	"encoding/json"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// DescriptionMax is the longest call description kept, in characters.
const DescriptionMax = 80

// descriptionProperty is the optional schema field every built-in tool offers
// (v0.8.3): a short human description of the call, shown instead of the raw
// arguments in the chat and the Trajectory.
const descriptionProperty = `"description":{"type":"string","description":"Short label for this call, e.g. \"Inspect repo layout\" (max 80 chars)."}`

// WithDescription adds the optional description property to a built-in
// tool's JSON schema. MCP tool schemas never get it.
func WithDescription(params string) json.RawMessage {
	const marker = `"properties":{`
	i := strings.Index(params, marker)
	if i < 0 {
		return json.RawMessage(params)
	}
	at := i + len(marker)
	sep := ","
	if strings.HasPrefix(params[at:], "}") {
		sep = ""
	}
	return json.RawMessage(params[:at] + descriptionProperty + sep + params[at:])
}

// Described is embedded in every built-in tool's argument struct so strict
// decoding accepts the optional description and still rejects any other
// unknown field.
type Described struct {
	Description string `json:"description,omitempty"`
}

// CleanDescription is the description as shown and stored: plain text on one
// line, trimmed, capped at DescriptionMax characters and masked like the other
// arguments.
func CleanDescription(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	if r := []rune(s); len(r) > DescriptionMax {
		s = strings.TrimSpace(string(r[:DescriptionMax]))
	}
	return redact.String(s)
}

// DescriptionOf reads the cleaned description from a call's raw arguments,
// or "" when there is none or the arguments do not parse.
func DescriptionOf(rawArgs string) string {
	var d Described
	if err := json.Unmarshal([]byte(rawArgs), &d); err != nil {
		return ""
	}
	return CleanDescription(d.Description)
}
