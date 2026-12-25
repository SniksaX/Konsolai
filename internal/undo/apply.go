package undo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Covers is the sentence that says what an undo does not take back.
const Covers = "undo covers files changed by tools and files kept from sandboxed commands; not .git, commits or commands run outside the sandbox"

const changedSince = "changed since"

// Result says what became of each path of an undo. A path is in one list only.
type Result struct {
	// Changed is the question of an undo that wrote nothing: these paths were
	// changed after the record.
	Changed  []ChangedError `json:"changed"`
	Restored []string       `json:"restored"`
	Removed  []Removed      `json:"removed"`
	// Already lists the paths that were as before without this undo.
	Already []string  `json:"already"`
	Skipped []Skipped `json:"skipped"`
}

// Removed is a file or a folder that the change created. Files is set for a
// folder.
type Removed struct {
	Path  string `json:"path"`
	Files int    `json:"files,omitempty"`
}

// Skipped is a path that stays as it is.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Apply takes the changes of rows back, newest first. It looks at all of them
// before it writes. agreed holds the paths that may be overwritten although
// they changed since. When it is nil and there are such paths, nothing is
// written and Changed names them. A path is undone as a whole or left alone.
// mark is called for each row that is undone. After an error the result says
// what was done until then.
func Apply(base string, rows []store.FileChangeRow, agreed []string, mark func(store.FileChangeRow) error) (Result, error) {
	yes := map[string]bool{}
	for _, p := range agreed {
		yes[filepath.Clean(p)] = true
	}
	skip, done := map[string]string{}, map[string]bool{}
	if _, err := os.Stat(base); err != nil {
		return result(rows, skip, done), err // every new file would look undone
	}
	// A path that is left alone can hold back another one, so look again until
	// no new one is found.
	var changed []ChangedError
	for n := -1; n < len(skip); {
		n = len(skip)
		changed = survey(base, rows, yes, agreed == nil, skip)
	}
	if len(changed) > 0 {
		res := result(nil, nil, nil)
		res.Changed = changed
		return res, nil
	}
	for _, r := range rows {
		path := filepath.Clean(r.Path)
		if skip[path] != "" {
			continue
		}
		// The file may have changed while the others were undone.
		s, err := Check(base, r)
		wrote := false
		switch {
		case err == nil && s == Done:
		case (err != nil || s == Changed) && !yes[path]:
			skip[path] = changedSince
			continue
		default:
			if err := Undo(base, r); err != nil {
				delete(done, path)
				return result(rows, skip, done), err
			}
			wrote = true
		}
		done[path] = done[path] || wrote
		if err := mark(r); err != nil {
			return result(rows, skip, done), err
		}
	}
	return result(rows, skip, done), nil
}

// survey looks at the rows without writing. It adds the paths that cannot be
// undone to skip. With ask it returns those that need the user's word.
func survey(base string, rows []store.FileChangeRow, yes map[string]bool, ask bool, skip map[string]string) (changed []ChangedError) {
	then, asked := map[string]version{}, map[string]bool{}
	for _, r := range rows {
		path := filepath.Clean(r.Path)
		if skip[path] != "" {
			continue
		}
		v, seen := then[path]
		if !seen {
			var err error
			if v, err = look(base, r, then); err != nil {
				skip[path] = why(err)
				continue
			}
		}
		_, folder := Folder(r)
		switch s := v.compare(r); {
		case s == Done:
			continue
		case r.UndoBlocked != "":
			skip[path] = r.UndoBlocked
			continue
		case s == Changed && folder && v.hash == "":
			skip[path] = "it is not a folder anymore"
			continue
		case s == Changed && !yes[path] && !ask:
			skip[path] = changedSince
			continue
		case s == Changed && !yes[path] && !asked[path]:
			asked[path] = true
			changed = append(changed, ChangedError{Path: r.Path, Folder: folder})
		}
		then[path] = v.before(r)
	}
	return changed
}

// why is the reason for a file that cannot be checked, without its full path.
func why(err error) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return "it cannot be checked: " + pathErr.Err.Error()
	}
	return "it cannot be checked"
}

// result sorts the paths into lists, in the order of the changes. The oldest
// change of a path says what came back. done has the paths that were reached:
// true when something was written.
func result(rows []store.FileChangeRow, skip map[string]string, done map[string]bool) Result {
	res := Result{Changed: []ChangedError{}, Restored: []string{}, Removed: []Removed{}, Already: []string{}, Skipped: []Skipped{}}
	seen := map[string]bool{}
	for _, r := range slices.Backward(rows) {
		path := filepath.Clean(r.Path)
		if seen[path] {
			continue
		}
		seen[path] = true
		files, _ := Folder(r)
		wrote, reached := done[path]
		switch {
		case skip[path] != "":
			res.Skipped = append(res.Skipped, Skipped{Path: r.Path, Reason: skip[path]})
		case !reached:
		case !wrote:
			res.Already = append(res.Already, r.Path)
		case r.ExistedBefore:
			res.Restored = append(res.Restored, r.Path)
		default:
			res.Removed = append(res.Removed, Removed{Path: r.Path, Files: files})
		}
	}
	return res
}
