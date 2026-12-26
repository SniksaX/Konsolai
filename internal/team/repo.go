package team

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// privateRepo is the git repository through which the members of a team share
// their work. It lies in the state folder and never has a working folder: Konsolai
// writes commits from memory, so no hook, filter or setting of the user runs, and
// the user's own repository is not touched. It holds only the files that somebody
// changed, so it stays small and holds no secret that nobody wrote.
type privateRepo struct {
	git, dir string
}

const (
	// joinedLine is the branch of what is joined so far, and startLine that of
	// the versions the project had before anybody changed them.
	joinedLine = "joined"
	startLine  = "start"
	// maxFiles bounds what one member may change.
	maxFiles = 2000
)

// workerLine is the branch of one worker.
func workerLine(name string) string { return "worker/" + name }

// file is one version of a file. Hash "" says that the file is deleted, or in
// startLine that the project had none.
type file struct {
	Hash string
	Exec bool
}

func (f file) mode() os.FileMode {
	if f.Exec {
		return 0o755
	}
	return 0o644
}

// files are the files that differ from the project, by path.
type files map[string]file

func openRepo(ctx context.Context, dir string) (*privateRepo, error) {
	r := &privateRepo{git: sandbox.SystemTool("git"), dir: dir}
	if r.git == "" {
		return nil, errors.New("team: git is not installed in a system folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return r, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// An empty template brings no hook.
	_, err := r.run(ctx, nil, "init", "--quiet", "--bare", "--template=")
	return r, err
}

// run starts git with nothing of the user's: no settings, no variables, and the
// repository named on the command line.
func (r *privateRepo) run(ctx context.Context, in []byte, args ...string) ([]byte, error) {
	return r.runIn(ctx, r.dir, in, args...)
}

func (r *privateRepo) runIn(ctx context.Context, folder string, in []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, r.git, append([]string{"--git-dir=" + r.dir, "-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0"}, args...)...)
	cmd.Dir = folder
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + r.dir, "LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0", "GIT_DEFAULT_HASH=sha1", "GIT_ATTR_NOSYSTEM=1"}
	cmd.Stdin = bytes.NewReader(in)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return out.Bytes(), fmt.Errorf("team: git %s: %w: %s", args[0], err, strings.TrimSpace(errs.String()))
	}
	return out.Bytes(), nil
}

// blobHash is the name git gives to this content.
func blobHash(data []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(data))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// goodPath reports a path that may stand in the repository and go into a copy.
func goodPath(rel string) bool {
	if rel != path.Clean(rel) || rel == "." || !filepath.IsLocal(rel) || strings.ContainsAny(rel, "\n\x00") {
		return false
	}
	return !slices.ContainsFunc(strings.Split(rel, "/"), func(part string) bool { return strings.EqualFold(part, ".git") })
}

