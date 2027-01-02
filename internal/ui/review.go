package ui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

const (
	reviewTextPrompt = "what should change (empty goes back): "
	skipHint         = "checking the result again (Ctrl+C skips only this check): "
)

// askReview shows the whole change and reads one answer. An unreadable line
// asks again: the work of the turn must not get lost through a typing error.
// rest returns the other lines of a paste, or is nil.
func (i *Interactor) askReview(ctx context.Context, q interaction.Question, out io.Writer, readLine func(prompt string) (string, error), rest func() string) (interaction.Answer, error) {
	late := 0
	read := func(prompt string) (string, error) {
		for {
			line, err := readLine(prompt)
			if err == nil || ctx.Err() != nil || !lineCancelled(err) || !checkJustEnded() || late == maxLate {
				return line, err
			}
			late++ // this Ctrl+C was meant for the check
		}
	}
	if Look() && (q.Review != nil || q.Plan != nil) {
		retry := func(err error) bool { // the same rule as in read
			if ctx.Err() != nil || !lineCancelled(err) || !checkJustEnded() || late == maxLate {
				return false
			}
			late++
			return true
		}
		return i.lookReview(ctx, q, out, readLine, retry, rest)
	}
	if q.Diff != "" {
		fmt.Fprint(out, ColorDiff(strings.TrimSuffix(q.Diff, "\n"))+"\n\n")
	}
	if q.Detail != "" {
		fmt.Fprint(out, q.Detail+"\n\n")
	}
	fmt.Fprint(out, "? "+q.Title+"\n")
	var options, keys []string
	texts := []struct {
		choice interaction.Choice
		text   string
	}{
		{interaction.ChoiceApprove, "[y] keep all"},
		{interaction.ChoiceChange, "[c] change something"},
		{interaction.ChoiceContinue, "[g] go on"},
		{interaction.ChoiceReject, "[n] keep nothing"},
	}
	if q.Review != nil && q.Review.ByUser {
		texts[0].text = "[y] keep anyway"
		texts[0], texts[1], texts[2] = texts[2], texts[0], texts[1]
	}
	if q.Review != nil && q.Review.Part != "" {
		texts[0].text, texts[2].text = "[y] keep it", "[g] decide later"
	}
	if q.Review != nil && q.Review.SameAgain {
		texts = append(texts[1:3:3], texts[0], texts[3]) // going on brought the same
	}
	if q.Kind == interaction.ShowPlan {
		texts[0].text, texts[3].text = "[y] build it", "[q] stop"
	}
	for _, o := range texts {
		if q.ChoiceAllowed(o.choice) {
			options, keys = append(options, o.text), append(keys, o.text[1:2])
		}
	}
	if q.ChoiceAllowed(interaction.ChoiceKeepSome) {
		options, keys = append(options, "["+extraNumbers(q)+"] "+keepTooLabel(q)), append(keys, extraNumbers(q))
	}
	prompt := "choice [" + strings.Join(keys, "/") + "]: "
	for {
		// As text, so that they stay on the screen whatever the editor draws.
		fmt.Fprintln(out, strings.Join(options, ", "))
		line, err := read(prompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		if numbers := extraAnswer(q, line); numbers != "" {
			return interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: numbers}, nil
		}
		choice := reviewChoice(q, line)
		if choice == "" {
			continue
		}
		if choice != interaction.ChoiceChange {
			return interaction.Answer{Choice: choice}, nil
		}
		text, err := read(reviewTextPrompt)
		if err != nil {
			return interaction.Answer{}, err
		}
		if rest != nil { // also after an empty line: a paste can begin with one
			text = plainText(text + rest())
		}
		if len([]rune(strings.TrimSpace(text))) > interaction.ChangeTextMax {
			fmt.Fprintf(out, "only the first %d characters are used\n", interaction.ChangeTextMax)
		}
		if text, err = q.ValidateText(choice, text); err == nil {
			return interaction.Answer{Choice: choice, Text: text}, nil
		}
	}
}

// reviewChoice reads the answer to a question without groups, or gives "".
func reviewChoice(q interaction.Question, text string) (c interaction.Choice) {
	plan := q.Kind == interaction.ShowPlan
	switch text = strings.ToLower(strings.TrimSpace(text)); {
	case text == "y", text == "yes":
		c = interaction.ChoiceApprove
	case text == "c", text == "change":
		c = interaction.ChoiceChange
	case text == "g", text == "go", text == "go on", text == "continue":
		c = interaction.ChoiceContinue
	case !plan && (text == "n" || text == "no"), plan && (text == "q" || text == "stop"):
		c = interaction.ChoiceReject
	}
	if !q.ChoiceAllowed(c) {
		return ""
	}
	return c
}

// extraAnswer reads the numbers of what is kept too, as in "1" or "1,2", or
// gives "".
func extraAnswer(q interaction.Question, text string) string {
	if !q.ChoiceAllowed(interaction.ChoiceKeepSome) {
		return ""
	}
	numbers, err := q.ValidateText(interaction.ChoiceKeepSome, text)
	if err != nil {
		return ""
	}
	return numbers
}

// extraNumbers are the numbers that extraAnswer takes, as "1" or "1-3".
func extraNumbers(q interaction.Question) string {
	if q.Review == nil || len(q.Review.Extras) < 2 {
		return "1"
	}
	return fmt.Sprintf("1-%d", len(q.Review.Extras))
}

func keepTooLabel(q interaction.Question) string {
	if q.ChoiceAllowed(interaction.ChoiceApprove) {
		return "keep all and that too"
	}
	return "keep that"
}

// maxLate bounds how many late Ctrl+C one question ignores.
const maxLate = 3

// plainText drops the control characters of pasted text.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(s, "\r", "\n"))
}

// WatchCheck implements agent.CheckWatcher: Ctrl+C skips the check. Its hint has
// a line of its own, whether the spinner of the check started before it or not.
func (i *Interactor) WatchCheck(ctx context.Context, command string) bool {
	out := i.opts.Err
	if out == nil {
		out = os.Stderr
	}
	if Look() && liveOwned.Load() {
		// The live line says it, as long as the check runs.
		command = strings.Join(strings.Fields(command), " ")
		checking.Store(&command)
		defer checking.CompareAndSwap(&command, nil)
	} else {
		aboveSpinner(func() {
			stickyErase()
			fmt.Fprintln(out, Current().Muted(skipHint+strings.Join(strings.Fields(command), " ")))
		})
	}
	skipped := make(chan struct{})
	defer SkipOnInterrupt(func() { close(skipped) })()
	select {
	case <-skipped:
		if hookTTY() && spinnerOff.Load() {
			// Ends the ^C of the terminal, no spinner clears it. The terminal
			// sends the signal first and prints ^C right after it.
			time.Sleep(50 * time.Millisecond)
			fmt.Fprintln(out)
		}
		return true
	case <-ctx.Done():
		return false
	}
}
