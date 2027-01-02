package ui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// openQuestion is a question on the screen. The cursor stands on the row below
// its last line.
type openQuestion struct {
	w       io.Writer
	rows    int // from the top edge down to the cursor
	cols    int
	resized int64
	noted   int64
	hinted  bool
	blank   bool // the last row that say printed is empty
	release func()
	// retry says that a read that ended with an error starts again, or is nil.
	retry func(error) bool
}

// termRows is the height of the terminal. Tests replace it.
var termRows = func() int {
	if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h > 0 {
		return h
	}
	return 24
}

// lookOut is where a question in the look is drawn.
func lookOut(w io.Writer) io.Writer {
	if w == nil {
		return os.Stdout
	}
	return w
}

// draw prints a question below what the turn printed so far.
func draw(w io.Writer, d drawn, oneKey bool) *openQuestion {
	q := &openQuestion{w: w, cols: transcriptWidth(), resized: resizes.Load(), noted: noted.Load()}
	asking.Add(1)
	free := holdLive()
	notices := func() {}
	if oneKey || boxHooks().Above == nil {
		notices = holdNotices()
	}
	counted := func() {}
	q.release = func() {
		counted() // before the live line comes back
		asking.Add(-1)
		free()
		notices()
	}
	if s := turnSink.Load(); s != nil {
		s.mu.Lock()
		s.endText()
		s.trBefore("question")
		s.mu.Unlock()
		t := s.tr
		from := t.now()
		counted = func() { t.waited.Add(int64(t.now().Sub(from))) }
	} else if boxHooks().Above == nil { // the prompt loop leaves an empty line itself
		fmt.Fprintln(w)
	}
	width := LookWidth()
	var out strings.Builder
	for _, b := range d.above {
		for _, l := range b(width) {
			out.WriteString(l + "\n")
		}
		out.WriteString("\n")
	}
	lines := d.frame.lines(width)
	out.WriteString(strings.Join(lines, "\n") + "\n")
	q.rows = len(lines)
	fmt.Fprint(w, out.String())
	return q
}

// say prints a line below the question.
func (q *openQuestion) say(line string) {
	fmt.Fprintln(q.w, line)
	q.blank = line == ""
	q.rows += theme.VisualLines(line, max(transcriptWidth(), 1))
}

// hint names the answers after one that is none, once.
func (q *openQuestion) hint(keys ...string) {
	if !q.hinted {
		q.hinted = true
		q.say(" " + asWarn("answer "+strings.Join(keys[:len(keys)-1], ", ")+" or "+keys[len(keys)-1]))
	}
}

func (f frame) keyNames() (out []string) {
	for _, k := range f.keys {
		out = append(out, k.key)
	}
	return out
}

// close ends the question. A frame that is still completely on the screen gives
// its place to line. below is how many rows stood under the cursor meanwhile.
func (q *openQuestion) close(line string, below int) {
	defer q.release()
	whole := q.rows+max(below, 1) <= termRows() && q.cols == transcriptWidth() && q.resized == resizes.Load() && q.noted == noted.Load()
	s := turnSink.Load()
	if whole {
		fmt.Fprint(q.w, "\r"+theme.CursorUp(q.rows)+theme.ClearBelow)
	} else if line != "" {
		fmt.Fprintln(q.w)
	}
	if line != "" {
		fmt.Fprintln(q.w, line)
	}
	if s != nil {
		s.mu.Lock()
		if s.tr.last = "answer"; line == "" && (whole || q.blank) {
			s.tr.last = "" // its empty line stands already
		}
		s.mu.Unlock()
	}
	if s == nil && line != "" {
		fmt.Fprintln(q.w)
	}
}

// promptFrame asks a question that one key answers. The keys are those of
// promptWith.
func (p *Prompter) promptFrame(q interaction.Question, all bool) (Decision, string, error) {
	BeforeOutput()
	d := keyQuestion(q, all)
	open := draw(p.writer(), d, true)
	for {
		b, err := p.nextKey()
		if err != nil {
			open.close("", 1)
			return 0, "", fmt.Errorf("ui: read prompt: %w", err)
		}
		dec, ok := decisionFor(b)
		if !ok || dec == ApproveAll && !all {
			open.hint(d.frame.keyNames()...)
			continue
		}
		if dec == ApproveAll {
			p.approveAll = true
		}
		line := ""
		if segs := d.after(dec); len(segs) > 0 {
			line = cutSegs(LookWidth(), segs...)
		}
		open.close(line, 1)
		return dec, "", nil
	}
}

