package sandbox

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// ranCommand is a command of the turn. The files it made are not older than
// started.
type ranCommand struct {
	line    string
	started int64
}

// builtFrom groups those of files that are in a folder of build output. files are
// new, and no check found anything in them.
func (l *layer) builtFrom(files []string) (out []Built) {
	fresh := map[string]bool{}
	folder := func(rel string) string {
		for _, dir := range safety.BuildFolders(rel) {
			if tracked, known := l.tracked[dir]; tracked || !known {
				continue
			}
			isNew, known := fresh[dir]
			if !known {
				_, err := os.Lstat(filepath.Join(l.turn.Project, dir))
				isNew = errors.Is(err, os.ErrNotExist)
				fresh[dir] = isNew
			}
			if isNew {
				return dir
			}
		}
		return ""
	}
	at := map[string]int{}
	var made []map[int]int // for each folder, how many files each command made
	for _, rel := range files {
		dir := folder(rel)
		if dir == "" || safety.SteersLater(rel) {
			continue
		}
		fi, err := os.Lstat(filepath.Join(l.dir, "up", rel))
		if err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o100 != 0 {
			continue
		}
		i, ok := at[dir]
		if !ok {
			i = len(out)
			at[dir] = i
			out, made = append(out, Built{Folder: dir}), append(made, map[int]int{})
		}
		out[i].Files = append(out[i].Files, rel)
		made[i][l.madeBy(fingerprintFrom(fi))]++
	}
	for i := range out {
		most := 0
		for id, n := range made[i] {
			if n > made[i][most] || n == made[i][most] && id > most {
				most = id
			}
		}
		if most > 0 {
			out[i].Command = l.ran[most-1].line
		}
	}
	slices.SortFunc(out, func(a, b Built) int { return strings.Compare(a.Folder, b.Folder) })
	return out
}

// madeBy is the number of the last command that began before the file was
// written, or 0.
func (l *layer) madeBy(fp fingerprint) int {
	for i := len(l.ran); i > 0; i-- {
		if l.ran[i-1].started <= fp.ctim {
			return i
		}
	}
	return 0
}
