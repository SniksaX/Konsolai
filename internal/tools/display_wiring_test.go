package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func displayWiringGuard(t *testing.T) (*safety.Guard, string, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	extra := filepath.Join(parent, "named")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return g, root, extra
}

func TestPlanPreviewUsesAbsoluteOnlyOutsideRoots(t *testing.T) {
	g, _, extra := displayWiringGuard(t)
	tool := newProposePlan(false, "").withGuard(g)
	act, err := tool.Prepare(`{"summary":"write files","steps":["write"],"files":["src/a.txt","` + filepath.Join(extra, "package.json") + `"]}`)
	if err != nil {
		t.Fatal(err)
	}
	prev := act.Preview()
	if !strings.Contains(prev, "src/a.txt") {
		t.Fatalf("in-root path changed: %q", prev)
	}
	if !strings.Contains(prev, filepath.Join(extra, "package.json")) {
		t.Fatalf("outside path not absolute: %q", prev)
	}
	if strings.Contains(prev, "src/a.txt:") {
		t.Fatalf("unexpected rewrite: %q", prev)
	}
}

func TestMkdirIntoNamedRootRunsRestThere(t *testing.T) {
	g, root, extra := displayWiringGuard(t)
	g.AllowRoots([]string{extra})
	tool := newShell(g, nil, false, false)
	act, err := tool.Prepare(`{"cmd":"mkdir -p ` + filepath.Join(extra, "app") + ` && npm init -y","cwd":"."}`)
	if err != nil {
		t.Fatal(err)
	}
	sa, ok := act.(*shellAction)
	if !ok {
		t.Fatalf("action %T", act)
	}
	if sa.cwd != filepath.Join(extra, "app") || !sa.createCwd {
		t.Fatalf("cwd=%q create=%v", sa.cwd, sa.createCwd)
	}
	if sa.cmd != "npm init -y" {
		t.Fatalf("cmd=%q", sa.cmd)
	}
	_ = root
}

func TestMkdirOutsideRootsIsRefused(t *testing.T) {
	g, _, _ := displayWiringGuard(t)
	tool := newShell(g, nil, false, false)
	_, err := tool.Prepare(`{"cmd":"mkdir -p /tmp/not-allowed-dir && touch x"}`)
	if err == nil {
		t.Fatal("mkdir outside roots should be refused")
	}
}
