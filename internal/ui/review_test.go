package ui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/creack/pty"
)

func reviewQuestion(goOn bool) interaction.Question {
	choices := []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange}
	if goOn {
		choices = append(choices, interaction.ChoiceContinue)
	}
	return interaction.ReviewQuestion("Keep these changes? 1 file, +1 -0", "Files:\n  new      a.txt  +1 -0", "diff --git a/a.txt b/a.txt\n@@ -0,0 +1,1 @@\n+one\n",
		append(choices, interaction.ChoiceReject))
}

func TestReviewPrompt(t *testing.T) {
	answer := func(c interaction.Choice, text string) interaction.Answer {
		return interaction.Answer{Choice: c, Text: text}
	}
	for _, tc := range []struct {
		goOn  bool
		lines []string
		want  interaction.Answer
	}{
		{false, []string{"y"}, answer(interaction.ChoiceApprove, "")},
		{false, []string{"n"}, answer(interaction.ChoiceReject, "")},
		{true, []string{"g"}, answer(interaction.ChoiceContinue, "")},
		{false, []string{"c", " use two "}, answer(interaction.ChoiceChange, "use two")},
		{false, []string{"c", "", "y"}, answer(interaction.ChoiceApprove, "")},
		// A typing error never decides, and "go on" is only for a limit.
		{false, []string{"", "what", "g", "all", "1", "n"}, answer(interaction.ChoiceReject, "")},
	} {
		read, prompts := scriptedLines(tc.lines...)
		var out bytes.Buffer
		i := NewInteractor(InteractorOptions{AutoApprove: func() bool { return true }, LineReader: read, Err: &out})
		got, err := i.AskQuestion(context.Background(), reviewQuestion(tc.goOn))
		if err != nil || got != tc.want || len(*prompts) != len(tc.lines) {
			t.Errorf("%q: %+v %v after %d prompts, want %+v", tc.lines, got, err, len(*prompts), tc.want)
		}
		for _, want := range []string{"+one", "new      a.txt", "? Keep these changes? 1 file"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("the question misses %q:\n%s", want, out.String())
			}
		}
		choices, prompt := "[y] keep all, [c] change something, [n] keep nothing\n", "choice [y/c/n]: "
		if tc.goOn {
			choices, prompt = "[y] keep all, [c] change something, [g] go on, [n] keep nothing\n", "choice [y/c/g/n]: "
		}
		if (*prompts)[0] != prompt {
			t.Errorf("prompt %q, want %q", (*prompts)[0], prompt)
		}
		// Once for each time it asks, first right under the question.
		if asked := strings.Count(strings.Join(*prompts, ""), prompt); strings.Count(out.String(), choices) != asked || !strings.Contains(out.String(), "+1 -0\n"+choices) {
			t.Errorf("%q: the choices are not there %d times:\n%s", tc.lines, asked, out.String())
		}
	}
	read, _ := scriptedLines()
	i := NewInteractor(InteractorOptions{LineReader: read, Err: &bytes.Buffer{}})
	if got, err := i.AskQuestion(context.Background(), reviewQuestion(false)); err == nil && got.Choice == interaction.ChoiceApprove {
		t.Errorf("Ctrl+C kept files: %+v", got)
	}
}

func TestReviewPromptAfterTheSameStop(t *testing.T) {
	read, prompts := scriptedLines("n")
	var out bytes.Buffer
	q := reviewQuestion(true)
	q.Review = &interaction.Review{Stopped: "it goes round in circles", SameAgain: true}
	if _, err := NewInteractor(InteractorOptions{LineReader: read, Err: &out}).AskQuestion(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if (*prompts)[0] != "choice [c/g/y/n]: " || !strings.Contains(out.String(), "[c] change something, [g] go on, ") {
		t.Errorf("prompt %q after\n%s", (*prompts)[0], out.String())
	}
}

// A number keeps the changes and that build output too. A wrong one asks again.
func TestReviewPromptExtras(t *testing.T) {
	read, prompts := scriptedLines("3", "2")
	var out bytes.Buffer
	q := reviewQuestion(false)
	q.Review = &interaction.Review{Extras: []interaction.ReviewExtra{{Folder: ".next", Files: 9, Command: "npm run build"}, {Folder: "out", Files: 1, Command: "npm run build"}}}
	q.Choices = []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceKeepSome, interaction.ChoiceReject}
	got, err := NewInteractor(InteractorOptions{LineReader: read, Err: &out}).AskQuestion(context.Background(), q)
	if err != nil || got.Choice != interaction.ChoiceKeepSome || got.Text != "2" {
		t.Errorf("%+v %v", got, err)
	}
	if len(*prompts) != 2 || (*prompts)[0] != "choice [y/c/n/1-2]: " || !strings.Contains(out.String(), "[1-2] keep all and that too") {
		t.Errorf("prompts %q after\n%s", *prompts, out.String())
	}
}

