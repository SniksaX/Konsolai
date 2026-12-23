package web

// WEB-32b (2): the deterministic fallback answer summary.
//
// When a session's last turn ends without a final assistant message (a finished
// turn whose model never produced the closing summary, or a failure before the
// answer), the page still needs a readable result. The summary below is built
// ONLY from recorded data: the session/turn status and reason, the stored file
// changes (path and +/− line counts from the recorded diff) and the stored
// shell actions (the display command and the recorded exit code). Nothing is
// invented and no file contents, prompt text or model output is copied in.
//
// The text is markdown with the same sections the answer uses:
//
//	**Result** finished (exit 0)
//
//	**Changes**
//	- `src/todo.ts` +4 −1
//
//	**Verification**
//	- `go test ./...` (exit 0)
//
//	**Notes**
//	- the model server is unreachable
//
// Every path is shown workspace-relative, home-relative or as a base name (never
// an absolute home path), and the reason is passed through the same sanitizer
// the turn_ended reason uses plus the shared redactor, so no URL, absolute path
// or credential literal can leak into the summary.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/store"
)

const (
	// fallbackSectionMax bounds each bullet section (newest actions/changes win).
	fallbackSectionMax = 10
	// fallbackReasonMax bounds the Notes line (the sanitizer also caps it).
	fallbackReasonMax = 240
	// fallbackMessageWindow is the newest-message window used to decide whether
	// the last turn already has a final assistant message.
	fallbackMessageWindow = 200
)

// answerFallbackJSON is the session-detail `answer_fallback` field. generated is
// always true: the text is derived, not a model answer.
type answerFallbackJSON struct {
	Text      string `json:"text"`
	Generated bool   `json:"generated"`
}

// fallbackInput is the RECORDED data of one turn. Only these fields are read.
type fallbackInput struct {
	Status    string
	ExitCode  *int
	Reason    string
	Workspace string
	Actions   []store.ActionRow
	Changes   []store.FileChangeRow
}

// fallbackResultLine is the one result line: the recorded status plus the exit
// code when the caller knows it.
func fallbackResultLine(status string, exitCode *int) string {
	status = strings.TrimSpace(status)
	if status == "" {
		status = "finished"
	}
	if exitCode != nil {
		return fmt.Sprintf("**Result** %s (exit %d)", status, *exitCode)
	}
	return fmt.Sprintf("**Result** %s", status)
}

// buildFallbackSummary assembles the deterministic markdown text. Sections with
// no recorded rows are omitted; the result line is always present.
func buildFallbackSummary(in fallbackInput) *answerFallbackJSON {
	var b strings.Builder
	b.WriteString(fallbackResultLine(in.Status, in.ExitCode))

	changes := fallbackChangeBullets(in.Changes, in.Workspace)
	if len(changes) > 0 {
		b.WriteString("\n\n**Changes**\n")
		b.WriteString(strings.Join(changes, "\n"))
	}
	verification := fallbackVerificationBullets(in.Actions, in.Workspace)
	if len(verification) > 0 {
		b.WriteString("\n\n**Verification**\n")
		b.WriteString(strings.Join(verification, "\n"))
	}
	if reason := fallbackReason(in.Reason, in.Workspace); reason != "" {
		b.WriteString("\n\n**Notes**\n- ")
		b.WriteString(reason)
	}
	return &answerFallbackJSON{Text: b.String(), Generated: true}
}

// fallbackChangeBullets renders the newest changes (chronological) as
// `- \`path\` +added −removed`.
func fallbackChangeBullets(changes []store.FileChangeRow, workspace string) []string {
	rows := append([]store.FileChangeRow(nil), changes...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Seq < rows[j].Seq })
	if len(rows) > fallbackSectionMax {
		rows = rows[len(rows)-fallbackSectionMax:]
	}
	bullets := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, change := range rows {
		path := fallbackDisplayPath(change.Path, workspace)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		if files, ok := sandbox.FolderFiles(change.AfterHash); ok {
			bullets = append(bullets, fmt.Sprintf("- `%s` new folder, %d files", path, files))
			continue
		}
		added, removed := fallbackDiffCounts(change.Diff)
		bullets = append(bullets, fmt.Sprintf("- `%s` +%d −%d", path, added, removed))
	}
	return bullets
}

