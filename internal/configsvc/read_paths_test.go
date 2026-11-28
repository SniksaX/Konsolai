package configsvc

import (
	"os"
	"strings"
	"testing"
)

func TestNoticeAndDiffTextUseTheServiceFile(t *testing.T) {
	path := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n")
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	// A clean file has no notice.
	if got := svc.Notice(); got != "" {
		t.Fatalf("notice %q", got)
	}
	if got := svc.Snapshot().Name; got != "default" {
		t.Fatalf("snapshot name %q", got)
	}
	diff, err := svc.DiffText()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "ui.theme") || !strings.Contains(diff, "jade") {
		t.Fatalf("diff %q", diff)
	}
	// The diff reads this service's path, not the process default.
	other := writeConfig(t, "defaults:\n  ui:\n    theme: rose\n")
	otherSvc := New(Options{Path: other})
	if _, err := otherSvc.Load(); err != nil {
		t.Fatal(err)
	}
	otherDiff, err := otherSvc.DiffText()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(otherDiff, "rose") || strings.Contains(otherDiff, "jade") {
		t.Fatalf("other diff %q", otherDiff)
	}
	// Removing the file surfaces a clean no-difference diff for an empty
	// config rather than reading another service's file.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	empty, err := svc.DiffText()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(empty, "no differences") {
		t.Fatalf("empty diff %q", empty)
	}
}