// Without an editor the prompt goes to the same stream as the choices.
func TestReviewChoicesWithoutEditor(t *testing.T) {
	var out bytes.Buffer
	i := NewInteractor(InteractorOptions{In: strings.NewReader("what\nc\n\nn\n"), Err: &out})
	got, err := i.AskQuestion(context.Background(), reviewQuestion(false))
	if err != nil || got.Choice != interaction.ChoiceReject {
		t.Errorf("%+v %v", got, err)
	}
	const ask = "[y] keep all, [c] change something, [n] keep nothing\nchoice [y/c/n]: "
	if _, asked, _ := strings.Cut(out.String(), "? Keep these changes? 1 file, +1 -0\n"); asked != ask+ask+reviewTextPrompt+ask {
		t.Errorf("after the question:\n%s", asked)
	}
}

// A stopped turn does not wait for Enter.
func TestStoppedPromptReturns(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	done := make(chan error, 1)
	go func() {
		_, err := readPromptLine(ctx, "? ", bufio.NewReader(r), &bytes.Buffer{})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the prompt still waits")
	}
}

// Ctrl+C while the last check runs skips the check. The next one stops the turn.
func TestInterruptSkipsTheCheckOnly(t *testing.T) {
	turn, stop := InterruptContext(context.Background())
	defer stop()
	i := NewInteractor(InteractorOptions{Err: &bytes.Buffer{}})
	skipped := make(chan bool, 1)
	go func() { skipped <- i.WatchCheck(turn, "go test ./...") }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		interrupt.mu.Lock()
		ready := interrupt.skip != nil
		interrupt.mu.Unlock()
		if ready || time.Now().After(deadline) {
			break
		}
	}
	press := func() {
		t.Helper()
		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
	}
	press()
	select {
	case s := <-skipped:
		if !s {
			t.Error("the check was not skipped")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl+C did nothing")
	}
	if turn.Err() != nil {
		t.Error("the turn was stopped too")
	}
	time.Sleep(sameInterrupt + 50*time.Millisecond)
	press()
	select {
	case <-turn.Done():
	case <-time.After(5 * time.Second):
		t.Error("the second Ctrl+C did not stop the turn")
	}
}

// A check that ends takes its hint with it: Ctrl+C stops the turn again.
func TestInterruptAfterTheCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	i := NewInteractor(InteractorOptions{Err: &bytes.Buffer{}})
	if i.WatchCheck(ctx, "x") {
		t.Error("nobody skipped the check")
	}
	// One that comes a moment late was meant for the check.
	if !InterruptSkips() {
		t.Error("a late Ctrl+C stops the turn")
	}
	forgetCheck()
	if InterruptSkips() {
		t.Error("the check that ended still takes Ctrl+C")
	}
}

// forgetCheck is the time after lateSkip.
func forgetCheck() {
	interrupt.mu.Lock()
	defer interrupt.mu.Unlock()
	interrupt.at, interrupt.ended = time.Time{}, time.Time{}
}

// In an editor Ctrl+C is a key. One that comes right after the check does not
// answer the question.
func TestLateKeyAfterTheCheck(t *testing.T) {
	for _, late := range []bool{true, false} {
		forgetCheck()
		if late {
			SkipOnInterrupt(func() {})()
		}
		n := 0
		i := NewInteractor(InteractorOptions{Err: &bytes.Buffer{}, LineReader: func(context.Context, string) (string, error) {
			if n++; n == 1 {
				return "", context.Canceled
			}
			return "y", nil
		}})
		got, err := i.AskQuestion(context.Background(), reviewQuestion(false))
		if err != nil || got.Cancelled == late || (got.Choice == interaction.ChoiceApprove) != late {
			t.Errorf("late %v: %+v %v", late, got, err)
		}
	}
	forgetCheck()
	SkipOnInterrupt(func() {})()
	n := 0
	i := NewInteractor(InteractorOptions{Err: &bytes.Buffer{}, LineReader: func(context.Context, string) (string, error) { n++; return "", io.EOF }})
	if got, _ := i.AskQuestion(context.Background(), reviewQuestion(false)); !got.Cancelled || n > maxLate+1 {
		t.Errorf("without input: %+v after %d prompts", got, n)
	}
	forgetCheck()
}