// head is the last commit of a line, or "".
func (r *privateRepo) head(ctx context.Context, line string) string {
	out, err := r.run(ctx, nil, "rev-parse", "--quiet", "--verify", "refs/heads/"+line)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// message is the text of a commit. A tree cannot say that a file is deleted.
type message struct {
	Text string
	Gone []string `json:",omitempty"`
}

// commit writes the files as the new head of a line. data has the content of those
// that the repository may not have yet, by hash. It is one git process, so a crash
// leaves the old head or the new one.
func (r *privateRepo) commit(ctx context.Context, line, text string, parents []string, fs files, data map[string][]byte) (string, error) {
	var b bytes.Buffer
	names := make([]string, 0, len(fs))
	m := message{Text: text}
	for rel, f := range fs {
		if !goodPath(rel) {
			return "", fmt.Errorf("team: %q cannot be shared", rel)
		}
		if f.Hash == "" {
			m.Gone = append(m.Gone, rel)
		} else {
			names = append(names, rel)
		}
	}
	slices.Sort(names)
	slices.Sort(m.Gone)
	marks := map[string]int{}
	for _, rel := range names {
		h := fs[rel].Hash
		if c, ok := data[h]; ok && marks[h] == 0 {
			marks[h] = len(marks) + 1
			fmt.Fprintf(&b, "blob\nmark :%d\ndata %d\n", marks[h], len(c))
			b.Write(c)
			b.WriteByte('\n')
		}
	}
	words, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "commit refs/heads/%s\ncommitter Konsolai <konsolai@localhost> %d +0000\ndata %d\n%s\n", line, time.Now().Unix(), len(words), words)
	for i, p := range parents {
		fmt.Fprintf(&b, "%s %s\n", map[bool]string{true: "from", false: "merge"}[i == 0], p)
	}
	b.WriteString("deleteall\n")
	quote := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	for _, rel := range names {
		f, mode, from := fs[rel], "100644", fs[rel].Hash
		if f.Exec {
			mode = "100755"
		}
		if n := marks[f.Hash]; n > 0 {
			from = ":" + strconv.Itoa(n)
		}
		fmt.Fprintf(&b, "M %s %s \"%s\"\n", mode, from, quote.Replace(rel))
	}
	b.WriteString("done\n")
	if _, err := r.run(ctx, b.Bytes(), "fast-import", "--quiet", "--done", "--force"); err != nil {
		return "", err
	}
	return r.head(ctx, line), nil
}

// files reads the files of a commit. "" has none.
func (r *privateRepo) files(ctx context.Context, commit string) (files, error) {
	fs := files{}
	if commit == "" {
		return fs, nil
	}
	out, err := r.run(ctx, nil, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(out), "\x00") {
		head, rel, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(head)
		if len(f) != 3 || f[1] != "blob" || !goodPath(rel) {
			return nil, fmt.Errorf("team: the private repository holds %q", rel)
		}
		fs[rel] = file{Hash: f[2], Exec: f[0] == "100755"}
	}
	out, err = r.run(ctx, nil, "cat-file", "commit", commit)
	if err != nil {
		return nil, err
	}
	var m message
	_, words, _ := strings.Cut(string(out), "\n\n")
	if err := json.Unmarshal([]byte(words), &m); err != nil {
		return nil, fmt.Errorf("team: the private repository holds a strange commit: %w", err)
	}
	for _, rel := range m.Gone {
		if !goodPath(rel) {
			return nil, fmt.Errorf("team: the private repository holds %q", rel)
		}
		fs[rel] = file{}
	}
	return fs, nil
}

// read returns the content of these files, by hash.
func (r *privateRepo) read(ctx context.Context, list ...file) (map[string][]byte, error) {
	out := map[string][]byte{}
	var ask bytes.Buffer
	for _, f := range list {
		if _, ok := out[f.Hash]; !ok && f.Hash != "" {
			out[f.Hash] = nil
			ask.WriteString(f.Hash + "\n")
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	got, err := r.run(ctx, ask.Bytes(), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for len(got) > 0 {
		head, rest, _ := bytes.Cut(got, []byte("\n"))
		f := strings.Fields(string(head))
		if len(f) != 3 || f[1] != "blob" {
			return nil, fmt.Errorf("team: the private repository lacks %s", head)
		}
		n, err := strconv.Atoi(f[2])
		if err != nil || n+1 > len(rest) {
			return nil, errors.New("team: the private repository gave a short answer")
		}
		out[f[0]] = rest[:n:n]
		got = rest[n+1:]
	}
	return out, nil
}

// ignored returns those of the paths that the .gitignore files of the project
// name. It reads these files and nothing else of the user's git.
func (r *privateRepo) ignored(ctx context.Context, project string, paths []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(paths) == 0 {
		return out, nil
	}
	got, err := r.runIn(ctx, project, []byte(strings.Join(paths, "\x00")+"\x00"), "-c", "core.bare=false", "--work-tree="+project, "check-ignore", "--no-index", "-z", "--stdin")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return out, nil // none
	}
	if err != nil {
		return nil, err
	}
	for _, p := range strings.Split(string(got), "\x00") {
		out[p] = p != ""
	}
	return out, nil
}
