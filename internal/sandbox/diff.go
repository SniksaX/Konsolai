package sandbox

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/diff"
)

const (
	// maxFileBytes is the largest file Keep copies: the snapshot for undo is
	// held in memory and stored.
	maxFileBytes = 16 << 20
	// maxDiffBytes is the most text a diff may be built from.
	maxDiffBytes = 1 << 20
	// maxDiffLines bounds the lines that differ. The diff needs memory in the
	// square of it, and a command in the box chooses the content.
	maxDiffLines = 2500
)

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Describe fills in the hash and the diff of a change that a command made outside
// the sandbox, in the form that undo reads.
func Describe(c *Change, oldMode, newMode os.FileMode) { _ = c.describe(oldMode, newMode) }

// describe fills in the hash, the diff and the approval of c. It returns a
// reason when the diff cannot show what changed: such a file must not be
// copied unseen.
func (c *Change) describe(oldMode, newMode os.FileMode) (hidden string) {
	kind := "file"
	if c.Deleted {
		kind = "deleted"
	} else {
		c.AfterHash = hashOf(c.After)
	}
	c.Approval = hashOf(fmt.Appendf(nil, "%s\x00%o\x00%s", kind, newMode, c.AfterHash))
	note := ""
	switch {
	case c.Deleted && len(c.Before) == 0:
		note = "deleted empty file\n"
	case c.Deleted:
	case !c.Existed && len(c.After) == 0:
		note = "new empty file\n"
	}
	switch {
	case c.Deleted && oldMode != 0o644:
		note = fmt.Sprintf("deleted file mode %#o\n", oldMode) + note
	case c.Deleted:
	case !c.Existed && newMode&0o100 != 0:
		note += fmt.Sprintf("new file mode %#o\n", newMode)
	case c.Existed && oldMode != newMode:
		note += fmt.Sprintf("old mode %#o\nnew mode %#o\n", oldMode, newMode)
	}
	text, hidden := c.textDiff()
	text, marked := markDiff(text)
	c.Diff = note + text
	return cmp.Or(hidden, marked)
}

// textDiff compares the contents.
func (c *Change) textDiff() (text, hidden string) {
	if bytes.Equal(c.Before, c.After) {
		return "", ""
	}
	switch {
	case !isText(c.Before) || !isText(c.After):
		return fmt.Sprintf("(not text: %d -> %d bytes)\n", len(c.Before), len(c.After)), "it is not text, so no diff can show the change"
	case len(c.Before)+len(c.After) > maxDiffBytes:
		return fmt.Sprintf("(diff too large: %d -> %d bytes)\n", len(c.Before), len(c.After)), "it is too large to show a diff"
	}
	if len(c.Before) == 0 || len(c.After) == 0 {
		return wholeDiff(c.Path, string(c.Before), string(c.After)), ""
	}
	oldLines := strings.SplitAfter(string(c.Before), "\n")
	newLines := strings.SplitAfter(string(c.After), "\n")
	total := len(oldLines) + len(newLines)
	for len(oldLines) > 0 && len(newLines) > 0 && oldLines[0] == newLines[0] {
		oldLines, newLines = oldLines[1:], newLines[1:]
	}
	for len(oldLines) > 0 && len(newLines) > 0 && oldLines[len(oldLines)-1] == newLines[len(newLines)-1] {
		oldLines, newLines = oldLines[:len(oldLines)-1], newLines[:len(newLines)-1]
	}
	const tooMany = "too many lines changed to show a diff"
	if len(oldLines)+len(newLines) > maxDiffLines || total > 2*4900 {
		return fmt.Sprintf("(diff too large: %d -> %d changed lines)\n", len(oldLines), len(newLines)), tooMany
	}
	text = diff.Unified(c.Path, string(c.Before), string(c.After), 3)
	if !strings.HasPrefix(text, "--- ") {
		return text, tooMany
	}
	// diff.Unified leaves out a final newline that comes or goes.
	switch was, is := bytes.HasSuffix(c.Before, []byte{'\n'}), bytes.HasSuffix(c.After, []byte{'\n'}); {
	case was && !is:
		text += "(the final newline was removed)\n"
	case is && !was:
		text += "(a final newline was added)\n"
	}
	return text, ""
}

// wholeDiff is the diff of a file that appears or goes away, in linear time.
func wholeDiff(path, before, after string) string {
	text, sign, hunk := after, "+", "@@ -0,0 +1,%d @@\n"
	if after == "" {
		text, sign, hunk = before, "-", "@@ -1,%d +0,0 @@\n"
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "--- a/%s\n+++ b/%s\n"+hunk, path, path, len(lines))
	for _, l := range lines {
		b.WriteString(sign + l + "\n")
	}
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\\ No newline at end of file\n")
	}
	return b.String()
}

func isText(b []byte) bool { return utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 }
