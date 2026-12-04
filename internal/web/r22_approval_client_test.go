package web_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// TestLiveClientR22Approval is the real-client R3 approval wave: the REAL
// web/src/api.ts patches a session's approval mode (Ask / Don't ask), reads it
// back from the session detail and the session list, and answers a plan with
// approve_all so the server persists all_safe for that session only. The
// never-auto policy under all_safe is pinned separately by
// TestR22NeverAutoQuestionsUnderAllSafe. It skips when node or the web
// dependencies are absent.
func TestLiveClientR22Approval(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_r22_approval.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("approval client script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	server := startApprovalServer(t,
		approvalPlan("write the guide", []string{"docs/guide.md"}, []string{"go build ./..."}),
		testsupport.FinishCall(),
	)
	other := r22SeedSession(t, server, "another session")

	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.base, server.srv.Token(), other)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("approval client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client approval script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK patch all_safe=yes back=ask detail=ask",
		"MARK approve-all session=all_safe other=ask list=all_safe",
		"APPROVAL-R22-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("approval client output misses %q\n%s", marker, text)
		}
	}
	// The other session is untouched by the answered session's approve_all.
	detail := server.sessionDetail(other)
	if detail["approval_mode"] != "ask" {
		t.Fatalf("other session approval_mode %v, want ask", detail["approval_mode"])
	}
}
