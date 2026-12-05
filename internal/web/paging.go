package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/store"
)

// Bounds of one session-detail page. The response is bounded whichever session
// is opened: the newest messages, the newest actions and the newest file
// changes, with oversized tool output and diffs capped and marked.
const (
	// DefaultMessagePage is the message page size when the request has no limit.
	DefaultMessagePage = 200
	// MaxMessagePage caps the limit a client may ask for; larger values are
	// clamped, not rejected, so a stale client still gets a page.
	MaxMessagePage = 500
	// ToolContentCap caps one tool-role message body in the API view.
	ToolContentCap = 8 * 1024
	// ActionOutputCap caps one action output in the API view.
	ActionOutputCap = 8 * 1024
	// ActionsMax bounds how many actions one detail response carries.
	ActionsMax = 200
	// FileChangesMax bounds how many file changes one detail response carries.
	FileChangesMax = 100
	// DiffCap caps one file-change diff in the API view.
	DiffCap = 64 * 1024

	messageCursorPrefix = "m:"
)

var (
	errInvalidLimit  = errors.New("invalid limit")
	errInvalidCursor = errors.New("invalid cursor")
)

// messagePageParams reads the message paging pair:
//
//	limit   optional page size, default DefaultMessagePage, clamped to
//	        MaxMessagePage; a non-integer or a value below 1 is bad_request.
//	before  optional opaque cursor from a previous next_cursor; absent means the
//	        first (newest) page; a malformed value is bad_request.
//
// Both values are validated before any store call.
func messagePageParams(r *http.Request) (limit, before int, err error) {
	limit = DefaultMessagePage
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 {
			return 0, 0, errInvalidLimit
		}
		if n > MaxMessagePage {
			n = MaxMessagePage
		}
		limit = n
	}
	if raw := r.URL.Query().Get("before"); raw != "" {
		seq, decErr := decodeMessageCursor(raw)
		if decErr != nil {
			return 0, 0, errInvalidCursor
		}
		before = seq
	}
	return limit, before, nil
}

// encodeMessageCursor turns the oldest seq of one page into the opaque cursor
// for the next older page. The wire form is URL-safe base64 of "m:<seq>", so a
// client only ever passes it back verbatim.
func encodeMessageCursor(seq int) string {
	raw := messageCursorPrefix + strconv.Itoa(seq)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// decodeMessageCursor validates a cursor produced by encodeMessageCursor.
func decodeMessageCursor(cursor string) (int, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0, errInvalidCursor
	}
	text := string(raw)
	if !strings.HasPrefix(text, messageCursorPrefix) {
		return 0, errInvalidCursor
	}
	seq, err := strconv.Atoi(strings.TrimPrefix(text, messageCursorPrefix))
	if err != nil || seq < 1 {
		return 0, errInvalidCursor
	}
	return seq, nil
}

// capText bounds one API text field. The stored row is never changed: the API
// view only shows the first limit bytes (on a UTF-8 boundary) and appends a
// visible marker naming the shown and the original size. The returned bool says
// whether the text was capped and the int is the original byte size.
func capText(kind, text string, limit int) (string, bool, int) {
	total := len(text)
	if total <= limit {
		return text, false, total
	}
	cut := limit
	for cut > 0 && !utf8.ValidString(text[:cut]) {
		cut--
	}
	marker := fmt.Sprintf("\n\n[%s truncated: showing the first %d of %d bytes]", kind, cut, total)
	return text[:cut] + marker, true, total
}

// tailWindow returns the newest max rows of an oldest→newest slice, still in
// oldest→newest order, and whether any older rows were dropped.
func tailWindow[T any](rows []T, max int) ([]T, bool) {
	if max < 1 || len(rows) <= max {
		return rows, false
	}
	return rows[len(rows)-max:], true
}

