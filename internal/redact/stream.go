package redact

import (
	"strings"
	"unicode/utf8"
)

// StreamHold is how many bytes of streamed output a Stream holds back until
// the next chunk or the end, so a secret split across two chunks is masked as
// one: it covers the longest secret pattern of the rules.
const StreamHold = 64

// streamLineReach is how far back a cut may move to the start of a line; a
// line longer than that is cut at a space instead.
const streamLineReach = 4096

// streamMaxHold bounds the text held when no safe cut exists (one long word or
// an open PEM block), so output is never held without limit.
const streamMaxHold = 64 * 1024

// Stream masks streamed text chunk by chunk. Write returns the masked text that
// is safe to show now and keeps the tail; Flush returns the rest at the end of
// the stream. The pieces joined equal masking the whole text, in order. It is
// not safe for concurrent use.
type Stream struct {
	pending string
}

// Write adds one chunk and returns the masked text that can be shown now.
func (st *Stream) Write(chunk string) string {
	s := st.pending + chunk
	cut := streamCut(s)
	st.pending = s[cut:]
	if cut == 0 {
		return ""
	}
	return String(s[:cut])
}

// Flush returns the masked rest at the end of the stream.
func (st *Stream) Flush() string {
	s := st.pending
	st.pending = ""
	if s == "" {
		return ""
	}
	return String(s)
}

// streamCut is where s can be cut so no secret spans the cut: StreamHold bytes
// before the end, moved back to the start of its line (or after a space when
// the line is very long), and before an unfinished PEM block.
func streamCut(s string) int {
	if len(s) <= StreamHold {
		return 0
	}
	c := len(s) - StreamHold
	for c > 0 && !utf8.RuneStart(s[c]) {
		c--
	}
	if nl := strings.LastIndexByte(s[:c], '\n'); nl >= 0 && c-nl <= streamLineReach {
		c = nl + 1
	} else if sp := strings.LastIndexAny(s[:c], " \t"); sp >= 0 {
		c = sp + 1
	} else {
		c = 0
	}
	if b := strings.LastIndex(s[:c], "-----BEGIN"); b >= 0 && !strings.Contains(s[b:c], "-----END") {
		c = b
	}
	if c == 0 && len(s) > streamMaxHold {
		c = len(s) - StreamHold
		for c > 0 && !utf8.RuneStart(s[c]) {
			c--
		}
	}
	return c
}
