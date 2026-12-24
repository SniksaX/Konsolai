package redact

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Hidden says how much Explain masked.
type Hidden struct {
	Places, Chars int
}

const marker = "[REDACTED:"

var markerRE = regexp.MustCompile(`\[REDACTED:[a-z]+\]`)

// Explain masks s as String does and counts what is missing, so a person who
// approves the text knows that they do not see all of it.
func Explain(s string) (string, Hidden) {
	var h Hidden
	out := mask(s, func(old, masked string) {
		// What stands before and after the marker is still visible.
		at := strings.LastIndex(masked, marker)
		end := at + strings.IndexByte(masked[at:], ']') + 1
		text := old[at : len(old)-(len(masked)-end)]
		// An earlier rule can have masked a part of it, which is counted.
		h.Places += 1 - len(markerRE.FindAllString(text, -1))
		h.Chars += utf8.RuneCountInString(markerRE.ReplaceAllString(text, ""))
	})
	return out, h
}

// String is one line for a question, or "" when nothing is masked. It does not
// guess what is masked: a short name can be a command too.
func (h Hidden) String() string {
	if h.Chars == 0 {
		return ""
	}
	places := "1 place"
	if h.Places > 1 {
		places = fmt.Sprintf("%d places", h.Places)
	}
	return fmt.Sprintf("not shown: %d characters in %s, marked [REDACTED]. It can be a secret, or code. Say yes only if you know what is there.", h.Chars, places)
}
