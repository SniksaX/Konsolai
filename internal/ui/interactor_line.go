package ui

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"sync"

	"golang.org/x/term"
)

// PromptLineReader reads one prompt line through the frontend's own editor
// (the REPL installs readline here). Cancellation must be reported as
// context.Canceled or io.EOF so the terminal adapter can report a cancelled
// answer; any other error is a prompt failure.
type PromptLineReader func(ctx context.Context, prompt string) (string, error)

var (
	promptLineMu sync.Mutex
	promptLineFn PromptLineReader
)

// SetPromptLineReader installs the line reader used by the terminal
// interactor for the remote and private-server questions. Pass nil to restore
// the plain stdin fallback. The REPL calls this once.
func SetPromptLineReader(fn PromptLineReader) {
	promptLineMu.Lock()
	promptLineFn = fn
	promptLineMu.Unlock()
}

// PromptLineFromEditor returns the installed reader, if any.
func PromptLineFromEditor() PromptLineReader {
	promptLineMu.Lock()
	fn := promptLineFn
	promptLineMu.Unlock()
	return fn
}

// readPromptLine writes one prompt line to out and reads one line from in. It
// mirrors the historical os.Stdin/os.Stderr prompt used by one-shot runs; the
// same buffered reader is kept across retries so a stray key does not consume
// the next answer.
func readPromptLine(ctx context.Context, prompt string, in *bufio.Reader, out io.Writer) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := io.WriteString(out, prompt); err != nil {
		return "", err
	}
	line, err := in.ReadString('\n')
	if err != nil && strings.TrimSpace(line) == "" {
		return "", err
	}
	return line, nil
}

// ttyPath is the terminal of this process. Tests replace it.
var ttyPath = "/dev/tty"

// HasTerminal reports whether someone can answer a question: an editor is
// installed, stdin is a terminal, or stdin is a pipe and the terminal opens.
func HasTerminal() bool {
	if CanReadPromptAnswer() {
		return true
	}
	f, err := os.OpenFile(ttyPath, os.O_RDONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// CanReadPromptAnswer reports whether a line prompt can be answered: the
// frontend's editor is installed, or stdin is a real terminal (the historical
// one-shot fallback reads os.Stdin). A character device such as /dev/null is
// not a terminal.
func CanReadPromptAnswer() bool {
	if PromptLineFromEditor() != nil {
		return true
	}
	return term.IsTerminal(int(os.Stdin.Fd()))
}
