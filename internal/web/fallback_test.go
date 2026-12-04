package web

// WEB-32b (2): the deterministic fallback summary. These are exact-output
// fixture tests: the recorded data in, the exact markdown out. No model, no
// prompt and no file contents are involved.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func fallbackInt(value int) *int { return &value }

// fallbackOKFixture is one finished turn: a changed source file, a markdown
// file rewritten through an absolute workspace path, one recorded passing
// verification command and one shell action with no recorded exit code.
func fallbackOKFixture() fallbackInput {
	workspace := filepath.Join("/tmp", "work", "app")
	return fallbackInput{
		Status:    "finished",
		ExitCode:  fallbackInt(0),
		Workspace: workspace,
		Changes: []store.FileChangeRow{
			{Seq: 1, Path: "src/todo.ts", Diff: "--- a/src/todo.ts\n+++ b/src/todo.ts\n@@ -1,1 +1,4 @@\n-old line\n+new line\n+next line\n+third line\n+fourth line\n"},
			{Seq: 2, Path: filepath.Join(workspace, "docs", "readme.md"), Diff: "--- a/docs/readme.md\n+++ b/docs/readme.md\n@@\n+added\n-removed one\n-removed two\n"},
		},
		Actions: []store.ActionRow{
			{Seq: 1, Tool: "write_file", Args: []byte(`{"path":"src/todo.ts"}`)},
			{Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./..."}`), ExitCode: fallbackInt(0)},
			{Seq: 3, Tool: "run_shell", Args: []byte(`{"cmd":"printf x > /tmp/work/app/out.txt"}`)},
		},
	}
}

func TestBuildFallbackSummaryOKExactOutput(t *testing.T) {
	got := buildFallbackSummary(fallbackOKFixture())
	if got == nil || !got.Generated {
		t.Fatalf("fallback = %+v, want generated=true", got)
	}
	want := "**Result** finished (exit 0)\n" +
		"\n" +
		"**Changes**\n" +
		"- `src/todo.ts` +4 −1\n" +
		"- `docs/readme.md` +1 −2\n" +
		"\n" +
		"**Verification**\n" +
		"- `go test ./...` (exit 0)"
	if got.Text != want {
		t.Fatalf("fallback text:\n%s\n\nwant:\n%s", got.Text, want)
	}
}

// fallbackFailedFixture is one failed turn before the answer: one recorded
// change and one failed verification, plus the recorded reason.
func fallbackFailedFixture() fallbackInput {
	workspace := filepath.Join("/tmp", "work", "app")
	return fallbackInput{
		Status:    "failed",
		ExitCode:  fallbackInt(2),
		Reason:    "permission denied: " + filepath.Join(workspace, "src", "x.go"),
		Workspace: workspace,
		Changes: []store.FileChangeRow{
			{Seq: 7, Path: "src/todo.ts", Diff: "--- a/src/todo.ts\n+++ b/src/todo.ts\n@@\n+new line\n"},
		},
		Actions: []store.ActionRow{
			{Seq: 9, Tool: "run_shell", Args: []byte(`{"cmd":"npm test"}`), ExitCode: fallbackInt(1)},
		},
	}
}

func TestBuildFallbackSummaryFailedExactOutput(t *testing.T) {
	got := buildFallbackSummary(fallbackFailedFixture())
	if got == nil || !got.Generated {
		t.Fatalf("fallback = %+v, want generated=true", got)
	}
	want := "**Result** failed (exit 2)\n" +
		"\n" +
		"**Changes**\n" +
		"- `src/todo.ts` +1 −0\n" +
		"\n" +
		"**Verification**\n" +
		"- `npm test` (exit 1)\n" +
		"\n" +
		"**Notes**\n" +
		"- permission denied: ./src/x.go"
	if got.Text != want {
		t.Fatalf("fallback text:\n%s\n\nwant:\n%s", got.Text, want)
	}
}

func TestFallbackSummarySanitizesPathsURLsAndSecrets(t *testing.T) {
	workspace := filepath.Join("/tmp", "work", "app")
	fixture := fallbackInput{
		Status:    "failed",
		ExitCode:  fallbackInt(1),
		Workspace: workspace,
		Reason:    "could not reach https://example.test/v1?" + "token=abc123 at " + filepath.Join(workspace, "src", "x.go") + " sk-" + "ABCDEFGHIJKLMNOPQRSTUVWX",
	}
	got := buildFallbackSummary(fixture)
	if got == nil {
		t.Fatal("no fallback summary")
	}
	for _, leaked := range []string{workspace, "/tmp/work", "example.test", "abc123", "sk-ABCDEFGHIJKLMNOP"} {
		if strings.Contains(got.Text, leaked) {
			t.Fatalf("fallback summary leaked %q:\n%s", leaked, got.Text)
		}
	}
	if !strings.Contains(got.Text, "**Notes**") || !strings.Contains(got.Text, "./src/x.go") {
		t.Fatalf("sanitized notes missing the relative path:\n%s", got.Text)
	}
}

func TestFallbackSummaryEmptySectionsAreOmitted(t *testing.T) {
	got := buildFallbackSummary(fallbackInput{Status: "finished", ExitCode: fallbackInt(0)})
	if got.Text != "**Result** finished (exit 0)" {
		t.Fatalf("fallback text %q, want only the result line", got.Text)
	}
}

func TestAnswerFallbackForSessionGating(t *testing.T) {
	messages := func(roles ...string) []store.Message {
		out := make([]store.Message, 0, len(roles))
		for index, role := range roles {
			out = append(out, store.Message{Seq: index + 1, Role: role, Content: role})
		}
		return out
	}
	sess := store.Session{ID: "s", Status: "finished", CWD: filepath.Join("/tmp", "work", "app")}
	cases := []struct {
		name     string
		status   string
		msgs     []store.Message
		hasMore  bool
		wantText bool
	}{
		{name: "finished without an answer", status: "finished", msgs: messages("user"), wantText: true},
		{name: "failed without an answer", status: "failed", msgs: messages("user", "tool"), wantText: true},
		{name: "finished with the answer", status: "finished", msgs: messages("user", "assistant"), wantText: false},
		{name: "failed after a final answer", status: "failed", msgs: messages("user", "assistant"), wantText: false},
		{name: "tool message is not the answer", status: "finished", msgs: messages("user", "tool"), wantText: true},
		{name: "aborted keeps no fallback", status: "aborted", msgs: messages("user"), wantText: false},
		{name: "empty session keeps no fallback", status: "finished", msgs: nil, wantText: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := sess
			session.Status = tc.status
			got := answerFallbackForSession(session, tc.msgs, tc.hasMore, nil, nil)
			if (got != nil) != tc.wantText {
				t.Fatalf("fallback = %+v, wantText=%v", got, tc.wantText)
			}
			if got != nil && (!got.Generated || !strings.HasPrefix(got.Text, "**Result** "+tc.status)) {
				t.Fatalf("fallback = %+v", got)
			}
		})
	}
}

