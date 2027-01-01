package llm

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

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

const (
	// leastMaxOutput is the smallest number in a refusal that can be a limit.
	leastMaxOutput = 1024
	// saferMaxOutput is the next cap when a refusal names no limit.
	saferMaxOutput = 16384
)

var wholeNumber = regexp.MustCompile(`\b\d+\b`)

// acceptedOutput reads from a refusal of the output cap which one the provider
// takes: the largest number in it below sent. A prompt that does not fit the
// context is another matter.
func acceptedOutput(err error, sent int) (int, bool) {
	var he *HTTPError
	if !errors.As(err, &he) || (he.Status != http.StatusBadRequest && he.Status != http.StatusUnprocessableEntity) {
		return 0, false
	}
	body := strings.ToLower(he.Body)
	if strings.Contains(body, "context") || !strings.Contains(body, "max_tokens") && !strings.Contains(body, "max_completion_tokens") {
		return 0, false
	}
	best := 0
	for _, text := range wholeNumber.FindAllString(body, -1) {
		if n, err := strconv.Atoi(text); err == nil && n >= leastMaxOutput && n < sent {
			best = max(best, n)
		}
	}
	if best == 0 && sent > saferMaxOutput {
		best = saferMaxOutput
	}
	return best, best > 0
}

// outputTokens is the output cap sent for a call, never above what the provider
// is known to accept.
func (c *Client) outputTokens(msgs []Message, tools []ToolSpec, opts ChatOptions) int {
	tokens := c.wantedOutput(msgs, tools, opts)
	if most := c.llmPolicy().MaxOutput(c.policyKey()); most > 0 {
		return min(tokens, most)
	}
	return tokens
}

// wantedOutput is the one place that computes the output cap that a call wants:
// the caller's cap, plus one reasoning budget when the call thinks or the model
// reasons and is not told to leave it, kept inside the context window. The try
// after a reply that was cut off during its reasoning gets much more of it.
func (c *Client) wantedOutput(msgs []Message, tools []ToolSpec, opts ChatOptions) int {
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
