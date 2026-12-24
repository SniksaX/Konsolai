package repl

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/creack/pty"
	"github.com/reeflective/readline"
)

// typeWhen types keys when the text appears.
type typeWhen struct {
	keys io.Writer
	text string
	seen strings.Builder
}

func (w *typeWhen) Write(p []byte) (int, error) {
	if w.seen.Write(p); w.text != "" && strings.Contains(w.seen.String(), w.text) {
		w.text = ""
		time.AfterFunc(30*time.Millisecond, func() { _, _ = io.WriteString(w.keys, "n") })
	}
	return len(p), nil
}

// What the user typed while the model worked is no yes to a file nobody has
// seen, whether readline or the terminal still holds it.
func TestTypedAheadAnswersNoFileQuestion(t *testing.T) {
	screen, tty, err := pty.Open()
	if err != nil {
		t.Skip(err)
	}
	in, out := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = tty, tty // readline sets the cursor
	t.Cleanup(func() { os.Stdin, os.Stdout = in, out; _ = tty.Close(); _ = screen.Close() })
	go func() { _, _ = io.Copy(io.Discard, screen) }()
	rd, err := NewReadline(func([]rune, int) readline.Completions { return readline.Completions{} }, func() string { return "" }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := rd.(*rlReader)
	ui.SetTerminalKeys(r.ReadKey, r.DropKeys)
	t.Cleanup(func() { ui.SetKeyReader(nil) })
	q := interaction.SensitiveWriteQuestion("keep Makefile: it runs code", "+x")
	for name, typed := range map[string]func(){
		"in the terminal": func() { _, _ = io.WriteString(screen, "yes please\n"); time.Sleep(50 * time.Millisecond) },
		"in readline":     func() { r.sh.Keys.Feed(false, []rune("yes please\r")...) },
	} {
		typed()
		w := &typeWhen{keys: screen, text: "uit"}
		got, err := ui.NewInteractor(ui.InteractorOptions{Out: w, Err: w}).AskQuestion(context.Background(), q)
		if err != nil || got.Choice != interaction.ChoiceReject {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}
