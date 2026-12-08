package event

// ToolCallBlock is one tool-call block of a model call, exactly as the
// provider returned it: the id, the function name and its raw JSON arguments.
type ToolCallBlock struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ModelCall reports one completed model call to a live frontend (F9, deeper
// trajectory). It is a live-visibility kind: the page sink opts in, and the
// terminal and headless sinks ignore it, so frozen bytes and ordered event
// lists stay unchanged. Unknown measurements are JSON null.
type ModelCall struct {
	Model            string          `json:"model"`
	StartedAt        string          `json:"started_at"`
	DurationMS       int64           `json:"duration_ms"`
	FirstTokenMS     *int64          `json:"first_token_ms"`
	GenerationMS     *int64          `json:"generation_ms"`
	PromptTokens     *int            `json:"prompt_tokens"`
	CompletionTokens *int            `json:"completion_tokens"`
	ReasoningTokens  *int            `json:"reasoning_tokens"`
	Reasoning        string          `json:"reasoning"`
	ToolCalls        []ToolCallBlock `json:"tool_calls"`
	// Agent is the scout id when a child agent made the call.
	Agent string `json:"agent,omitempty"`
	// RateLimits are the 429 waits spent before this call answered; absent
	// when there was none. DurationMS never includes them.
	RateLimits []RateLimitSpan `json:"rate_limits,omitempty"`
	// CachedTokens is the prompt tokens served from the provider's cache
	// (v0.8.3); absent when the provider did not say.
	CachedTokens *int `json:"cached_tokens,omitempty"`
	// ContextWindow is the model's context window in tokens when the call
	// ran (v0.8.3), for the page's context fill; absent when unknown.
	ContextWindow int `json:"context_window,omitempty"`
}

// RateLimitSpan is one 429 wait of a model call: the rate-limit retry number,
// the Retry-After value in seconds (0 when none was sent) and the time waited.
type RateLimitSpan struct {
	Attempt     int   `json:"attempt"`
	RetryAfterS int   `json:"retry_after_s"`
	WaitedMS    int64 `json:"waited_ms"`
}

func (ModelCall) eventType() string { return "model_call" }
