package web_test

// WEB-24 Track T: the F12 page contract through the REAL web client. The Go
// test starts the production web chain with a scripted build turn; the node
// script (web/tests/live/client_finish.mjs) drives it with the committed
// web/src/api.ts (turn POST, SSE stream, plan answer, session reload, trajectory)
// and builds the real Turn summary card with web/src/turnSummary.ts, asserting
// that the reloaded session carries the finish summary once in full markdown and
// never the synthetic "not executed: turn ended" row.
//
// The in-memory backend stores messages and file changes but not action rows, so
// the command part of the card is asserted in the Postgres variant; that variant
// skips without KONSOLAI_TEST_DATABASE_URL. Both skip when node or
// web/node_modules is absent; the client source is built by Vite inside the
// script, so no committed bundle is needed.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/testsupport"
)

// r24FinishClientSummary is the finish summary the script and the server share.
const r24FinishClientSummary = "# Done\n\nAll **good**: `go test ./...` passes.\n\n- one\n- two\n"

// r24FinishClientReplies is the scripted build turn the real client drives.
func r24FinishClientReplies(t *testing.T) []llm.Message {
	t.Helper()
	finishArgs, err := json.Marshal(map[string]string{"summary": r24FinishClientSummary})
	if err != nil {
		t.Fatal(err)
	}
	return []llm.Message{
		approvalPlan("build the shop", []string{"main.go"}, []string{"echo hello"}),
		approvalToolCall("w1", "write_file", map[string]any{"path": "main.go", "content": "package main\n"}),
		approvalToolCall("s1", "run_shell", map[string]any{"cmd": "echo hello"}),
		testsupport.Assistant(testsupport.ToolCall("finish-1", "finish", string(finishArgs))),
	}
}

// r24AssertFinishClientOutput asserts the marks the real-client script prints in
// every mode.
func r24AssertFinishClientOutput(t *testing.T, output string) {
	t.Helper()
	for _, marker := range []string{
		"MARK turn-created ",
		"MARK plan-answered",
		"MARK stream-closed frames=",
		"MARK session-finish-summary-ok",
		"MARK turn-summary-card files=",
		"MARK F12-CLIENT-OK",
	} {
		if !strings.Contains(output, marker) {
			t.Fatalf("the real-client F12 output misses %q\n%s", marker, output)
		}
	}
}

// TestR24F12RealClient drives one completed build turn through the real client
// source over the in-memory backend and checks the F12 page contract end to end.
func TestR24F12RealClient(t *testing.T) {
	webDir := b1WebDir(t)
	server := startB7Web(t, buildDecision, r24FinishClientReplies(t)...)
	output := b1RunNode(t, webDir, "client_finish.mjs", server.base, server.srv.Token(), "memory")
	r24AssertFinishClientOutput(t, output)
}

// TestR24PostgresF12RealClient is the full F12 real-client pass over Postgres,
// where the stored action rows also feed the Turn summary card's command list.
func TestR24PostgresF12RealClient(t *testing.T) {
	webDir := b1WebDir(t)
	server := startPostgresWeb(t, buildDecision, r24FinishClientReplies(t)...)
	output := b1RunNode(t, webDir, "client_finish.mjs", server.base, server.srv.Token(), "full")
	r24AssertFinishClientOutput(t, output)
	if strings.Contains(output, "commands=0") {
		t.Fatalf("the Postgres real-client run has no Turn summary command row\n%s", output)
	}
}
