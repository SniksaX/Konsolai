package repl

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/rivo/uniseg"
)

// clean makes a name or a text from a file, a server or the settings safe for
// one row: no control character, and nothing that turns the direction of the
// text around.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n':
			return ' '
		case unicode.IsControl(r), r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, s)
}

var colorRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// noteText is clean for lines that have colors.
func noteText(s string) string {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		var b strings.Builder
		at := 0
		for _, m := range colorRe.FindAllStringIndex(l, -1) {
			b.WriteString(clean(l[at:m[0]]) + l[m[0]:m[1]])
			at = m[1]
		}
		lines[i] = b.String() + clean(l[at:])
	}
	return strings.Join(lines, "\n")
}

// cut shortens a text without colors to width columns.
func cut(s string, width int) string {
	if theme.DisplayWidth(s) <= width {
		return s
	}
	if width < 1 {
		return ""
	}
	var b strings.Builder
	n := 0
	for gr := uniseg.NewGraphemes(s); gr.Next(); {
		w := theme.DisplayWidth(gr.Str())
		if n+w > width-1 {
			break
		}
		b.WriteString(gr.Str())
		n += w
	}
	return b.String() + "…"
}

// cutHead is cut for a path: its end says more than its beginning.
func cutHead(s string, width int) string {
	if theme.DisplayWidth(s) <= width {
		return s
	}
	if width < 1 {
		return ""
	}
	rs := []rune(s)
	for len(rs) > 0 && theme.DisplayWidth(string(rs)) > width-1 {
		rs = rs[1:]
	}
	return "…" + string(rs)
}

// wrapKeep wraps text at spaces and keeps its line breaks, its indentation and
// every word. A word that is longer than a row goes on in the next one.
func wrapKeep(text string, width int) []string {
	width = max(width, 1)
	var out []string
	for _, line := range strings.Split(text, "\n") {
		for {
			end, next := rowEnd(line, width)
			out = append(out, strings.TrimRight(line[:end], " "))
			if next >= len(line) {
				break
			}
			line = line[next:]
		}
	}
	return out
}

// rowEnd is where the first row of line ends and where the next one begins.
func rowEnd(line string, width int) (end, next int) {
	n, pos, brk := 0, 0, 0
	word, space := false, false
	for gr := uniseg.NewGraphemes(line); gr.Next(); {
		s := gr.Str()
		if s == " " {
			space = word
			pos++
			n++
			continue
		}
		if space {
			brk, space = pos, false
		}
		word = true
		w := theme.DisplayWidth(s)
		if n+w > width {
			switch {
			case brk > 0:
				return brk, brk
			case pos > 0:
				return pos, pos
			}
		}
		pos += len(s)
		n += w
	}
	return len(line), len(line)
}

// lookEcho is the submitted text as it stays on the screen: complete, with its
// own line breaks, and two spaces under the mark.
func lookEcho(text string) string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, strings.ReplaceAll(StripTerminalNoise(text), "\t", "    "))
	rows := wrapKeep(text, boxWidth()-6)
	for i, row := range rows {
		if i > 0 && row != "" {
			rows[i] = "  " + row
		}
	}
	return theme.Style(theme.Accent, "› ") + strings.Join(rows, "\n")
}
