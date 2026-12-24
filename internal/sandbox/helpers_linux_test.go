package sandbox

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The tests run real commands in real boxes. KONSOLAI_TEST_SANDBOX names the
// methods that must work ("overlay", "unshare" or both, with a comma): CI sets
// it, so a machine that cannot start a box fails there and does not skip.

// TestMain sets a fake secret for every box, so no parallel test sets it.
func TestMain(m *testing.M) {
	os.Setenv("FAKE_API_KEY", "FAKE-API-KEY")
	os.Exit(m.Run())
}

func required(method string) bool {
	return strings.Contains(","+os.Getenv("KONSOLAI_TEST_SANDBOX")+",", ","+method+",")
}

// onEachMethod runs a test on both ways to mount the layer.
func onEachMethod(t *testing.T, fn func(t *testing.T, e *engine)) {
	t.Helper()
	for _, m := range []string{methodOverlay, methodUnshare} {
		t.Run(m, func(t *testing.T) { fn(t, testEngine(t, m)) })
	}
}

// onEachParallel is onEachMethod for tests that do not set variables.
func onEachParallel(t *testing.T, fn func(t *testing.T, e *engine)) {
	t.Helper()
	t.Parallel()
	for _, m := range []string{methodOverlay, methodUnshare} {
		t.Run(m, func(t *testing.T) {
			t.Parallel()
			fn(t, testEngine(t, m))
		})
	}
}

func testEngine(t testing.TB, method string) *engine {
	t.Helper()
	root := tempDir(t)
	home := filepath.Join(root, "home")
	put(t, filepath.Join(home, ".ssh/id_rsa"), "FAKE-PRIVATE-KEY\n")
	put(t, filepath.Join(home, ".bashrc"), "# my shell\n")
	e := newEngine(Options{Dir: filepath.Join(root, "sandbox"), Home: home})
	e.methods = []string{method}
	if s := e.Status(context.Background()); s.State != Active {
		if required(method) {
			t.Fatalf("the %s box must work here: %s (fix: %s)", method, s.Reason, s.Fix)
		}
		t.Skipf("no %s box here: %s", method, s.Reason)
	}
	return e
}

// tempDir is not t.TempDir: a layer holds folders without permissions, and the
// box must be able to show the path under a fake home folder.
func tempDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sandbox-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := removeTree(dir); err != nil {
			t.Error(err)
		}
	})
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func put(t testing.TB, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func get(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return string(b)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// box is one project with an open layer.
type box struct {
	t       testing.TB
	e       *engine
	l       *layer
	project string
	records []Change
}

func newBox(t testing.TB, e *engine, files map[string]string, plan ...string) *box {
	t.Helper()
	b := &box{t: t, e: e, project: filepath.Join(e.home, "app")}
	if err := os.MkdirAll(b.project, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		put(t, filepath.Join(b.project, name), text)
	}
	b.reopen(Turn{}, plan...)
	return b
}

func (b *box) reopen(turn Turn, plan ...string) {
	b.t.Helper()
	turn.Project = b.project
	l, err := b.e.Open(context.Background(), turn)
	if err != nil {
		b.t.Fatal(err)
	}
	b.l = l.(*layer)
	b.t.Cleanup(func() { _ = l.Close() })
	b.l.SetPlan(plan)
}

func (b *box) path(rel string) string { return filepath.Join(b.project, rel) }
func (b *box) read(rel string) string { return get(b.path(rel)) }

// run runs one command and fails the test when the box itself fails.
func (b *box) run(line string) (string, int) {
	b.t.Helper()
	return b.runCmd(Command{Line: line})
}

func (b *box) runCmd(c Command) (string, int) {
	b.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var out bytes.Buffer
	c.Out = &out
	r, err := b.l.Run(ctx, c)
	if err != nil {
		b.t.Fatalf("run %q: %v\n%s", c.Line, err, out.String())
	}
	return out.String(), r.ExitCode
}

func (b *box) request(approved map[string]string) KeepRequest {
	return KeepRequest{Approved: approved, Record: func(c Change) error {
		b.records = append(b.records, c)
		return nil
	}}
}

func (b *box) keep() Report {
	b.t.Helper()
	r, err := b.l.Keep(context.Background(), b.request(nil))
	if err != nil {
		b.t.Fatal(err)
	}
	return r
}

func (b *box) leftovers() map[string]Entry {
	b.t.Helper()
	list, _, err := b.l.Leftovers(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	m := map[string]Entry{}
	for _, e := range list {
		m[e.Path] = e
	}
	return m
}

func kept(r Report) string {
	var s []string
	for _, c := range r.Kept {
		s = append(s, c.Path)
	}
	return strings.Join(s, " ")
}

func refused(r Report) string {
	var s []string
	for _, c := range r.Refused {
		s = append(s, c.Path+": "+c.Reason)
	}
	return strings.Join(s, "; ")
}

func want(t testing.TB, what, got, wanted string) {
	t.Helper()
	if got != wanted {
		t.Errorf("%s: got %q, want %q", what, got, wanted)
	}
}
