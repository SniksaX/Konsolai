package tools

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func scratchShell(t *testing.T) (Tool, *Scratch, string) {
	t.Helper()
	root := t.TempDir()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	sc := NewScratch()
	t.Cleanup(func() { _ = sc.Remove() })
	tool, ok := NewRegistry(g, io.Discard, nil, nil, nil, Options{Scratch: sc}).Get("run_shell")
	if !ok {
		t.Fatal("missing run_shell")
	}
	return tool, sc, root
}

// TestScratchCwdIsCreatedUsableAndRemoved: cwd "scratch" runs in a per-turn
// directory under the OS temp dir, outside the project; files can be written
// there; Remove deletes it at turn end.
func TestScratchCwdIsCreatedUsableAndRemoved(t *testing.T) {
	tool, sc, root := scratchShell(t)
	act, err := tool.Prepare(`{"cmd":"echo hi > note.txt && cat note.txt && pwd","cwd":"scratch"}`)
	if err != nil {
		t.Fatal(err)
	}
	res, err := act.Run(context.Background())
	if err != nil || res.IsError {
		t.Fatalf("run: %v %+v", err, res)
	}
	dir, err := sc.Dir()
	if err != nil {
		t.Fatal(err)
	}
	tmp, _ := filepath.EvalSymlinks(os.TempDir())
	if !strings.HasPrefix(dir, tmp+string(filepath.Separator)) || strings.HasPrefix(dir, root) {
		t.Fatalf("scratch %q is not under the temp dir %q or is inside the project", dir, tmp)
	}
	if !strings.Contains(res.Output, "hi") || !strings.Contains(res.Output, dir) {
		t.Fatalf("output %q", res.Output)
	}
	if _, err := os.Stat(filepath.Join(dir, "note.txt")); err != nil {
		t.Fatalf("the scratch file is missing: %v", err)
	}
	if err := sc.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("scratch still exists after Remove: %v", err)
	}
}

// TestScratchKeepsTheGuard: outside the project and the scratch directory
// commands stay blocked, and only run_shell gets the scratch root.
func TestScratchKeepsTheGuard(t *testing.T) {
	tool, sc, _ := scratchShell(t)
	if _, err := tool.Prepare(`{"cmd":"ls","cwd":"../elsewhere"}`); err == nil || !strings.Contains(err.Error(), `cwd "scratch"`) {
		t.Fatalf("outside cwd: %v", err)
	}
	if _, err := tool.Prepare(`{"cmd":"cp note.txt /var/tmp/x","cwd":"scratch"}`); err == nil || !strings.Contains(err.Error(), "denied by rule") {
		t.Fatalf("a scratch command writing elsewhere: %v", err)
	}
	if _, err := tool.Prepare(`{"cmd":"node -e \"fetch('/orders')\" /orders"}`); err == nil || !strings.Contains(err.Error(), "denied by rule escape: /orders") || !strings.Contains(err.Error(), "scratch/try.mjs") {
		t.Fatalf("a refused path does not say how to go on: %v", err)
	}
	dir, _ := sc.Dir()
	g, _ := safety.New(t.TempDir())
	if _, err := g.ResolvePath(dir); err == nil {
		t.Fatal("the project guard allows the scratch directory")
	}
	if _, err := tool.Prepare(`{"cmd":"ls","cwd":"nope"}`); err != nil {
		t.Fatal(err)
	}
	act, _ := tool.Prepare(`{"cmd":"ls","cwd":"nope"}`)
	res, _ := act.Run(context.Background())
	if !res.IsError || !strings.Contains(res.Output, "cwd does not exist") || !strings.Contains(res.Output, `cwd "scratch"`) {
		t.Fatalf("missing cwd: %+v", res)
	}
	if spec := tool.Spec().Function; !strings.Contains(spec.Description, `cwd "scratch"`) {
		t.Fatalf("run_shell description does not mention scratch: %q", spec.Description)
	}
}

// TestScratchWithoutProvider: with no per-turn scratch, "scratch" is an
// ordinary project path, as before.
func TestScratchWithoutProvider(t *testing.T) {
	act, err := shellToolFor(t).Prepare(`{"cmd":"ls","cwd":"scratch"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(act.(*shellAction).cwd, "konsolai-scratch-") {
		t.Fatalf("cwd %q", act.(*shellAction).cwd)
	}
}
