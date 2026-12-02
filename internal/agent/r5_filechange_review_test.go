package agent

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/tools"
)

// Adversarial review of the v0.8 live file_changed frame: the 64 KiB diff cap,
// the UTF-8 boundary, the truncation marker/original size, and the path the
// frame carries. The frame must not add anything beyond the change the tool
// reported (no env, no server paths).
func TestFileChangedFrameCapsTheDiffAndKeepsTheChangeOnly(t *testing.T) {
	large := "--- a/big.txt\n+++ b/big.txt\n" + strings.Repeat("+added line\n", 20000)
	if len(large) <= maxFileChangedDiff {
		t.Fatalf("test fixture %d bytes is not over the cap", len(large))
	}
	event := fileChangedEvent(tools.FileChange{
		Path: "big.txt", ExistedBefore: true, AfterHash: "h", Diff: large,
	})
	if !event.Truncated {
		t.Fatal("oversize diff is not marked truncated")
	}
	if event.OriginalBytes != len(large) {
		t.Fatalf("original_bytes %d, want %d", event.OriginalBytes, len(large))
	}
	if len(event.Diff) > maxFileChangedDiff+200 {
		t.Fatalf("capped diff is %d bytes, cap is %d", len(event.Diff), maxFileChangedDiff)
	}
	if !utf8.ValidString(event.Diff) {
		t.Fatal("capped diff is not valid UTF-8")
	}
	if !strings.Contains(event.Diff, "[diff truncated:") {
		t.Fatalf("capped diff misses the truncation note: %q", event.Diff[len(event.Diff)-120:])
	}
	// The line counters come from the whole diff, not the capped prefix.
	if event.LinesAdded != 20000 {
		t.Fatalf("lines_added %d, want 20000", event.LinesAdded)
	}
	if event.IsNew || event.IsDeleted {
		t.Fatalf("flags is_new=%v is_deleted=%v", event.IsNew, event.IsDeleted)
	}
	if !strings.Contains(event.Diff, "+added line") {
		t.Fatal("capped diff lost the file content")
	}
}

func TestFileChangedFrameKeepsSmallDiffExact(t *testing.T) {
	diff := "--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-old\n+new\n"
	event := fileChangedEvent(tools.FileChange{
		Path: "sub/a.txt", ExistedBefore: false, AfterHash: "h", Diff: diff,
	})
	if event.Truncated || event.OriginalBytes != len(diff) || event.Diff != diff {
		t.Fatalf("small diff frame %+v", event)
	}
	if !event.IsNew || event.IsDeleted {
		t.Fatalf("new-file flags is_new=%v is_deleted=%v", event.IsNew, event.IsDeleted)
	}
	if event.LinesAdded != 1 || event.LinesRemoved != 1 {
		t.Fatalf("line counters added=%d removed=%d", event.LinesAdded, event.LinesRemoved)
	}
	// The frame carries the path the tool reported; for the usual model-relative
	// write that is the cwd-relative display path and it is not rewritten.
	if event.Path != "sub/a.txt" {
		t.Fatalf("path %q, want the tool's relative display path", event.Path)
	}
}

// TestFileChangedFramePathPassesAbsolutePathsThrough documents a contract edge
// found by review: the live frame's path is the tool's display path, so a model
// that writes an absolute in-project path produces an absolute file_changed path
// (the documented contract says cwd-relative). Severity is low: the path is the
// user's own project path and the stored row uses the same display form, but a
// page that joins it to the session cwd must not assume relativity. Reported to
// the Lead; this test pins the current behaviour so a deliberate fix updates it.
func TestFileChangedFramePathPassesAbsolutePathsThrough(t *testing.T) {
	event := fileChangedEvent(tools.FileChange{
		Path: "/tmp/project/sub/a.txt", ExistedBefore: true, AfterHash: "h",
		Diff: "--- a/a.txt\n+++ b/a.txt\n+new\n",
	})
	if event.Path != "/tmp/project/sub/a.txt" {
		t.Fatalf("path %q, want the tool's display path untouched", event.Path)
	}
}

func TestUnifiedDiffStatIgnoresHeaders(t *testing.T) {
	// Header lines are skipped; a content line that begins with "+++"/"---" is
	// indistinguishable from a header under this rule (counted as a header, not
	// as a change). The counters are display-only, so this is pinned as the
	// current behaviour rather than treated as a data bug.
	diff := "--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,3 @@\n context\n-removed\n+added\n+added too\n--- not a header line\n"
	added, removed := unifiedDiffStat(diff)
	if added != 2 || removed != 1 {
		t.Fatalf("added=%d removed=%d, want 2/1 for this diff", added, removed)
	}
}
