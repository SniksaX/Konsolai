package memory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestRedactedMessageKeepsToolArgumentsValidJSON: storing a message masks a
// secret inside tool-call arguments and leaves them valid JSON, whatever the
// text around the secret looks like.
func TestRedactedMessageKeepsToolArgumentsValidJSON(t *testing.T) {
	secret := "Zq8vL2xTn4RkB7wY"
	for _, args := range []string{
		`{"note": "password: ` + secret + `", "x": 1}`,
		`{"note":"token=` + secret + `","list":["a","b"]}`,
		`{"a":"-----BEGIN PRIVATE KEY-----\nabc","b":"-----END PRIVATE KEY-----","c":1}`,
		`{"cmd":"curl -H 'Authorization: Bearer ` + secret + `' https://example.test","n":2}`,
		`[{"k":"api_key=` + secret + `"},"plain"]`,
	} {
		got := redactMessage(llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "t", Arguments: args}},
		}}).ToolCalls[0].Function.Arguments
		if !json.Valid([]byte(got)) {
			t.Errorf("arguments are not valid JSON:\n  in:  %s\n  out: %s", args, got)
		}
		if strings.Contains(got, secret) {
			t.Errorf("the secret survived: %s", got)
		}
	}
}
