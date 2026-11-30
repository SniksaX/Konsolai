package web

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
)

var unsafeURL = regexp.MustCompile(`(?i)(href|src)\s*=\s*"(?:javascript|data|vbscript):[^"]*"`)

// renderMarkdown renders model-controlled markdown with raw HTML disabled and
// unsafe URL schemes stripped. The browser only receives this HTML.
func renderMarkdown(src string) string {
	var buf bytes.Buffer
	if err := goldmark.New().Convert([]byte(src), &buf); err != nil {
		return ""
	}
	out := unsafeURL.ReplaceAllString(buf.String(), `$1="#"`)
	return strings.TrimSpace(out)
}
