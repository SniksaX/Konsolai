package repl

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// The input box of the look: a rule with a word, the typed text, the menu, a
// rule and the status line.
//
// readline draws from the prompt down. It keeps its own count of rows and has no
// lock for them, so only its goroutine may write here. Others leave what they
// want in lookBox and wake it. The next redraw starts at the upper rule then.

// holdNotes is how long a notice waits for the box of an accepted line to go.
const holdNotes = time.Second

type lookBox struct {
	mu sync.Mutex
	// reading is set while readline draws the box.
	reading bool
	// notes wait to be printed above the box, draws to repaint what is there.
	notes []string
	draws []func()
	// lost says that the cursor stands where the upper rule goes, with nothing
	// below it.
	lost bool
	// ended is when the line was accepted, as long as its box stands above the
	// cursor.
	ended time.Time
	// keep says that nothing was printed since the box of an empty line, so the
	// next one opens in its place.
	keep bool

	// The goroutine that reads the line owns the rest.

	// busy is set while a key is handled. A redraw that comes from there may be
	// the last one, which does not print the typed text again.
	busy bool
	// answer is set for the line of a question.
	answer bool
	// shown are the notes above the box, gap the blank rows below them.
	shown []string
	gap   int
	// rule, width and before are what was drawn last: the upper rule, the
	// terminal's width and the text up to the cursor.
	rule, before string
	width        int

	word   func() string
	status func() footerInfo
}

// boxWidth is the width of the box. It never wraps.
func boxWidth() int { return min(ui.LookWidth(), max(theme.TermWidth(), 1)) }

// wordRule is the upper rule with its word.
func wordRule(word string, width int) string {
	rest := width - 3 - theme.DisplayWidth(word)
	if word == "" || rest < 1 {
		return frameRule(width)
	}
	return theme.Style(theme.Subtle, "─ ") + theme.Style(theme.Muted, word) + " " + frameRule(rest)
}

// SetBox installs what the box says: the word of the upper rule and the facts
// of the status line. Both are read again for every redraw.
func (r *rlReader) SetBox(word func() string, status func() footerInfo) {
	r.box.word, r.box.status = word, status
}

func (r *rlReader) boxWord() string {
	switch {
	case r.box.answer:
		return "your answer"
	case r.box.word != nil:
		return r.box.word()
	case r.shellOn:
		return "shell"
	}
	name, _ := commands.ActiveInputMode()
	return name
}

// guardCommands marks the time in which a key is handled.
func (r *rlReader) guardCommands() {
	all := map[string]func(){}
	for name, fn := range r.sh.Keymap.Commands() {
		if fn == nil {
			continue
		}
		all[name] = func() {
			prev := r.box.busy
			r.box.busy = true
			defer func() { r.box.busy = prev }()
			fn()
		}
	}
	r.sh.Keymap.Register(all)
}

// openBox prints the top of a new box.
func (r *rlReader) openBox(answer bool) {
	b := &r.box
	b.mu.Lock()
	if !b.keep || answer {
		b.shown, b.gap = nil, 0
	}
	if b.gap > 0 { // the blank row belongs to the box again
		fmt.Fprint(os.Stdout, theme.CursorUp(b.gap))
	}
	b.answer, b.keep = answer, false
	b.reading, b.ended, b.draws = true, time.Time{}, nil
	b.mu.Unlock()
	r.paintTop(nil, 0, true)
}

// closeBox ends the reading. stands says that the cursor is right below the
// text of the box.
func (r *rlReader) closeBox(stands bool) {
	b := &r.box
	b.mu.Lock()
	b.reading, b.lost, b.draws = false, false, nil
	if stands {
		b.ended = time.Now()
	}
	left := len(b.notes) > 0
	b.mu.Unlock()
	if left {
		time.AfterFunc(holdNotes, r.flushNotes)
	}
}

// eraseBox removes the box of the line that was just read. Notices that came
// meanwhile take its place, and one that comes now waits until the box is gone.
func (r *rlReader) eraseBox(w io.Writer, line string) {
	b := &r.box
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ended.IsZero() {
		return
	}
	notes := b.notes
	b.ended, b.notes = time.Time{}, nil
	var out strings.Builder
	out.WriteString("\r" + theme.CursorUp(r.rows+2+b.gap) + theme.ClearBelow)
	if len(notes) > 0 {
		b.shown, b.gap = append(b.shown, notes...), 1
		out.WriteString(strings.Join(notes, "\n") + "\n")
	}
	out.WriteString(strings.Repeat("\n", b.gap))
	fmt.Fprint(w, out.String())
	b.keep = !b.answer && strings.TrimSpace(line) == ""
}

// Note keeps a line for the next box, which prints it above itself.
func (r *rlReader) Note(text string) {
	r.box.mu.Lock()
	r.box.notes = append(r.box.notes, noteText(text))
	r.box.mu.Unlock()
}

// Above prints whole lines above the box and draws the box again. When there is
// no box it runs print, and no box opens before that is done. It reports whether
// the box took the lines. Any goroutine may call it.
func (r *rlReader) Above(text string, print func()) bool {
	b := &r.box
	b.mu.Lock()
	if !b.reading && b.ended.IsZero() && !b.keep {
		defer b.mu.Unlock()
		print()
		return false
	}
	b.notes = append(b.notes, noteText(text))
	reading := b.reading
	b.mu.Unlock()
	if reading {
		r.sh.Keys.RequestRefresh()
	} else {
		time.AfterFunc(holdNotes, r.flushNotes)
	}
	return true
}

