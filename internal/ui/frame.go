package ui

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// fkey is one key of a question. short is the label for a narrow terminal.
type fkey struct{ key, label, short string }

// frame is a question on the screen: the title is in its top edge and the keys
// are in its bottom edge.
type frame struct {
	tone   func(string) string
	title  string
	counts []seg // at the right of the top edge
	blocks []block
	keys   []fkey
}

// block draws one group of lines for a width. Between blocks is an empty line.
type block func(width int) []string

// bodyWidth is the width of the content for a terminal of width columns.
func bodyWidth(width int) int {
	if width < lookFrame {
		return width - 1
	}
	return width - 6
}

// lines draws the frame. Nothing in it is ever cut: what does not fit in an edge
// goes into the body, and what does not fit there wraps.
func (f frame) lines(width int) []string {
	inner := bodyWidth(width)
	title := reveal(f.title)
	var body []string
	add := func(lines []string) {
		if len(lines) > 0 && len(body) > 0 {
			body = append(body, "")
		}
		body = append(body, lines...)
	}
	framed := width >= lookFrame
	atEdge := framed && theme.DisplayWidth(title) <= width-6
	if !atEdge {
		add(styledLines(title, theme.Bold, inner))
	}
	counts := f.counts
	if !atEdge || theme.DisplayWidth(title)+segsWidth(counts) > width-9 {
		add(wrapSegs(counts, inner))
		counts = nil
	}
	for _, b := range f.blocks {
		add(b(inner))
	}
	keys := f.keySegs(false)
	if segsWidth(keys) > width-6 {
		keys = f.keySegs(true)
	}
	keysIn := !framed || segsWidth(keys) > width-6
	if keysIn {
		add(f.keyLines(inner))
	}
	var out []string
	if !framed {
		for _, l := range body {
			if l != "" {
				l = " " + l
			}
			out = append(out, l)
		}
		return out
	}
	top := []seg{{"╭─", f.tone}}
	if atEdge {
		top = append(top, plain(" "), seg{title, theme.Bold}, plain(" "))
	}
	right := []seg{{"─╮", f.tone}}
	if len(counts) > 0 {
		right = append(append([]seg{plain(" ")}, counts...), plain(" "), right[0])
	}
	out = append(out, f.edge(width, top, right))
	side := styled(seg{"│", f.tone})
	row := func(l string) {
		out = append(out, side+"  "+l+strings.Repeat(" ", max(inner-theme.VisibleWidth(l), 0))+"  "+side)
	}
	row("")
	for _, l := range body {
		row(l)
	}
	if len(body) > 0 {
		row("")
	}
	bottom := []seg{{"╰─", f.tone}}
	if !keysIn {
		bottom = append(append(append(bottom, plain(" ")), keys...), plain(" "))
	}
	return append(out, f.edge(width, bottom, []seg{{"╯", f.tone}}))
}

func (f frame) edge(width int, left, right []seg) string {
	line := append(append([]seg(nil), left...), seg{strings.Repeat("─", max(width-segsWidth(left)-segsWidth(right), 0)), f.tone})
	return cutSegs(width, append(line, right...)...)
}

func (k fkey) segs(short bool) []seg {
	label := k.label
	if short && k.short != "" {
		label = k.short
	}
	return []seg{{k.key, asAccent}, plain(" " + label)}
}

func (f frame) keySegs(short bool) (out []seg) {
	for i, k := range f.keys {
		if i > 0 {
			out = append(out, muted(" · "))
		}
		out = append(out, k.segs(short)...)
	}
	return out
}

// keyLines are the keys as lines of the body, with whole keys on each line.
func (f frame) keyLines(width int) (out []string) {
	var line []seg
	for _, k := range f.keys {
		next := k.segs(true)
		if len(line) > 0 {
			if segsWidth(line)+3+segsWidth(next) <= width {
				line = append(append(line, muted(" · ")), next...)
				continue
			}
			out = append(out, cutSegs(width, line...))
		}
		line = next
	}
	if len(line) > 0 {
		out = append(out, cutSegs(width, line...))
	}
	return out
}

// wrapSegs breaks styled text at spaces.
func wrapSegs(segs []seg, width int) []string {
	if len(segs) == 0 {
		return nil
	}
	if segsWidth(segs) <= width {
		return []string{cutSegs(width, segs...)}
	}
	var text strings.Builder
	for _, s := range segs {
		text.WriteString(s.text)
	}
	return wrapCells(text.String(), width)
}

func styledLines(text string, style func(string) string, width int) []string {
	lines := wrapCells(text, width)
	for i, l := range lines {
		lines[i] = styled(seg{l, style})
	}
	return lines
}

