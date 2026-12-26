package design

import (
	"bytes"
	"strconv"
)

// mark is the attribute that tells which start tag of the page an element came
// from.
const mark = "data-konsolai-tag"

// tag is one start tag of a page. nth counts the tags with the same text before
// it.
type tag struct {
	text string
	at   int
	nth  int
}

// startTags finds the start tags of a page. It is not a full parser: it knows
// comments, quoted values, and the elements whose content is only text.
func startTags(page []byte) (list []tag) {
	seen := map[string]int{}
	lower := bytes.ToLower(page)
	for i := 0; i < len(page); {
		n := bytes.IndexByte(page[i:], '<')
		if n < 0 {
			return list
		}
		i += n
		if bytes.HasPrefix(page[i:], []byte("<!--")) {
			end := bytes.Index(page[i+4:], []byte("-->"))
			if end < 0 {
				return list
			}
			i += 4 + end + 3
			continue
		}
		if i+1 >= len(page) || !letter(page[i+1]) {
			i++
			continue
		}
		end := tagEnd(page, i)
		if end < 0 {
			return list
		}
		text := string(page[i:end])
		list = append(list, tag{text: text, at: i, nth: seen[text]})
		seen[text]++
		name := tagName(lower[i:end])
		i = end
		switch name {
		case "script", "style", "textarea", "title", "noscript", "iframe", "xmp", "noembed", "noframes":
			close := bytes.Index(lower[i:], []byte("</"+name))
			if close < 0 {
				return list
			}
			i += close
		}
	}
	return list
}

func letter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func tagName(text []byte) string {
	end := 1
	for end < len(text) && !bytes.ContainsRune([]byte(" \t\r\n\f/>"), rune(text[end])) {
		end++
	}
	return string(text[1:end])
}

// tagEnd is the place behind the ">" of the tag at i, or -1.
func tagEnd(page []byte, i int) int {
	quote := byte(0)
	for ; i < len(page); i++ {
		switch c := page[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case (c == '"' || c == '\'') && bytes.HasSuffix(bytes.TrimRight(page[:i], " \t\r\n\f"), []byte("=")):
			quote = c
		case c == '>':
			return i + 1
		}
	}
	return -1
}

// markTags adds the number of its tag to each element, and the script right
// after the start of the head, or at the start of the page.
func markTags(page []byte, tags []tag, script string) []byte {
	var out bytes.Buffer
	from, in := 0, false
	for n, t := range tags {
		name := tagName(bytes.ToLower([]byte(t.text)))
		if name != "html" && name != "head" && !in {
			out.Write(page[from:t.at])
			out.WriteString(script)
			from, in = t.at, true
		}
		name = t.text[:1+len(name)]
		out.Write(page[from:t.at])
		out.WriteString(name + " " + mark + `="` + strconv.Itoa(n) + `"` + t.text[len(name):])
		from = t.at + len(t.text)
	}
	if !in {
		out.WriteString(script)
	}
	out.Write(page[from:])
	return out.Bytes()
}
