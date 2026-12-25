package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/rivo/uniseg"

	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

// seg is one styled part of a line; the plain text is cut before styling, so
// a cut line keeps its colors.
type seg struct {
	text  string
	style func(string) string
}

func role(r theme.Role) func(string) string {
	return func(s string) string { return theme.Style(r, s) }
}

var (
	asMuted   = role(theme.Muted)
	asSubtle  = role(theme.Subtle)
	asAccent  = role(theme.Accent)
	asSuccess = role(theme.Success)
	asError   = role(theme.Error)
	asWarn    = role(theme.Warn)
)

func plain(text string) seg { return seg{text: text} }
func muted(text string) seg { return seg{text: text, style: asMuted} }

func segsWidth(segs []seg) (n int) {
	for _, s := range segs {
		n += theme.DisplayWidth(s.text)
	}
	return n
}

// cutSegs joins the segments, cut to width with "…" when they do not fit.
func cutSegs(width int, segs ...seg) string {
	var b strings.Builder
	if segsWidth(segs) <= width {
		for _, sg := range segs {
			b.WriteString(styled(sg))
		}
		return b.String()
	}
	used := 0
	for _, sg := range segs {
		w := theme.DisplayWidth(sg.text)
		if used+w <= width-1 {
			b.WriteString(styled(sg))
			used += w
			continue
		}
		b.WriteString(styled(seg{text: cutText(sg.text, width-1-used) + "…", style: sg.style}))
		break
	}
	return b.String()
}

func styled(s seg) string {
	if s.style == nil || s.text == "" {
		return s.text
	}
	return s.style(s.text)
}

// cutText keeps the leading graphemes of s that fit in width columns.
func cutText(s string, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	n := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		w := theme.DisplayWidth(gr.Str())
		if n+w > width {
			break
		}
		b.WriteString(gr.Str())
		n += w
	}
	return b.String()
}

// apart puts right at the right edge of width. The left part is cut when both
// do not fit.
func apart(width int, left, right []seg) string {
	if len(right) == 0 {
		return cutSegs(width, left...)
	}
	r := segsWidth(right)
	room := max(width-r-2, 1)
	line := cutSegs(room, left...)
	return line + strings.Repeat(" ", max(width-r-theme.VisibleWidth(line), 0)) + cutSegs(width, right...)
}

// clean makes text of a model, a command or a file safe for one line: colors,
// control characters and characters that turn or hide text are dropped.
func clean(s string) string {
	s = theme.StripANSI(strings.ReplaceAll(s, "\t", "    "))
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != '\u200d' {
			return -1
		}
		return r
	}, s)
}

// cleanLine is clean without extra spaces.
func cleanLine(s string) string { return strings.Join(strings.Fields(clean(s)), " ") }

// wrapCells breaks text at spaces into lines of width columns, and a longer word
// where it must. Spaces inside a line stay, so that columns of code do.
func wrapCells(text string, width int) []string {
	width = max(width, 4)
	var out []string
	for _, para := range strings.Split(text, "\n") {
		para = strings.TrimRight(para, " ")
		for theme.DisplayWidth(para) > width {
			head := cutText(para, width)
			if rest := para[len(head):]; !strings.HasPrefix(rest, " ") {
				if i := strings.LastIndexByte(head, ' '); i > 0 && strings.TrimSpace(head[:i]) != "" {
					head = head[:i]
				}
			}
			if head == "" { // one character wider than the line
				break
			}
			out = append(out, strings.TrimRight(head, " "))
			para = strings.TrimLeft(para[len(head):], " ")
		}
		out = append(out, para)
	}
	return out
}

// shortTime is 0.7s below ten seconds, then 14s, then 2m 05s.
func shortTime(d time.Duration) string {
	switch {
	case d < 9950*time.Millisecond:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return wholeTime(d)
	}
}

func wholeTime(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm %02ds", s/60, s%60)
}

// shortCount is 950, 1.2k or 65k.
func shortCount(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 9950:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%dk", (n+500)/1000)
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