// say is a block with one paragraph for each text.
func say(style func(string) string, texts ...string) block {
	return func(width int) (out []string) {
		for _, t := range texts {
			if strings.TrimSpace(t) != "" {
				out = append(out, styledLines(reveal(t), style, width)...)
			}
		}
		return out
	}
}

// join puts blocks below each other without an empty line.
func join(blocks ...block) block {
	return func(width int) (out []string) {
		for _, b := range blocks {
			out = append(out, b(width)...)
		}
		return out
	}
}

// listed is a list with its first line, and a hanging indent below it.
func listed(title string, style func(string) string, lines []string) block {
	return func(width int) []string {
		if len(lines) == 0 {
			return nil
		}
		out := styledLines(title, style, width)
		for _, l := range lines {
			out = append(out, hang("  ", []seg{plain("  ")}, l, nil, width)...)
		}
		return out
	}
}

// hang wraps text behind first, and puts indent before its other lines.
func hang(indent string, first []seg, text string, style func(string) string, width int) (out []string) {
	in := max(segsWidth(first), theme.VisibleWidth(indent))
	for i, l := range wrapCells(reveal(text), width-in) {
		head := cutSegs(width, first...)
		if i > 0 {
			head = indent
		}
		out = append(out, head+styled(seg{l, style}))
	}
	return out
}

// labelled is a muted word in a column of 12, with text next to it.
func labelled(label, text string) block {
	return func(width int) []string {
		return hang(strings.Repeat(" ", labelCol), []seg{muted(label + strings.Repeat(" ", max(labelCol-len(label), 2)))}, text, nil, width)
	}
}

const (
	labelCol = 12
	nameCol  = 20
)

// frow is one file or folder of a question: its name, what is said about it and
// a number at the right.
type frow struct {
	name, text string
	right      []seg
	below      string // muted, below the row
	warn       string // in the warn color, before text
}

// rows draws files below each other. What does not fit next to a name goes below
// it, so that nothing is cut.
func rows(list ...frow) block {
	return func(width int) (out []string) {
		col := nameCol
		for _, r := range list {
			if w := theme.DisplayWidth(reveal(r.name)) + 3; w > col && w <= width/2 {
				col = w
			}
		}
		for _, r := range list {
			out = append(out, r.lines(col, width)...)
		}
		return out
	}
}

func (r frow) lines(col, width int) (out []string) {
	name, text, warn := reveal(r.name), reveal(r.text), reveal(r.warn)
	var said []seg // next to the name
	if warn != "" {
		said = append(said, seg{warn, asWarn})
	}
	if text != "" {
		if warn != "" {
			text = ", " + text
		}
		said = append(said, muted(text))
	}
	right := segsWidth(r.right)
	if right > 0 {
		right += 2
	}
	line := func(left []seg) {
		if len(r.right) == 0 {
			out = append(out, cutSegs(width, left...))
			return
		}
		out = append(out, apart(width, left, r.right))
	}
	below := func(s string, style func(string) string) {
		if s != "" {
			out = append(out, hang("  ", []seg{plain("  ")}, s, style, width)...)
		}
	}
	switch w := theme.DisplayWidth(name); {
	case w+2 <= col && col+segsWidth(said)+right <= width:
		if len(said) == 0 {
			line([]seg{plain(name)})
			break
		}
		line(append([]seg{plain(name + strings.Repeat(" ", col-w))}, said...))
	case w+2+segsWidth(said)+right <= width && len(said) > 0 && w+2 > col:
		line(append([]seg{plain(name + "  ")}, said...))
	default:
		names := wrapCells(name, width-right)
		for _, n := range names[:len(names)-1] {
			out = append(out, n)
		}
		line([]seg{plain(names[len(names)-1])})
		below(warn, asWarn)
		below(strings.TrimPrefix(text, ", "), asMuted)
	}
	below(r.below, asMuted)
	return out
}

// lineCells are the added and removed lines of a file. In a frame the numbers of
// several files stand below each other.
func lineCells(added, removed int) []seg {
	return linesCells(fmt.Sprint(added), fmt.Sprint(removed), "%5s")
}

// reveal makes text safe to draw. Unlike clean it hides nothing: a question must
// show what a terminal would not. Line breaks stay.
func reveal(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\t", "    ")
	bad := func(r rune) bool {
		return r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != '\u200d')
	}
	if strings.IndexFunc(s, bad) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if bad(r) {
			fmt.Fprintf(&b, "<U+%04X>", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