// fallbackVerificationBullets renders the recorded shell verifications:
// `- \`command\` (exit N)`. A row without both a display command and an exit
// code is not a recorded verification and is skipped.
func fallbackVerificationBullets(actions []store.ActionRow, workspace string) []string {
	rows := append([]store.ActionRow(nil), actions...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Seq < rows[j].Seq })
	if len(rows) > fallbackSectionMax {
		rows = rows[len(rows)-fallbackSectionMax:]
	}
	bullets := make([]string, 0, len(rows))
	for _, action := range rows {
		if action.ExitCode == nil {
			continue
		}
		command := actionCommand(action, workspace)
		if command == "" {
			continue
		}
		bullets = append(bullets, fmt.Sprintf("- `%s` (exit %d)", command, *action.ExitCode))
	}
	return bullets
}

// fallbackDiffCounts counts the added/removed lines of one stored unified diff.
// Header lines (+++ / ---) are not changes; an empty diff counts as +0 −0.
func fallbackDiffCounts(diff string) (added, removed int) {
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			removed++
		}
	}
	return added, removed
}

// fallbackDisplayPath makes a stored path safe to show: workspace-relative when
// it is inside the workspace, home-relative when it is inside the home
// directory, otherwise the base name only. It never returns an absolute path.
func fallbackDisplayPath(raw, workspace string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		clean = strings.TrimPrefix(filepath.ToSlash(clean), "./")
		if clean == "." || clean == "" {
			return ""
		}
		return clean
	}
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		if rel, err := filepath.Rel(filepath.Clean(workspace), clean); err == nil &&
			rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return filepath.ToSlash(rel)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		if rel, err := filepath.Rel(filepath.Clean(home), clean); err == nil &&
			rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.Base(clean)
}

// fallbackReason sanitizes the recorded failure reason for the Notes bullet:
// the turn_ended sanitizer removes the core prefix and URLs, the display
// sanitizer hides the workspace/home prefixes, and the shared redactor masks
// credentials before the line is capped.
func fallbackReason(reason, workspace string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		// Recorded data only: an empty reason must not become an invented note.
		return ""
	}
	reason = sanitizeReason(reason)
	reason = fallbackSanitizeText(reason, workspace)
	reason = redact.String(reason)
	reason = strings.Join(strings.Fields(reason), " ")
	if runes := []rune(reason); len(runes) > fallbackReasonMax {
		reason = string(runes[:fallbackReasonMax]) + "…"
	}
	return reason
}

