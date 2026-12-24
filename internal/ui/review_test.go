package ui

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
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
		if strings.Contains((*prompts)[0], "[g]") != tc.goOn {
			t.Errorf("prompt %q", (*prompts)[0])
		}
	}
	read, _ := scriptedLines()
	i := NewInteractor(InteractorOptions{LineReader: read, Err: &bytes.Buffer{}})
	if got, err := i.AskQuestion(context.Background(), reviewQuestion(false)); err == nil && got.Choice == interaction.ChoiceApprove {
		t.Errorf("Ctrl+C kept files: %+v", got)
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
	if i.WatchCheck(ctx, "x") || InterruptSkips() {
		t.Error("the check that ended still takes Ctrl+C")
	}
}