// TestTurnEndedDataCarriesFallback pins the wire payload of the turn_ended
// frame: the fallback text plus generated:true under the documented keys.
func TestTurnEndedDataCarriesFallback(t *testing.T) {
	fixture := buildFallbackSummary(fallbackFailedFixture())
	raw, err := json.Marshal(turnEndedData{Status: "failed", ExitCode: 2, Reason: "boom",
		FallbackSummary: fixture.Text, Generated: fixture.Generated})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Status          string `json:"status"`
		ExitCode        int    `json:"exit_code"`
		Reason          string `json:"reason"`
		FallbackSummary string `json:"fallback_summary"`
		Generated       bool   `json:"generated"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "failed" || body.ExitCode != 2 || body.Reason != "boom" {
		t.Fatalf("terminal fields changed: %s", raw)
	}
	if body.FallbackSummary != fixture.Text || !body.Generated {
		t.Fatalf("fallback fields missing: %s", raw)
	}
	if !strings.Contains(body.FallbackSummary, "**Result** failed (exit 2)") {
		t.Fatalf("fallback text %q", body.FallbackSummary)
	}
}

// TestPublishEndedFrameCarriesFallback drives the real publish path: the ring
// frame the page reads carries fallback_summary and generated.
func TestPublishEndedFrameCarriesFallback(t *testing.T) {
	lt := &liveTurn{subs: map[chan struct{}]struct{}{}, cancelC: make(chan struct{})}
	fallback := buildFallbackSummary(fallbackInput{Status: "finished", ExitCode: fallbackInt(0), Reason: ""})
	lt.publishEnded(&turnEnd{status: "finished", exitCode: 0}, fallback)
	lt.mu.Lock()
	frames := append([]frame(nil), lt.frames...)
	lt.mu.Unlock()
	if len(frames) != 1 || frames[0].typ != "turn_ended" {
		t.Fatalf("frames %+v, want one turn_ended", frames)
	}
	if !strings.Contains(string(frames[0].data), `"fallback_summary":"**Result** finished (exit 0)"`) {
		t.Fatalf("turn_ended frame misses the fallback: %s", frames[0].data)
	}
	if !strings.Contains(string(frames[0].data), `"generated":true`) {
		t.Fatalf("turn_ended frame misses generated:true: %s", frames[0].data)
	}
}

// fallbackTestServer is a minimal real server for the session-detail contract.
func fallbackTestServer(t *testing.T, cwd string) (*Server, *session.Memory, *http.Client, string) {
	t.Helper()
	mem := session.NewMemory(session.MemoryOptions{})
	srv, err := New(Options{
		Sessions: mem, CWD: cwd, Profile: "p", History: "not-saved", Approval: "ask",
		Token: "exchange-token", Dist: distFS(),
		StartTurn: func(context.Context, TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	client, base := exchange(t, srv.Handler())
	return srv, mem, client, base
}

func fallbackSessionDetail(t *testing.T, client *http.Client, base, id string) map[string]json.RawMessage {
	t.Helper()
	resp, err := client.Get(base + "/api/sessions/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session detail status %d", resp.StatusCode)
	}
	var detail map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	return detail
}

// TestSessionDetailFallbackScopesToTheLastTurn is the WEB-32c item 1 bug: a
// two-turn session whose first turn wrote a.go and whose second turn failed
// without an answer must never mention turn one's file in the reloaded detail
// fallback. Row Seq values share the session counter (memory.Recorder uses
// NextSeq for messages, actions and file changes), so the fallback only keeps
// rows recorded after the last user message.
func TestSessionDetailFallbackScopesToTheLastTurn(t *testing.T) {
	workspace := filepath.Join("/tmp", "work", "app")
	if err := osMkdirAll(workspace); err != nil {
		t.Fatal(err)
	}
	_, mem, client, base := fallbackTestServer(t, workspace)
	ctx := context.Background()
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", Title: "two turns", CWD: workspace, Mode: "answer"})
	if err != nil {
		t.Fatal(err)
	}
	appendMessage := func(role, content string) {
		t.Helper()
		seq, err := mem.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.AppendMessage(ctx, id, seq, store.Message{Role: role, Content: content}); err != nil {
			t.Fatal(err)
		}
	}
	recordChange := func(path, diff string) {
		t.Helper()
		seq, err := mem.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := mem.RecordFileChange(ctx, store.FileChangeIn{SessionID: id, Seq: seq, Path: path, Diff: diff}); err != nil {
			t.Fatal(err)
		}
	}

	// Turn one: user message, the a.go change, then the final answer.
	appendMessage("user", "first turn: fix a.go")
	recordChange("a.go", "--- a/a.go\n+++ b/a.go\n@@\n+package a\n")
	appendMessage("assistant", "fixed a.go")
	// Turn two: user message, its own b.go change, then failure before an answer.
	appendMessage("user", "second turn: run the build")
	recordChange("b.go", "--- a/b.go\n+++ b/b.go\n@@\n+package b\n-removed\n")
	if err := mem.EndSession(ctx, id, "failed"); err != nil {
		t.Fatal(err)
	}
	if err := mem.SetSessionLastReason(ctx, id, "the model server returned an error"); err != nil {
		t.Fatal(err)
	}

	detail := fallbackSessionDetail(t, client, base, id)
	raw, ok := detail["answer_fallback"]
	if !ok {
		t.Fatalf("failed second turn has no answer_fallback: %v", detail)
	}
	var fallback answerFallbackJSON
	if err := json.Unmarshal(raw, &fallback); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fallback.Text, "a.go") {
		t.Fatalf("the reloaded fallback mentions the first turn's file:\n%s", fallback.Text)
	}
	if !strings.Contains(fallback.Text, "`b.go` +1 −1") {
		t.Fatalf("the reloaded fallback misses the failed turn's own change:\n%s", fallback.Text)
	}
	if !strings.Contains(fallback.Text, "**Result** failed") || !strings.Contains(fallback.Text, "the model server returned an error") {
		t.Fatalf("the reloaded fallback misses its result/reason:\n%s", fallback.Text)
	}
}

// TestAnswerFallbackScopesRowsByLastUserSeq is the unit half: actions and
// changes recorded before the last user message are excluded, the turn's own
// ones stay (the same-turn case), and an unknown boundary drops the row
// sections rather than guessing ("Result + Notes only").
func TestAnswerFallbackScopesRowsByLastUserSeq(t *testing.T) {
	workspace := filepath.Join("/tmp", "work", "app")
	// Seq 1-4: turn one (user, action, change, assistant). Seq 6-9: turn two.
	msgs := []store.Message{
		{Seq: 1, Role: "user", Content: "first"},
		{Seq: 2, Role: "tool", Content: "old tool output"},
		{Seq: 3, Role: "assistant", Content: "first answer"},
		{Seq: 6, Role: "user", Content: "second"},
		{Seq: 9, Role: "tool", Content: "current tool output"},
	}
	sess := store.Session{ID: "s", Status: "failed", CWD: workspace, LastReason: "boom"}
	actions := []store.ActionRow{
		{Seq: 2, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./old"}`), ExitCode: fallbackInt(0)},
		{Seq: 8, Tool: "run_shell", Args: []byte(`{"cmd":"go test ./..."}`), ExitCode: fallbackInt(1)},
	}
	changes := []store.FileChangeRow{
		{Seq: 3, Path: "a.go", Diff: "+package a\n"},
		{Seq: 7, Path: "b.go", Diff: "+package b\n-removed\n"},
	}
	got := answerFallbackForSession(sess, msgs, false, actions, changes)
	if got == nil {
		t.Fatal("no fallback for the failed turn without an answer")
	}
	if strings.Contains(got.Text, "a.go") || strings.Contains(got.Text, "go test ./old") {
		t.Fatalf("the fallback includes rows from before the last user message:\n%s", got.Text)
	}
	for _, want := range []string{"`b.go` +1 −1", "`go test ./...` (exit 1)", "**Result** failed"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("the same-turn rows are missing %q:\n%s", want, got.Text)
		}
	}
	// No visible user message means the row boundary is unknown: keep only
	// Result + Notes instead of guessing with unbounded rows.
	unknown := answerFallbackForSession(sess, []store.Message{{Seq: 1, Role: "tool", Content: "x"}}, true, actions, changes)
	if unknown == nil || strings.Contains(unknown.Text, "**Changes**") || strings.Contains(unknown.Text, "**Verification**") {
		t.Fatalf("unknown boundary should omit the row sections, got %+v", unknown)
	}
}

