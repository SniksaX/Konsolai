package ui

// WEB-26: a line prompt without an editor reads stdin, so it must not be shown
// when stdin cannot be a terminal. It reports EOF without printing anything.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestW26PromptLineDoesNotPrintAnUnanswerableQuestion(t *testing.T) {
	// A pipe on stdin: the historical fallback cannot read a line answer.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old })

	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{Out: &out, Err: &out})
	_, err = i.promptLine(context.Background(), "ask [y/N]: ")
	if !errors.Is(err, io.EOF) {
		t.Fatalf("promptLine error %v, want EOF", err)
	}
	if strings.Contains(out.String(), "ask") {
		t.Fatalf("an unanswerable question was printed: %q", out.String())
	}
}

func TestW26PromptLineStillAnswersWhenStdinIsATerminal(t *testing.T) {
	// With an injected reader the historical fallback is unchanged.
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{In: strings.NewReader("y\n"), Err: &out})
	line, err := i.promptLine(context.Background(), "ask [y/N]: ")
	if err != nil || strings.TrimSpace(line) != "y" {
		t.Fatalf("line %q err %v", line, err)
	}
	if !strings.Contains(out.String(), "ask [y/N]") {
		t.Fatalf("the answerable question was not printed: %q", out.String())
	}
}
