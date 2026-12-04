package web_test

// WEB-33 (6): the footer values. The turn's duration must be its WALL time (not
// the model+tool sum, and not 0 when the turn took time), and the tokens must be
// summed over every provider call of the turn. Both are exposed for the live
// footer (turn_ended data) and for a reloaded session (session detail
// turn_stats).

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/testsupport"
)

const w33LookupDecision = `{"intent":"lookup","language":"en","reason":"test","reasoning":false,"effort":"low","task":"other","continues_session":0,"needs_memory":false}`

// turnEndedStats is the WEB-33 footer contract of the turn_ended frame.
type turnEndedStats struct {
	Status           string `json:"status"`
	ExitCode         int    `json:"exit_code"`
	DurationMS       int64  `json:"duration_ms"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
}

// sessionTurnStats is the additive session-detail turn_stats block.
type sessionTurnStats struct {
	Turn             int   `json:"turn"`
	DurationMS       int64 `json:"duration_ms"`
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	ModelCalls       int   `json:"model_calls"`
	Actions          int   `json:"actions"`
	FilesChanged     int   `json:"files_changed"`
}

// TestFooterStatsAreWallTimeAndSummedTokens drives a real turn with TWO provider
// calls (read_file then finish), one delayed by 25 ms, then checks the live
// turn_ended footer and the reloaded session detail.
func TestFooterStatsAreWallTimeAndSummedTokens(t *testing.T) {
	server := startApprovalServerDecision(t, w33LookupDecision,
		approvalToolCall("r1", "read_file", map[string]any{"path": "notes.txt"}),
		approvalToolCall("f1", "finish", map[string]any{"summary": "read the notes"}),
	)
	if err := os.WriteFile(filepath.Join(server.projectDir, "notes.txt"), []byte("the notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The delay makes the wall duration deterministic and non-zero (the model
	// call is only part of the turn; the sum of model+tool time would be smaller
	// and is no longer the source of the footer duration).
	server.provider.DelayNextReply(25 * time.Millisecond)
	turnID, sessionID := server.postTurnIDs("read the notes", "lookup")
	stream := server.openEvents()
	frames := stream.collectUntilClosed()
	stream.close()
	server.waitIdle(sessionID)

	// Live footer: turn_ended carries wall duration + summed tokens.
	var ended *turnEndedStats
	for index := range frames {
		if frames[index].Type != "turn_ended" {
			continue
		}
		var data turnEndedStats
		if err := json.Unmarshal(frames[index].Data, &data); err != nil {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(frames[index].Data, &envelope); err != nil {
				t.Fatalf("turn_ended data %s: %v", frames[index].Data, err)
			}
			if err := json.Unmarshal(envelope.Data, &data); err != nil {
				t.Fatalf("turn_ended envelope %s: %v", frames[index].Data, err)
			}
		}
		ended = &data
	}
	if ended == nil {
		t.Fatalf("no turn_ended frame in %v", frameTypes(frames))
	}
	if ended.Status != "finished" || ended.ExitCode != 0 {
		t.Fatalf("turn_ended status/exit = %q/%d", ended.Status, ended.ExitCode)
	}
	if ended.DurationMS < 20 {
		t.Fatalf("turn_ended duration_ms = %d, want the turn wall time (>= the 25 ms provider delay)", ended.DurationMS)
	}
	// Two scripted tool-call replies report 4 prompt + 2 completion tokens each.
	if ended.PromptTokens != 8 || ended.CompletionTokens != 4 {
		t.Fatalf("turn_ended tokens = %d/%d, want the sum over the 2 provider calls (8/4)", ended.PromptTokens, ended.CompletionTokens)
	}

	// Reloaded session: the detail exposes the same footer facts for the last turn.
	status, raw := server.getRaw("/api/sessions/" + url.PathEscape(sessionID))
	if status != 200 {
		t.Fatalf("session detail status %d: %s", status, raw)
	}
	var detail struct {
		TurnStats *sessionTurnStats `json:"turn_stats"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("decode session detail: %v", err)
	}
	if detail.TurnStats == nil {
		t.Fatalf("session detail has no turn_stats: %s", raw)
	}
	stats := detail.TurnStats
	if stats.Turn != 1 || stats.ModelCalls != 2 {
		t.Fatalf("turn_stats turn/calls = %d/%d, want 1/2", stats.Turn, stats.ModelCalls)
	}
	if stats.PromptTokens != ended.PromptTokens || stats.CompletionTokens != ended.CompletionTokens {
		t.Fatalf("session tokens = %d/%d, live = %d/%d", stats.PromptTokens, stats.CompletionTokens, ended.PromptTokens, ended.CompletionTokens)
	}
	if stats.PromptTokens == 0 || stats.CompletionTokens == 0 {
		t.Fatalf("session tokens are zero although 2 provider calls were made: %+v", stats)
	}
	if stats.DurationMS < 20 {
		t.Fatalf("session turn_stats duration_ms = %d, want the wall time (>= 25 ms delay)", stats.DurationMS)
	}
	if stats.Actions < 1 {
		t.Fatalf("turn_stats actions = %d, want the recorded read_file action", stats.Actions)
	}
	if turnID == "" {
		t.Fatal("turn id missing")
	}
	_ = testsupport.FinishCall
}