// pageMessageRows builds the bounded, capped JSON view of one message page and
// renders its HTML from the capped content.
func pageMessageRows(msgs []store.Message) []messageJSON {
	out := make([]messageJSON, 0, len(msgs))
	for _, m := range msgs {
		content := m.Content
		truncated, total := false, len(content)
		if m.Role == "tool" {
			content, truncated, total = capText("content", content, ToolContentCap)
		}
		var calls json.RawMessage
		if len(m.ToolCalls) > 0 {
			calls = append(json.RawMessage(nil), m.ToolCalls...)
		} else {
			calls = json.RawMessage("[]")
		}
		out = append(out, messageJSON{Seq: m.Seq, Role: m.Role, Content: content,
			HTML: renderMarkdown(content), ToolCalls: calls, ToolCallID: m.ToolCallID, CWD: m.CWD,
			ContentTruncated: truncated, ContentBytes: total})
	}
	return out
}

// pageActionRows builds the bounded, capped JSON view of the newest actions.
func pageActionRows(acts []store.ActionRow, workspace string) []actionJSON {
	window, _ := tailWindow(acts, ActionsMax)
	out := make([]actionJSON, 0, len(window))
	for _, a := range window {
		output, truncated, total := capText("output", a.Output, ActionOutputCap)
		var exitCode any
		if a.ExitCode != nil {
			exitCode = *a.ExitCode
		}
		blocked, denied, waiting, timeout, reason := actionOutcome(a)
		view := toolCallView(a.Tool, a.Args, workspace)
		startedAt := ""
		if a.StartedAt != nil && !a.StartedAt.IsZero() {
			startedAt = a.StartedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, actionJSON{Seq: a.Seq, Tool: a.Tool, Kind: a.Kind,
			Decision: a.Decision, IsError: a.IsError, Blocked: blocked, Denied: denied, Waiting: waiting,
			Timeout: timeout, TimedOut: timeout, Reason: reason,
			Output: output, ExitCode: exitCode, Command: actionCommand(a, workspace), DurationMS: a.DurationMS,
			OutputTruncated: truncated, OutputBytes: total,
			CallID: a.ToolCallID, Target: view.Target, Path: view.Path, StartedAt: startedAt})
	}
	return out
}

// pageFileChangeRows builds the bounded, capped JSON view of the newest file
// changes; the diff is kept for the Changes view but capped with a marker.
func pageFileChangeRows(changes []store.FileChangeRow) []fileChangeJSON {
	window, _ := tailWindow(changes, FileChangesMax)
	out := make([]fileChangeJSON, 0, len(window))
	for _, c := range window {
		diff, truncated, total := capText("diff", c.Diff, DiffCap)
		added, removed := diffLineCounts(c.Diff)
		out = append(out, fileChangeJSON{Seq: c.Seq, Path: c.Path, Existed: c.ExistedBefore, BeforeHash: c.BeforeHash,
			AfterHash: c.AfterHash, Diff: diff, DiffTruncated: truncated, DiffBytes: total,
			Added: added, Removed: removed, IsNew: !c.ExistedBefore, IsDeleted: c.ExistedBefore && strings.TrimSpace(c.AfterHash) == ""})
	}
	return out
}

// actionCommand is the display command of a shell action ("" for other tools):
// workspace root as ".", home as "~", one line, capped for the page.
func actionCommand(a store.ActionRow, workspace string) string {
	if a.Tool != "run_shell" {
		return ""
	}
	var args struct {
		Cmd     string `json:"cmd"`
		Command string `json:"command"`
	}
	if err := json.Unmarshal(a.Args, &args); err != nil {
		return ""
	}
	command := args.Cmd
	if strings.TrimSpace(command) == "" {
		command = args.Command
	}
	return displayCommand(command, workspace)
}

// actionOutcome derives the page's outcome flags from the stored columns only.
// A refused action never ran a process, so the page shows blocked/denied (with
// the recorded reason) instead of "exit not recorded"; a timed-out shell run is
// shown as a timeout even though the process was killed.
// A plan-gate refusal is "waiting" (it runs once a plan is approved), a safety
// rule or outside-project write is "blocked", a user "no" is "denied"; an
// argument error stays a plain error (0.7.1 A15/A16).
func actionOutcome(a store.ActionRow) (blocked, denied, waiting, timeout bool, reason string) {
	switch a.Decision {
	case "gate_blocked", "rejected", "invalid", "blocked", "code_running_rejected", "code_running_refused":
		why := actionReason(a)
		switch refusalOutcome(a.Decision, why) {
		case "waiting":
			return false, false, true, false, why
		case "blocked":
			return true, false, false, false, why
		case "denied":
			return false, true, false, false, why
		}
		if a.Decision == "code_running_rejected" || a.Decision == "code_running_refused" {
			return false, true, false, false, why
		}
	}
	if strings.HasPrefix(strings.TrimSpace(a.Meta), "timed out ") {
		return false, false, false, true, strings.TrimSpace(a.Meta)
	}
	return false, false, false, false, ""
}

