package agent

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// RecordMissingToolReplies makes the recorded history valid after an
// interrupted or early-ended step: every tool call in the trailing assistant
// message that has no reply gets a synthetic reply in tool_call order. A
// non-finish call keeps the historical "not executed: turn ended" content; a
// finish call gets FinishInterruptedReply so a page never mistakes an
// interrupted turn for a completed one or renders it as the turn summary. It
// runs after Run so a later resume never loads a dangling tool_calls group.
func RecordMissingToolReplies(ctx context.Context, rec Recorder, msgs []llm.Message) {
	if rec == nil {
		return
	}
	names := unansweredToolNames(msgs)
	if len(names) == 0 {
		return
	}
	// A canceled turn must still record its synthetic replies.
	ctx = context.WithoutCancel(ctx)
	for _, reply := range llm.MissingToolReplies(msgs) {
		if names[reply.ToolCallID] == "finish" {
			reply.Content = FinishInterruptedReply
		}
		_ = rec.Message(ctx, reply)
	}
}
