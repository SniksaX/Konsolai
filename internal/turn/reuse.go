package turn

import (
	"context"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// reuseUserRecorder drops the turn's first user message: a regenerated turn
// replays the stored user row instead of appending a second copy. Every other
// write (assistant, tool, actions, file changes) passes through unchanged.
type reuseUserRecorder struct {
	inner agent.Recorder
	done  bool
}

func newReuseUserRecorder(inner agent.Recorder) agent.Recorder {
	return &reuseUserRecorder{inner: inner}
}

func (r *reuseUserRecorder) Message(ctx context.Context, m llm.Message) error {
	if m.Role == llm.RoleUser && !r.done {
		r.done = true
		return nil
	}
	return r.inner.Message(ctx, m)
}

func (r *reuseUserRecorder) Action(ctx context.Context, a agent.ActionRecord) error {
	return r.inner.Action(ctx, a)
}

func (r *reuseUserRecorder) FileChange(ctx context.Context, c tools.FileChange) error {
	return r.inner.FileChange(ctx, c)
}

// historyWithoutTrailingUser drops the stored user message a regenerated turn
// replays as its current request, so the prompt carries it exactly once.
func historyWithoutTrailingUser(history []llm.Message) []llm.Message {
	if n := len(history); n > 0 && history[n-1].Role == llm.RoleUser {
		return history[:n-1]
	}
	return history
}
