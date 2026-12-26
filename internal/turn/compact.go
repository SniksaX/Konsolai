package turn

import (
	"context"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/store"
)

const (
	compactKeep   = 4
	compactPrompt = "Summarize this conversation for continuing it: user goals, decisions, files changed, open issues. Under 300 words."
)

func ShouldCompact(promptTokens, window int) bool {
	if window < 1 || promptTokens < 1 {
		return false
	}
	return ShouldCompactRatio(promptTokens, window, 0)
}

func ShouldCompactRatio(promptTokens, window int, threshold float64) bool {
	if window < 1 || promptTokens < 1 {
		return false
	}
	if threshold <= 0 || threshold >= 1 {
		threshold = 0.7
	}
	return float64(promptTokens) > threshold*float64(window)
}

func HistoryWithSummary(msgs []llm.Message, summary string, after int) []llm.Message {
	if strings.TrimSpace(summary) == "" {
		return msgs
	}
	rest := msgs
	if after > 0 {
		if after >= len(msgs) {
			rest = nil
		} else {
			rest = msgs[after:]
		}
	}
	note := "Summary of earlier conversation: " + summary
	if len(rest) > 0 && rest[0].Role == llm.RoleUser {
		rest[0].Content = note + "\n\n" + rest[0].Content
		return rest
	}
	return append([]llm.Message{{Role: llm.RoleUser, Content: note}}, rest...)
}

func LoadCompacted(ctx context.Context, mem *memory.Guard, sessionID, profile, cwd string) []llm.Message {
	if sessionID != "" && mem != nil && mem.Service() != nil {
		svc := mem.Service()
		sess, err := svc.SessionByID(ctx, sessionID)
		msgs, merr := svc.LoadMessages(ctx, sessionID)
		if merr != nil {
			mem.Fail(merr)
			return nil
		}
		llmMsgs := memory.ToLLM(msgs)
		if err == nil && sess.CompactSummary != "" {
			var rest []store.Message
			upto := 0
			if sess.CompactedUpto != nil {
				upto = *sess.CompactedUpto
			}
			for _, m := range msgs {
				if m.Seq > upto {
					rest = append(rest, m)
				}
			}
			return repairHistory(HistoryWithSummary(memory.ToLLM(rest), sess.CompactSummary, 0))
		}
		return repairHistory(llmMsgs)
	}
	if sess, ok := memory.LoadLast(profile, cwd, 0); ok {
		if sess.CompactSummary != "" && !hasSummaryNote(sess.Messages) {
			return repairHistory(HistoryWithSummary(sess.Messages, sess.CompactSummary, sess.CompactedUpto))
		}
		return repairHistory(sess.Messages)
	}
	return nil
}

// LoadStoredHistory loads one session's messages from the session service only:
// it never falls back to the local last-session file, which belongs to whichever
// conversation ran last. A frontend that supplies the full history uses it so a
// new or continued session can never read another session's content.
func LoadStoredHistory(ctx context.Context, mem *memory.Guard, sessionID string) []llm.Message {
	if sessionID == "" || mem == nil || mem.Service() == nil {
		return nil
	}
	svc := mem.Service()
	sess, err := svc.SessionByID(ctx, sessionID)
	msgs, merr := svc.LoadMessages(ctx, sessionID)
	if merr != nil {
		mem.Fail(merr)
		return nil
	}
	llmMsgs := memory.ToLLM(msgs)
	if err == nil && sess.CompactSummary != "" {
		var rest []store.Message
		upto := 0
		if sess.CompactedUpto != nil {
			upto = *sess.CompactedUpto
		}
		for _, m := range msgs {
			if m.Seq > upto {
				rest = append(rest, m)
			}
		}
		return repairHistory(HistoryWithSummary(memory.ToLLM(rest), sess.CompactSummary, 0))
	}
	return repairHistory(llmMsgs)
}

// repairHistory makes a history loaded from the store or the local last session
// valid for a model request. An older interrupted run may have left an
// assistant tool_calls message without all its replies.
func repairHistory(msgs []llm.Message) []llm.Message {
	return llm.RepairToolCalls(msgs)
}

func hasSummaryNote(msgs []llm.Message) bool {
	return len(msgs) > 0 && strings.HasPrefix(msgs[0].Content, "Summary of earlier conversation:")
}

func CompactMessages(ctx context.Context, client *llm.Client, msgs []llm.Message) (summary string, upto int, err error) {
	if len(msgs) <= compactKeep {
		return "", 0, nil
	}
	head := msgs[:len(msgs)-compactKeep]
	var b strings.Builder
	for _, m := range head {
		if m.Role == llm.RoleSystem && !llm.IsOutcome(m) {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", m.Role, m.Text())
	}
	out, _, err := client.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: compactPrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, nil, llm.ChatOptions{Thinking: false, MaxTokens: 1500, Temperature: 0.2})
	if err != nil {
		return "", 0, err
	}
	return strings.TrimSpace(out.Content), len(head), nil
}

func PersistCompact(ctx context.Context, mem *memory.Guard, sessionID, profile, cwd, summary string, upto int, msgs []llm.Message) {
	if mem != nil && mem.Service() != nil && sessionID != "" {
		svc := mem.Service()
		uptoSeq := upto
		if rows, err := svc.LoadMessages(ctx, sessionID); err == nil && len(rows) > compactKeep {
			uptoSeq = safeCompactSeq(rows, len(rows)-compactKeep-1)
		}
		if err := svc.SetCompact(ctx, sessionID, uptoSeq, summary); err != nil {
			mem.Fail(err)
		}
	}
	if mem.InMemory() || cwd == "" {
		return
	}
	prev, _ := memory.LoadLast(profile, cwd, 0)
	prev.Profile = profile
	prev.CWD = cwd
	prev.Messages = msgs
	prev.CompactSummary = summary
	prev.CompactedUpto = upto
	_ = memory.SaveLast(prev)
}

// safeCompactSeq moves a compact boundary back so the kept tail never starts
// with tool replies whose assistant message would be summarized away. A tool
// group is kept whole or dropped whole.
func safeCompactSeq(rows []store.Message, cut int) int {
	if len(rows) == 0 {
		return 0
	}
	if cut < 0 {
		cut = 0
	}
	if cut >= len(rows) {
		return rows[len(rows)-1].Seq
	}
	for cut > 0 && rows[cut+1].Role == "tool" {
		cut--
	}
	if cut == 0 && len(rows) > 1 && rows[1].Role == "tool" {
		// The whole tail would be orphan tool replies: keep everything.
		return 0
	}
	return rows[cut].Seq
}
