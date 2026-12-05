package repl

import "strings"

// StripTerminalNoise removes terminal control sequences from one input line:
// CSI (ESC [ ... final byte), OSC and the other string sequences (ESC ] / P /
// X / ^ / _ ... ended by BEL or ESC \), two-byte ESC sequences and C0 control
// characters other than tab and newline (multi-line input keeps its lines). A terminal that types its own sequences into a
// fresh shell (VS Code shell integration "ESC ] 633 ; ...", bracketed paste
// markers) then leaves an empty line, and an empty line never starts a turn
// (0.7.1 A14). Printable text, including non-ASCII, is kept unchanged.
func StripTerminalNoise(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return (r < 0x20 && r != '\t' && r != '\n') || r == 0x7f }) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == 0x1b:
			i = skipEscape(s, i)
		case (c < 0x20 && c != '\t' && c != '\n') || c == 0x7f:
			i++
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// skipEscape returns the index just past the escape sequence starting at i.
func skipEscape(s string, i int) int {
	i++ // ESC
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[': // CSI: parameters and intermediates, then one final byte 0x40-0x7e
		i++
		for i < len(s) && (s[i] < 0x40 || s[i] > 0x7e) {
			i++
		}
		if i < len(s) {
			i++
		}
		return i
	case ']', 'P', 'X', '^', '_': // string sequences end with BEL or ESC \
		i++
		for i < len(s) {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
			i++
		}
		return i
	case 'O', 'N': // SS3 / SS2: one more byte
		if i+1 < len(s) {
			return i + 2
		}
		return i + 1
	default: // two-byte sequence (ESC 7, ESC =, ...)
		return i + 1
	}
}
