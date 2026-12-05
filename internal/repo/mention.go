package repo

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// MentionScanCap is the largest folder an @ mention lists; a bigger one
// answers capped with no entries, so typing more of the name narrows it.
const MentionScanCap = 2000

// MentionEntry is one completion of an @ mention.
type MentionEntry struct {
	// Rel is the path relative to the mention root, with a trailing "/" for a
	// folder.
	Rel       string
	Abs       string
	Dir       bool
	Sensitive bool
}

// MentionEntries lists what an @ mention typed as query can complete to under
// cwd: the entries of query's folder part whose names start with the rest,
// folders first, then by path. .git and git-ignored entries are hidden; a
// sensitive file stays listed and flagged. capped reports a folder above
// MentionScanCap. The terminal @ menu and the web composer share it.
func MentionEntries(cwd, query string) (entries []MentionEntry, capped bool) {
	if cwd == "" {
		return nil, false
	}
	dirPart, base := "", query
	if i := strings.LastIndex(query, "/"); i >= 0 {
		dirPart, base = query[:i], query[i+1:]
	}
	absDir := cwd
	if dirPart != "" {
		absDir = filepath.Join(cwd, filepath.FromSlash(dirPart))
	}
	ents, err := os.ReadDir(absDir)
	if err != nil {
		return nil, false
	}
	if len(ents) > MentionScanCap {
		return nil, true
	}
	var paths []string
	for _, e := range ents {
		if e.Name() == ".git" && e.IsDir() {
			continue
		}
		paths = append(paths, filepath.Join(absDir, e.Name()))
	}
	ignored := gitIgnored(Root(cwd), paths)
	for _, e := range ents {
		name := e.Name()
		if name == ".git" && e.IsDir() {
			continue
		}
		if base != "" && !strings.HasPrefix(name, base) {
			continue
		}
		abs := filepath.Join(absDir, name)
		rel := name
		if dirPart != "" {
			rel = dirPart + "/" + name
		}
		dir := e.IsDir()
		if dir {
			rel += "/"
		}
		sensitive := redact.SensitivePath(abs)
		if ignored[abs] && !sensitive {
			continue
		}
		entries = append(entries, MentionEntry{Rel: rel, Abs: abs, Dir: dir, Sensitive: sensitive})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Dir != entries[j].Dir {
			return entries[i].Dir
		}
		return entries[i].Rel < entries[j].Rel
	})
	return entries, false
}

// gitIgnored reports which of abs git ignores in the repository at root.
func gitIgnored(root string, abs []string) map[string]bool {
	out := map[string]bool{}
	if root == "" || len(abs) == 0 {
		return out
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return out
	}
	var stdin bytes.Buffer
	back := map[string]string{}
	for _, p := range abs {
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		rel = filepath.ToSlash(rel)
		back[rel] = p
		stdin.WriteString(rel)
		stdin.WriteByte(0)
	}
	if stdin.Len() == 0 {
		return out
	}
	cmd := exec.Command("git", "-C", root, "check-ignore", "-z", "--stdin")
	cmd.Stdin = &stdin
	raw, err := cmd.Output()
	if err != nil && len(raw) == 0 {
		return out
	}
	for _, rel := range strings.Split(string(raw), "\x00") {
		if rel == "" {
			continue
		}
		if p, ok := back[rel]; ok {
			out[p] = true
		}
	}
	return out
}
