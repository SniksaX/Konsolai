package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/store"
)

// 0.7.1 A5/A6: one display form per tool call, shared by the live frames and
// the stored actions: target is what the row prints, path is the
// workspace-relative file the row links to ("" when the call names no file).
func TestV071ToolCallView(t *testing.T) {
	ws := t.TempDir()
	home, _ := os.UserHomeDir()
	cases := []struct {
		tool, args, target, path string
	}{
		{"write_file", `{"path":"src/db.ts","content":"x"}`, "src/db.ts", "src/db.ts"},
		{"write_file", `{"path":"` + filepath.Join(ws, "src/abs.ts") + `","content":"x"}`, "src/abs.ts", "src/abs.ts"},
		{"edit_file", `{"path":"./README.md","old_str":"a","new_str":"b"}`, "README.md", "README.md"},
		{"read_file", `{"path":"src/a.go","start_line":10,"end_line":40}`, "src/a.go:10-40", "src/a.go"},
		{"read_file", `{"path":"AGENTS.md"}`, "AGENTS.md", "AGENTS.md"},
		{"list_dir", `{}`, ".", ""},
		{"list_dir", `{"path":"src"}`, "src", ""},
		{"run_shell", `{"cmd":"bun -e 'import { x } from \"./a.ts\"'"}`, `bun -e 'import { x } from "./a.ts"'`, ""},
		{"run_shell", `{"command":"ls ` + ws + `/src"}`, "ls ./src", ""},
		{"search", `{"pattern":"TODO","path":"src"}`, "TODO in src", ""},
		{"find_files", `{"glob":"**/*.ts"}`, "**/*.ts", ""},
		{"web_fetch", `{"url":"https://example.com/a"}`, "https://example.com/a", ""},
		{"web_search", `{"query":"go release notes","count":3}`, "go release notes", ""},
		{"outline", `{"path":"src/a.go"}`, "src/a.go", "src/a.go"},
		{"fs__write_file", `{"path":"` + filepath.Join(ws, "notes.txt") + `","content":"x"}`, "notes.txt", "notes.txt"},
	}
	for _, c := range cases {
		got := toolCallView(c.tool, []byte(c.args), ws)
		if got.Target != c.target || got.Path != c.path {
			t.Errorf("%s %s: got target %q path %q, want %q %q", c.tool, c.args, got.Target, got.Path, c.target, c.path)
		}
	}
	if home != "" && home != "/" {
		outside := toolCallView("write_file", []byte(`{"path":"`+filepath.Join(home, "elsewhere", "x.txt")+`","content":"x"}`), ws)
		if outside.Path != "" || strings.Contains(outside.Target, home) || !strings.HasPrefix(outside.Target, "~") {
			t.Errorf("outside write: target %q path %q, want a ~ target and no link", outside.Target, outside.Path)
		}
	}
}

// A6/A15/A16: stored actions carry the call id, the display target, the link
// path and the start time; refusals are classified from the stored columns.
func TestV071ActionRowsCarryTargetAndOutcome(t *testing.T) {
	ws := t.TempDir()
	started := time.Date(2026, 12, 5, 14, 25, 37, 0, time.UTC)
	exit2 := 2
	acts := []store.ActionRow{
		{Seq: 9, Tool: "write_file", Args: []byte(`{"path":"src/db.ts","content":"x"}`), Kind: "mutating", Decision: "auto", ToolCallID: "call_3", StartedAt: &started, Output: "wrote src/db.ts (96 bytes)"},
		{Seq: 20, Tool: "run_shell", Args: []byte(`{"cmd":"ls missing-dir"}`), Kind: "readonly", Decision: "auto", IsError: true, ExitCode: &exit2, ToolCallID: "call_6", DurationMS: 5},
		{Seq: 24, Tool: "run_shell", Args: []byte(`{"cmd":"sudo ls"}`), Kind: "readonly", Decision: "invalid", IsError: true, ToolCallID: "call_7", Output: "error: denied by rule privilege: sudo ls"},
		{Seq: 25, Tool: "web_fetch", Args: []byte(`{"url":"https://example.com"}`), Kind: "mutating", Decision: "gate_blocked", IsError: true, ToolCallID: "call_8", Output: "error: web_fetch is locked until a plan is approved; call propose_plan"},
		{Seq: 26, Tool: "fs__write_file", Args: []byte(`{"path":"/srv/x"}`), Kind: "mutating", Decision: "invalid", IsError: true, ToolCallID: "call_9", Output: "error: write outside the project (/srv/x)"},
		{Seq: 27, Tool: "write_file", Args: []byte(`{"path":"a"}`), Kind: "mutating", Decision: "invalid", IsError: true, ToolCallID: "call_10", Output: "error: invalid arguments for write_file; check the tool schema"},
	}
	rows := pageActionRows(acts, ws)
	if len(rows) != len(acts) {
		t.Fatalf("%d rows", len(rows))
	}
	write := rows[0]
	if write.CallID != "call_3" || write.Target != "src/db.ts" || write.Path != "src/db.ts" || write.StartedAt != "2026-12-05T14:25:37Z" {
		t.Fatalf("write row %+v", write)
	}
	if rows[1].Target != "ls missing-dir" || rows[1].Blocked || rows[1].Waiting {
		t.Fatalf("failed shell row %+v", rows[1])
	}
	if !rows[2].Blocked || rows[2].Reason != "denied by rule privilege: sudo ls" {
		t.Fatalf("privilege refusal must be blocked with its reason: %+v", rows[2])
	}
	if rows[3].Blocked || !rows[3].Waiting || !strings.Contains(rows[3].Reason, "locked until a plan is approved") {
		t.Fatalf("plan-gate refusal must be waiting, not blocked: %+v", rows[3])
	}
	if !rows[4].Blocked || !strings.Contains(rows[4].Reason, "write outside the project") {
		t.Fatalf("outside write must be blocked: %+v", rows[4])
	}
	if rows[5].Blocked || rows[5].Waiting {
		t.Fatalf("an argument error is an error, not a refusal: %+v", rows[5])
	}
}

