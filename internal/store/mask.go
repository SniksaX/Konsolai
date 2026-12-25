package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
)

// The Mask functions turn a caller's row into the row that may be kept: secrets
// masked, outputs clipped. Postgres and the in-memory backend both use them, so
// a session kept without a database is masked exactly like a stored one.

// MaskMessage masks the content and tool calls and fills the token estimate.
func MaskMessage(m Message) Message {
	m.Content = redact.String(m.Content)
	if len(m.ToolCalls) > 0 {
		m.ToolCalls = redact.JSON(m.ToolCalls)
	} else {
		m.ToolCalls = nil
	}
	if m.TokenEstimate == 0 {
		m.TokenEstimate = (len(m.Content) + len(m.ToolCalls)) / 4
	}
	return m
}

// storedDecision is the word that the decision column accepts. It has none of
// its own for the question about a file written in the same turn.
func storedDecision(decision string) string {
	switch decision {
	case "run_written_approved":
		return "approved"
	case "run_written_rejected":
		return "rejected"
	}
	return decision
}

// MaskAction returns the action row to keep and its longer full output.
func MaskAction(a ActionIn) (row ActionRow, fullOutput string, err error) {
	a.Decision = storedDecision(a.Decision)
	args := a.Args
	if len(args) == 0 {
		args = []byte("{}")
	}
	args = redact.JSON(args)
	if !json.Valid(args) {
		// Tool arguments can be arbitrary model text. Postgres jsonb rejects
		// invalid JSON (22P02), so keep the redacted text as a JSON string.
		if args, err = json.Marshal(redact.String(string(a.Args))); err != nil {
			return ActionRow{}, "", fmt.Errorf("store: record action args: %w", err)
		}
	}
	full := a.FullOutput
	if full == "" {
		full = a.Output
	}
	row = ActionRow{
		Seq: a.Seq, Tool: a.Tool, Args: args, Kind: a.Kind, Decision: a.Decision,
		RejectReason: redact.String(a.RejectReason), IsError: a.IsError,
		Output: clipString(redact.String(a.Output), maxOutput), Meta: redact.String(a.Meta),
		DurationMS: int64(a.Duration / time.Millisecond), ToolCallID: a.ToolCallID, ExitCode: a.ExitCode,
		Place: a.Place,
	}
	if !a.StartedAt.IsZero() {
		started := a.StartedAt.UTC()
		row.StartedAt = &started
	}
	// A shell run that timed out or whose command could not start must not look
	// like "exit not recorded" next to the normal exit codes: record the shell
	// conventions 124 (timeout) and 127 (command not found / could not execute).
	if a.Tool == "run_shell" && a.IsError {
		switch {
		case strings.HasPrefix(strings.TrimSpace(a.Meta), "timed out ") && (a.ExitCode == nil || *a.ExitCode < 0):
			code := 124
			row.ExitCode = &code
		case a.ExitCode == nil && a.Meta != StoppedMeta && (a.Decision == "auto" || a.Decision == "approved" || a.Decision == "approved_all"):
			code := 127
			row.ExitCode = &code
		}
	}
	return row, clipString(redact.String(full), maxFullOutput), nil
}

// MaskFileChange masks the diff and keeps the previous content only when an
// undo may use it: UndoBlocked says why it was dropped.
func MaskFileChange(c FileChangeIn) FileChangeRow {
	row := FileChangeRow{
		SessionID: c.SessionID, Seq: c.Seq, Path: c.Path, ExistedBefore: c.ExistedBefore,
		AfterHash: c.AfterHash, Diff: redact.String(c.Diff),
	}
	// A folder's record holds no content, whatever its name, such as a virtual
	// environment called .env.
	_, folder := sandbox.FolderFiles(c.AfterHash)
	switch {
	case redact.SensitivePath(c.Path) && !folder:
		row.UndoBlocked = "sensitive file"
	case c.ExistedBefore && len(c.Before) > maxBefore:
		row.UndoBlocked = "too large"
	case c.ExistedBefore && redact.String(string(c.Before)) != string(c.Before):
		row.UndoBlocked = "redacted content"
	case c.ExistedBefore:
		row.BeforeContent, row.BeforeHash = c.Before, sha256Hex(c.Before)
	}
	return row
}

// MaskAgentRun masks the texts of one scout run. The transcript is masked by
// the caller that builds it.
func MaskAgentRun(run AgentRun) AgentRun {
	run.Task = redact.String(run.Task)
	run.Summary = redact.String(run.Summary)
	run.Error = redact.String(run.Error)
	run.Name = redact.String(run.Name)
	return run
}

// MaskAgentTask masks the texts of one agent task.
func MaskAgentTask(task AgentTask) AgentTask {
	task.Title = redact.String(task.Title)
	task.Brief = redact.String(task.Brief)
	task.Acceptance = redact.String(task.Acceptance)
	return task
}
