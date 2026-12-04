package web

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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
		out = append(out, actionJSON{Seq: a.Seq, Tool: a.Tool, Kind: a.Kind, Output: output,
			ExitCode: exitCode, Command: actionCommand(a, workspace), DurationMS: a.DurationMS,
			OutputTruncated: truncated, OutputBytes: total})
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
		out = append(out, fileChangeJSON{Path: c.Path, Existed: c.ExistedBefore, BeforeHash: c.BeforeHash,
			AfterHash: c.AfterHash, Diff: diff, DiffTruncated: truncated, DiffBytes: total})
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