// --- questions that read a line ---------------------------------------------

const boxPrompt = "› "

// boxRows is what an input box takes: two rules, the status line and a spare
// row, and the text. A status line as wide as the terminal needs one more.
func boxRows(line string) int {
	rows := 4 + theme.VisualLines(boxPrompt+line, max(transcriptWidth(), 1))
	if transcriptWidth() <= LookWidth() {
		rows++
	}
	return rows
}

// readBox reads one line in a box below the question, and takes the box away.
func (q *openQuestion) readBox(ctx context.Context, editor bool, read func(context.Context, string) (string, error)) (string, error) {
	if !editor {
		width := LookWidth()
		fmt.Fprintln(q.w, asSubtle("─ ")+asMuted("your answer")+" "+asSubtle(strings.Repeat("─", max(width-14, 0))))
	}
	line, err := read(ctx, asAccent("›")+" ")
	switch {
	case editor:
		if erase := boxHooks().Erase; erase != nil {
			erase(line)
		}
	case err == nil:
		up := 1 + theme.VisualLines(boxPrompt+strings.TrimRight(line, "\n"), max(transcriptWidth(), 1))
		fmt.Fprint(q.w, "\r"+theme.CursorUp(up)+theme.ClearBelow)
	default: // the cursor still stands behind the prompt
		fmt.Fprint(q.w, "\r"+theme.CursorUp(1)+theme.ClearBelow)
	}
	return line, err
}

var errNoAnswer = errors.New("ui: no answer")

// ask reads lines until take accepts one, at most most times (0 for no limit).
// answer is the line that takes the place of the question.
func (q *openQuestion) ask(ctx context.Context, editor bool, read func(string) (string, error), most int, take func(line string) (answer string, ok bool)) error {
	q.say("")
	tallest := 0
	for try := 1; ; try++ {
		line, err := q.readBox(ctx, editor, func(_ context.Context, prompt string) (string, error) { return read(prompt) })
		tallest = max(tallest, boxRows(line))
		if err != nil && q.retry != nil && q.retry(err) {
			try--
			continue
		}
		if err != nil {
			q.close("", tallest)
			return err
		}
		if answer, ok := take(line); ok {
			q.close(answer, tallest)
			return nil
		}
		if try == most {
			q.close("", tallest)
			return errNoAnswer
		}
	}
}

// lineInput is the terminal and the reader of a question that reads a line.
func (i *Interactor) lineInput(ctx context.Context) (w io.Writer, editor bool, read func(string) (string, error), err error) {
	w = lookOut(i.opts.Out)
	editor = i.lineReader() != nil
	if !editor && i.opts.In == nil && !CanReadPromptAnswer() {
		return w, false, nil, io.EOF // nobody can answer, so nothing is asked
	}
	return w, editor, func(prompt string) (string, error) { return i.promptLineTo(ctx, prompt, w) }, nil
}

func line(segs []seg) string { return cutSegs(LookWidth(), segs...) }

// askYesNo asks about data that leaves the machine. It gives errNoAnswer after
// most lines that are neither y nor n.
func (i *Interactor) askYesNo(ctx context.Context, q interaction.Question, most int) (ans interaction.Answer, err error) {
	w, editor, read, err := i.lineInput(ctx)
	if err != nil {
		return interaction.Answer{}, err
	}
	d := drawn{frame: frame{tone: asWarn, title: sentence(q.Title), keys: []fkey{{"y", "yes", ""}, {"n", "no", ""}}}}
	if detail := newDetail(q); detail != "" {
		d.frame.blocks = []block{say(nil, detail)}
	}
	open := draw(w, d, false)
	err = open.ask(ctx, editor, read, most, func(text string) (string, bool) {
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "y", "yes":
			ans.Choice = interaction.ChoiceYes
			return line(verdict(Approve, "Yes", "", q.Title)), true
		case "n", "no":
			ans.Choice = interaction.ChoiceNo
			return line(verdict(Reject, "", "No", q.Title)), true
		}
		open.hint("y", "n")
		return "", false
	})
	return ans, err
}

