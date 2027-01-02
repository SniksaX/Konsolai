package llm

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// The ways a provider is told not to think, for one request.
const (
	// ThinkingOffToggle is thinking: {"type": "disabled"} (DeepSeek).
	ThinkingOffToggle = "thinking"
	// ThinkingOffReasoning is reasoning: {"enabled": false} (OpenRouter, Together).
	ThinkingOffReasoning = "reasoning"
	// ThinkingOffEffort is reasoning_effort: "none".
	ThinkingOffEffort = "effort"
)

// muchMoreRoom is the least reasoning room of the second try after a reply that
// was cut off during its reasoning.
const muchMoreRoom = 32768

// unknownOutput stands for the output of a call without a cap.
const unknownOutput = 8192

// strayReasoning is what a model that was told not to think may still spend.
const strayReasoning = 64

// answerNow asks for the answer when a model cannot be told not to think.
const answerNow = "Answer now. Keep any reasoning to a few sentences."

// stepNow is for a model that planned all its work in its thoughts.
const stepNow = "Your last try used all its room for thinking, and nothing of it was kept. Do not plan the whole work and do not write code in your thoughts. Take one small step now with one tool call, such as writing the first small file."

// SetThinkingOff sets how this provider switches thinking off for one request.
// An empty style means that there is no known way.
func (c *Client) SetThinkingOff(style string) {
	if c == nil {
		return
	}
	switch style {
	case ThinkingOffToggle, ThinkingOffReasoning, ThinkingOffEffort:
	default:
		style = ""
	}
	c.mu.Lock()
	c.thinkingOff = style
	c.mu.Unlock()
}

// offStyle is how to switch thinking off, or "" when the provider has no way or
// refused it for this model.
func (c *Client) offStyle() string {
	c.mu.Lock()
	style := c.thinkingOff
	c.mu.Unlock()
	if style == "" || c.llmPolicy().AlwaysThinks(c.policyKey()) {
		return ""
	}
	return style
}

func (c *Client) policyKey() string { return toolChoiceKey(c.baseURL, c.ModelID()) }

// switchesOff is the style this call sends to keep the model from thinking, or
// "". A model that was never seen to think is sent nothing: some providers
// refuse the field for it.
func (c *Client) switchesOff(opts ChatOptions) string {
	if opts.Thinking || opts.ModelDecides {
		return ""
	}
	if _, reasons := c.reasoningBudget(); !reasons {
		return ""
	}
	return c.offStyle()
}

// refusesThinkingOff reports a provider that does not take the switch.
func refusesThinkingOff(err error) bool {
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusBadRequest && he.Status != http.StatusUnprocessableEntity) {
		return false
	}
	body := strings.ToLower(he.Body)
	return !strings.Contains(body, "reasoning_content") && (strings.Contains(body, "reasoning") || strings.Contains(body, "thinking"))
}

// refusesRoom reports that much more room is not to be had: the provider does not
// give it, or the daily limit of the model does not allow it.
func refusesRoom(err error) bool {
	var he *HTTPError
	var limit *DayLimitError
	return errors.As(err, &he) && he.Status == http.StatusBadRequest || errors.As(err, &limit) && limit.Err == nil
}

// reasonedMessage is an answer that has the reasoning field also when it is empty.
type reasonedMessage struct {
	Message
	ReasoningContent string `json:"reasoning_content"`
}

// wantsReasoningBack reports a provider that asks for the reasoning of earlier
// answers. One that was made without thinking has none, and neither has one that
// was read from the history.
func wantsReasoningBack(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(he.Body), "reasoning_content")
}

// cutError is a reply that has an outcome of its own, but whose reasoning left
// no room for the answer or that has no answer at all. The next try is better.
type cutError struct {
	outcome error  // what the call returns when no try is left
	empty   bool   // the reply ended normally with reasoning only
	trace   func() // the trace of the reply, for that case
}

func (e *cutError) Error() string { return ErrReasoningTruncated.Error() }
func (e *cutError) Unwrap() error { return ErrReasoningTruncated }