// TestSessionDetailEmitsAnswerFallback covers the HTTP contract: a finished
// turn with no final assistant message carries answer_fallback {text,generated};
// a message with the answer suppresses it; an aborted turn never gets one.
func TestSessionDetailEmitsAnswerFallback(t *testing.T) {
	workspace := filepath.Join("/tmp", "work", "app")
	if err := osMkdirAll(workspace); err != nil {
		t.Fatal(err)
	}
	_, mem, client, base := fallbackTestServer(t, workspace)
	ctx := context.Background()
	id, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", Title: "demo", CWD: workspace, Mode: "answer"})
	if err != nil {
		t.Fatal(err)
	}
	seq, err := mem.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendMessage(ctx, id, seq, store.Message{Role: "user", Content: "do the thing"}); err != nil {
		t.Fatal(err)
	}
	if err := mem.EndSession(ctx, id, "finished"); err != nil {
		t.Fatal(err)
	}
	detail := fallbackSessionDetail(t, client, base, id)
	raw, ok := detail["answer_fallback"]
	if !ok {
		t.Fatalf("finished turn without an answer has no answer_fallback: %v", detail)
	}
	var fallback answerFallbackJSON
	if err := json.Unmarshal(raw, &fallback); err != nil {
		t.Fatal(err)
	}
	if !fallback.Generated || fallback.Text != "**Result** finished" {
		t.Fatalf("answer_fallback = %+v", fallback)
	}

	// A final assistant message suppresses the fallback.
	seq, err = mem.NextSeq(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.AppendMessage(ctx, id, seq, store.Message{Role: "assistant", Content: "the answer"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := fallbackSessionDetail(t, client, base, id)["answer_fallback"]; ok {
		t.Fatal("a finished answer still carries answer_fallback")
	}

	// An aborted turn keeps the historical detail (no fallback).
	abortedID, err := mem.CreateSession(ctx, store.NewSession{Profile: "p", Title: "stop", CWD: workspace, Mode: "answer"})
	if err != nil {
		t.Fatal(err)
	}
	seq, _ = mem.NextSeq(ctx, abortedID)
	_ = mem.AppendMessage(ctx, abortedID, seq, store.Message{Role: "user", Content: "stop"})
	if err := mem.EndSession(ctx, abortedID, "aborted"); err != nil {
		t.Fatal(err)
	}
	if _, ok := fallbackSessionDetail(t, client, base, abortedID)["answer_fallback"]; ok {
		t.Fatal("an aborted session carries answer_fallback")
	}
}

// osMkdirAll keeps the fixture directory neutral and inside /tmp.
func osMkdirAll(path string) error {
	return os.MkdirAll(path, 0o755)
}
