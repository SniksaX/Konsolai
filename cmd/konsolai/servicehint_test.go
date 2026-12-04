package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
)

type hintTestConfirmer struct{}

func (hintTestConfirmer) Confirm(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}

func (hintTestConfirmer) ConfirmForced(string, string) (interaction.Decision, string, error) {
	return interaction.Approve, "", nil
}

// TestServiceHintPrompt pins the B6 one-shot prompt and its r/c/s mapping.
func TestServiceHintPrompt(t *testing.T) {
	cases := []struct {
		answer string
		want   agent.ServiceHintDecision
	}{
		{"r\n", agent.ServiceHintRetry},
		{"retry\n", agent.ServiceHintRetry},
		{"s\n", agent.ServiceHintStop},
		{"stop\n", agent.ServiceHintStop},
		{"c\n", agent.ServiceHintContinue},
		{"\n", agent.ServiceHintContinue},
	}
	for _, tc := range cases {
		var out bytes.Buffer
		c := &serviceHintConfirmer{
			Confirmer: hintTestConfirmer{}, tty: true,
			in: strings.NewReader(tc.answer), out: &out,
		}
		got, err := c.ConfirmServiceHint("go test ./...", "127.0.0.1:5432")
		if err != nil || got != tc.want {
			t.Fatalf("answer %q: %v err=%v, want %v", tc.answer, got, err, tc.want)
		}
		text := out.String()
		for _, want := range []string{
			"go test ./...", "127.0.0.1:5432", "Start it and retry / Continue without this check / Stop", "[r/c/s]",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("prompt %q misses %q", text, want)
			}
		}
	}

	// A non-interactive run keeps the plain failure path without reading.
	var out bytes.Buffer
	c := &serviceHintConfirmer{Confirmer: hintTestConfirmer{}, tty: false, in: strings.NewReader("r\n"), out: &out}
	if got, err := c.ConfirmServiceHint("go test", "localhost:5432"); err != nil || got != agent.ServiceHintContinue {
		t.Fatalf("non-interactive hint %v err=%v, want continue", got, err)
	}
	if out.Len() != 0 {
		t.Fatalf("non-interactive hint printed %q", out.String())
	}
}