// A5/A7: file changes carry their seq (turn attribution) and the +N -M counts.
func TestV071FileChangeRowsCarrySeqAndCounts(t *testing.T) {
	diff := "--- a/src/db.ts\n+++ b/src/db.ts\n@@ -1,2 +1,3 @@\n-old\n+new\n+more\n keep\n"
	rows := pageFileChangeRows([]store.FileChangeRow{
		{Seq: 10, Path: "src/db.ts", ExistedBefore: true, AfterHash: "h", Diff: diff},
		{Seq: 14, Path: "src/app.ts", ExistedBefore: false, AfterHash: "h2", Diff: "--- a/src/app.ts\n+++ b/src/app.ts\n@@ -0,0 +1 @@\n+x\n"},
	})
	if rows[0].Seq != 10 || rows[0].Added != 2 || rows[0].Removed != 1 || rows[0].IsNew {
		t.Fatalf("edit row %+v", rows[0])
	}
	if rows[1].Seq != 14 || rows[1].Added != 1 || rows[1].Removed != 0 || !rows[1].IsNew {
		t.Fatalf("new file row %+v", rows[1])
	}
}

func frameData(t *testing.T, lt *liveTurn, typ string) map[string]any {
	t.Helper()
	lt.mu.Lock()
	defer lt.mu.Unlock()
	for _, f := range lt.frames {
		if f.typ != typ {
			continue
		}
		var env struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(f.data, &env); err != nil {
			t.Fatal(err)
		}
		return env.Data
	}
	t.Fatalf("no %s frame", typ)
	return nil
}

// A5/A8: the live tool_started frame carries the same target/path as the
// stored action (from the model_call arguments), and turn_started carries the
// server start time so a reattached page can keep the clock.
func TestV071LiveFramesCarryTargetPathAndStart(t *testing.T) {
	ws := t.TempDir()
	lt := &liveTurn{id: "turn-1", session: "session-1", workspace: ws, startedAt: time.Date(2026, 12, 5, 14, 25, 5, 0, time.UTC)}
	sink := &webSink{turn: lt}
	sink.Emit(event.TurnStarted{Model: "good"})
	sink.Emit(event.ModelCall{Model: "good", ToolCalls: []event.ToolCallBlock{{ID: "call_3", Name: "write_file", Arguments: `{"path":"src/db.ts","content":"x"}`}}})
	sink.Emit(event.ToolStarted{ID: "call_3", Tool: "write_file", Summary: "write src/db.ts (96 B, new)", Mode: "mutating"})
	sink.Emit(event.ToolRejected{ID: "call_7", Tool: "run_shell", Reason: "denied by rule privilege: sudo ls", Args: "sudo ls"})

	started := frameData(t, lt, "turn_started")
	if started["started_at"] != "2026-12-05T14:25:05Z" {
		t.Fatalf("turn_started %v", started)
	}
	tool := frameData(t, lt, "tool_started")
	if tool["target"] != "src/db.ts" || tool["path"] != "src/db.ts" {
		t.Fatalf("tool_started must carry the real target and path, got %v", tool)
	}
	if _, err := time.Parse(time.RFC3339Nano, tool["started_at"].(string)); err != nil {
		t.Fatalf("tool_started started_at %v", tool["started_at"])
	}
	rejected := frameData(t, lt, "tool_rejected")
	if rejected["target"] != "sudo ls" || rejected["outcome"] != "blocked" {
		t.Fatalf("tool_rejected %v", rejected)
	}
}
