package main

// WEB-26: the answer-readable predicate and the private-MCP prompt must not
// print a question when the answer stream is not readable.

import (
	"bytes"
	"strings"
	"testing"
)

func TestW26PromptAnswerableRequiresTheEditorOrStdinTTY(t *testing.T) {
	cases := []struct {
		editor, stdinTTY, want bool
	}{
		{true, false, true},
		{false, true, true},
		{true, true, true},
		{false, false, false},
	}
	for _, c := range cases {
		if got := promptAnswerable(c.editor, c.stdinTTY); got != c.want {
			t.Fatalf("promptAnswerable(%v,%v)=%v want %v", c.editor, c.stdinTTY, got, c.want)
		}
	}
}

func TestW26MCPPrivatePromptIsNotShownWhenUnanswerable(t *testing.T) {
	var out bytes.Buffer
	ok, err := confirmMCPPrivate("srv", false, strings.NewReader("y\n"), &out)
	if err != nil || ok {
		t.Fatalf("unanswerable private consent ok=%v err=%v", ok, err)
	}
	if out.Len() != 0 {
		t.Fatalf("an unanswerable private-MCP question was printed: %q", out.String())
	}
	// A readable terminal still asks and only yes allows.
	out.Reset()
	ok, err = confirmMCPPrivate("srv", true, strings.NewReader("y\n"), &out)
	if err != nil || !ok {
		t.Fatalf("readable private consent ok=%v err=%v", ok, err)
	}
	if !strings.Contains(out.String(), "this sends MCP results from srv") {
		t.Fatalf("readable prompt missing: %q", out.String())
	}
}

func TestW26MCPPrivatePromptFunctionSkipsTheQuestionWhenStdinIsNotATerminal(t *testing.T) {
	oldTTY, oldOut := stdinIsTTY, mcpPrivatePromptOut
	var out bytes.Buffer
	stdinIsTTY = func() bool { return false }
	mcpPrivatePromptOut = &out
	t.Cleanup(func() { stdinIsTTY, mcpPrivatePromptOut = oldTTY, oldOut })
	ok, err := mcpPrivatePrompt("srv")
	if err != nil || ok {
		t.Fatalf("unanswerable private-MCP prompt ok=%v err=%v", ok, err)
	}
	if out.Len() != 0 {
		t.Fatalf("an unanswerable private-MCP question was printed: %q", out.String())
	}
}
