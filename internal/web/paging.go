package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/diff"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/limits"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/sandbox"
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
		var picked *design.Picked
		if m.Role == "user" {
			content, _, picked = design.Split(content)
		}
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
		at := ""
		if !m.CreatedAt.IsZero() {
			at = m.CreatedAt.UTC().Format(time.RFC3339)
		}
		out = append(out, messageJSON{Seq: m.Seq, Role: m.Role, Content: content, CreatedAt: at,
			HTML: renderMarkdown(content), ToolCalls: calls, ToolCallID: m.ToolCallID, CWD: m.CWD, Attachments: m.Attachments, Picked: picked,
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
		row := actionJSON{Seq: a.Seq, Tool: a.Tool, Kind: a.Kind,
			Decision: a.Decision, IsError: a.IsError, Blocked: blocked, Denied: denied, Waiting: waiting, Repeated: a.Meta == store.RepeatedMeta,
			Timeout: timeout, TimedOut: timeout, Reason: reason,
			Output: output, ExitCode: exitCode, Command: actionCommand(a, workspace), DurationMS: a.DurationMS,
			OutputTruncated: truncated, OutputBytes: total,
			CallID: a.ToolCallID, Target: view.Target, Path: view.Path, StartedAt: startedAt,
			Description: tools.DescriptionOf(string(a.Args)), Cwd: shellCwd(a.Tool, a.Args), Place: a.Place}
		if added, removed, ok := tools.EditLines(a.Tool, a.Args, a.Meta); ok && !a.IsError {
			row.Added, row.Removed = &added, &removed
		}
		out = append(out, row)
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
		files, _ := sandbox.FolderFiles(c.AfterHash)
		out = append(out, fileChangeJSON{Seq: c.Seq, Path: c.Path, Existed: c.ExistedBefore, BeforeHash: c.BeforeHash,
			AfterHash: c.AfterHash, Diff: diff, DiffTruncated: truncated, DiffBytes: total,
			Added: added, Removed: removed, IsNew: !c.ExistedBefore, IsDeleted: c.ExistedBefore && strings.TrimSpace(c.AfterHash) == "", FileCount: files})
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
	case "gate_blocked", "rejected", "invalid", "blocked", "code_running_rejected", "code_running_refused", "run_written_rejected":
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
		// Any other refused call (an argument or schema error) still shows why.
		return false, false, false, false, why
	}
	if strings.HasPrefix(strings.TrimSpace(a.Meta), "timed out ") {
		return false, false, false, true, strings.TrimSpace(a.Meta)
	}
	if (a.Meta == store.StoppedMeta || strings.HasPrefix(a.Meta, limits.StoppedMeta) || strings.HasPrefix(a.Meta, limits.NotStartedMeta)) && a.IsError {
		return false, false, false, false, a.Meta
	}
	return false, false, false, false, ""
}

// diffLineCounts counts the added and removed lines of a unified diff (the
// full stored diff, never the capped API copy).
func diffLineCounts(text string) (added, removed int) { return diff.Count(text) }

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
		if line == "user rejected:" {
			// A "no" at the approval prompt without a typed reason.
			return "approval refused"
		}
		if line != "" {
			return truncateRunes(line, 240)
		}
	}
	return ""
}

