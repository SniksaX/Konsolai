package scout

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// TestMaskedTranscriptKeepsToolArgumentsValidJSON: a secret inside a string
// value that is followed by more fields must be masked without eating the
// closing quote, so the stored arguments still parse.
func TestMaskedTranscriptKeepsToolArgumentsValidJSON(t *testing.T) {
	secret := "Zq8vL2xTn4RkB7wY"
	cases := []string{
		`{"note": "password: ` + secret + `", "x": 1}`,
		`{"note":"token=` + secret + `","list":["a","b"]}`,
		`{"a":"-----BEGIN PRIVATE KEY-----\nabc","b":"-----END PRIVATE KEY-----","c":1}`,
		`{"cmd":"curl -H 'Authorization: Bearer ` + secret + `' https://example.test","n":2}`,
	}
	for _, args := range cases {
		tr := &transcript{}
		_ = tr.Message(context.Background(), llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{
			{ID: "c1", Type: "function", Function: llm.FunctionCall{Name: "run_shell", Arguments: args}},
		}})
		got := tr.masked()[0].ToolCalls[0].Function.Arguments
		if !json.Valid([]byte(got)) {
			t.Errorf("masked arguments are not valid JSON:\n  in:  %s\n  out: %s", args, got)
		}
		if strings.Contains(got, secret) {
			t.Errorf("the secret survived:\n  out: %s", got)
		}
	}
}
