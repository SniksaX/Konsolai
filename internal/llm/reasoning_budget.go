package llm

// defaultReasoningHeadroom is the reasoning budget of a client that was given
// none, the default of llm.thinking_max_tokens.
const defaultReasoningHeadroom = 4096

// windowReserve is the part of the context window kept free when a reasoning
// budget is added, since the prompt size is only an estimate.
const windowReserve = 1024

// SetReasoningHeadroom sets the output tokens added to a call's cap for a model
// that reasons, so the reasoning does not eat the answer's budget. known says
// the configuration already marks the model as a reasoning one; otherwise the
// client learns it from the first reply cut off during its reasoning.
func (c *Client) SetReasoningHeadroom(tokens int, known bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.reasoningHeadroom = tokens
	c.reasoningKnown = known
}

func (c *Client) reasoningBudget() (tokens int, reasons bool) {
	c.mu.Lock()
	tokens, reasons = c.reasoningHeadroom, c.reasoningKnown
	c.mu.Unlock()
	if tokens <= 0 {
		tokens = defaultReasoningHeadroom
	}
	return tokens, reasons || c.llmPolicy().Reasons(c.policyKey())
}

// outputTokens is the one place that computes the output cap sent for a call:
// the caller's cap, plus one reasoning budget when the call thinks or the model
// reasons and is not told to leave it, kept inside the context window. The try
// after a reply that was cut off during its reasoning gets much more of it.
func (c *Client) outputTokens(msgs []Message, tools []ToolSpec, opts ChatOptions) int {
	headroom, reasons := c.reasoningBudget()
	extra := 0
	if opts.Thinking && opts.ThinkingBudget > 0 && !c.sendThinkKwargs {
		extra = opts.ThinkingBudget
	}
	if opts.MaxTokens > 0 {
		if reasons && c.switchesOff(opts) == "" {
			extra = max(extra, headroom)
		}
		if opts.moreRoom {
			extra = max(8*extra, 8*headroom, muchMoreRoom)
		}
	}
	if extra == 0 {
		return opts.MaxTokens
	}
	total := opts.MaxTokens + extra
	if opts.moreRoom {
		total = max(total, opts.ReasoningRetryTokens)
	}
	room := c.ContextWindow() - c.EstimatePromptTokens(msgs, tools) - windowReserve
	return max(opts.MaxTokens, min(total, room))
}
