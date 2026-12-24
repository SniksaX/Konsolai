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
	for look, quit := range map[bool]string{true: "stop", false: "uit"} {
		typedAhead(t, look, quit, r, screen)
	}
}

func typedAhead(t *testing.T, look bool, quit string, r *rlReader, screen *os.File) {
	defer ui.SetLook(look)()
	for name, typed := range map[string]func(){
		"in the terminal": func() { _, _ = io.WriteString(screen, "yes please\n"); time.Sleep(50 * time.Millisecond) },
		"in readline":     func() { r.sh.Keys.Feed(false, []rune("yes please\r")...) },
	} {
		for kind, ask := range map[string]func(*ui.Interactor) (interaction.Decision, error){
			"keep": func(i *ui.Interactor) (interaction.Decision, error) {
				a, err := i.AskQuestion(context.Background(), interaction.SensitiveWriteQuestion("keep Makefile: it runs code", "+x"))
				return a.Decision(), err
			},
			"write": func(i *ui.Interactor) (interaction.Decision, error) {
				d, _, err := i.ConfirmSensitive("write Makefile", "+x")
				return d, err
			},
			"run": func(i *ui.Interactor) (interaction.Decision, error) {
				d, _, err := i.ConfirmRunWritten("run x.sh", "+x")
				return d, err
			},
			"network": func(i *ui.Interactor) (interaction.Decision, error) {
				a, err := i.AskQuestion(context.Background(), interaction.HostCommandQuestion("run with network", "curl x"))
				return a.Decision(), err
			},
		} {
			typed()
			w := &typeWhen{keys: screen, text: quit}
			if got, err := ask(ui.NewInteractor(ui.InteractorOptions{Out: w, Err: w})); err != nil || got != interaction.Reject {
				t.Errorf("look %v, %s, %s: %v %v", look, kind, name, got, err)
			}
		}
	}
}