// turnStatsJSON is the footer block of one turn. duration_ms is the turn's
// WALL time, from its user message to the last recorded event of the turn
// (message, model call or action), without the time the user took to answer
// questions, and the token fields are sums over the turn's provider calls (never
// the model+tool duration sum). user_seq keys the turn to its user message (0.7.1
// A24); model is the model that served the turn's last provider call (A22).
type turnStatsJSON struct {
	Turn             int    `json:"turn"`
	UserSeq          int    `json:"user_seq"`
	StartedAt        string `json:"started_at,omitempty"`
	DurationMS       int64  `json:"duration_ms"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	ModelCalls       int    `json:"model_calls"`
	Model            string `json:"model,omitempty"`
	Actions          int    `json:"actions"`
	FilesChanged     int    `json:"files_changed"`
	// RateLimits are the 429 waits of the turn's model calls in order
	// (v0.8.3), shown as one collapsed row in the chat; absent when none.
	RateLimits []event.RateLimitSpan `json:"rate_limits,omitempty"`
	// CachedTokens sums the prompt tokens served from the provider's cache
	// over the calls that reported it, and CachePromptTokens the prompt
	// tokens of those same calls, so the page can show a true hit rate
	// (v0.8.3). Both absent when no call reported a cache count.
	CachedTokens      *int `json:"cached_tokens,omitempty"`
	CachePromptTokens int  `json:"cache_prompt_tokens,omitempty"`
	// GenerationMS sums the generation time of the calls that recorded one
	// and GenerationTokens their completion tokens, for tokens per second
	// (v0.8.3). Both absent when no call recorded a generation time.
	GenerationMS     int64 `json:"generation_ms,omitempty"`
	GenerationTokens int   `json:"generation_tokens,omitempty"`
	// Flow says how an act or build turn ended. Absent when no row of it was
	// loaded.
	Flow *turnFlowJSON `json:"flow,omitempty"`
	// Shared says which shared files of a project the model read. Absent when it
	// had none.
	Shared *turnSharedJSON `json:"shared,omitempty"`
	// start is when the turn began.
	start time.Time
}

// turnFlowJSON is the stored row of store.FlowTool. Kept and Check are set for
// a try-first turn only.
type turnFlowJSON struct {
	Flow    string `json:"flow"`
	Outcome string `json:"outcome"`
	Kept    *int   `json:"kept,omitempty"`
	Check   string `json:"check,omitempty"`
	Steps   int    `json:"steps"`
	// Start is how the user can start the app of the turn.
	Start *tools.StartCommand `json:"start,omitempty"`
	// Undone says that files were kept and none of the changes is left.
	Undone bool `json:"undone,omitempty"`
}

// addTurnFlows gives each turn the flow row recorded before the next user
// message, and takes the time that the user's answers took out of the turn's
// time. asked are the questions of the session. A change that the user typed at a
// question is a message of its own, so one row can stand for several turns of the
// page: its time of all answers counts what the turns before it had already. A row
// of an older version does not say when the turn ended, so the time of that turn
// stays as it is. before is the bound of an older page: a later row may belong to
// a turn that is not on it. cut says that rows are missing in changes, so that
// nothing can be called undone.
func addTurnFlows(turns []turnStatsJSON, before int, acts []store.ActionRow, asked []store.ActionRow, changes []store.FileChangeRow, cut bool) {
	earlier := int64(0) // the wait in turns of the page that no row ended yet
	for i := range turns {
		from, to := turns[i].UserSeq, before
		if i+1 < len(turns) {
			to = turns[i+1].UserSeq
		}
		answers, ended := int64(0), false
		end := turns[i].start.Add(time.Duration(turns[i].DurationMS) * time.Millisecond)
		for _, a := range acts {
			if a.Tool != store.FlowTool || a.Seq <= from || to > 0 && a.Seq >= to {
				continue
			}
			var row struct {
				turnFlowJSON
				AnswerMS int64 `json:"answer_ms"`
				// BroughtBack is a second row: the time between them is no work.
				BroughtBack bool `json:"brought_back"`
			}
			if json.Unmarshal(a.Args, &row) != nil {
				continue
			}
			if row.BroughtBack {
				// Its answer decides, and the turn keeps its time.
			} else if answers += max(0, row.AnswerMS); a.StartedAt != nil {
				end, ended = *a.StartedAt, true
			}
			flow := row.turnFlowJSON
			if flow.Flow == "" {
				continue
			}
			left := slices.ContainsFunc(changes, func(c store.FileChangeRow) bool { return c.Seq > from && c.Seq < a.Seq })
			flow.Undone = flow.Outcome == "kept" && flow.Kept != nil && *flow.Kept > 0 && !left && !cut
			if flow.Undone {
				flow.Start = nil
			}
			turns[i].Flow = &flow
		}
		if turns[i].start.IsZero() {
			continue
		}
		waited := waitedIn(asked, turns[i].start, end)
		if !ended {
			earlier += waited
		} else {
			// Not every question has a row. When the turns before are not on the
			// page, nobody knows what they had.
			if i > 0 || turns[i].Turn <= 1 || len(asked) == 0 {
				waited = max(waited, answers-earlier)
			}
			earlier = 0
		}
		turns[i].DurationMS = max(0, end.Sub(turns[i].start).Milliseconds()-waited)
	}
}

// waitedIn is how much of the time from start to end went by while a question
// was open.
func waitedIn(asked []store.ActionRow, start, end time.Time) (ms int64) {
	for _, q := range asked {
		if q.StartedAt == nil {
			continue
		}
		from, to := *q.StartedAt, q.StartedAt.Add(time.Duration(q.DurationMS)*time.Millisecond)
		if from.Before(start) {
			from = start
		}
		if to.After(end) {
			to = end
		}
		ms += max(0, to.Sub(from).Milliseconds())
	}
	return ms
}

// turnStatsForSession builds the per-turn footer blocks of the loaded message
// page. firstOrdinal, the turn number of the page's first user message, matches
// the llm_calls turn numbers (the count of user messages when the call ran).
func (s *Server) turnStatsForSession(ctx context.Context, id string, msgs []store.Message, hasMore bool, acts []store.ActionRow, changes []store.FileChangeRow) []turnStatsJSON {
	if s == nil || s.opts.Sessions == nil || id == "" {
		return nil
	}
	calls, err := s.opts.Sessions.ListLLMCalls(ctx, id)
	if err != nil {
		calls = nil
	}
	firstOrdinal := 1
	if hasMore && len(msgs) > 0 {
		if all, err := s.opts.Sessions.LoadMessages(ctx, id); err == nil {
			for _, message := range all {
				if message.Seq >= msgs[0].Seq {
					break
				}
				if message.Role == "user" {
					firstOrdinal++
				}
			}
		}
	}
	return turnStatsList(msgs, firstOrdinal, calls, acts, changes)
}

// shellCwd is the working folder a run_shell or start_app call named, or "" for the
// workspace root and every other tool.
func shellCwd(tool string, args []byte) string {
	if tool != "run_shell" && tool != "start_app" {
		return ""
	}
	var a struct {
		Cwd string `json:"cwd"`
	}
	if json.Unmarshal(args, &a) != nil {
		return ""
	}
	cwd := strings.TrimSpace(a.Cwd)
	if cwd == "." || cwd == "./" {
		return ""
	}
	return redact.String(cwd)
}

// turnStatsList splits the page at each user message: the turn owns the
// messages, actions and file changes recorded after its user message and
// before the next one, and the llm_calls rows with its turn number.
func turnStatsList(msgs []store.Message, firstOrdinal int, calls []store.LLMCall, acts []store.ActionRow, changes []store.FileChangeRow) []turnStatsJSON {
	type bounds struct {
		index    int
		from, to int // seq range (from, to); to 0 means open
	}
	var users []bounds
	for index, message := range msgs {
		if message.Role != "user" {
			continue
		}
		if n := len(users); n > 0 {
			users[n-1].to = message.Seq
		}
		users = append(users, bounds{index: index, from: message.Seq})
	}
	inRange := func(seq int, b bounds) bool { return seq > b.from && (b.to == 0 || seq < b.to) }
	out := make([]turnStatsJSON, 0, len(users))
	for i, b := range users {
		user := msgs[b.index]
		stats := turnStatsJSON{Turn: firstOrdinal + i, UserSeq: user.Seq}
		var earliest, latest time.Time
		span := func(start time.Time, durationMS int64) {
			if start.IsZero() {
				return
			}
			if earliest.IsZero() || start.Before(earliest) {
				earliest = start
			}
			if end := start.Add(time.Duration(durationMS) * time.Millisecond); latest.IsZero() || end.After(latest) {
				latest = end
			}
		}
		for _, message := range msgs[b.index+1:] {
			if b.to != 0 && message.Seq >= b.to {
				break
			}
			if isUndoNote(message) {
				continue // written later, when the turn was over
			}
			span(message.CreatedAt, 0)
		}
		for _, call := range calls {
			if call.Turn != stats.Turn {
				continue
			}
			stats.ModelCalls++
			if call.PromptTokens != nil {
				stats.PromptTokens += *call.PromptTokens
			}
			if call.CompletionTokens != nil {
				stats.CompletionTokens += *call.CompletionTokens
			}
			if call.Model != "" {
				stats.Model = call.Model
			}
			if call.GenerationMS != nil && *call.GenerationMS > 0 && call.CompletionTokens != nil {
				stats.GenerationMS += *call.GenerationMS
				stats.GenerationTokens += *call.CompletionTokens
			}
			if call.CachedTokens != nil {
				sum := *call.CachedTokens
				if stats.CachedTokens != nil {
					sum += *stats.CachedTokens
				}
				stats.CachedTokens = &sum
				if call.PromptTokens != nil {
					stats.CachePromptTokens += *call.PromptTokens
				}
			}
			if len(call.RateLimits) > 0 {
				var spans []event.RateLimitSpan
				if json.Unmarshal(call.RateLimits, &spans) == nil {
					stats.RateLimits = append(stats.RateLimits, spans...)
				}
			}
			span(call.StartedAt, call.DurationMS)
		}
		for _, action := range acts {
			if !inRange(action.Seq, b) {
				continue
			}
			stats.Actions++
			if action.StartedAt != nil {
				span(*action.StartedAt, action.DurationMS)
			}
		}
		for _, change := range changes {
			if inRange(change.Seq, b) {
				stats.FilesChanged++
			}
		}
		start := earliest
		if !user.CreatedAt.IsZero() {
			start = user.CreatedAt
		}
		if !start.IsZero() {
			stats.start, stats.StartedAt = start, start.UTC().Format(time.RFC3339)
		}
		if !start.IsZero() && latest.After(start) {
			stats.DurationMS = latest.Sub(start).Milliseconds()
		}
		out = append(out, stats)
	}
	return out
}
