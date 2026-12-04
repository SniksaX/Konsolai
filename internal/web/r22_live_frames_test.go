package web_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// r22LiveFramesTurn is the real scripted act turn behind the live-frames
// contract: an approved plan writes live.txt and runs a printing shell command,
// so the page stream carries model_status, tool_output (the real stdout of the
// shell) and the enriched file_changed (path, diff, line counts) before the
// turn ends.
func r22LiveFramesTurn() []llm.Message {
	return []llm.Message{
		approvalPlan("write and run the live file", []string{"live.txt"}, []string{"printf hello-live"}),
		testsupport.Assistant(testsupport.ToolCall("write-live", "write_file", `{"path":"live.txt","content":"hello-live\n"}`)),
		testsupport.Assistant(testsupport.ToolCall("shell-live", "run_shell", `{"cmd":"printf hello-live"}`)),
		testsupport.FinishCall(),
	}
}

// TestLiveClientR22LiveFrames is the real-client proof of R6/R13: the REAL
// web/src/api.ts parses the live frames, and the REAL web/src/live.ts reducer
// keeps the model phase, the printing shell tool's stdout and the enriched file
// change. The Go side starts the production web chain over the scripted
// provider and asserts the node script's MARK lines and exit code. It skips
// when node or the web dependencies are absent.
func TestLiveClientR22LiveFrames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_r22_live.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("live frames script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	server := startApprovalServer(t, r22LiveFramesTurn()...)
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.base, server.srv.Token())
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("live frames client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client live-frames script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK tool-output id=shell-live stdout=hello-live truncated=false",
		"MARK file-change path=live.txt lines-added=",
		"MARK live-frames ok model_status=yes tool_output=yes file_changed=yes",
		"LIVE-R22-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("live client output misses %q\n%s", marker, text)
		}
	}
	// The reducer kept a real model phase; the exact phase depends on when the
	// script stops observing, so every documented phase is accepted.
	phase := regexp.MustCompile(`MARK model-status phase=(waiting_first_token|thinking|streaming) tokens=\d+`).FindString(text)
	if phase == "" {
		t.Fatalf("live client output has no valid model status line\n%s", text)
	}
}
