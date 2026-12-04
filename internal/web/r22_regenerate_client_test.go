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

// TestLiveClientR22Regenerate is the real-client R2 regenerate wave: the REAL
// web/src/api.ts reads the regenerate dialog info, starts regenerate turns with
// undo_files false and true, follows their real SSE streams, and reads the
// session detail back. The Go side seeds two stored conversations (S3's helpers)
// and asserts the file side effects: the keep flow leaves notes.txt at the new
// content, the undo flow restores it. It skips when node or the web
// dependencies are absent.
func TestLiveClientR22Regenerate(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_r22_regenerate.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("regenerate client script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	server := startRegenerateServer(t, approvalAnswerDecision,
		testsupport.ContentMessage("regenerated answer"),
		testsupport.ContentMessage("regenerated answer"),
	)
	keep := server.createSession("keep the files")
	server.seedConversation(keep)
	undo := server.createSession("undo the files")
	server.seedConversation(undo)

	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeout(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.base, server.srv.Token(), keep, undo)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("regenerate client output:\n%s", output)
	if err != nil {
		t.Fatalf("the real client regenerate script failed: %v", err)
	}
	text := string(output)
	for _, marker := range []string{
		"MARK info can=true running=false files=1 last=\"second question\"",
		"MARK keep roles=user,assistant,user,assistant users=2 answers=2",
		"MARK undo messages=4 last=\"regenerated answer\"",
		"MARK after can=true running=false",
		"REGENERATE-R22-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("regenerate client output misses %q\n%s", marker, text)
		}
	}

	// undo_files=true restored the recorded before content.
	content, err := os.ReadFile(filepath.Join(server.projectDir, "notes.txt"))
	if err != nil || string(content) != "old content" {
		t.Fatalf("undo_files=true did not restore notes.txt: %q err=%v", content, err)
	}
	// The keep flow kept exactly one user row per earlier turn and no duplicate.
	messages, err := server.sessions.LoadMessages(context.Background(), keep)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 4 || messages[3].Content != "regenerated answer" {
		t.Fatalf("keep messages %+v", messages)
	}
}
