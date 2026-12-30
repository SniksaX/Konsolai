package team

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// merged is what joining a worker's files to the joined ones gives.
type merged struct {
	files files
	data  map[string][]byte
	// changed are the paths that differ from what is joined.
	changed []string
	// conflicts are paths where both sides changed the same lines. Their file in
	// files has both versions between marks.
	conflicts []string
}

// at is the version of a path that a line shows: its own, or the project's.
func (fs files) at(rel string, start files) file {
	if f, ok := fs[rel]; ok {
		return f
	}
	return start[rel]
}

// merge joins theirs to ours. base is what was joined when the worker's copy was
// made, and start has the project's versions. A file that only one side changed is
// taken; text that both changed goes line by line through git merge-file.
func (r *privateRepo) merge(ctx context.Context, base, ours, theirs, start files, who string) (merged, error) {
	m := merged{files: files{}, data: map[string][]byte{}}
	paths := map[string]bool{}
	for rel, f := range ours {
		m.files[rel] = f
	}
	for _, side := range []files{base, theirs} {
		for rel := range side {
			paths[rel] = true
		}
	}
	list := make([]string, 0, len(paths))
	for rel := range paths {
		list = append(list, rel)
	}
	slices.Sort(list)
	for _, rel := range list {
		b, o, t := base.at(rel, start), ours.at(rel, start), theirs.at(rel, start)
		switch {
		case t == b || t == o:
			continue
		case o == b:
			m.files[rel] = t
		case b.Hash == "" || o.Hash == "" || t.Hash == "":
			// One deleted what the other changed, or both made the file.
			f, data, err := r.mergeText(ctx, b, o, t, "joined", who)
			if err != nil {
				return merged{}, err
			}
			m.files[rel], m.data[f.file.Hash] = f.file, data
			m.conflicts = append(m.conflicts, rel)
		default:
			f, data, err := r.mergeText(ctx, b, o, t, "joined", who)
			if err != nil {
				return merged{}, err
			}
			m.files[rel], m.data[f.file.Hash] = f.file, data
			if f.conflict {
				m.conflicts = append(m.conflicts, rel)
			}
		}
		m.changed = append(m.changed, rel)
	}
	return m, nil
}

type mergedFile struct {
	file     file
	conflict bool
}

func (r *privateRepo) mergeText(ctx context.Context, b, o, t file, ours, who string) (mergedFile, []byte, error) {
	data, err := r.read(ctx, b, o, t)
	if err != nil {
		return mergedFile{}, nil, err
	}
	dir, err := os.MkdirTemp(r.dir, "merge-")
	if err != nil {
		return mergedFile{}, nil, err
	}
	defer os.RemoveAll(dir)
	var names []string
	for i, f := range []file{o, b, t} {
		p := filepath.Join(dir, []string{"joined", "before", "theirs"}[i])
		if err := os.WriteFile(p, data[f.Hash], 0o600); err != nil {
			return mergedFile{}, nil, err
		}
		names = append(names, p)
	}
	out, err := r.run(ctx, nil, append([]string{"merge-file", "-p", "--diff3", "-L", ours, "-L", "before", "-L", who}, names...)...)
	res := mergedFile{file: file{Exec: o.Exec}}
	if b.Exec == o.Exec {
		res.file.Exec = t.Exec
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		res.conflict = true
	case errors.As(err, &exit):
		// It is no text: the joined version stays, and the worker decides.
		res.conflict, out = true, data[o.Hash]
	default:
		return mergedFile{}, nil, err
	}
	res.file.Hash = blobHash(out)
	return res, out, nil
}

// hasMarks reports text in which a conflict is still open.
func hasMarks(text []byte) bool {
	open := false
	for _, line := range bytes.Split(text, []byte("\n")) {
		s := string(line)
		switch {
		case strings.HasPrefix(s, "<<<<<<< "):
			open = true
		case open && strings.HasPrefix(s, ">>>>>>> "):
			return true
		}
	}
	return false
}
