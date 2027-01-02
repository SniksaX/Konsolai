package turn

import (
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// A summary is no text of the user, so it says nothing about the language.
func TestSaidBefore(t *testing.T) {
	talk := []llm.Message{
		{Role: llm.RoleUser, Content: "Summary of earlier conversation: the page is there."},
		{Role: llm.RoleUser, Content: "Fais le pied de page."}, {Role: llm.RoleAssistant, Content: "Done."}, {Role: llm.RoleUser, Content: "continue"},
	}
	if got := strings.Join(saidBefore(t.Context(), nil, "", talk), "|"); got != "Fais le pied de page.|continue" {
		t.Errorf("the user said %q", got)
	}
}