// diffLineCounts counts the added and removed lines of a unified diff (the
// full stored diff, never the capped API copy).
func diffLineCounts(diff string) (added, removed int) {
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

// actionReason returns the recorded refusal reason, falling back to the first
// error line of the recorded tool message (gate rejects carry no reject_reason).
func actionReason(a store.ActionRow) string {
	if reason := strings.TrimSpace(a.RejectReason); reason != "" {
		return truncateRunes(reason, 240)
	}
	for _, line := range strings.Split(a.Output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "error:"))
		if line != "" {
			return truncateRunes(line, 240)
		}
	}
	return ""
}

// turnStatsJSON is the additive session-detail footer block for the last turn.
// duration_ms is the turn's WALL time (span of the recorded activities ending at
// the last recorded activity), and the token fields are sums over the turn's
// provider calls (never the model+tool duration sum).
type turnStatsJSON struct {
	Turn             int   `json:"turn"`
	DurationMS       int64 `json:"duration_ms"`
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	ModelCalls       int   `json:"model_calls"`
	Actions          int   `json:"actions"`
	FilesChanged     int   `json:"files_changed"`
}

// turnStatsForSession builds the footer block for the session's last turn from
// the recorded llm_calls (newest turn number), the last-turn actions/file
// changes (Seq boundary: the last user message) and the session activity time.
func (s *Server) turnStatsForSession(ctx context.Context, id string, sess store.Session, msgs []store.Message, hasMore bool, acts []store.ActionRow, changes []store.FileChangeRow) *turnStatsJSON {
	if s == nil || s.opts.Sessions == nil || id == "" {
		return nil
	}
	calls, err := s.opts.Sessions.ListLLMCalls(ctx, id)
	if err != nil {
		calls = nil
	}
	lastTurn := 0
	for _, call := range calls {
		if call.Turn > lastTurn {
			lastTurn = call.Turn
		}
	}
	if lastTurn == 0 && !hasMore {
		for _, message := range msgs {
			if message.Role == "user" {
				lastTurn++
			}
		}
	}
	if lastTurn == 0 {
		return nil
	}
	stats := &turnStatsJSON{Turn: lastTurn}
	var earliest, latest time.Time
	updateSpan := func(start time.Time, durationMS int64) {
		if start.IsZero() {
			return
		}
		if earliest.IsZero() || start.Before(earliest) {
			earliest = start
		}
		end := start.Add(time.Duration(durationMS) * time.Millisecond)
		if latest.IsZero() || end.After(latest) {
			latest = end
		}
	}
	for _, call := range calls {
		if call.Turn != lastTurn {
			continue
		}
		stats.ModelCalls++
		if call.PromptTokens != nil {
			stats.PromptTokens += *call.PromptTokens
		}
		if call.CompletionTokens != nil {
			stats.CompletionTokens += *call.CompletionTokens
		}
		updateSpan(call.StartedAt, call.DurationMS)
	}
	boundary, hasBoundary := lastUserMessageSeq(msgs)
	turnActs := acts
	turnChanges := changes
	if hasBoundary && boundary > 0 {
		turnActs = fallbackActionsAfter(acts, boundary)
		turnChanges = fallbackChangesAfter(changes, boundary)
	}
	stats.Actions = len(turnActs)
	stats.FilesChanged = len(turnChanges)
	for _, action := range turnActs {
		if action.StartedAt == nil {
			continue
		}
		updateSpan(*action.StartedAt, action.DurationMS)
	}
	if !earliest.IsZero() {
		end := latest
		if !sess.LastActivity.IsZero() && sess.LastActivity.After(end) {
			end = sess.LastActivity
		}
		if end.After(earliest) {
			stats.DurationMS = end.Sub(earliest).Milliseconds()
		}
	}
	return stats
}
