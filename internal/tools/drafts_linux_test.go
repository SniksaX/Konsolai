package tools

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// drafts is a try-first turn with all its tools in a real sandbox.
type drafts struct {
	t   *testing.T
	dir string
	box *staging.Box
	reg *Registry
}

func newDrafts(t *testing.T, git bool, files map[string]string) *drafts {
	t.Helper()
	base, err := os.MkdirTemp("", "drafts-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = exec.Command("chmod", "-R", "u+rwX", base).Run(); _ = os.RemoveAll(base) })
	e := sandbox.New(sandbox.Options{Dir: filepath.Join(base, "sandbox")})
	if s := e.Status(context.Background()); s.State != sandbox.Active {
		if os.Getenv("KONSOLAI_TEST_SANDBOX") != "" {
			t.Fatalf("the sandbox must work here: %s", s.Reason)
		}
		t.Skipf("no sandbox here: %s", s.Reason)
	}
	d := &drafts{t: t, dir: filepath.Join(base, "app")}
	for name, text := range files {
		p := filepath.Join(d.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if git {
		if out, err := exec.Command("git", "-C", d.dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	g, err := safety.New(d.dir)
	if err != nil {
		t.Fatal(err)
	}
	d.box = staging.New(staging.Options{TryFirst: true, Open: func() (sandbox.Layer, error) {
		return e.Open(context.Background(), sandbox.Turn{Project: g.Root()})
	}})
	t.Cleanup(d.box.Close)
	scratch := NewScratch()
	t.Cleanup(func() { _ = scratch.Remove() })
	d.reg = NewRegistry(g, io.Discard, func(ctx context.Context) ([]string, error) { return repo.Files(ctx, g.Root()) }, nil, nil, Options{Box: d.box, Scratch: scratch})
	return d
}

// call returns the output, or "error: " and the reason.
func (d *drafts) call(tool string, args map[string]any) string {
	d.t.Helper()
	x, _ := d.reg.Get(tool)
	raw, _ := json.Marshal(args)
	a, err := x.Prepare(string(raw))
	if err != nil {
		return "error: " + err.Error()
	}
	r, err := a.Run(context.Background())
	if err != nil {
		return "error: " + err.Error()
	}
	if r.Change != nil {
		d.t.Errorf("%s %s reports a change of the project", tool, raw)
	}
	if r.IsError {
		return "error: " + r.Output
	}
	return r.Output
}

func (d *drafts) sh(cmd string) string {
	return strings.TrimPrefix(d.call("run_shell", map[string]any{"cmd": cmd}), "exit_code: 0\n")
}

func (d *drafts) has(what, got string, parts ...string) {
	d.t.Helper()
	for _, p := range parts {
		if want, no := strings.CutPrefix(p, "!"); strings.Contains(got, want) == no {
			d.t.Errorf("%s: %q, want %q", what, got, p)
		}
	}
}

type m = map[string]any

// TestFileToolsShareTheSandbox: in a try-first turn every tool sees the same
// files, whoever wrote them, and the project stays as it was.
func TestFileToolsShareTheSandbox(t *testing.T) {
	for name, git := range map[string]bool{"git": true, "no git": false} {
		t.Run(name, func(t *testing.T) {
			d := newDrafts(t, git, map[string]string{".gitignore": "node_modules/\n", "a.go": "package a\n\nfunc Old() {}\n", "gone.go": "package a\n", "dir/x.txt": "x\n", "dir/y.txt": "y\n", "all/z": "z\n"})
			d.has("edit", d.call("edit_file", m{"path": "a.go", "old_str": "Old", "new_str": "New"}), "edited a.go (+1 -1)")
			d.has("write", d.call("write_file", m{"path": "sub/new.go", "content": "package sub\n\nfunc Fresh() {}\n"}), "wrote sub/new.go")
			d.has("shell", d.sh("cat a.go sub/new.go; rm gone.go dir/x.txt; rm -r all; echo 'func Made() {}' >> sub/new.go; mkdir -p node_modules/p made; echo Fresh > node_modules/p/i.js; echo x > made/by-shell"), "New", "Fresh")

			d.has("read", d.call("read_file", m{"path": "sub/new.go"}), "func Made", "of 4)")
			d.has("read deleted", d.call("read_file", m{"path": "gone.go"}), "error: ", "no such file")
			d.has("read all", d.call("read_file", m{"path": "dir/y.txt"}), "y")
			d.has("root", d.call("list_dir", m{}), "a.go", "sub/", "made/", "!gone.go", "!all/")
			d.has("dir", d.call("list_dir", m{"path": "dir"}), "y.txt", "!x.txt")
			d.has("new dir", d.call("list_dir", m{"path": "sub"}), "new.go")
			d.has("deleted dir", d.call("list_dir", m{"path": "all"}), "error: ", "no such file")
			d.has("find", d.call("find_files", m{"glob": "**"}), "sub/new.go", "made/by-shell", "a.go", "!gone.go", "!x.txt", "!node_modules", "!all/z")
			d.has("search", d.call("search", m{"pattern": "New|Old|Fresh"}), "a.go:3: func New", "sub/new.go:3: func Fresh", "!Old", "!node_modules")
			d.has("outline", d.call("outline", m{"path": "sub/new.go"}), "func Fresh", "func Made")
			d.has("outline dir", d.call("outline", m{"path": "sub"}), "func Fresh")
			d.has("edit again", d.call("edit_file", m{"path": "sub/new.go", "old_str": "Made", "new_str": "Built"}), "edited")
			d.has("write over", d.call("write_file", m{"path": "a.go", "content": "package a\n"}), "wrote a.go")
			d.has("write deleted", d.call("write_file", m{"path": "gone.go", "content": "package again\n"}), "wrote gone.go")
			d.has("edit deleted", d.call("edit_file", m{"path": "dir/x.txt", "old_str": "x", "new_str": "y"}), "error: ", "does not exist")
			d.has("shell", d.sh("cat sub/new.go a.go gone.go"), "func Built", "package a\npackage again")

			got, _ := os.ReadFile(filepath.Join(d.dir, "a.go"))
			if _, err := os.Stat(filepath.Join(d.dir, "sub")); err == nil || !strings.Contains(string(got), "Old") {
				t.Error("a draft reached the project")
			}
		})
	}
}

// TestFileToolsFollowNoLinkOfACommand: a link that a command makes could lead
// the host's file tools anywhere.
func TestFileToolsFollowNoLinkOfACommand(t *testing.T) {
	d := newDrafts(t, true, map[string]string{"real.txt": "r\n", "d/x": "x\n"})
	secret := filepath.Join(filepath.Dir(d.dir), "secret.txt")
	if err := os.WriteFile(secret, []byte("FAKE-SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Built from parts: a command that names the place would run outside.
	d.sh(`up=$(printf '\056\056'); ln -s $up/secret.txt link; rm -r d; ln -s $up d; ln -sf $up/secret.txt real.txt`)
	for tool, args := range map[string][]m{
		"read_file":  {{"path": "link"}, {"path": "d/secret.txt"}, {"path": "real.txt"}},
		"write_file": {{"path": "link", "content": "x"}, {"path": "d/secret.txt", "content": "x"}, {"path": "real.txt", "content": "x"}},
		"edit_file":  {{"path": "link", "old_str": "FAKE", "new_str": "x"}, {"path": "real.txt", "old_str": "r", "new_str": "x"}},
		"outline":    {{"path": "link"}, {"path": "real.txt"}},
		"search":     {{"pattern": "FAKE"}},
	} {
		for _, a := range args {
			out := d.call(tool, a)
			if tool != "search" && !strings.HasPrefix(out, "error: ") || strings.Contains(out, "FAKE") {
				t.Errorf("%s %v: %s", tool, a, out)
			}
		}
	}
	d.has("reason", d.call("read_file", m{"path": "link"}), "a command made a link here")
	if got, _ := os.ReadFile(secret); string(got) != "FAKE-SECRET\n" {
		t.Errorf("the file outside changed: %q", got)
	}
}

// TestDraftsOutsideTheProject: another folder is written directly, as before.
func TestDraftsOutsideTheProject(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a": "a\n"})
	x, _ := d.reg.Get("write_file")
	inside, err := x.Prepare(`{"path":"a","content":"b"}`)
	if err != nil || !inside.(interface{ Waits() bool }).Waits() {
		t.Fatalf("a project file does not wait: %v", err)
	}
	other := t.TempDir()
	g, _ := safety.New(d.dir)
	g = g.WithRoots(other)
	v := fileView{guard: g, box: d.box}
	if _, ok := v.draft(filepath.Join(other, "x")); ok {
		t.Error("a file outside the project waits in the sandbox")
	}
	if err := v.write(context.Background(), filepath.Join(other, "n", "x"), "x\n", "", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(other, "n", "x")); string(got) != "x\n" {
		t.Errorf("%q", got)
	}
}

// TestDraftsKeepSecretsMasked: the masks go by the name in the project, not by
// where the sandbox holds the file.
func TestDraftsKeepSecretsMasked(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a": "a\n"})
	d.sh("printf 'API_KEY=FAKE-VALUE-123456\\n' > .env")
	for _, out := range []string{d.call("read_file", m{"path": ".env"}), d.call("search", m{"pattern": "API_KEY"})} {
		if strings.Contains(out, "FAKE-VALUE") {
			t.Errorf("a secret is shown: %s", out)
		}
	}
}

// TestNoDraftsInAPlanFirstTurn: with a plan the file tools write the project.
func TestNoDraftsInAPlanFirstTurn(t *testing.T) {
	d := newDrafts(t, false, map[string]string{"a": "a\n"})
	d.box.TryFirst = false
	x, _ := d.reg.Get("write_file")
	a, err := x.Prepare(`{"path":"a","content":"b\n"}`)
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.Run(context.Background())
	if err != nil || r.Change == nil || r.Draft != "" {
		t.Fatalf("%+v %v", r, err)
	}
	if got, _ := os.ReadFile(filepath.Join(d.dir, "a")); string(got) != "b\n" {
		t.Errorf("%q", got)
	}
}

// TestGitInATryFirstTurn: git writes before the first change only. Reading
// always works, and git sees the project without the drafts.
func TestGitInATryFirstTurn(t *testing.T) {
	d := newDrafts(t, true, map[string]string{"a": "a\n"})
	x, _ := d.reg.Get("run_shell")
	try := func(cmd string) string {
		raw, _ := json.Marshal(m{"cmd": cmd})
		if _, err := x.Prepare(string(raw)); err != nil {
			return err.Error()
		}
		return ""
	}
	for _, cmd := range []string{"git checkout -b fix", "git status", "git log | head -1"} {
		if e := try(cmd); e != "" {
			t.Errorf("%s: %s", cmd, e)
		}
	}
	d.has("in a pipe", try("git checkout -b fix | cat"), "a command of its own")
	d.call("write_file", m{"path": "b", "content": "b\n"})
	for _, cmd := range []string{"git add .", "git commit -m x", "git push", "git stash"} {
		d.has(cmd, try(cmd), "git does not see them", "next message")
	}
	d.has("status", d.sh("git status --short"), "?? b")
	raw, _ := json.Marshal(m{"cmd": "git init -q x && echo made", "cwd": "scratch"})
	if _, err := x.Prepare(string(raw)); err != nil {
		t.Errorf("in the scratch folder: %v", err)
	}
	// A program that could read anything needs every draft.
	raw, _ = json.Marshal(m{"cmd": "bash deploy.sh", "needs": "network"})
	if _, err := x.Prepare(string(raw)); err == nil || !strings.Contains(err.Error(), "could need or overwrite b") {
		t.Errorf("a network command over drafts: %v", err)
	}
}