// fallbackSanitizeText replaces the workspace and home prefixes in free text.
func fallbackSanitizeText(text, workspace string) string {
	if workspace = strings.TrimSpace(workspace); workspace != "" {
		clean := filepath.Clean(workspace)
		if clean != "" && clean != "/" {
			text = strings.ReplaceAll(text, clean, ".")
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		text = strings.ReplaceAll(text, home, "~")
	}
	return text
}

// lastTurnHasFinalAssistant reads the newest message page and reports whether
// the last turn (after its last user message) already has a non-empty assistant
// message. known is false when the page does not reach the turn's user message.
func lastTurnHasFinalAssistant(msgs []store.Message, hasMore bool) (known, hasFinal bool) {
	lastUser := -1
	for index := len(msgs) - 1; index >= 0; index -= 1 {
		if msgs[index].Role == "user" {
			lastUser = index
			break
		}
	}
	if lastUser < 0 {
		// The turn's user message is not in this page (or the session is empty):
		// the caller cannot decide, so no fallback is emitted.
		return false, false
	}
	for index := lastUser + 1; index < len(msgs); index += 1 {
		if msgs[index].Role == "assistant" && strings.TrimSpace(msgs[index].Content) != "" {
			return true, true
		}
	}
	return true, false
}

// answerFallbackForSession builds the session-detail answer_fallback. It is
// emitted only for a finished or failed session whose last turn has no final
// assistant message; every other status keeps the historical detail unchanged.
func answerFallbackForSession(
	sess store.Session,
	msgs []store.Message,
	hasMore bool,
	actions []store.ActionRow,
	changes []store.FileChangeRow,
) *answerFallbackJSON {
	status := strings.TrimSpace(sess.Status)
	if status != "finished" && status != "failed" {
		return nil
	}
	known, hasFinal := lastTurnHasFinalAssistant(msgs, hasMore)
	if !known || hasFinal {
		return nil
	}
	// Scope the recorded rows to the LAST TURN: messages, actions and file
	// changes share the session's NextSeq counter, so every row after the last
	// user message belongs to the turn that failed/ended without an answer. A
	// two-turn session must never leak turn one's files into turn two's fallback.
	// If the boundary is unavailable, the row sections are omitted (Result +
	// Notes only) instead of guessing with unbounded rows.
	boundary, hasBoundary := lastUserMessageSeq(msgs)
	if !hasBoundary || boundary <= 0 {
		return buildFallbackSummary(fallbackInput{
			Status: status, Reason: sess.LastReason, Workspace: sess.CWD,
		})
	}
	return buildFallbackSummary(fallbackInput{
		Status:    status,
		Reason:    sess.LastReason,
		Workspace: sess.CWD,
		Actions:   fallbackActionsAfter(actions, boundary),
		Changes:   fallbackChangesAfter(changes, boundary),
	})
}

// lastUserMessageSeq returns the Seq of the last user message in the page. The
// session counter is shared by messages/actions/changes, so this is the exact
// boundary between the previous turns and the current one.
func lastUserMessageSeq(msgs []store.Message) (int, bool) {
	for index := len(msgs) - 1; index >= 0; index -= 1 {
		if msgs[index].Role == "user" {
			return msgs[index].Seq, true
		}
	}
	return 0, false
}

// snapshotTurnBaseline records the newest stored action/change Seq before the
// turn runs, so turnEndedFallback can select only the rows this turn recorded.
// Best-effort: a nil session service or a store error leaves the zero baseline.
func (s *Server) snapshotTurnBaseline(ctx context.Context, lt *liveTurn) {
	if s == nil || lt == nil || s.opts.Sessions == nil || lt.session == "" {
		return
	}
	if rows, _, err := s.opts.Sessions.ListActionsPage(ctx, lt.session, 1); err == nil && len(rows) > 0 {
		lt.baseActionSeq = rows[len(rows)-1].Seq
	}
	if rows, _, err := s.opts.Sessions.ListFileChangesPage(ctx, lt.session, 1); err == nil && len(rows) > 0 {
		lt.baseChangeSeq = rows[len(rows)-1].Seq
	}
}

// turnEndedFallback builds the turn_ended fallback_summary from the rows this
// turn recorded (the baseline Seq snapshot is taken before the turn starts).
func (s *Server) turnEndedFallback(ctx context.Context, lt *liveTurn, end *turnEnd, sawAnswerText bool) *answerFallbackJSON {
	if lt == nil || end == nil || s.opts.Sessions == nil || lt.session == "" {
		return nil
	}
	if end.status != "finished" && end.status != "failed" {
		return nil
	}
	if sawAnswerText {
		// The turn published its answer (streamed or final), so the page already
		// has the assistant text; no fallback is generated (the frozen live
		// fixtures must stay identical for every answered turn).
		return nil
	}
	msgs, hasMore, err := s.opts.Sessions.LoadMessagesPage(ctx, lt.session, fallbackMessageWindow, 0)
	if err != nil {
		return nil
	}
	known, hasFinal := lastTurnHasFinalAssistant(msgs, hasMore)
	if !known || hasFinal {
		return nil
	}
	actions, _, _ := s.opts.Sessions.ListActionsPage(ctx, lt.session, ActionsMax)
	changes, _, _ := s.opts.Sessions.ListFileChangesPage(ctx, lt.session, FileChangesMax)
	actions = fallbackActionsAfter(actions, lt.baseActionSeq)
	changes = fallbackChangesAfter(changes, lt.baseChangeSeq)
	exitCode := end.exitCode
	return buildFallbackSummary(fallbackInput{
		Status:    end.status,
		ExitCode:  &exitCode,
		Reason:    end.reason,
		Workspace: lt.workspace,
		Actions:   actions,
		Changes:   changes,
	})
}

// fallbackActionsAfter keeps the shell actions recorded after the turn-start
// baseline Seq snapshot.
func fallbackActionsAfter(actions []store.ActionRow, base int) []store.ActionRow {
	if base <= 0 {
		return actions
	}
	out := make([]store.ActionRow, 0, len(actions))
	for _, action := range actions {
		if action.Seq > base {
			out = append(out, action)
		}
	}
	return out
}

// fallbackChangesAfter keeps the file changes recorded after the baseline.
func fallbackChangesAfter(changes []store.FileChangeRow, base int) []store.FileChangeRow {
	if base <= 0 {
		return changes
	}
	out := make([]store.FileChangeRow, 0, len(changes))
	for _, change := range changes {
		if change.Seq > base {
			out = append(out, change)
		}
	}
	return out
}
