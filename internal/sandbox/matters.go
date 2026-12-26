package sandbox

import (
	"fmt"
	"strings"
)

const (
	// longDiff and longBytes are what the diff of one file may have before a
	// question says how long it is.
	longDiff  = 400
	longBytes = 64 << 10
	// MaxAllDiffs bounds the diffs of one question about many files. A file that
	// does not fit gets a question of its own.
	MaxAllDiffs = 2 << 20
)

// Matters says in short words why the user should look at this file before the
// others of a question, or is "".
func (h Held) Matters() string {
	var why []string
	if h.Late {
		why = append(why, "can run code later")
	}
	switch n := strings.Count(h.Diff, "\n"); {
	case n > longDiff:
		if _, hunks, ok := strings.Cut(h.Diff, "\n@@"); ok {
			n = strings.Count(hunks, "\n") - 1 // without the head of the diff
		}
		why = append(why, fmt.Sprintf("%d lines", n))
	case len(h.Diff) > longBytes:
		why = append(why, fmt.Sprintf("%d KiB", len(h.Diff)>>10))
	}
	return strings.Join(why, ", ")
}

// Headed is the diff with the name of the file above it. A diff that does not
// name it, such as that of a link or an empty file, can then stand among others.
func (h Held) Headed() string {
	diff := h.Diff
	if diff != "" && !strings.HasSuffix(diff, "\n") {
		diff += "\n"
	}
	name := VisibleName(h.Path)
	return "diff --git a/" + name + " b/" + name + "\n" + diff
}

// DiffCount counts the added and the removed lines of a diff.
func DiffCount(diff string) (plus, minus int) {
	inHunk := false
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "@@"):
			inHunk = true
		case !inHunk:
		case strings.HasPrefix(l, "+"):
			plus++
		case strings.HasPrefix(l, "-"):
			minus++
		}
	}
	return plus, minus
}
