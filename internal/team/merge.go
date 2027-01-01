package team

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path"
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
	// stays are paths that cannot hold both versions, such as pictures, or a file where
	// the other side has a folder. files has the joined version of them, and the one of
	// the worker, if there is any, under the name in aside.
	stays []string
	aside map[string]string
}

// both reports a merge that somebody has to finish.
func (m merged) both() bool { return len(m.conflicts)+len(m.stays) > 0 }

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
		case o == b, t.Hash == "" && o.Hash == b.Hash:
			m.files[rel] = t
		case o.Hash == "" && t.Hash == b.Hash:
			continue // only its rights changed, and the file is deleted
		default:
			f, data, err := r.mergeText(ctx, b, o, t, "joined", who)
			if err != nil {
				return merged{}, err
			}
			if f.binary {
				m.stays = append(m.stays, rel)
				continue
			}
			m.files[rel], m.data[f.file.Hash] = f.file, data
			if f.conflict {
				m.conflicts = append(m.conflicts, rel)
			}
		}
		m.changed = append(m.changed, rel)
	}
	m.setAside(ours, theirs, start, who)
	return m, nil
}

// setAside keeps the version of the worker of each path that cannot stand beside what is
// joined: git has no file where another path has a folder, and would drop one of them.
func (m *merged) setAside(ours, theirs, start files, who string) {
	m.aside = map[string]string{}
	live := func(rel string) bool { return m.files[rel].Hash != "" }
	free := func(name string) string {
		for _, taken := m.files[name]; taken || start[name].Hash != ""; _, taken = m.files[name] {
			name += "-"
		}
		return name
	}
	for _, rel := range m.stays {
		if t := theirs.at(rel, start); t.Hash != "" {
			m.aside[rel] = free(rel + ".from-" + who)
		}
	}
	for rel := range m.files {
		for top := path.Dir(rel); top != "."; top = path.Dir(top) {
			if !live(top) {
				continue
			}
			if ours.at(top, start).Hash != "" {
				if !live(rel) {
					continue
				}
				m.aside[rel] = free(top + ".from-" + who + rel[len(top):])
			} else {
				m.aside[top] = free(top + ".from-" + who)
			}
		}
	}
	for rel, name := range m.aside {
		if !slices.Contains(m.stays, rel) {
			m.stays = append(m.stays, rel)
		}
		m.files[rel], m.files[name] = ours.at(rel, start), theirs.at(rel, start)
		m.changed = append(m.changed, name)
		mine := func(one string) bool { return one == rel }
		m.changed, m.conflicts = slices.DeleteFunc(m.changed, mine), slices.DeleteFunc(m.conflicts, mine)
	}
	slices.Sort(m.stays)
	slices.Sort(m.changed)
}

// names lists what stays, each with the place of the other version.
func (m merged) names() string {
	var out []string
	for _, rel := range m.stays {
		if name := m.aside[rel]; name != "" {
			out = append(out, rel+" (the other version is "+name+")")
		} else {
			out = append(out, rel+" (the other side deleted it)")
		}
	}
	return strings.Join(out, ", ")
}

type mergedFile struct {
	file     file
	conflict bool
	// binary says that it is no text. file is then the first version.
	binary bool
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
		return mergedFile{file: o, conflict: true, binary: true}, data[o.Hash], nil
	default:
		return mergedFile{}, nil, err
	}
	res.file.Hash = blobHash(out)
	return res, out, nil
}

// open lists those of the paths in which a conflict is still open. Only the marks that a
// join or bringIn wrote count, and not those that the project had before, as in a text
// about git.
func (r *privateRepo) open(ctx context.Context, fs, start files, paths []string) (out []string, err error) {
	var list []file
	for _, rel := range paths {
		list = append(list, fs.at(rel, start), start[rel])
	}
	data, err := r.read(ctx, list...)
	if err != nil {
		return nil, err
	}
	for _, rel := range paths {
		if marks(data[fs.at(rel, start).Hash]) > marks(data[start[rel].Hash]) {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out, nil
}

func marks(text []byte) (n int) {
	open := false
	for _, line := range strings.Split(string(text), "\n") {
		line = strings.TrimSuffix(line, "\r")
		switch {
		case line == "<<<<<<< joined", line == "<<<<<<< project":
			open = true
		case open && strings.HasPrefix(line, ">>>>>>> "):
			open = false
			n++
		}
	}
	return n
}
