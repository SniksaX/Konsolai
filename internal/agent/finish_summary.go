package agent

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// FinishInterruptedReply is the stored finish tool reply when a turn ended
// before the finish call could run (interrupt, abort, rejection, error). It is
// distinct from llm.MissingToolReply on purpose: the page can tell an
// interrupted turn from a completed one and never renders it as the turn
// summary, while the stored tool_calls group still has a reply for every call so
// a later resume can load it.
const FinishInterruptedReply = "turn ended before the finish call was executed"

// storeFinishSummary records the answer of a turn that ended with an executed
// finish call:
//
//   - every tool call the turn left without a reply gets one, so the stored
//     history stays a valid tool_calls group; the finish call's reply carries
//     the real summary (the same text the turn emitted as its answer) instead
//     of the synthetic "not executed: turn ended" row;
//   - the summary is then recorded as the final assistant message content, with
//     its markdown intact and no display cap, so a page reads it back as the
//     final message of the turn.
//
// Both are also appended to the in-process history so the deferred
// RecordMissingToolReplies sees a complete group and stores nothing synthetic.
func storeFinishSummary(ctx context.Context, rec Recorder, msgs *[]llm.Message, answer string) {
	if rec == nil || msgs == nil || answer == "" {
		return
	}
	names := unansweredToolNames(*msgs)
	if len(names) > 0 {
		for _, reply := range llm.MissingToolReplies(*msgs) {
			if names[reply.ToolCallID] == "finish" {
				reply.Content = answer
			}
			*msgs = append(*msgs, reply)
			_ = rec.Message(context.WithoutCancel(ctx), reply)
		}
	}
	final := llm.Message{Role: llm.RoleAssistant, Content: answer}
	*msgs = append(*msgs, final)
	_ = rec.Message(context.WithoutCancel(ctx), final)
}

// unansweredToolNames maps the tool-call ids of the trailing assistant message
// that still have no tool reply to their tool name.
func unansweredToolNames(msgs []llm.Message) map[string]string {
	nameByID := map[string]string{}
	pending := map[string]bool{}
	for _, message := range msgs {
		switch message.Role {
		case llm.RoleAssistant:
			nameByID = map[string]string{}
			pending = map[string]bool{}
			for _, call := range message.ToolCalls {
				if call.ID == "" {
					continue
				}
				nameByID[call.ID] = call.Function.Name
				pending[call.ID] = true
			}
		case llm.RoleTool:
			delete(pending, message.ToolCallID)
		}
	}
	out := make(map[string]string, len(pending))
	for id := range pending {
		out[id] = nameByID[id]
	}
	return out
}
