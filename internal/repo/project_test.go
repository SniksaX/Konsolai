package repo

import "testing"

func TestHasSource(t *testing.T) {
	for file, want := range map[string]bool{
		"README.md": false, "LICENSE": false, "AGENTS.md": false, ".gitignore": false, ".github/workflows/ci.yml": false, "docs/.keep": false,
		"main.go": true, "readme.py": true, "notes.md": true, "src/README.md": true, "package.json": true,
	} {
		if got := HasSource([]string{"README", file}); got != want {
			t.Errorf("%s: %v, want %v", file, got, want)
		}
	}
	if HasSource(nil) {
		t.Error("an empty folder has source")
	}
}
