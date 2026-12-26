package sandbox

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path"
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
	network bool
}

// node identifies a file wherever it is moved to.
type node struct{ dev, ino uint64 }

func (f fingerprint) node() node { return node{f.dev, f.ino} }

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
		out[i].Command = l.mostly(made[i])
	}
	slices.SortFunc(out, func(a, b Built) int { return strings.Compare(a.Folder, b.Folder) })
	return out
}

// mostly is the command that made most files, or "". made says how many files
// each one made.
func (l *layer) mostly(made map[int]int) string {
	most := 0
	for id, n := range made {
		if n > made[most] || n == made[most] && id > most {
			most = id
		}
	}
	if most == 0 {
		return ""
	}
	return l.ran[most-1].line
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

const (
	// maxBuiltFiles and maxBuiltBytes are the most that builtFolder reads. A larger
	// folder has its own question.
	maxBuiltFiles = 5000
	maxBuiltBytes = 64 << 20
	// maxOdd is how many files of a folder are named by themselves. One question
	// about the folder is better than more of them.
	maxOdd = 20
	// maxBuiltDiff is the most text of Built.Diff.
	maxBuiltDiff = 256 << 10
)

// builtFound is what builtFolder said about one version of a folder.
type builtFound struct {
	version string
	built   *Built
}

// errAsk says that a folder needs its own question.
var errAsk = errors.New("sandbox: not plain build output")

// builtFolders finds the folders of all that are build output and that git
// ignores, and that need no question of their own: every file in them was made
// by a command of this turn without network.
func (l *layer) builtFolders(ctx context.Context, all []Entry, leave *leaving) error {
	for i := range all {
		e := &all[i]
		if e.Kind != Folder || e.Packages || e.Files == 0 || len(e.links) > 0 || !slices.Contains(safety.BuildFolders(e.Path+"/x"), e.Path) {
			continue
		}
		if tracked, known := l.tracked[e.Path]; tracked || !known {
			continue
		}
		found, ok := l.built[e.Path]
		if !ok || found.version != e.Version {
			b, err := l.builtFolder(ctx, e, leave)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				b = nil // the question about the folder is always right
			}
			found = builtFound{e.Version, b}
			l.built[e.Path] = found
		}
		e.Built = found.built
	}
	return nil
}

func (l *layer) builtFolder(ctx context.Context, e *Entry, leave *leaving) (*Built, error) {
	root, err := os.OpenRoot(l.turn.Project)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	classes := safety.NewWriteClassifier(l.turn.Project, l.turn.ExtraSensitive)
	left := map[string]bool{}
	for _, r := range e.Left {
		left[r.Path] = true
	}
	type part struct {
		rel string
		fi  os.FileInfo
		id  int // the command
	}
	var parts []part
	size := int64(0)
	top := filepath.Join(l.dir, "up", e.Path)
	err = filepath.WalkDir(top, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return errors.Join(err, ctx.Err())
		}
		fi, err := d.Info()
		if err != nil || isDeletedMark(fi) {
			return err
		}
		rel := path.Join(e.Path, p[len(top)+1:])
		id := l.madeOffline(rel, fingerprintFrom(fi))
		closed := fi.Mode().IsRegular() && fi.Mode()&0o400 == 0 // reading it would change it
		if id == 0 || closed || safety.DependencyFolder(rel) != "" {
			return errAsk
		}
		if covers(left, rel) || leave.out(rel, false) {
			return nil
		}
		parts = append(parts, part{rel, fi, id})
		if size += fi.Size(); size > maxBuiltBytes || len(parts) > maxBuiltFiles {
			return errAsk
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	b := &Built{Folder: e.Path, Ignored: true}
	made := map[int]int{}
	var diffs strings.Builder
	for _, p := range parts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		diff, odd, err := l.oddPart(root, classes, p.rel, p.fi)
		switch {
		case err != nil:
			return nil, err
		case odd != nil:
			odd.Within = e.Path
			if b.Odd = append(b.Odd, *odd); len(b.Odd) > maxOdd {
				return nil, errAsk
			}
		default:
			made[p.id]++
			b.Files = append(b.Files, p.rel)
			if diffs.Len()+len(diff) <= maxBuiltDiff {
				diffs.WriteString(diff)
			}
		}
	}
	b.Command, b.Diff = l.mostly(made), diffs.String()
	return b, nil
}

// madeOffline is madeBy for a file that a command without network made. It is 0
// when that is not sure.
func (l *layer) madeOffline(rel string, fp fingerprint) int {
	id := l.madeBy(fp)
	// A file from right before the command can have the time of its start.
	if id == 0 || l.ran[id-1].network || fp.ctim == l.ran[id-1].started || l.foreign[fp.node()] || l.was(rel).exists {
		return 0
	}
	return id
}

// oddPart returns a file that is named by itself: a link, a program, one that runs
// or steers something later, or one with hidden characters. For any other file it
// returns the diff.
func (l *layer) oddPart(root *os.Root, classes *safety.WriteClassifier, rel string, fi os.FileInfo) (diff string, odd *Held, err error) {
	var v verdict
	if fi.Mode()&os.ModeSymlink != 0 {
		e := Entry{Path: rel, Kind: Linked}
		_, e.Reason = l.classify(classes.At, rel, nil, nil)
		if e.Reason == "" && safety.CodeRunningFolder(rel, l.turn.ExtraSensitive) {
			e.Reason = "everything behind this link runs code later"
		}
		e.RunsCode = e.Reason != ""
		v = l.prepareLink(root, e)
	} else {
		data, mode, err := l.readUp(rel)
		if err != nil {
			return "", nil, err
		}
		c := Change{Path: rel, After: data}
		hidden := c.describe(0o644, 0o644)
		if text := isText(data); !text {
			hidden = ""
		} else if len(data) > maxDiffBytes {
			_, hidden = markDiff(wholeDiff(rel, "", string(data)))
		}
		_, reason := l.classify(classes.At, rel, nil, data)
		if hidden == "" && reason == "" && mode&0o100 == 0 && !safety.SteersLater(rel) && !isProgram(data) {
			name := VisibleName(rel)
			return "diff --git a/" + name + " b/" + name + "\n" + c.Diff, nil, nil
		}
		v = l.prepare(root, rel, KeepRequest{})
	}
	if v.write == nil || v.refuse != "" {
		return "", nil, errAsk
	}
	return "", &Held{Change: v.write.Change, Reason: v.held, Show: v.show, Late: v.late}, nil
}

// isProgram reports a program or a library for Linux, macOS or Windows.
func isProgram(b []byte) bool {
	if len(b) < 8 || isText(b) {
		return false
	}
	switch binary.BigEndian.Uint32(b) {
	case 0x7f454c46, 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe:
		return true
	case 0xcafebabe:
		return binary.BigEndian.Uint32(b[4:]) < 45 // a Java class has its version there
	}
	return bytes.HasPrefix(b, []byte("MZ"))
}

// approve decides about the files of a folder that are named by themselves: what
// the user did not agree to is left out. It reports false when the folder is not
// kept now.
func (b *Built) approve(r KeepRequest, leave *leaving, rep *Report) bool {
	files := len(b.Files)
	held := false
	for _, h := range b.Odd {
		if h.Reason == "" || r.agreed(h.Path, h.Approval) {
			files++
			continue
		}
		held = true
		rep.Held = append(rep.Held, h)
		leave.without[h.Path] = true
	}
	if held && r.Approved == nil {
		rep.Waiting = append(rep.Waiting, b.Folder)
		return false
	}
	return files > 0
}
