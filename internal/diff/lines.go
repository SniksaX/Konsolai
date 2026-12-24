package diff

import (
	"fmt"
	"strings"
)

// LineKind says what one line of a unified diff is.
type LineKind byte

const (
	Context LineKind = ' '
	Added   LineKind = '+'
	Removed LineKind = '-'
	Hunk    LineKind = '@'
	// Header is a file header or a note such as "\ No newline at end of file".
	Header LineKind = 'h'
)

// Kinds sorts the lines of a unified diff. A line of a hunk is told by its place
// and not by its text: the added line "++ b/x" reads "+++ b/x" and is no header.
func Kinds(lines []string) []LineKind {
	kinds := make([]LineKind, len(lines))
	left, right := 0, 0 // lines the hunk still has on each side
	for i, l := range lines {
		k := Context
		switch {
		case strings.HasPrefix(l, "@@"):
			k = Hunk
			left, right = hunkSize(l)
		case strings.HasPrefix(l, "\\"):
			k = Header
		case left <= 0 && right <= 0 && (strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "diff ")):
			k = Header
		case strings.HasPrefix(l, "+"):
			k = Added
			right--
		case strings.HasPrefix(l, "-"):
			k = Removed
			left--
		case strings.HasPrefix(l, " "):
			left, right = left-1, right-1
		}
		kinds[i] = k
	}
	return kinds
}

// hunkSize reads "@@ -1,2 +3,4 @@". A side without a count has one line.
func hunkSize(l string) (left, right int) {
	size := func(field string) int {
		start, n := 0, 1
		_, _ = fmt.Sscanf(field, "%d,%d", &start, &n)
		return n
	}
	f := strings.Fields(l)
	if len(f) < 3 || !strings.HasPrefix(f[1], "-") || !strings.HasPrefix(f[2], "+") {
		return 0, 0
	}
	return size(f[1][1:]), size(f[2][1:])
}

// Count counts the added and the removed lines of a unified diff.
func Count(text string) (added, removed int) {
	for _, k := range Kinds(strings.Split(text, "\n")) {
		switch k {
		case Added:
			added++
		case Removed:
			removed++
		}
	}
	return added, removed
}
