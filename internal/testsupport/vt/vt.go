// Package vt is a small terminal for tests: it shows what the user sees after
// all cursor movements, with the lines that scrolled away.
package vt

import (
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

type cell struct {
	ch    string // "" is the second half of a wide character
	style string
}

type row struct {
	cells []cell
	// more says that the terminal broke the line here.
	more bool
}

// Screen is the terminal. It is safe for several goroutines.
type Screen struct {
	mu       sync.Mutex
	w, h     int
	rows     []row // the scrolled ones first, then h rows
	r, c     int   // r counts in rows
	sr, sc   int
	style    string
	rest     string
	Hidden   bool // the cursor
	Backgrnd bool // a background was painted
	// Raw is a terminal in raw mode, where a new line keeps the column.
	Raw bool
}

// New is an empty screen.
func New(w, h int) *Screen {
	s := &Screen{w: w, h: h}
	for range h {
		s.rows = append(s.rows, row{})
	}
	return s
}

// Size is the width and the height of the terminal.
func (s *Screen) Size() (w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w, s.h
}

func (s *Screen) top() int { return len(s.rows) - s.h }

var token = regexp.MustCompile(`^(?:\x1b\[([0-9;?<>=: ]*)([@-~])|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()][A-Z0-9]|\x1b[^\[\]()])`)

func (s *Screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	text := s.rest + string(p)
	s.rest = ""
	for len(text) > 0 {
		switch text[0] {
		case 0x1b:
			m := token.FindStringSubmatch(text)
			if m == nil {
				if len(text) < 200 {
					s.rest = text
					return len(p), nil
				}
				text = text[1:]
				continue
			}
			s.escape(m)
			text = text[len(m[0]):]
			continue
		case '\r':
			s.c = 0
		case '\n':
			s.down(false)
			if !s.Raw {
				s.c = 0
			}
		case '\b':
			s.c = max(min(s.c, s.w-1)-1, 0)
		case '\t':
			s.c = min(s.c/8*8+8, s.w-1)
		default:
			if text[0] < 0x20 || text[0] == 0x7f {
				break
			}
			if !utf8.FullRuneInString(text) {
				s.rest = text
				return len(p), nil
			}
			g, rest, width, _ := uniseg.FirstGraphemeClusterInString(text, -1)
			s.put(g, max(width, 1))
			text = rest
			continue
		}
		text = text[1:]
	}
	return len(p), nil
}

func (s *Screen) put(g string, width int) {
	if s.c+width > s.w {
		s.down(true)
		s.c = 0
	}
	r := &s.rows[s.r]
	for len(r.cells) < s.c+width {
		r.cells = append(r.cells, cell{ch: " "})
	}
	r.cells[s.c] = cell{g, s.style}
	for i := 1; i < width; i++ {
		r.cells[s.c+i] = cell{"", s.style}
	}
	s.c += width
}

func (s *Screen) down(more bool) {
	if more { // a line feed keeps the mark of a line that was broken earlier
		s.rows[s.r].more = true
	}
	s.r++
	if s.r == len(s.rows) {
		s.rows = append(s.rows, row{})
	}
}

func (s *Screen) cut(r, from, to int) {
	cells := s.rows[r].cells
	if to >= len(cells) {
		s.rows[r].cells = cells[:min(from, len(cells))]
		s.rows[r].more = false
		return
	}
	for i := from; i < to; i++ {
		cells[i] = cell{ch: " "}
	}
}

func (s *Screen) escape(m []string) {
	arg, k := m[1], m[2]
	switch {
	case m[0] == "\x1b7", k == "s" && arg == "":
		s.sr, s.sc = s.r-s.top(), s.c
	case m[0] == "\x1b8", k == "u" && arg == "":
		s.r, s.c = s.top()+s.sr, s.sc
	}
	if k == "" {
		return
	}
	if strings.HasPrefix(arg, "?") {
		if arg == "?25" {
			s.Hidden = k == "l"
		}
		return
	}
	var a []int
	for _, x := range strings.Split(arg, ";") {
		n, _ := strconv.Atoi(x)
		a = append(a, n)
	}
	n := max(a[0], 1)
	switch k {
	case "A":
		s.r = max(s.r-n, s.top())
		s.c = min(s.c, s.w-1)
	case "B":
		s.r = min(s.r+n, len(s.rows)-1)
	case "C":
		s.c = min(s.c+n, s.w-1)
	case "D":
		s.c = max(min(s.c, s.w-1)-n, 0)
	case "G":
		s.c = min(n, s.w) - 1
	case "H":
		s.r, s.c = s.top()+min(n, s.h)-1, 0
		if len(a) > 1 {
			s.c = min(max(a[1], 1), s.w) - 1
		}
	case "K":
		switch a[0] {
		case 0:
			s.cut(s.r, min(s.c, s.w-1), s.w)
		case 1:
			s.cut(s.r, 0, s.c+1)
		case 2:
			s.cut(s.r, 0, s.w)
		}
	case "J":
		if a[0] == 0 {
			s.cut(s.r, min(s.c, s.w-1), s.w)
			for i := s.r + 1; i < len(s.rows); i++ {
				s.rows[i] = row{}
			}
		} else {
			for i := s.top(); i < len(s.rows); i++ {
				s.rows[i] = row{}
			}
		}
	case "m":
		s.sgr(arg, a)
	}
}

func (s *Screen) sgr(arg string, a []int) {
	if a[0] == 0 {
		s.style = ""
		return
	}
	for i := 0; i < len(a); i++ {
		switch {
		case a[i] == 38:
			i += 2
			if a[i-1] == 2 {
				i += 2
			}
		case a[i] == 7, a[i] >= 40 && a[i] <= 48, a[i] >= 100 && a[i] <= 107:
			s.Backgrnd = true
		}
	}
	s.style = arg
}

// Resize changes the size as most terminals do: broken lines are joined and
// broken again.
func (s *Screen) Resize(w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []row
	last, old := len(s.rows), s.r
	for last > s.r+1 && len(s.rows[last-1].cells) == 0 {
		last--
	}
	for i := 0; i < last; i++ {
		start := i
		var cells []cell
		at := -1
		for ; ; i++ {
			if i == old {
				at = len(cells) + s.c
			}
			cells = append(cells, s.rows[i].cells...)
			if !s.rows[i].more || i+1 >= last {
				break
			}
			for len(cells) < (i-start+1)*s.w {
				cells = append(cells, cell{ch: " "})
			}
		}
		first := len(out)
		for len(cells) > w {
			out = append(out, row{cells: cells[:w:w], more: true})
			cells = cells[w:]
		}
		out = append(out, row{cells: cells})
		if at >= 0 {
			s.r, s.c = first+at/w, at%w
			for len(out) <= s.r {
				out = append(out, row{})
			}
		}
	}
	for len(out) < h {
		out = append(out, row{})
	}
	s.rows, s.w, s.h = out, w, h
	if s.r < s.top() {
		s.rows = s.rows[:max(s.r+1, h)]
	}
}

func text(r row) string {
	var b strings.Builder
	for _, c := range r.cells {
		b.WriteString(c.ch)
	}
	return strings.TrimRight(b.String(), " ")
}

func (s *Screen) lines(from int) []string {
	var out []string
	for _, r := range s.rows[from:] {
		out = append(out, text(r))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// Text is what is on the screen now, without empty lines at the end.
func (s *Screen) Text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines(s.top()), "\n")
}

// All is Text with the lines that scrolled away.
func (s *Screen) All() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines(0), "\n")
}

// Scrolled is how many rows left the screen at the top.
func (s *Screen) Scrolled() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.top()
}

// Cursor is the row on the screen and the column, from 0.
func (s *Screen) Cursor() (row, col int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.r - s.top(), min(s.c, s.w-1)
}

// ANSI is All with its colors.
func (s *Screen) ANSI() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	n := len(s.lines(0))
	for _, r := range s.rows[:n] {
		style := ""
		for _, c := range r.cells {
			if c.style != style {
				b.WriteString("\x1b[0m")
				if c.style != "" {
					b.WriteString("\x1b[" + c.style + "m")
				}
				style = c.style
			}
			b.WriteString(c.ch)
		}
		if style != "" {
			b.WriteString("\x1b[0m")
		}
		b.WriteByte('\n')
	}
	return b.String()
}
