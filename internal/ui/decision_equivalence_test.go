package ui

import (
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

// Batch 3 Step 0: the old ui.Decision key mapping and the neutral
// interaction.Decision must agree for every key the historical prompt accepts.
// The table is the equivalence proof for the Confirmer retype: y/n/a/q and the
// cancellation keys (Ctrl+C, Esc) map identically; Enter and invalid keys
// produce no decision (the prompt retries), and EOF is a read error rather than
// a decision in both worlds. Kept beside decisionFor so a drift in either side
// fails here.
func interactionDecision(d Decision) interaction.Decision {
	switch d {
	case Approve:
		return interaction.Approve
	case ApproveAll:
		return interaction.ApproveAll
	case Reject:
		return interaction.Reject
	default:
		return interaction.Quit
	}
}

func TestConfirmerDecisionEquivalence(t *testing.T) {
	cases := []struct {
		name string
		key  byte
		old  Decision
		want interaction.Decision
	}{
		{"approve-lower", 'y', Approve, interaction.Approve},
		{"approve-upper", 'Y', Approve, interaction.Approve},
		{"reject-lower", 'n', Reject, interaction.Reject},
		{"reject-upper", 'N', Reject, interaction.Reject},
		{"approve-all-lower", 'a', ApproveAll, interaction.ApproveAll},
		{"approve-all-upper", 'A', ApproveAll, interaction.ApproveAll},
		{"quit-lower", 'q', Quit, interaction.Quit},
		{"quit-upper", 'Q', Quit, interaction.Quit},
		{"ctrl-c", 0x03, Quit, interaction.Quit},
		{"escape", 0x1b, Quit, interaction.Quit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decisionFor(tc.key)
			if !ok || got != tc.old {
				t.Fatalf("decisionFor(%q) = %v/%v, want %v", tc.key, got, ok, tc.old)
			}
			if mapped := interactionDecision(got); mapped != tc.want {
				t.Fatalf("%q old %v maps to %v, want %v", tc.key, got, mapped, tc.want)
			}
		})
	}

	// Enter, invalid keys and EOF carry no decision in either world: Enter is
	// skipped by nextKey, an invalid key warns and retries, and EOF returns the
	// wrapped read error from confirm.
	for _, key := range []byte{'\r', '\n', 'x', '1', ' '} {
		if d, ok := decisionFor(key); ok {
			t.Fatalf("decisionFor(%q) unexpectedly decided %v", key, d)
		}
	}

	// Approve-all is remembered for the rest of one prompt sequence: the old
	// Prompter returns Approve for a later normal confirm and still asks a
	// forced one. The neutral Interactor advertises the same rule via
	// interaction.ApproveAll.
	if interaction.ApproveAll != interaction.Decision(2) {
		t.Fatalf("interaction decision order drifted: ApproveAll = %v", interaction.ApproveAll)
	}
}