// flushNotes prints the notes that no box took.
func (r *rlReader) flushNotes() {
	b := &r.box
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reading || len(b.notes) == 0 {
		return
	}
	if wait := holdNotes - time.Since(b.ended); wait > 0 {
		// This call is for the box of an earlier line.
		time.AfterFunc(wait, r.flushNotes)
		return
	}
	for _, n := range b.notes {
		ui.WriteNotice(os.Stdout, n)
	}
	// The place of the last box cannot be found below them.
	b.notes, b.ended, b.keep = nil, time.Time{}, false
}

// Redraw runs draw, which repaints the text that ends where the box begins, and
// draws the box again below it. When no line is being read it only runs draw.
// Any goroutine may call it.
func (r *rlReader) Redraw(draw func()) {
	b := &r.box
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case b.reading:
		b.draws = append(b.draws, draw)
		r.sh.Keys.RequestRefresh()
	case b.ended.IsZero():
		draw()
	}
}

// redrawLost draws the whole box where the cursor stands: something else erased
// the old one.
func (r *rlReader) redrawLost() {
	b := &r.box
	b.mu.Lock()
	reading := b.reading
	b.lost = reading
	b.mu.Unlock()
	if reading {
		r.sh.Keys.RequestRefresh()
	}
}

// paintTop draws what stands above the typed text when something of it changed,
// and keeps free rows for the text. readline asks for it before it writes a
// redraw, so the cursor still stands where the last one left it.
func (r *rlReader) paintTop(line []rune, cursor int, first bool) {
	b := &r.box
	b.mu.Lock()
	notes, draws, lost := b.notes, b.draws, b.lost || first
	b.notes, b.draws, b.lost = nil, nil, false
	b.mu.Unlock()
	width := theme.TermWidth()
	rule := wordRule(r.boxWord(), boxWidth())
	before := string(line[:min(max(cursor, 0), len(line))])
	if len(notes)+len(draws) == 0 && !lost && rule == b.rule && width == b.width {
		r.makeRoom(line, cursor)
		b.before = before
		return
	}
	var out strings.Builder
	switch {
	case lost && !first:
		b.shown, b.gap = nil, 0
	case !lost:
		up := r.rowsToRule(width) + b.gap
		if len(draws) > 0 {
			for _, n := range b.shown {
				up += theme.VisualLines(n, width)
			}
			notes = append(b.shown, notes...)
			b.shown, b.gap = nil, 0
		}
		out.WriteString("\r" + theme.CursorUp(up) + theme.ClearBelow)
	}
	if len(draws) > 0 {
		fmt.Fprint(os.Stdout, out.String())
		out.Reset()
		for _, draw := range draws {
			draw()
		}
	}
	for _, n := range notes {
		out.WriteString(n + "\n")
		b.gap = 1
	}
	b.shown = append(b.shown, notes...)
	out.WriteString(strings.Repeat("\n", b.gap) + rule + "\n")
	// readline moves up from the row where it left the cursor.
	indent := theme.VisibleWidth(r.prompt)
	rows, row := rowsBelow(string(line), indent, width), rowsBelow(before, indent, width)
	free := max(rows, r.row) + 1
	out.WriteString(strings.Repeat("\n", free) + theme.CursorUp(free-r.row))
	fmt.Fprint(os.Stdout, out.String())
	r.rows, r.row = rows, row
	b.rule, b.width, b.before = rule, width, before
}

// rowsToRule is how far the upper rule is above the cursor. A terminal that got
// another width may have wrapped the rule and the text again.
func (r *rlReader) rowsToRule(width int) int {
	b := &r.box
	if width == b.width || !rewraps() {
		return 1 + r.row
	}
	return theme.VisualLines(b.rule, width) + rowsBelow(b.before, theme.VisibleWidth(r.prompt), width)
}

// rewraps says whether the terminal wraps old lines again when its width
// changes. Most do.
func rewraps() bool {
	kind := os.Getenv("TERM")
	return os.Getenv("XTERM_VERSION") == "" && kind != "linux" && !strings.HasPrefix(kind, "st-") &&
		(os.Getenv("STY") == "" || os.Getenv("TMUX") != "")
}

// below is everything under the typed text.
func (r *rlReader) below() string {
	width := boxWidth()
	menu, last := "", ""
	switch {
	case r.at != nil && r.at.Open():
		menu, last = r.at.lookRows(width), r.keyLine(r.at.lookKeys(), width)
	case r.menu != nil && r.menu.Open():
		menu, last = r.menu.lookRows(width), r.keyLine(r.menu.lookKeys(), width)
	case r.box.status != nil:
		last = lookStatus(r.box.status(), width)
	case r.footer != nil:
		last = r.footer()
	}
	out := frameRule(width)
	if menu != "" {
		out = "\n" + menu + "\n\n" + out
	}
	end := width
	if last != "" {
		out += "\n" + last
		end = theme.VisibleWidth(last)
	}
	if end >= theme.TermWidth() {
		// readline clears the rest of the row after this text. On a full row that
		// is the last letter, so it gets an empty row to clear.
		out += "\n"
	}
	return out
}

// questionAbove prints the text of a question above its box when it has no room
// before the answer, and returns the prompt that is left.
func questionAbove(prompt string) string {
	width := boxWidth()
	if !strings.Contains(prompt, "\n") && theme.VisibleWidth(prompt)+8 <= width {
		return prompt
	}
	text := strings.Join(wrapKeep(strings.TrimSpace(theme.StripANSI(prompt)), width), "\n")
	fmt.Fprint(os.Stdout, text+"\n\n")
	return theme.Style(theme.Accent, "› ")
}
