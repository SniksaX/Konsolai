package sandbox

import (
	"cmp"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file finds text that a diff shows differently from what a program
// reads. Each finding is marked in the diff, and the file is held.

const (
	// maxGap is the widest run of spaces inside or before code, in columns
	// with a tab as 4. A wider one can push code off the screen.
	maxGap = 60
	// maxEmptyLines is the same from top to bottom.
	maxEmptyLines = 60
)

// blank holds characters that Unicode counts as letters, marks or symbols but
// that show nothing: joiners, fillers, vowel carriers, variation selectors and
// the empty braille cell.
var blank = &unicode.RangeTable{
	R16: []unicode.Range16{{0x034f, 0x034f, 1}, {0x115f, 0x1160, 1}, {0x17b4, 0x17b5, 1}, {0x180b, 0x180f, 1}, {0x2800, 0x2800, 1},
		{0x3164, 0x3164, 1}, {0xfe00, 0xfe0f, 1}, {0xffa0, 0xffa0, 1}},
	R32: []unicode.Range32{{0x1d159, 0x1d159, 1}, {0xe0000, 0xe0fff, 1}},
}

// invisible reports characters that show nothing or break the line. Besides
// blank these are all characters Unicode does not call graphic: controls,
// direction marks, line and paragraph separators, tags, private and unassigned
// ones.
func invisible(r rune) bool {
	return r != '\t' && r != '\n' && !unicode.IsGraphic(r) || unicode.Is(blank, r)
}

// oddSpace reports spaces other than the common one. The two no-break spaces
// are normal in French text, so they are marked but hold nothing.
func oddSpace(r rune) (odd, normal bool) {
	return r != ' ' && unicode.Is(unicode.Zs, r), r == 0x00a0 || r == 0x202f
}

// hidesText is for names, which must not even break the line.
func hidesText(s string) bool {
	if !utf8.ValidString(s) || strings.ContainsAny(s, "\r\n\t") {
		return true
	}
	_, hidden := markLine(s)
	return hidden == hiddenChars
}

// Visible writes what a terminal or a page would not show, or would obey, as
// <U+202E>. It keeps line breaks and tabs. Every text of a command that a
// question shows goes through it.
func Visible(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r", "<U+000D>"), "\n")
	for i, l := range lines {
		lines[i], _ = markLine(l)
	}
	return strings.Join(lines, "\n")
}

var reColor = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// NoColors removes the codes that only set a color or a style. Everything else
// that a terminal obeys stays, and Visible marks it.
func NoColors(s string) string { return reColor.ReplaceAllString(s, "") }

// VisibleName is Visible for a file name, which stays on one line.
func VisibleName(s string) string {
	return Visible(strings.NewReplacer("\n", "<U+000A>", "\t", "<U+0009>").Replace(s))
}

// ShownCommand is Visible for a command. Its line breaks stay, and every line
// after the first begins with "> ", as in a shell, so that none of them can look
// like a line of Konsolai. Every other invisible character is marked.
func ShownCommand(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.ReplaceAll(Visible(strings.ReplaceAll(s, "\t", "<U+0009>")), "\n", "\n> ")
}

// FirstLine is the first line of a command, for the middle of a sentence. It says
// when there is more.
func FirstLine(s string) string {
	first, _, more := strings.Cut(strings.TrimSpace(s), "\n")
	if first = VisibleName(strings.TrimSuffix(first, "\r")); more {
		first += " ..."
	}
	return first
}

// ShownName is VisibleName for a name inside a sentence or a list. A name with
// spaces, commas or other marks is put in quotes, so that it cannot read as two
// names or as words of Konsolai.
func ShownName(s string) string {
	plain := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._-/@+~", r)
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !plain(r) }) < 0 && !strings.HasSuffix(s, ".") {
		return VisibleName(s)
	}
	return `"` + strings.ReplaceAll(VisibleName(s), `"`, `\"`) + `"`
}

const (
	hiddenChars = "it has invisible characters"
	hiddenGap   = "it has code behind a long run of spaces"
	hiddenLines = "it has code behind many empty lines"
)

