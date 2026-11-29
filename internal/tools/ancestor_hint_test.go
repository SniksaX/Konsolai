package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func ancestorHintEnv(t *testing.T) (*safety.Guard, string) {
	t.Helper()
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	sibling := filepath.Join(parent, "named")
	for _, dir := range []string{root, sibling, filepath.Join(sibling, "src")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	g.AllowPlanFiles([]string{filepath.Join(sibling, "src", "a.ts")})
	return g, sibling
}

func TestShellCwdParentOfApprovedRootExplainsTheGrant(t *testing.T) {
	g, sibling := ancestorHintEnv(t)
	tool := newShell(g, nil, false, false)
	_, err := tool.Prepare(`{"cmd":"npm run typecheck","cwd":"` + sibling + `"}`)
	if err == nil {
		t.Fatal("parent of the approved root must stay refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "parent of an approved root") || !strings.Contains(msg, "name the folder in the request") {
		t.Fatalf("cwd refusal does not explain the grant: %v", err)
	}
}

func TestShellCwdNamedRootIsAllowed(t *testing.T) {
	g, sibling := ancestorHintEnv(t)
	g.AllowRoots([]string{sibling})
	tool := newShell(g, nil, false, false)
	if _, err := tool.Prepare(`{"cmd":"npm run typecheck","cwd":"` + sibling + `"}`); err != nil {
		t.Fatalf("named root cwd must be allowed: %v", err)
	}
}
