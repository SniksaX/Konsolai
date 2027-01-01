package look

import (
	"bufio"
	"bytes"
	"slices"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// Secret is a value that must not leave the computer in a picture. Name says to
// the user what it is, and never holds the value.
type Secret struct{ Name, Value string }

// EnvSecrets are the values of a file such as .env.
func EnvSecrets(file string, text []byte) (out []Secret) {
	in := bufio.NewScanner(bytes.NewReader(text))
	in.Buffer(nil, 1<<20)
	add := func(name, value string) {
		if counts(value) {
			out = append(out, Secret{Name: name + " from " + file, Value: value})
		}
	}
	for in.Scan() {
		name, value, ok := strings.Cut(strings.TrimSpace(in.Text()), "=")
		name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "export "))
		if !ok || name == "" || strings.HasPrefix(name, "#") {
			if line := strings.TrimSpace(in.Text()); !ok && !strings.HasPrefix(line, "#") {
				add("a line", strings.Trim(line, `"'`)) // a value over several lines, such as a private key
			}
			continue
		}
		value = strings.TrimSpace(value)
		if q := value[:min(1, len(value))]; q == `"` || q == "'" || q == "`" {
			if inner, _, closed := strings.Cut(value[1:], q); closed {
				value = inner
			} else {
				value = value[1:]
			}
		} else {
			// Some readers take the rest after a # as a comment, and some do not.
			if short, _, cut := strings.Cut(value, " #"); cut {
				add(name, strings.TrimSpace(short))
			}
		}
		add(name, value)
	}
	if in.Err() != nil {
		out = append(out, Secret{Name: file + ", which could not be read"})
	}
	return out
}

// counts leaves out what stands on many pages and says nothing: short values,
// ports and the words for yes and no.
func counts(value string) bool {
	value = squeeze(value)
	digits := strings.Trim(value, "0123456789") == ""
	return len([]rune(value)) >= 4 && !(digits && len(value) < 6) && !slices.Contains([]string{"true", "false", "null", "none"}, value)
}

// squeeze makes two spellings of a text equal: a page can break a value over
// lines and elements, and show it in capitals.
func squeeze(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) || !unicode.IsPrint(c) {
			return -1
		}
		return unicode.ToLower(c)
	}, s)
}

// holds reports whether a text shows the value. A short one must stand alone:
// "test" is not in "latest".
func holds(text, squeezed, value string) bool {
	v := squeeze(value)
	if v == "" {
		return false
	}
	if len([]rune(v)) >= 8 {
		return strings.Contains(squeezed, v)
	}
	part := func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) }
	text = strings.ToLower(text)
	for from := 0; ; {
		i := strings.Index(text[from:], v)
		if i < 0 {
			return false
		}
		at := from + i
		before, after := []rune(text[max(0, at-4):at]), []rune(text[at+len(v):min(len(text), at+len(v)+4)])
		if (len(before) == 0 || !part(before[len(before)-1])) && (len(after) == 0 || !part(after[0])) {
			return true
		}
		from = at + 1
	}
}

// hidden stands for a text that holds a secret.
const hidden = "[not shown: it holds a secret value]"

// Hide takes the secrets out of every text of the report. why says why no
// picture of it may leave the computer, or is "". Text inside a picture or a
// canvas of the page cannot be read, so it is not found.
func (r *Report) Hide(secrets []Secret) (why string) {
	var names []string
	found := func(text string) bool {
		squeezed, hit := squeeze(text), false
		for _, s := range secrets {
			if s.Value != "" && holds(text, squeezed, s.Value) {
				hit = true
				if !slices.Contains(names, s.Name) {
					names = append(names, s.Name)
				}
			}
		}
		if redact.String(text) != text {
			hit = true
			if len(names) == 0 {
				names = append(names, "something that looks like a key or a password")
			}
		}
		return hit
	}
	hide := func(s *string) {
		if found(*s) {
			*s = hidden
		}
	}
	hide(&r.Failed)
	hide(&r.Output)
	unread, moved := false, false
	for i := range r.Views {
		v := &r.Views[i]
		found(v.Words)
		found(v.Before)
		unread, moved = unread || v.Unread, moved || v.Moved
		v.Words, v.Before = "", ""
		hide(&v.URL)
		hide(&v.Title)
		hide(&v.Measured)
		for j := range v.Findings {
			hide(&v.Findings[j].Said)
			hide(&v.Findings[j].Note)
		}
		for j := range v.Parts {
			hide(&v.Parts[j].Name)
			hide(&v.Parts[j].Text)
		}
		for j := range v.Outside {
			hide(&v.Outside[j])
		}
	}
	for _, s := range secrets {
		if s.Value == "" { // a file with values that nobody could read
			names = append(names, s.Name)
		}
	}
	switch {
	case len(names) > 3:
		names = append(names[:3], "more")
		fallthrough
	case len(names) > 0:
		// A script can write a value in another way, where no search finds it.
		for i := range r.Views {
			if r.Views[i].Measured != "" {
				r.Views[i].Measured = hidden
			}
		}
		return "a secret value is on the page or cannot be ruled out: " + strings.Join(names, ", ")
	case unread:
		return "the text of the page could not be read, so nobody knows whether it shows a secret value"
	case moved:
		return "the page did not hold still for the picture, so nobody knows whether it shows a secret value"
	}
	return ""
}