// endsComment reports that nothing but the end of a comment follows a long run
// of spaces: "*/", "-->", or the closing "#" or "|" of a box or a table. Then no
// code is hidden there. The diff still says how many spaces there are.
func endsComment(rest string) bool {
	switch strings.TrimRight(rest, " \t") {
	case "*/", "-->", "#", "|":
		return true
	}
	return false
}

// markLine writes the invisible characters of a line as <U+202E> and a long
// run of spaces as <400 spaces>. It returns what was hidden, or "".
func markLine(line string) (marked, hidden string) {
	line, ending := strings.CutSuffix(line, "\r")
	plain := !ending
	for i := 0; plain && i < len(line); i++ {
		plain = line[i] >= 0x20 && line[i] < 0x7f || line[i] == '\t'
	}
	if plain && len(line) <= maxGap/4 {
		return line, ""
	}
	var b strings.Builder
	runes := []rune(line)
	for i := 0; i < len(runes); {
		width, end := 0, i
		for ; end < len(runes) && (runes[end] == '\t' || unicode.Is(unicode.Zs, runes[end])); end++ {
			if width++; runes[end] == '\t' {
				width += 3
			}
		}
		if width > maxGap && end < len(runes) {
			fmt.Fprintf(&b, "<%d spaces>", end-i)
			if hidden == "" && !endsComment(string(runes[end:])) {
				hidden = hiddenGap
			}
			i = end
			continue
		}
		for ; i < end; i++ {
			odd, normal := oddSpace(runes[i])
			if odd {
				fmt.Fprintf(&b, "<U+%04X>", runes[i])
			} else {
				b.WriteRune(runes[i])
			}
			if odd && !normal {
				hidden = hiddenChars
			}
		}
		if i == len(runes) {
			break
		}
		if invisible(runes[i]) && !inEmoji(runes, i) {
			fmt.Fprintf(&b, "<U+%04X>", runes[i])
			hidden = hiddenChars
		} else {
			b.WriteRune(runes[i])
		}
		i++
	}
	if ending {
		b.WriteByte('\r')
	}
	return b.String(), hidden
}

// inEmoji reports a selector or a joiner that belongs to an emoji: one
// selector behind a symbol, or a joiner between two symbols. More of them, or
// one behind a letter, can carry a hidden text.
func inEmoji(r []rune, i int) bool {
	symbol := func(j int) bool {
		return j >= 0 && j < len(r) && (unicode.Is(unicode.So, r[j]) && !invisible(r[j]) || r[j] >= 0x1f3fb && r[j] <= 0x1f3ff)
	}
	switch r[i] {
	case 0xfe0f:
		keycap := i > 0 && i+1 < len(r) && r[i+1] == 0x20e3 && strings.ContainsRune("0123456789#*", r[i-1])
		return symbol(i-1) || keycap
	case 0x200d:
		return (symbol(i-1) || i > 1 && r[i-1] == 0xfe0f && symbol(i-2)) && symbol(i+1)
	}
	return false
}

// markDiff marks a diff. Only added lines hold the file: what was there before
// is not this change's.
func markDiff(text string) (marked, hidden string) {
	lines := strings.SplitAfter(text, "\n")
	// The header is told by its place: an added line can start with "++ b/".
	header := 0
	if strings.HasPrefix(text, "--- ") {
		header = 2
	}
	var b strings.Builder
	empty := 0
	for i, l := range lines {
		body, end := strings.CutSuffix(l, "\n")
		sign, rest := "", body
		if body != "" {
			sign, rest = body[:1], body[1:]
		}
		m, why := markLine(rest)
		if sign == "+" && i >= header {
			if strings.TrimSpace(rest) == "" {
				empty++
			} else {
				if empty > maxEmptyLines {
					fmt.Fprintf(&b, "(%d empty lines above)\n", empty)
					why = cmp.Or(why, hiddenLines)
				}
				empty = 0
			}
			hidden = cmp.Or(hidden, why)
		} else {
			empty = 0
		}
		b.WriteString(sign + m)
		if end {
			b.WriteByte('\n')
		}
	}
	return b.String(), hidden
}