// lookClarify is askClarify in the look, with the same answers.
func (i *Interactor) lookClarify(ctx context.Context, q interaction.Question) (ans interaction.Answer, err error) {
	w, editor, read, err := i.lineInput(ctx)
	if err != nil {
		return interaction.Answer{}, err
	}
	d := drawn{frame: frame{tone: asAccent, title: q.Title, keys: []fkey{{"1-4", "choose", ""}, {"s", "skip", ""}, {"c", "cancel", ""}}}}
	d.frame.blocks = []block{func(width int) (out []string) {
		if q.Detail != "" { // the plan that the question is about
			for _, said := range strings.Split(q.Detail, "\n") {
				out = append(out, hang("   ", nil, said, nil, width)...)
			}
			out = append(out, "")
		}
		for n, opt := range append(append([]string(nil), q.Options...), "something else") {
			if n >= len(q.Options) {
				n = 3
			}
			out = append(out, hang("   ", []seg{{fmt.Sprint(n + 1), asAccent}, plain("  ")}, opt, nil, width)...)
		}
		return out
	}}
	open := draw(w, d, false)
	chose := func(c interaction.Choice, text string) (string, bool) {
		ans = interaction.Answer{Choice: c, Text: text}
		if n := strings.Index("123", strings.TrimPrefix(string(c), "option_")); text == "" && n >= 0 && n < len(q.Options) {
			text = q.Options[n]
		}
		return line(verdict(Approve, "Your answer", "", text)), true
	}
	typing, tries := false, 0
	err = open.ask(ctx, editor, read, 0, func(text string) (string, bool) {
		tries++
		if typing {
			if valid, bad := q.ValidateText(interaction.ChoiceOption4, text); bad == nil {
				return chose(interaction.ChoiceOption4, valid)
			}
		} else {
			switch strings.ToLower(strings.TrimSpace(text)) {
			case "1":
				return chose(interaction.ChoiceOption1, "")
			case "2":
				return chose(interaction.ChoiceOption2, "")
			case "3":
				return chose(interaction.ChoiceOption3, "")
			case "s", "skip":
				ans.Choice = interaction.ChoiceSkip
				return line(verdict(Reject, "", "Skipped", q.Title)), true
			case "c", "cancel":
				ans.Cancelled = true
				return line(verdict(Quit, "", "", q.Title)), true
			case "4":
				typing, tries = true, 0
				open.say(" " + asMuted("Type your answer."))
				return "", false
			}
		}
		if tries < 3 {
			if !typing {
				open.hint("1 to 4", "s", "c")
			}
			return "", false
		}
		ans.Choice = interaction.ChoiceSkip
		return line(verdict(Reject, "", "Skipped", q.Title)), true
	})
	return ans, err
}

// groupsQuestion draws the groups with their files. cut says that a group shows
// only the first most of them.
func groupsQuestion(q interaction.Question, most int) (d drawn, cut bool) {
	d.frame = frame{tone: asWarn, title: sentence(q.Title), keys: []fkey{{"y", "keep all", ""}, {"n", "keep none", ""}, {"1,3", "keep those", ""}}}
	if len(q.Matters) > 0 {
		var first []frow
		for _, f := range q.Matters {
			first = append(first, fileRow(f))
		}
		d.above = diffBlocks(q.Diff, q.Matters)
		d.frame.blocks = append(d.frame.blocks, rows(first...))
	}
	d.frame.blocks = append(d.frame.blocks, func(width int) (out []string) {
		for n, g := range q.Options {
			first := []seg{{fmt.Sprint(n + 1), asAccent}, plain("  ")}
			out = append(out, hang(strings.Repeat(" ", segsWidth(first)), first, g, nil, width)...)
		}
		return out
	})
	var title string
	var lines []string
	flush := func() {
		if title == "" && len(lines) == 0 {
			return
		}
		if len(lines) > most {
			cut = true
		}
		d.frame.blocks = append(d.frame.blocks, listed(title, nil, upTo(lines, most)))
		title, lines = "", nil
	}
	for _, l := range strings.Split(q.Detail, "\n") {
		if strings.HasPrefix(l, " ") {
			lines = append(lines, strings.TrimSpace(l))
			continue
		}
		flush()
		title = l
	}
	flush()
	if cut {
		d.frame.keys = append(d.frame.keys, fkey{"l", "list every file", "list all"})
	}
	return d, cut
}

