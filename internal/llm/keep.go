package llm

import (
	"context"
	"encoding/json"
	"time"

	"github.com/SniksaX/Konsolai/internal/trace"
)

// arrived is what one try asked for and what came back, also when it failed on its way.
// Only the trace of whole calls reads it.
type arrived struct {
	maxTokens int
	finish    string
	acc       *accum
}

// keepCall writes one try whole, when the user asked for that.
func (c *Client) keepCall(ctx context.Context, began time.Time, attempt int, msgs []Message, tools []ToolSpec, opts ChatOptions, got *arrived, msg Message, usage Usage, err error) {
	if got == nil {
		return
	}
	_, model := c.traceIdentity()
	one := trace.Call{
		At: began.UTC(), Model: model, Host: traceHost(c.baseURL), Attempt: attempt, MS: time.Since(began).Milliseconds(),
		MaxTokens: got.maxTokens, Thinking: opts.Thinking, ToolChoice: opts.ToolChoice, Finish: got.finish,
		Sent: usage.PromptTokens, Cached: usage.CachedTokens, Written: usage.CompletionTokens,
	}
	if acc := got.acc; acc != nil {
		one.Finish = acc.finish
		if msg.Content == "" && msg.ReasoningContent == "" && len(msg.ToolCalls) == 0 {
			msg, _ = acc.message() // the connection ended in the middle of it
		}
	}
	one.Content, one.Reasoning = msg.Content, msg.ReasoningContent
	if len(msg.ToolCalls) > 0 {
		one.ToolCalls, _ = json.Marshal(msg.ToolCalls)
	}
	for _, t := range tools {
		one.Tools = append(one.Tools, t.Function.Name)
	}
	for _, m := range msgs {
		raw, merr := json.Marshal(m)
		if merr != nil {
			raw = []byte(`null`)
		}
		one.Messages = append(one.Messages, raw)
	}
	if err != nil {
		one.Error = err.Error()
	}
	trace.KeepCall(ctx, one)
}