// cutByReasoning checks a finished reply. written is the number of characters
// of the answer and the tool calls.
func cutByReasoning(finish string, msg Message, usage Usage, reasoningModel, thinking bool, ratio float64) error {
	reasoned := usage.ReasoningTokens
	var filter ThinkFilter
	answer := filter.Write(msg.Content)
	answer = strings.TrimSpace(answer + filter.Flush())
	if inline := len(strings.TrimSpace(msg.Content)) - len(answer); inline > 0 && reasoned == 0 {
		reasoned = estimateReasoningTokens(inline, ratio) // <think> inside the text
	}
	written := len(answer)
	for _, tc := range msg.ToolCalls {
		written += len(tc.Function.Name) + len(tc.Function.Arguments)
	}
	if finish != "length" {
		if written == 0 && finish != "" && reasoned > 0 {
			return &cutError{empty: true}
		}
		return nil
	}
	if written == 0 && (reasoningModel || reasoned > 0) {
		// The reasoning tokens ate the whole max_completion_tokens budget.
		return ErrReasoningTruncated
	}
	total := usage.CompletionTokens
	if total == 0 {
		total = reasoned + estimateReasoningTokens(written, ratio)
	}
	if reasoned > 0 && reasoned*2 >= total {
		if thinking {
			return &cutError{}
		}
		return &cutError{outcome: ErrTruncated}
	}
	return nil
}

// errLongThought is a small step whose thoughts went on and on. Nearly all of these used
// their whole room and wrote nothing, so the next try begins before that.
var errLongThought = fmt.Errorf("%w (it was stopped early)", ErrReasoningTruncated)

// leastThoughtRoom is the room that thoughts always get.
const leastThoughtRoom = 8192

// thoughtRoom is how long the thoughts of this try may be before its first word, or 0 for
// no such limit. Only a try that is followed by the word to take a small step has one.
func (c *Client) thoughtRoom(msgs []Message, tools []ToolSpec, opts ChatOptions) int {
	if !opts.SmallSteps || opts.stepTold || opts.moreRoom || opts.lastTry || len(tools) == 0 {
		return 0
	}
	room := c.outputTokens(msgs, tools, opts) * 5 / 8
	if room < leastThoughtRoom {
		return 0
	}
	return room
}

// roomTries is how many tries follow a reply that was cut off during its
// reasoning: one with much more room, or with the word to take a small step, and one
// without thinking.
const roomTries = 2

// nextAfterCut prepares the options of the next try after such a reply, and the
// messages to add to it. It reports false when no try is left.
func (c *Client) nextAfterCut(msgs []Message, tools []ToolSpec, opts ChatOptions, cut error) (ChatOptions, []Message, bool) {
	if opts.lastTry {
		return opts, msgs, false
	}
	var ce *cutError
	empty := errors.As(cut, &ce) && ce.empty
	if opts.SmallSteps && !opts.stepTold && !opts.moreRoom && ce == nil && len(tools) > 0 && errors.Is(cut, ErrReasoningTruncated) {
		step := opts
		step.stepTold = true
		return step, withWord(msgs, stepNow), true
	}
	if !opts.moreRoom && !opts.stepTold && !empty {
		more := opts
		more.moreRoom = true
		if c.outputTokens(msgs, tools, more) > c.outputTokens(msgs, tools, opts) {
			return more, msgs, true
		}
	}
	last := opts
	last.lastTry = true
	last.Thinking, last.ModelDecides, last.ThinkingBudget = false, false, 0
	if c.switchesOff(last) != "" || c.sendThinkKwargs {
		if c.switchesOff(opts) == "" && (opts.Thinking || !c.sendThinkKwargs) {
			last.moreRoom = false
			return last, msgs, true
		}
	}
	// The model cannot be told not to think, or thinks all the same.
	last.moreRoom = true
	return last, withWord(msgs, answerNow), true
}

// withWord adds a word of Konsolai for one try.
func withWord(msgs []Message, text string) []Message {
	return Normalize(append(append([]Message(nil), msgs...), Message{Role: RoleUser, Content: text}))
}
