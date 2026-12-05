package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// The @ mention listing is shared by the terminal menu and the web composer:
// one folder level under the typed prefix, folders first, .git and ignored
// entries hidden, sensitive files kept but flagged.

func mentionTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range map[string]string{
		"src/db.ts":   "export const db = 1;\n",
		"src/app.ts":  "import { db } from './db';\n",
		"README.md":   "# demo\n",
		"dist/out.js": "built\n",
		".env":        "TOKEN=value\n",
		".gitignore":  "dist/\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	return dir
}

func mentionRels(entries []MentionEntry) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.Rel)
	}
	return out
}

func TestMentionEntriesListOneLevelFoldersFirst(t *testing.T) {
	dir := mentionTree(t)
	entries, capped := MentionEntries(dir, "")
	if capped {
		t.Fatal("a small folder is not capped")
	}
	if got, want := mentionRels(entries), []string{"src/", ".env", ".gitignore", "README.md"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("entries %v, want %v (dist/ is ignored, .git is hidden)", got, want)
	}
	if !entries[0].Dir || entries[0].Abs != filepath.Join(dir, "src") {
		t.Fatalf("folder entry %+v", entries[0])
	}
	if !entries[1].Sensitive || entries[3].Sensitive {
		t.Fatalf(".env is flagged sensitive, README.md is not: %+v", entries)
	}
}

func TestMentionEntriesFilterByTypedPrefix(t *testing.T) {
	dir := mentionTree(t)
	inner, _ := MentionEntries(dir, "src/")
	if got, want := mentionRels(inner), []string{"src/app.ts", "src/db.ts"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("src/ entries %v, want %v", got, want)
	}
	only, _ := MentionEntries(dir, "src/d")
	if got, want := mentionRels(only), []string{"src/db.ts"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("src/d entries %v, want %v", got, want)
	}
	if none, _ := MentionEntries(dir, "missing/"); len(none) != 0 {
		t.Fatalf("a missing folder lists nothing: %v", none)
	}
	if none, _ := MentionEntries("", ""); len(none) != 0 {
		t.Fatalf("no folder lists nothing: %v", none)
	}
}