// typist is a user at a real terminal: it types when a text appears.
type typist struct {
	mu    sync.Mutex
	seen  strings.Builder
	keys  io.Writer
	steps [][2]string // the text to wait for, and what to type then; \x00 is a pause
}

func (u *typist) Write(p []byte) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.seen.Write(p)
	for len(u.steps) > 0 && strings.Contains(u.seen.String(), u.steps[0][0]) {
		u.seen.Reset()
		keys := u.steps[0][1]
		u.steps = u.steps[1:]
		time.AfterFunc(30*time.Millisecond, func() {
			for _, part := range strings.Split(keys, "\x00") {
				_, _ = io.WriteString(u.keys, part)
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
	return len(p), nil
}

// atTerminal puts stdin on a terminal of the test.
func atTerminal(t *testing.T, steps ...[2]string) (*Interactor, *typist) {
	t.Helper()
	screen, tty, err := pty.Open()
	if err != nil {
		t.Skip(err)
	}
	old := os.Stdin
	os.Stdin = tty
	t.Cleanup(func() { os.Stdin = old; _ = tty.Close(); _ = screen.Close() })
	go func() { _, _ = io.Copy(io.Discard, screen) }() // the echo
	u := &typist{keys: screen, steps: steps}
	return NewInteractor(InteractorOptions{Out: u, Err: u}), u
}

// Every line of a paste belongs to the text, and none answers a question that
// the user has not seen.
func TestPasteAtTheReview(t *testing.T) {
	const menu = "choice [y/c/n]: "
	i, u := atTerminal(t, [2]string{menu, "c\n"}, [2]string{"goes back): ", "please also\ny\nhandle\x07 this"}, [2]string{menu, "n\n"})
	got, err := i.AskQuestion(context.Background(), reviewQuestion(false))
	if err != nil || got.Choice != interaction.ChoiceChange || got.Text != "please also\ny\nhandle this" {
		t.Errorf("%+v %v", got, err)
	}
	// Also when it begins with an empty line.
	i, u = atTerminal(t, [2]string{menu, "c\n"}, [2]string{"goes back): ", "\nplease also\ny\nhandle this\n"}, [2]string{menu, "n\n"})
	if got, err := i.AskQuestion(context.Background(), reviewQuestion(false)); err != nil || got.Text != "please also\ny\nhandle this" {
		t.Errorf("after an empty line: %+v %v", got, err)
	}
	if _, err := io.WriteString(u.keys, "y\n"); err != nil { // typed too early
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got, err = i.AskQuestion(context.Background(), reviewQuestion(false)); err != nil || got.Choice != interaction.ChoiceReject {
		t.Errorf("the second question: %+v %v", got, err)
	}
}

// An editor holds what was typed while the model worked. It does not answer the
// last question.
func TestReviewForgetsTypedKeys(t *testing.T) {
	i, u := atTerminal(t)
	if _, err := io.WriteString(u.keys, "y\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	dropped := false
	SetTerminalKeys(readStdinKey, func() { dropped = true })
	t.Cleanup(func() { SetKeyReader(nil) })
	i.opts.LineReader = func(context.Context, string) (string, error) {
		if f, done := terminalInput(); f == nil || drain(f, 0) != "" {
			t.Error("the terminal still holds the old line")
		} else {
			done()
		}
		return "n", nil
	}
	if got, err := i.AskQuestion(context.Background(), reviewQuestion(false)); err != nil || got.Choice != interaction.ChoiceReject || !dropped {
		t.Errorf("%+v %v, dropped %v", got, err, dropped)
	}
}

// Scrolling in a long diff does not answer the question about it. Esc does.
func TestArrowsAtAQuestion(t *testing.T) {
	const menu = "uit"
	q := interaction.SensitiveWriteQuestion("keep Makefile: it runs code", "diff --git a/Makefile b/Makefile\n@@ -0,0 +1,1 @@\n+x\n")
	for keys, want := range map[string]interaction.Choice{"\x1b[A\x1b[5~\x1b[1;5B\x1bOyn": interaction.ChoiceReject, "\x1b[By": interaction.ChoiceApprove, "\x1b": interaction.ChoiceQuit} {
		i, _ := atTerminal(t, [2]string{menu, keys})
		if got, err := i.AskQuestion(context.Background(), q); err != nil || got.Choice != want {
			t.Errorf("%q: %+v %v, want %s", keys, got, err, want)
		}
	}
}

// Every form of an arrow or a function key is one key, also on a slow line. Its
// last byte, often an A, must not answer "all".
func TestNoKeyAnswersAll(t *testing.T) {
	pause, end := keyPause, keyEnd
	t.Cleanup(func() { keyPause, keyEnd = pause, end })
	for keys, want := range map[string]interaction.Decision{
		"\x1b[A": interaction.Reject, "\x1b[[A": interaction.Reject, "\x1b[1;2A": interaction.Reject, "\x1bO1;2A": interaction.Reject,
		"\x1b\x1b[A": interaction.Reject, "\x1b\x1bOA": interaction.Reject,
		"\x1b[7$\x00\x00\x00": interaction.Reject,
		"\x1b\x00[A":          interaction.Reject, "\x1b[\x00A": interaction.Reject, "\x1b[1;\x002A": interaction.Reject,
		"\x1b": interaction.Quit, "\x1b\x1b": interaction.Quit, "\x1b[1;": interaction.Quit,
	} {
		if want == interaction.Reject {
			keys += "n"
			keyPause, keyEnd = 10*time.Second, 10*time.Second
			if strings.Contains(keys, "$") { // it ends with a pause
				keyPause = 10 * time.Millisecond
			}
		} else {
			keyPause, keyEnd = 40*time.Millisecond, 40*time.Millisecond
		}
		i, _ := atTerminal(t, [2]string{"uit", keys})
		if got, _, err := i.Confirm("write a.txt", "+x"); err != nil || got != want {
			t.Errorf("%q: %v %v, want %v", keys, got, err, want)
		}
		if i.prompter().approveAll {
			t.Errorf("%q approves every later question", keys)
		}
	}
}

func TestLongTextSaysThatItIsCut(t *testing.T) {
	read, _ := scriptedLines("c", strings.Repeat("x", interaction.ChangeTextMax+5))
	var out bytes.Buffer
	got, err := NewInteractor(InteractorOptions{LineReader: read, Err: &out}).AskQuestion(context.Background(), reviewQuestion(false))
	if err != nil || len(got.Text) != interaction.ChangeTextMax || !strings.Contains(out.String(), "only the first 4000 characters are used") {
		t.Errorf("%d characters, %v:\n%s", len(got.Text), err, out.String())
	}
}

// checkOutput runs the last check as a turn does: the hint and the spinner come
// from two goroutines, in either order.
func checkOutput(t *testing.T, tty, spinnerFirst bool) string {
	t.Helper()
	defer ForceTheme(Palette{})()
	defer forgetCheck()
	var buf safeBuffer
	defer TestHook(&buf, tty, 2*time.Millisecond, nil)()
	sink := NewEventSink(EventSinkOptions{Out: &buf, Err: &buf})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	watched := make(chan struct{})
	watch := func() {
		go func() {
			defer close(watched)
			NewInteractor(InteractorOptions{Err: &buf}).WatchCheck(ctx, "npm  test")
		}()
		time.Sleep(20 * time.Millisecond)
	}
	if !spinnerFirst {
		watch()
	}
	sink.Emit(event.Busy{ID: "last-check", Label: "running the check", On: true})
	time.Sleep(20 * time.Millisecond)
	if spinnerFirst {
		watch()
	}
	sink.Emit(event.Busy{ID: "last-check"})
	cancel()
	<-watched
	return buf.String()
}

// The hint of the last check has a line of its own, and the spinner runs below.
func TestCheckHintHasItsOwnLine(t *testing.T) {
	const hint = "checking the result again (Ctrl+C skips only this check): npm test\n"
	for _, first := range []bool{true, false} {
		out := checkOutput(t, true, first)
		before, after, ok := strings.Cut(out, hint)
		if !ok || strings.Contains(after, "checking the result again") || !strings.HasSuffix(before, clearLine) {
			t.Errorf("spinner first %v: %q", first, out)
		}
		if strings.Contains(before, "running the check") != first || !strings.Contains(after, "running the check") ||
			!strings.HasSuffix(after, clearLine+showCursor) {
			t.Errorf("spinner first %v, the spinner is not below the hint or stays: %q", first, out)
		}
		if out := checkOutput(t, false, first); out != hint {
			t.Errorf("without a terminal: %q", out)
		}
		restore := SetSpinnerOff(true)
		if out := checkOutput(t, true, first); out != hint {
			t.Errorf("--plain: %q", out)
		}
		restore()
	}
}
