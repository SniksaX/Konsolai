package agent

import (
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// The step-limit nudge (Group 3c/6b) is an internal instruction to the model,
// never the user's words: it may reach the provider as the historical user-role
// message (the frozen Batch-2 recording pins those bytes) but the stored
// transcript must carry it as a SYSTEM note, and it must not count as a user
// message there.
func TestStepLimitNoteIsAStoredSystemNote(t *testing.T) {
	rec := &collectRec{}
	_, rep, runErr := setupCfg(t, []llm.Message{
		assistant(call("r1", "read_file", `{"path":"missing.txt"}`)),
		{Role: llm.RoleAssistant, Content: "step limit summary"},
	}, stubConfirm{d: interaction.Approve}, Config{
		MaxSteps: 1, Intent: "act", Recorder: rec,
	})
	if !errors.Is(runErr, ErrMaxSteps) {
		t.Fatalf("run error %v, want ErrMaxSteps", runErr)
	}

	// The model request keeps the historical user-role note (frozen provider
	// bytes), so the recorded Batch-2 transcript stays byte-identical.
	sawProviderUserNote := false
	for _, messages := range rep.reqs {
		for _, message := range messages {
			if message.Role == llm.RoleUser && message.Content == MaxStepsNote {
				sawProviderUserNote = true
			}
		}
	}
	if !sawProviderUserNote {
		t.Fatalf("the provider request lost the historical user-role step-limit note")
	}

	// The stored transcript has the note once, as a system message.
	noteRoles := 0
	userNotes := 0
	userMessages := 0
	for _, message := range rec.msgs {
		if message.Content == MaxStepsNote {
			noteRoles++
			if message.Role == llm.RoleSystem {
				continue
			}
			if message.Role == llm.RoleUser {
				userNotes++
			}
		}
		if message.Role == llm.RoleUser {
			userMessages++
		}
	}
	if userNotes != 0 {
		t.Fatalf("the step-limit note was stored as a user message")
	}
	if noteRoles != 1 {
		t.Fatalf("%d stored step-limit notes, want exactly one: %+v", noteRoles, rec.msgs)
	}
	if userMessages != 1 {
		t.Fatalf("%d stored user messages, want only the real user message: %+v", userMessages, rec.msgs)
	}
}