// lookGroups asks which groups of files to keep, with the answers of
// askKeepFiles.
func (i *Interactor) lookGroups(ctx context.Context, q interaction.Question, w io.Writer, read func(string) (string, error)) (ans interaction.Answer, err error) {
	editor := i.lineReader() != nil
	most := keepGroupLines
	for {
		d, cut := groupsQuestion(q, most)
		if most != keepGroupLines {
			d.above = nil // the diffs are there already
		}
		list, tries := false, 0
		open := draw(w, d, false)
		err = open.ask(ctx, editor, read, 0, func(text string) (string, bool) {
			tries++
			switch text = strings.ToLower(strings.TrimSpace(text)); text {
			case "y", "yes", "a", "all":
				ans.Choice = interaction.ChoiceApprove
				return line(verdict(Approve, "Keep all", "", "")), true
			case "n", "no", "none", "q":
				ans.Choice = interaction.ChoiceReject
				return line(verdict(Reject, "", "Keep none", "")), true
			case "l", "list":
				if cut {
					list = true
					return "", true
				}
			}
			if groups, bad := q.ValidateText(interaction.ChoiceKeepSome, text); bad == nil {
				ans = interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: groups}
				return line(verdict(Approve, "Keep "+groups, "", "")), true
			}
			if tries < 3 {
				open.hint("y", "n", "numbers like 1,3")
				return "", false
			}
			ans.Choice = interaction.ChoiceReject
			return line(verdict(Reject, "", "Keep none", "no answer")), true
		})
		if err != nil || !list {
			return ans, err
		}
		most = len(q.Detail)
	}
}

// lookReview asks the last question of a try-first turn, or the one about the
// plan of an Auto turn, with the answers of askReview.
func (i *Interactor) lookReview(ctx context.Context, q interaction.Question, w io.Writer, read func(string) (string, error), retry func(error) bool, rest func() string) (ans interaction.Answer, err error) {
	frameOf := reviewFrame
	if q.Plan != nil {
		frameOf = cardFrame
	}
	d := frameOf(q)
	open := draw(w, d, false)
	editor := i.lineReader() != nil
	open.retry = retry
	typing := false
	err = open.ask(ctx, editor, read, 0, func(text string) (string, bool) {
		if typing {
			if rest != nil { // also after an empty line: a paste can begin with one
				text = plainText(text + rest())
			}
			if len([]rune(strings.TrimSpace(text))) > interaction.ChangeTextMax {
				open.say(" " + asWarn(fmt.Sprintf("Only the first %d characters are used.", interaction.ChangeTextMax)))
			}
			valid, bad := q.ValidateText(interaction.ChoiceChange, text)
			if typing = false; bad != nil {
				open.say(" " + asMuted("Nothing to change. The question still waits."))
				return "", false
			}
			ans = interaction.Answer{Choice: interaction.ChoiceChange, Text: valid}
			lines := hang("  ", []seg{{"›", asAccent}, plain(" ")}, valid, nil, LookWidth())
			return strings.Join(lines, "\n"), true
		}
		if numbers := extraAnswer(q, text); numbers != "" {
			ans = interaction.Answer{Choice: interaction.ChoiceKeepSome, Text: numbers}
			return "", true // what follows says it
		}
		choice := reviewChoice(q, text)
		if choice == "" {
			open.hint(d.frame.keyNames()...)
			return "", false
		}
		ans = interaction.Answer{Choice: choice}
		switch choice {
		case interaction.ChoiceChange:
			typing = true
			open.say(" What should change? An empty line goes back.")
			return "", false
		case interaction.ChoiceContinue:
			return line(verdict(Approve, "Go on", "", "")), true
		}
		if q.Plan != nil && choice == interaction.ChoiceApprove {
			return line(verdict(Approve, "Build it", "", q.Plan.Title)), true
		} else if q.Plan != nil {
			return line(verdict(Quit, "", "", `"continue" shows the plan again`)), true
		}
		return "", true // what follows says it
	})
	if err != nil {
		return interaction.Answer{}, err
	}
	return ans, nil
}
