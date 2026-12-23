package safety

import (
	"regexp"
	"strings"
)

// quoteKind says how the shell protects one character of a word.
type quoteKind byte

const (
	quoteNone    quoteKind = iota // expanded by the shell
	quoteDouble                   // only $ still expands
	quoteLiteral                  // single quoted or escaped
)

// quotedWord is one word of a command after quote removal, with the protection
// of every byte. Expansions are not performed.
type quotedWord struct {
	text  string
	quote []quoteKind
}

// starts reports whether the word begins with an unprotected c.
func (w quotedWord) starts(c byte) bool {
	return len(w.text) > 0 && w.text[0] == c && w.quote[0] == quoteNone
}

var reHomeWord = regexp.MustCompile(`^\$(?:HOME|PWD|\{HOME\}|\{PWD\})(?:/|$)`)

// mayBecomeFlag reports whether an expansion can turn the word into an option,
// or change the option it already is.
func (w quotedWord) mayBecomeFlag() bool {
	if w.starts('$') {
		return !reHomeWord.MatchString(w.text)
	}
	if w.starts('{') || w.starts('*') || w.starts('?') || w.starts('[') {
		return true
	}
	if !strings.HasPrefix(w.text, "-") {
		return false
	}
	for i := range w.quote {
		c := w.text[i]
		if (c == '$' && w.quote[i] != quoteLiteral) || (w.quote[i] == quoteNone && strings.IndexByte("{*?[", c) >= 0) {
			return true
		}
	}
	return false
}

// quotedWords splits one command segment the way bash does. ok is false when a
// quote does not close, which also means SplitSegments cut inside a quote.
func quotedWords(s string) (words []quotedWord, ok bool) {
	var text strings.Builder
	var quote []quoteKind
	open := false
	put := func(c byte, q quoteKind) {
		text.WriteByte(c)
		quote = append(quote, q)
		open = true
	}
	flush := func() {
		if open {
			words = append(words, quotedWord{text: text.String(), quote: quote})
		}
		text.Reset()
		quote = nil
		open = false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ' ', '\t', '\n':
			flush()
		case '\\':
			if i+1 >= len(s) {
				return nil, false
			}
			i++
			put(s[i], quoteLiteral)
		case '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			open = true
			for _, b := range []byte(s[i+1 : i+1+end]) {
				put(b, quoteLiteral)
			}
			i += end + 1
		case '"':
			open = true
			for i++; ; i++ {
				if i >= len(s) {
					return nil, false
				}
				if s[i] == '"' {
					break
				}
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0 {
					i++
					put(s[i], quoteLiteral)
					continue
				}
				put(s[i], quoteDouble)
			}
		default:
			put(c, quoteNone)
		}
	}
	flush()
	return words, true
}
