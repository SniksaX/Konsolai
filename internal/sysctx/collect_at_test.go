package sysctx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// CollectAt describes the directory it is given, never the process working
// directory: a web server launched in one folder serves sessions in others.
func TestCollectAtDescribesTheGivenDirectory(t *testing.T) {
	launch := t.TempDir()
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(launch, "launch-only.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "project-only.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(launch)
	snap, err := CollectAt(project)
	if err != nil {
		t.Fatal(err)
	}
	if snap.CWD != project {
		t.Fatalf("CWD %q, want %q", snap.CWD, project)
	}
	text := snap.String()
	if !strings.Contains(text, "project-only.txt") || strings.Contains(text, "launch-only.txt") {
		t.Fatalf("listing describes the wrong folder:\n%s", text)
	}
	if strings.Contains(text, launch) {
		t.Fatalf("snapshot leaks the process folder:\n%s", text)
	}
}

// An empty directory argument keeps the historical process-cwd behavior.
func TestCollectAtEmptyFallsBackToProcessDir(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	snap, err := CollectAt("")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := filepath.EvalSymlinks(snap.CWD); got != dir {
		if snap.CWD != dir {
			t.Fatalf("CWD %q, want %q", snap.CWD, dir)
		}
	}
}
