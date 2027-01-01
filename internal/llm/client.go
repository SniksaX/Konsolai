package llm

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/trace"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

type Message struct {
	Role       Role       `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	// ReasoningContent is the provider's thinking text. DeepSeek requires it
	// to be sent back while a request carries tools, and only then.
	ReasoningContent string `json:"reasoning_content,omitempty"`
	// Pictures belong to a user message. A request carries them in its content.
	Pictures []Picture `json:"pictures,omitempty"`
}

type ToolSpec struct {
	Type     string       `json:"type"`
	Function FunctionSpec `json:"function"`
}

type FunctionSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

var (
	ErrTruncated = errors.New("model output was cut off (max tokens)")
	// ErrReasoningTruncated means the reasoning tokens used the whole output
	// budget before any answer text was written.
	ErrReasoningTruncated = errors.New("llm: the model used its whole output budget on reasoning before writing an answer")
	ErrIdleTimeout        = errors.New("llm: idle timeout")
)

const (
	defaultIdleTimeout   = 120 * time.Second
	defaultRetries       = 3
	defaultRetryWait     = 2 * time.Second
	progressPeriod       = 200 * time.Millisecond
	defaultContextWindow = 32768
	defaultFastWindow    = 8192
	defaultTokensPerChar = 0.30
	tokensPerCharAlpha   = 0.5
)

type Progress struct {
	ReasoningTokens int
	ContentTokens   int
}

type HTTPError struct {
	Status int
	Body   string
	// RetryAfter is the seconds from a Retry-After header, when present.
	RetryAfter int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("llm: %d: %s", e.Status, strings.TrimSpace(e.Body))
}

type Client struct {
	baseURL         string
	model           string
	modelName       string
	http            *http.Client
	idleTimeout     time.Duration
	retryWait       time.Duration
	rateWait        func(time.Duration)
	onRateLimit     func(int)
	mu              sync.Mutex
	contextWindow   int
	windowReady     bool
	windowFrom      WindowSource
	providerWindow  int
	tokensPerChar   float64
	fallbackWindow  int
	sendThinkKwargs bool
	windowPinned    bool
	retries         int
	// dial and offlineEvery take the place of the real look at the connection in tests.
	dial         func(context.Context) bool
	offlineEvery time.Duration
	// fast is the optional small model, whose step the main model takes over.
	fast               bool
	onCall             func(CallInfo)
	apiKey             func() (string, error)
	maxTokensField     string
	sendTemperature    bool
	policy             func() error
	onUsage            func(Usage)
	spendGuard         func(model string, input, output int) (done func(), err error)
	probeTimeout       time.Duration
	remoteProbeTimeout time.Duration
	thinkingMode       string
	reasoningHeadroom  int
	reasoningKnown     bool
	thinkingOff        string
	reasoningEffort    string
	vision             bool
	// hookMu guards the optional per-turn hooks (pre-request policy, usage
	// observer) and the last reasoning fallback note. The web frontend shares
	// one client across concurrent turns, and each turn installs its own hooks.
	hookMu            sync.RWMutex
	onFail            func(error)
	lastReasoningNote string
	traceProfile      string
	traceModel        string
	// stateMu guards state and own. A client attached to a core runtime shares
	// that runtime's llm policy; a client without one keeps its own, so two
	// clients never share a downgrade without an explicit runtime.
	stateMu sync.Mutex
	state   *corestate.LLMPolicy
	own     *corestate.LLMPolicy
	// concurrency is the endpoint request limit while agents are enabled; 0
	// keeps the v0.7.5 path (no limiter, the client's own transport). It is
	// the host default; maxParallel (agents.max_parallel) and the server's
	// slot count take precedence, in that order.
	concurrency int
	maxParallel int
	// sticky is the llm.sticky_slots mode; agentSlot marks an agent's child
	// client, whose slot (-1 until its first request) is its own.
	sticky    string
	agentSlot bool
	slot      int
	// jitter returns the random part added to a rate-limit wait; tests pin it.
	jitter func(time.Duration) time.Duration
}

// SetTraceIdentity names the structured trace identity of this client: the
// profile that owns it and the configured model id it serves. The provider trace
// lines then log profile=<name> model=<id>, the same identifier the frontend's
// turn create line logs (B3). Empty values fall back to the client's model.
func (c *Client) SetTraceIdentity(profile, model string) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.traceProfile = strings.TrimSpace(profile)
	c.traceModel = strings.TrimSpace(model)
	c.hookMu.Unlock()
}

// traceIdentity returns the configured trace profile and model identifier,
// falling back to the client's model when no identity was set.
func (c *Client) traceIdentity() (string, string) {
	c.hookMu.RLock()
	profile, model := c.traceProfile, c.traceModel
	c.hookMu.RUnlock()
	if model == "" {
		model = c.model
	}
	return profile, model
}

// Endpoint returns the configured API base URL of this client. The turn runner
// uses it to name the host in a routing failure without reading a key.
func (c *Client) Endpoint() string { return c.baseURL }

// IsDeadHostError reports a connection that cannot work at all (refused host or
// unknown host), the failures that must not be retried with the long backoff and
// that must not fall through to a second provider call sequence (B4).
func IsDeadHostError(err error) bool { return isDeadHostError(err) }

// SetRuntime attaches the core runtime whose llm policy this client shares.
// A nil runtime detaches it and gives the client its own private policy again.
func (c *Client) SetRuntime(rt *corestate.Runtime) {
	if c == nil {
		return
	}
	c.stateMu.Lock()
	if rt == nil {
		c.state = nil
	} else {
		c.state = rt.LLM()
	}
	c.stateMu.Unlock()
}

// llmPolicy returns the shared policy when a runtime is attached, else this
// client's own. The own policy is created lazily so two clients never share a
// decision by accident.
func (c *Client) llmPolicy() *corestate.LLMPolicy {
	if c == nil {
		return nil
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if c.state != nil {
		return c.state
	}
	if c.own == nil {
		c.own = corestate.NewLLMPolicy()
	}
	return c.own
}

// A connection of HTTP/2 that is silent for pingAfter is asked whether it still
// lives, and closed without an answer after pingWait. After a change of the
// network the next try would otherwise go to the same dead connection.
const (
	pingAfter = 30 * time.Second
	pingWait  = 10 * time.Second
)

// newHTTPClient is the HTTP client of one endpoint: its own transport with a
// 5 s dial timeout, and a redirect to another host drops the bearer key.
// idlePerHost 0 keeps the Go default of idle connections per host.
func newHTTPClient(idlePerHost int) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	tr.HTTP2 = &http.HTTP2Config{SendPingTimeout: pingAfter, PingTimeout: pingWait}
	if idlePerHost > 0 {
		tr.MaxIdleConnsPerHost = idlePerHost
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 0 && req.URL.Host != via[0].URL.Host {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

// sharedIdleConns is the idle connection pool per host of the shared endpoint
// client used while agents are enabled.
const sharedIdleConns = 32

// SetConcurrency sets the endpoint request limit used while agents are
// enabled. n > 0 makes every attempt hold a slot of the limiter shared by all
// clients of the same runtime and endpoint, and sends requests through one
// HTTP client per endpoint. n <= 0 turns both off: the v0.7.5 request path.
func (c *Client) SetConcurrency(n int) {
	if c == nil {
		return
	}
	if n < 0 {
		n = 0
	}
	c.stateMu.Lock()
	c.concurrency = n
	c.stateMu.Unlock()
}

// SetMaxParallel sets the explicit per-endpoint request limit
// (agents.max_parallel); 0 leaves the server slot count or the host default.
func (c *Client) SetMaxParallel(n int) {
	if c == nil {
		return
	}
	if n < 0 {
		n = 0
	}
	c.stateMu.Lock()
	c.maxParallel = n
	c.stateMu.Unlock()
}

// endpointMax is the size of the endpoint limiter: agents.max_parallel when
// set, else the server's slot count when known, else the host default. It
// depends on the endpoint only, so every client of one endpoint (two models
// included) agrees on one limit.
func (c *Client) endpointMax(fallback int) int {
	c.stateMu.Lock()
	explicit := c.maxParallel
	c.stateMu.Unlock()
	if explicit > 0 {
		return explicit
	}
	if slots := c.serverSlots(); slots > 0 {
		return slots
	}
	return fallback
}

// Concurrency is the endpoint request limit; 0 means no limiter.
func (c *Client) Concurrency() int {
	if c == nil {
		return 0
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.concurrency
}

// limiter returns the shared endpoint limiter, or nil when the client has no
// concurrency limit.
func (c *Client) limiter() *corestate.Limiter {
	n := c.Concurrency()
	if n <= 0 {
		return nil
	}
	return c.llmPolicy().Limiter(strings.TrimRight(c.baseURL, "/"), c.endpointMax(n))
}

// httpClient is the HTTP client for one request: the client's own while no
// limiter is set, else the one shared by every client of the endpoint.
func (c *Client) httpClient() *http.Client {
	if c.Concurrency() <= 0 {
		return c.http
	}
	key := "http\x00" + strings.TrimRight(c.baseURL, "/")
	if hc, ok := c.llmPolicy().Shared(key, func() any { return newHTTPClient(sharedIdleConns) }).(*http.Client); ok {
		return hc
	}
	return c.http
}

func New(baseURL, model string) *Client {
	return &Client{
		baseURL:         strings.TrimRight(baseURL, "/"),
		model:           model,
		http:            newHTTPClient(0),
		idleTimeout:     defaultIdleTimeout,
		retryWait:       defaultRetryWait,
		retries:         defaultRetries,
		contextWindow:   defaultContextWindow,
		tokensPerChar:   defaultTokensPerChar,
		fallbackWindow:  defaultContextWindow,
		maxTokensField:  "max_tokens",
		sendTemperature: true,
		probeTimeout:    reachTimeout,
	}
}

// Child returns a client for a sub-agent built from this client's settings:
// the same endpoint, model, key resolver, request options, retries and
// context window, the same llm policy (runtime, limiter and shared endpoint
// HTTP client), and none of its hooks. The child's pre-request policy, usage
// hook and call observer start empty, so hooks installed on one client never
// fire for another.
func (c *Client) Child() *Client {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	window, ready, perChar, fallback, pinned, model := c.contextWindow, c.windowReady, c.tokensPerChar, c.fallbackWindow, c.windowPinned, c.model
	from, provider := c.windowFrom, c.providerWindow
	headroom, reasons, off := c.reasoningHeadroom, c.reasoningKnown, c.thinkingOff
	c.mu.Unlock()
	profile, traceModel := c.traceIdentity()
	rateWait, onRateLimit := c.rateLimitHandlers()
	child := &Client{
		vision:             c.ReadsPictures(),
		spendGuard:         c.spending(),
		baseURL:            c.baseURL,
		model:              model,
		modelName:          c.modelName,
		http:               c.http,
		idleTimeout:        c.idleTimeout,
		retryWait:          c.retryWait,
		rateWait:           rateWait,
		onRateLimit:        onRateLimit,
		contextWindow:      window,
		windowReady:        ready,
		windowFrom:         from,
		providerWindow:     provider,
		tokensPerChar:      perChar,
		fallbackWindow:     fallback,
		sendThinkKwargs:    c.sendThinkKwargs,
		windowPinned:       pinned,
		retries:            c.retries,
		fast:               c.fast,
		apiKey:             c.apiKey,
		maxTokensField:     c.maxTokensField,
		sendTemperature:    c.sendTemperature,
		probeTimeout:       c.probeTimeout,
		remoteProbeTimeout: c.remoteProbeTimeout,
		thinkingMode:       c.thinkingMode,
		reasoningHeadroom:  headroom,
		reasoningKnown:     reasons,
		thinkingOff:        off,
		reasoningEffort:    c.reasoningEffort,
		traceProfile:       profile,
		traceModel:         traceModel,
		state:              c.llmPolicy(),
		concurrency:        c.Concurrency(),
		maxParallel:        c.maxParallelValue(),
		sticky:             c.stickyMode(),
		agentSlot:          true,
		slot:               -1,
		jitter:             c.jitter,
	}
	return child
}

// NewFast is a client for the lightweight router/answer model.
// Thinking kwargs stay off until SetThinkKwargs.
func NewFast(baseURL, model string) *Client {
	c := New(baseURL, model)
	c.sendThinkKwargs = false
	c.fast = true
	c.contextWindow = defaultFastWindow
	c.fallbackWindow = defaultFastWindow
	return c
}

// SetThinkKwargs controls whether chat_template_kwargs.enable_thinking is sent.
func (c *Client) SetThinkKwargs(on bool) {
	if c == nil {
		return
	}
	c.sendThinkKwargs = on
}

// SetModelName records the config name used in fix-it hints. It never changes
// the id sent to the server.
func (c *Client) SetModelName(name string) {
	if c == nil {
		return
	}
	c.modelName = strings.TrimSpace(name)
}

// SetThinkingMode sets DeepSeek's per-request thinking toggle: "enabled" or
// "disabled". An empty value sends no toggle.
func (c *Client) SetThinkingMode(mode string) {
	if c == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "enabled", "disabled":
		c.thinkingMode = strings.ToLower(strings.TrimSpace(mode))
	default:
		c.thinkingMode = ""
	}
}

// SetRateLimitHandlers injects the wait and the notice for a 429 retry. The
// wait defaults to time.Sleep; tests replace it so they never sleep.
func (c *Client) SetRateLimitHandlers(wait func(time.Duration), notice func(int)) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.rateWait = wait
	c.onRateLimit = notice
	c.hookMu.Unlock()
}

// SetRateLimitNotice replaces only the 429 notice (the injected wait stays):
// an agent's child client sends its notice through the event sink instead of
// the parent's stderr line.
func (c *Client) SetRateLimitNotice(notice func(int)) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.onRateLimit = notice
	c.hookMu.Unlock()
}

// rateLimitHandlers is a snapshot of the 429 wait and notice.
func (c *Client) rateLimitHandlers() (func(time.Duration), func(int)) {
	c.hookMu.RLock()
	defer c.hookMu.RUnlock()
	return c.rateWait, c.onRateLimit
}

// noteRateLimit calls the 429 notice, if any, with the wait in seconds.
func (c *Client) noteRateLimit(n int) {
	if _, notice := c.rateLimitHandlers(); notice != nil {
		notice(n)
	}
}

// SetReasoningEffort sets the top-level reasoning_effort value: none,
// minimal, low, medium or high. Empty or "default" omits the field.
func (c *Client) SetReasoningEffort(v string) {
	if c == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "none", "minimal", "low", "medium", "high":
		c.reasoningEffort = strings.ToLower(strings.TrimSpace(v))
	default:
		c.reasoningEffort = ""
	}
}

// ReasoningEffort is the configured value, or "" when the field is omitted.
func (c *Client) ReasoningEffort() string {
	if c == nil {
		return ""
	}
	return c.reasoningEffort
}

// LastReasoningFallback reports the value a provider made the client adopt
// after a reasoning_effort rejection, for the trace.
func (c *Client) LastReasoningFallback() string {
	if c == nil {
		return ""
	}
	c.hookMu.RLock()
	defer c.hookMu.RUnlock()
	return c.lastReasoningNote
}

// preRequestPolicy returns the installed policy hook, safe for concurrent use.
func (c *Client) preRequestPolicy() func() error {
	if c == nil {
		return nil
	}
	c.hookMu.RLock()
	defer c.hookMu.RUnlock()
	return c.policy
}

// usageObserver returns the installed usage hook, safe for concurrent use.
func (c *Client) usageObserver() func(Usage) {
	if c == nil {
		return nil
	}
	c.hookMu.RLock()
	defer c.hookMu.RUnlock()
	return c.onUsage
}

// SetAPIKey installs a call-time bearer-key resolver. It is read before each
// request, so a rotated key applies without a new client.
func (c *Client) SetAPIKey(fn func() (string, error)) {
	if c == nil {
		return
	}
	c.apiKey = fn
}

// SetMaxTokensField chooses the output-cap field sent in the request body.
func (c *Client) SetMaxTokensField(field string) {
	if c == nil {
		return
	}
	field = strings.TrimSpace(field)
	if field == "" {
		field = "max_tokens"
	}
	c.maxTokensField = field
}

// SetSendTemperature controls whether the temperature field is sent.
func (c *Client) SetSendTemperature(on bool) {
	if c == nil {
		return
	}
	c.sendTemperature = on
}

func (c *Client) tokensField() string {
	if c.maxTokensField == "" {
		return "max_tokens"
	}
	return c.maxTokensField
}

// SetPolicy installs a pre-request gate; an error stops the call before it is sent.
func (c *Client) SetPolicy(fn func() error) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.policy = fn
	c.hookMu.Unlock()
}

// SetUsageHook observes token usage after each attempt.
func (c *Client) SetUsageHook(fn func(Usage)) {
	if c == nil {
		return
	}
	c.hookMu.Lock()
	c.onUsage = fn
	c.hookMu.Unlock()
}

var errPlainHTTPKey = errors.New("llm: refusing to send an API key over plain HTTP to a non-local host; use https")

func localPlainHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ipLocal(ip)
	}
	ips, err := net.LookupIP(h)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !ipLocal(ip) {
			return false
		}
	}
	return true
}

func ipLocal(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// authorize adds the bearer header. An empty key leaves the request unauthenticated.
func (c *Client) authorize(req *http.Request) (string, error) {
	if c.apiKey == nil {
		return "", nil
	}
	key, err := c.apiKey()
	if err != nil {
		return "", err
	}
	if key == "" {
		return "", nil
	}
	if req.URL.Scheme == "http" && !localPlainHost(req.URL.Hostname()) {
		return "", fmt.Errorf("%w (%s)", errPlainHTTPKey, req.URL.Hostname())
	}
	req.Header.Set("Authorization", "Bearer "+key)
	trace.AddSecret(key)
	return key, nil
}

// PinContext keeps the context window at n and skips the server probe.
func (c *Client) PinContext(n int) {
	if c == nil || n <= 0 {
		return
	}
	c.mu.Lock()
	c.contextWindow = n
	c.windowReady = true
	c.windowPinned = true
	c.windowFrom = WindowFromSettings
	c.mu.Unlock()
}

// SetRetry sets how many extra tries a call gets that failed on its way, and
// the pause before the first one (see retryPause). n < 0 keeps the count.
func (c *Client) SetRetry(n int, wait time.Duration) {
	if c == nil {
		return
	}
	if n >= 0 {
		c.retries = n
	}
	if wait > 0 {
		c.retryWait = wait
	}
}

func (c *Client) ModelID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.model
}

func (c *Client) SendsThinkKwargs() bool { return c.sendThinkKwargs }

func (c *Client) ContextWindow() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.contextWindow <= 0 {
		return defaultContextWindow
	}
	return c.contextWindow
}

func (c *Client) TokensPerChar() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tokensPerChar <= 0 {
		return defaultTokensPerChar
	}
	return c.tokensPerChar
}

func MessageChars(msgs []Message) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)
		n += len(m.ToolCallID)
		for _, tc := range m.ToolCalls {
			n += len(tc.ID) + len(tc.Type) + len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
	return n
}

func ToolsSchemaChars(tools []ToolSpec) int {
	n := 0
	for _, t := range tools {
		n += len(t.Type) + len(t.Function.Name) + len(t.Function.Description) + len(t.Function.Parameters)
	}
	return n
}

func (c *Client) EstimatePromptTokens(msgs []Message, tools []ToolSpec) int {
	ratio := c.TokensPerChar()
	return int(float64(MessageChars(msgs))*ratio+float64(ToolsSchemaChars(tools))*ratio) + c.pictureTokens(msgs)
}

// CallInfo is one chat completion attempt. ModelMS is the wall time of that attempt.
type CallInfo struct {
	Model            string
	Endpoint         string
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	ModelMS          int
}

// SetCallObserver installs a best-effort hook invoked after each completion
// attempt. A nil hook disables it. The hook must not affect the call result.
func (c *Client) SetCallObserver(fn func(CallInfo)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.onCall = fn
	c.mu.Unlock()
}

// traceHost is the endpoint host of the provider (never the key/path).
func traceHost(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" {
		return "unknown"
	}
	return parsed.Host
}

// traceErrorClass is the stable class of a provider failure.
func traceErrorClass(err error) string {
	if err == nil {
		return ""
	}
	var he *HTTPError
	if errors.As(err, &he) {
		return fmt.Sprintf("http-%d", he.Status)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	return "provider"
}

func traceErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return redact.String(err.Error())
}

func (c *Client) observeCall(usage Usage, d time.Duration) {
	if c == nil {
		return
	}
	c.mu.Lock()
	fn := c.onCall
	model := c.model
	c.mu.Unlock()
	if fn == nil {
		return
	}
	ms := int(d / time.Millisecond)
	if ms < 0 {
		ms = 0
	}
	defer func() { _ = recover() }()
	fn(CallInfo{
		Model:            model,
		Endpoint:         c.baseURL,
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		ReasoningTokens:  usage.ReasoningTokens,
		ModelMS:          ms,
	})
}

func (c *Client) observePrompt(msgs []Message, usage Usage) {
	chars := MessageChars(msgs)
	if usage.PromptTokens <= 0 || chars <= 0 || c.pictureTokens(msgs) > 0 {
		return // with pictures the count says nothing about the text
	}
	observed := float64(usage.PromptTokens) / float64(chars)
	c.mu.Lock()
	c.tokensPerChar = tokensPerCharAlpha*observed + (1-tokensPerCharAlpha)*c.tokensPerChar
	c.mu.Unlock()
}

func (c *Client) SetIdleTimeout(d time.Duration) {
	if d > 0 {
		c.idleTimeout = d
	}
}

// ResolveModel returns the configured model, or the one model advertised by
// /models when the id is empty, and finds its context window (see setWindow).
// An ambiguous or mismatched list fails with the served ids instead of making
// up an id the server does not serve.
func (c *Client) ResolveModel(ctx context.Context) (string, error) {
	id, err := c.resolveModel(ctx)
	c.failed(err)
	return id, err
}

func (c *Client) resolveModel(ctx context.Context) (string, error) {
	if policy := c.preRequestPolicy(); policy != nil {
		if err := policy(); err != nil {
			return "", err
		}
	}
	c.mu.Lock()
	if c.model != "" && c.windowReady {
		id := c.model
		c.mu.Unlock()
		return id, nil
	}
	want := c.model
	c.mu.Unlock()

	fetchCtx, cancel := context.WithTimeout(ctx, c.probeBudget())
	defer cancel()
	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, c.baseURL+"/models", nil)
	if err != nil {
		if want != "" {
			c.setWindow(0, false)
			return want, nil
		}
		return "", fmt.Errorf("llm: build models request: %w", err)
	}
	key, aerr := c.authorize(req)
	if aerr != nil {
		if want != "" {
			c.setWindow(0, false)
			return want, nil
		}
		return "", &ProbeError{Kind: ProbeAuthFailed, Endpoint: c.baseURL, Err: aerr}
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		if want != "" {
			c.setWindow(0, true)
			return want, nil
		}
		return "", &ProbeError{Kind: probeTransportKind(fetchCtx, err), Endpoint: c.baseURL, Err: fmt.Errorf("llm: list models: %w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		herr := httpErrorKey(resp, key)
		if want != "" {
			c.setWindow(0, false)
			return want, nil
		}
		kind := ProbeHTTPError
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			kind = ProbeAuthFailed
		}
		return "", &ProbeError{Kind: kind, Status: resp.StatusCode, Endpoint: c.baseURL, Err: herr}
	}
	var body struct {
		Data []struct {
			ID          string `json:"id"`
			MaxModelLen int    `json:"max_model_len"`
			// ContextLength is what OpenRouter sends.
			ContextLength int `json:"context_length"`
			Meta          struct {
				NCtx int `json:"n_ctx"`
			} `json:"meta"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		if want != "" {
			c.setWindow(0, false)
			return want, nil
		}
		return "", fmt.Errorf("llm: decode models: %w", err)
	}
	if len(body.Data) == 0 {
		if want != "" {
			c.setWindow(0, false)
			return want, nil
		}
		return "", errors.New("llm: server advertises no models; set the model id")
	}
	served := make([]string, 0, len(body.Data))
	for _, m := range body.Data {
		if m.ID != "" {
			served = append(served, m.ID)
		}
	}
	chosen := body.Data[0]
	if want == "" {
		if len(body.Data) != 1 {
			name := c.modelName
			if name == "" {
				name = "<name>"
			}
			example := "<model-id>"
			if len(served) > 0 {
				example = served[0]
			}
			return "", fmt.Errorf("llm: server at %s serves %d models: %s; set the model id: run: /set model id %s %s", c.baseURL, len(body.Data), servedIDList(served), name, example)
		}
	} else {
		found := false
		for _, m := range body.Data {
			if m.ID == want {
				chosen = m
				found = true
				break
			}
		}
		if !found {
			return "", &NotServedError{Entry: c.modelName, Model: want, Endpoint: c.baseURL, Served: served}
		}
	}
	win := chosen.MaxModelLen
	if win <= 0 {
		win = chosen.Meta.NCtx
	}
	if win <= 0 {
		win = chosen.ContextLength
	}
	if win <= 0 {
		win = c.propsNCtx(ctx)
	}
	c.setWindow(win, false)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.model == "" {
		c.model = chosen.ID
	}
	return c.model, nil
}

// servedIDList lists the served ids for one error, capped so a provider with
// a large catalog still prints one readable line.
func servedIDList(ids []string) string {
	const maxIDs = 10
	if len(ids) == 0 {
		return "none"
	}
	if len(ids) <= maxIDs {
		return strings.Join(ids, ", ")
	}
	return strings.Join(ids[:maxIDs], ", ") + fmt.Sprintf(", +%d more", len(ids)-maxIDs)
}

func (c *Client) propsNCtx(ctx context.Context) int {
	ctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	root := strings.TrimSuffix(c.baseURL, "/v1")
	for _, u := range []string{c.baseURL + "/props", root + "/props"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		if _, err := c.authorize(req); err != nil {
			continue
		}
		resp, err := c.httpClient().Do(req)
		if err != nil {
			continue
		}
		var body struct {
			NCtx                      int `json:"n_ctx"`
			DefaultGenerationSettings struct {
				NCtx int `json:"n_ctx"`
			} `json:"default_generation_settings"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if err != nil {
			continue
		}
		if body.DefaultGenerationSettings.NCtx > 0 {
			return body.DefaultGenerationSettings.NCtx
		}
		if body.NCtx > 0 {
			return body.NCtx
		}
	}
	return 0
}

type ChatOptions struct {
	// Thinking asks the model to think. Without it the provider is told not to,
	// for this call only, where it has a way to say so.
	Thinking bool
	// ModelDecides sends no such word when Thinking is off: the model keeps its
	// own way, as a step in the middle of a piece of work does.
	ModelDecides   bool
	Temperature    float64
	TopP           float64
	MaxTokens      int
	ResponseSchema json.RawMessage
	OnProgress     func(Progress)
	// OnReasoning receives the model's reasoning text as it streams (the
	// whole text once for a non-streamed reply). It is display only (v0.8.3)
	// and never changes the call result.
	OnReasoning func(string)
	// OnRetry hears of every extra try after a call that failed on its way,
	// before the wait. What onDelta and OnReasoning got of that call is void.
	OnRetry     func(Retry)
	IdleTimeout time.Duration
	// ToolChoice is "" (auto), "required", or a function name sent as a named tool_choice.
	ToolChoice string
	// ThinkingBudget is the cap for a thinking step. Servers that accept
	// chat_template_kwargs receive it as thinking_budget. Others get it
	// added to MaxTokens.
	ThinkingBudget int
	// ReasoningRetryTokens is the smallest total cap of the try with much more
	// room after a reply that was cut off during its reasoning.
	ReasoningRetryTokens int
	// SmallSteps is for a call in the middle of long work: when its reasoning leaves
	// no room for a word, the next try is told to take one small step. Much more room
	// would only let it plan the whole work again.
	SmallSteps bool
	// moreRoom marks the try with much more room, stepTold the one that was told to
	// take a small step, and lastTry the one without thinking.
	moreRoom, stepTold, lastTry bool
	// thoughtRoom ends the answer when the thoughts alone are longer, in tokens. 0 is never.
	thoughtRoom int
	// got is filled for the trace of whole calls, and nil without it.
	got *arrived
	// Trace observes one completed model call (F9 deeper trajectory). It is
	// called once per successful completion, after the response is read; a nil
	// callback disables the measurement. It must never affect the call result.
	Trace func(CallTrace)
}

type Usage struct {
	PromptTokens     int
	CompletionTokens int
	ReasoningTokens  int
	// CachedTokens is prompt_tokens_details.cached_tokens (v0.8.3), the prompt
	// tokens the provider served from its cache. CachedReported says the
	// provider sent the field at all, so 0 hits is told apart from unknown.
	CachedTokens   int
	CachedReported bool
}

type usageJSON struct {
	PromptTokens      int                `json:"prompt_tokens"`
	CompletionTokens  int                `json:"completion_tokens"`
	ReasoningTokens   int                `json:"reasoning_tokens"`
	CompletionDetails *completionDetails `json:"completion_tokens_details"`
	PromptDetails     *promptDetails     `json:"prompt_tokens_details"`
}

type promptDetails struct {
	CachedTokens *int `json:"cached_tokens"`
}

type completionDetails struct {
	ReasoningTokens int `json:"reasoning_tokens"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type responseFormat struct {
	Type       string         `json:"type"`
	JSONSchema jsonSchemaSpec `json:"json_schema"`
}

type jsonSchemaSpec struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
	Strict bool            `json:"strict"`
}

type chatRequest struct {
	Model              string              `json:"model"`
	Messages           []Message           `json:"messages"`
	Stream             bool                `json:"stream"`
	Temperature        float64             `json:"temperature"`
	TopP               float64             `json:"top_p,omitempty"`
	MaxTokens          int                 `json:"max_tokens,omitempty"`
	ChatTemplateKwargs *chatTemplateKwargs `json:"chat_template_kwargs,omitempty"`
	Thinking           *thinkingToggle     `json:"thinking,omitempty"`
	Reasoning          *reasoningToggle    `json:"reasoning,omitempty"`
	ReasoningEffort    string              `json:"reasoning_effort,omitempty"`
	Tools              []ToolSpec          `json:"tools,omitempty"`
	ToolChoice         json.RawMessage     `json:"tool_choice,omitempty"`
	ResponseFormat     *responseFormat     `json:"response_format,omitempty"`
	StreamOptions      *streamOptions      `json:"stream_options,omitempty"`
	IDSlot             *int                `json:"id_slot,omitempty"`
	// reasoned puts the reasoning field on every answer, see reasonedMessage.
	reasoned bool
}

type completeChoice struct {
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

type completeResponse struct {
	Choices []completeChoice `json:"choices"`
	Usage   *usageJSON       `json:"usage"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type thinkingToggle struct {
	Type string `json:"type"`
}

type reasoningToggle struct {
	Enabled bool `json:"enabled"`
}

type chatTemplateKwargs struct {
	EnableThinking bool `json:"enable_thinking"`
	ThinkingBudget int  `json:"thinking_budget,omitempty"`
}

type streamDeltaTool struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string            `json:"content"`
			Reasoning        string            `json:"reasoning"`
			ReasoningContent string            `json:"reasoning_content"`
			ToolCalls        []streamDeltaTool `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usageJSON `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func usageOf(u *usageJSON) Usage {
	if u == nil {
		return Usage{}
	}
	out := Usage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens}
	if u.CompletionDetails != nil && u.CompletionDetails.ReasoningTokens > 0 {
		out.ReasoningTokens = u.CompletionDetails.ReasoningTokens
	} else if u.ReasoningTokens > 0 {
		out.ReasoningTokens = u.ReasoningTokens
	}
	if u.PromptDetails != nil && u.PromptDetails.CachedTokens != nil && *u.PromptDetails.CachedTokens >= 0 {
		out.CachedTokens = *u.PromptDetails.CachedTokens
		out.CachedReported = true
	}
	return out
}

// EstimateReasoningTokens converts a streamed reasoning length with the
// calibrated tokens-per-character ratio (chars / (1/ratio)).
func (c *Client) EstimateReasoningTokens(chars int) int {
	if c == nil {
		return 0
	}
	return estimateReasoningTokens(chars, c.TokensPerChar())
}

func estimateReasoningTokens(chars int, ratio float64) int {
	if chars <= 0 {
		return 0
	}
	if ratio <= 0 {
		ratio = defaultTokensPerChar
	}
	return int(float64(chars)*ratio + 0.5)
}

// Complete sends a streaming chat completion and returns the assembled assistant message.
func (c *Client) Complete(ctx context.Context, msgs []Message, tools []ToolSpec, opts ChatOptions) (Message, Usage, error) {
	return c.StreamTools(ctx, msgs, tools, opts, nil)
}

// Stream sends a chat completion request and invokes onDelta for each content token.
func (c *Client) Stream(ctx context.Context, msgs []Message, opts ChatOptions, onDelta func(string) error) (Usage, error) {
	_, usage, err := c.StreamTools(ctx, msgs, nil, opts, onDelta)
	return usage, err
}

// StreamTools streams content deltas and returns the full assistant message, including tool calls.
func (c *Client) StreamTools(ctx context.Context, msgs []Message, tools []ToolSpec, opts ChatOptions, onDelta func(string) error) (Message, Usage, error) {
	msg, usage, err := c.complete(ctx, msgs, tools, opts, onDelta)
	c.failed(err)
	return msg, usage, err
}

// chatPayload builds the request body, omitting temperature when the provider
// rejects it and naming the output cap with the model's field.
// payloadMessages strips the thinking text when the request does not carry
// tools: DeepSeek ignores (and other providers may reject) it there, while a
// tool request requires it back on every assistant message that has it.
func payloadMessages(msgs []Message, withTools bool) []Message {
	if withTools {
		return msgs
	}
	needs := false
	for i := range msgs {
		if msgs[i].ReasoningContent != "" {
			needs = true
			break
		}
	}
	if !needs {
		return msgs
	}
	out := make([]Message, len(msgs))
	copy(out, msgs)
	for i := range out {
		out[i].ReasoningContent = ""
	}
	return out
}

func (c *Client) chatPayload(r chatRequest) map[string]any {
	m := map[string]any{
		"model":    r.Model,
		"messages": wireMessages(r.Messages, c.ReadsPictures(), r.reasoned),
		"stream":   r.Stream,
	}
	if c.sendTemperature {
		m["temperature"] = r.Temperature
	}
	if r.TopP != 0 {
		m["top_p"] = r.TopP
	}
	if r.MaxTokens > 0 {
		m[c.tokensField()] = r.MaxTokens
	}
	if r.ChatTemplateKwargs != nil {
		m["chat_template_kwargs"] = r.ChatTemplateKwargs
	}
	if r.Thinking != nil {
		m["thinking"] = r.Thinking
	}
	if r.Reasoning != nil {
		m["reasoning"] = r.Reasoning
	}
	if r.ReasoningEffort != "" {
		m["reasoning_effort"] = r.ReasoningEffort
	}
	if len(r.Tools) > 0 {
		m["tools"] = r.Tools
	}
	if len(r.ToolChoice) > 0 {
		m["tool_choice"] = r.ToolChoice
	}
	if r.ResponseFormat != nil {
		m["response_format"] = r.ResponseFormat
	}
	if r.StreamOptions != nil {
		m["stream_options"] = r.StreamOptions
	}
	if r.IDSlot != nil {
		m["id_slot"] = *r.IDSlot
	}
	return m
}

func (c *Client) complete(ctx context.Context, msgs []Message, tools []ToolSpec, opts ChatOptions, onDelta func(string) error) (Message, Usage, error) {
	msgs = RepairToolCalls(Normalize(msgs))
	// The slots of retries that change the request. A call that failed on its way
	// is counted by tries.
	extra := 0
	// A forced tool_choice always keeps one slot for the single auto retry:
	// providers that reject tool_choice in thinking mode cost a 400 first.
	if strings.TrimSpace(opts.ToolChoice) != "" && strings.ToLower(opts.ToolChoice) != "auto" {
		extra++
	}
	if len(tools) > 0 {
		// One slot for the reasoning_effort retry with tools.
		extra++
	}
	// One slot for a short 429 retry-after.
	extra++
	var msg Message
	var usage Usage
	var err error
	tries := 0
	roomTry := 0
	asked := opts
	deadRetries := 0
	gone := offline{left: offlineWait}
	skipWait := false
	// lim is nil unless agents are enabled: then every attempt holds one slot
	// of the endpoint limiter and a 429 takes its own backoff retries. The
	// limiter asks the server for its slots, so the policy comes first: nothing
	// may reach a remote server before the user agreed.
	if policy := c.preRequestPolicy(); policy != nil && c.Concurrency() > 0 {
		if err := policy(); err != nil {
			return Message{}, Usage{}, err
		}
	}
	lim := c.limiter()
	rateRetries := 0
	// waits are this call's 429 waits; the trace of the answering attempt
	// carries them.
	var waits []RateLimitWait
	if trace := opts.Trace; trace != nil {
		opts.Trace = func(ct CallTrace) {
			if len(waits) > 0 {
				ct.RateLimits = append([]RateLimitWait(nil), waits...)
			}
			trace(ct)
		}
	}
	for attempt := 0; attempt <= extra; attempt++ {
		if attempt > 0 && !skipWait {
			if werr := pause(ctx, c.retryPause(1)); werr != nil {
				return Message{}, Usage{}, werr
			}
		}
		skipWait = false
		t0 := time.Now()
		profile, model := c.traceIdentity()
		trace.Info("provider", "call start", "profile", profile, "model", model, "host", traceHost(c.baseURL), "attempt", attempt)
		if lim != nil {
			if aerr := lim.Acquire(ctx); aerr != nil {
				return Message{}, Usage{}, aerr
			}
		}
		off := c.switchesOff(opts)
		if opts.got = nil; trace.KeepsCall(ctx) {
			opts.got = &arrived{}
		}
		began := time.Now()
		msg, usage, err = c.completeAttempt(ctx, msgs, tools, opts, onDelta)
		c.keepCall(ctx, began, attempt, msgs, tools, opts, opts.got, msg, usage, err)
		if lim != nil {
			// The slot is released before any retry wait.
			lim.Release()
			noteLimiter(lim, err)
		}
		c.observeCall(usage, time.Since(t0))
		providerLevel := trace.LevelInfo
		if err != nil {
			retryable := false
			if isDeadHostError(err) {
				retryable = deadRetries == 0
			} else {
				retryable = tries < c.retriesFor(err) || errors.Is(err, ErrReasoningTruncated) && !opts.lastTry
			}
			if retryable {
				providerLevel = trace.LevelWarn
			} else {
				providerLevel = trace.LevelError
			}
		}
		trace.Log(providerLevel, "provider", "call end", "profile", profile, "model", model, "host", traceHost(c.baseURL), "attempt", attempt,
			"ms", time.Since(t0).Milliseconds(), "tokens_prompt", usage.PromptTokens, "tokens_completion", usage.CompletionTokens,
			"error", traceErrorClass(err), "message", traceErrorMessage(err))
		if err == nil {
			c.answeredBefore().Store(true)
		} else {
			again, werr := c.waitOnline(ctx, &gone, err, opts.OnRetry)
			if werr != nil {
				return Message{}, Usage{}, werr
			}
			if again {
				attempt--
				skipWait = true
				continue
			}
			if gone.left <= 0 {
				c.observePrompt(msgs, usage)
				return Message{}, Usage{}, err
			}
		}
		if err != nil && isDeadHostError(err) {
			// A dead host (connection refused / no such host) gets at most ONE
			// immediate retry: a dead endpoint must not cost two 2s waits.
			if deadRetries >= 1 {
				c.observePrompt(msgs, usage)
				return Message{}, Usage{}, err
			}
			deadRetries++
			skipWait = true
			continue
		}
		if err != nil && lim != nil && isRateLimited(err) {
			n, _ := rateLimitSeconds(err)
			if n > 15 {
				return Message{}, Usage{}, fmt.Errorf("%w; the provider asked to retry in %ds, which is too long for this run; retry later or change the model", err, n)
			}
			if rateRetries < maxRateRetries {
				rateRetries++
				wait := c.rateBackoff(n, rateRetries)
				c.noteRateLimit(int((wait + time.Second - 1) / time.Second))
				began := time.Now()
				if werr := c.waitRateLimit(ctx, wait); werr != nil {
					return Message{}, Usage{}, werr
				}
				waits = append(waits, RateLimitWait{Attempt: rateRetries, RetryAfterS: n, WaitedMS: time.Since(began).Milliseconds()})
				// A rate-limit retry does not use one of the normal attempts.
				attempt--
				skipWait = true
				continue
			}
		}
		if err != nil && lim == nil {
			if n, ok := rateLimitSeconds(err); ok {
				if n > 15 {
					return Message{}, Usage{}, fmt.Errorf("%w; the provider asked to retry in %ds, which is too long for this run; retry later or change the model", err, n)
				}
				// Each call spends its own bounded 429 retries: nothing is
				// remembered across calls, so a later 429 in a long session
				// (or on another turn of the same runtime) waits again.
				if rateRetries < maxRateRetries {
					rateRetries++
					c.noteRateLimit(n)
					began := time.Now()
					if werr := c.waitRateLimit(ctx, time.Duration(n)*time.Second); werr != nil {
						return Message{}, Usage{}, werr
					}
					waits = append(waits, RateLimitWait{Attempt: rateRetries, RetryAfterS: n, WaitedMS: time.Since(began).Milliseconds()})
					// A rate-limit retry does not use one of the normal attempts.
					attempt--
					skipWait = true
					continue
				}
			}
		}
		if off != "" && refusesThinkingOff(err) {
			// This model cannot be told not to think. Remember it, and make the
			// same call without the word.
			c.llmPolicy().MarkAlwaysThinks(c.policyKey())
			attempt--
			skipWait = true
			continue
		}
		if off == "" && len(tools) > 0 && wantsReasoningBack(err) && c.llmPolicy().MarkWantsReasoning(c.policyKey()) {
			// An earlier answer has no reasoning. Remember to say so with an empty
			// field, and make the same call again.
			attempt--
			skipWait = true
			continue
		}
		if off == "" && !opts.lastTry && c.offStyle() != "" && wantsReasoningBack(err) {
			// The empty field is refused too, so this call goes on without thinking.
			opts.lastTry, opts.Thinking, opts.ModelDecides, opts.ThinkingBudget = true, false, false, 0
			c.llmPolicy().MarkReasons(c.policyKey())
			attempt--
			skipWait = true
			continue
		}
		if most, ok := acceptedOutput(err, c.outputTokens(msgs, tools, opts)); ok && c.llmPolicy().LowerMaxOutput(c.policyKey(), most) {
			// The provider gives less output than asked for. Remember it, and make
			// the same call with what it takes.
			attempt--
			skipWait = true
			continue
		}
		if opts.moreRoom && !opts.lastTry && refusesRoom(err) {
			if next, again, ok := c.nextAfterCut(msgs, tools, opts, err); ok {
				next.moreRoom = false
				opts, msgs = next, again
				attempt--
				skipWait = true
				continue
			}
		}
		if err != nil && isToolChoiceRejection(err) && strings.TrimSpace(opts.ToolChoice) != "" && strings.ToLower(opts.ToolChoice) != "auto" && attempt == 0 {
			// The provider rejects any tool_choice in thinking mode. Switch this
			// runtime to auto for that endpoint/model and retry once.
			c.llmPolicy().DisableForcedToolChoice(toolChoiceKey(c.baseURL, c.ModelID()))
			continue
		}
		if err != nil {
			if v, ok := reasoningEffortRejection(err); ok && len(tools) > 0 {
				if c.llmPolicy().SetReasoningFallback(toolChoiceKey(c.baseURL, c.ModelID()), v) {
					// Function tools with reasoning_effort are rejected: retry once
					// with the value the provider named and keep it for the runtime.
					c.hookMu.Lock()
					c.lastReasoningNote = v
					c.hookMu.Unlock()
					continue
				}
			}
		}
		if usage.ReasoningTokens > 0 || errors.Is(err, ErrReasoningTruncated) {
			if !opts.Thinking || !c.sendThinkKwargs {
				// A local server told to think says nothing about the default.
				c.llmPolicy().MarkReasons(c.policyKey())
			}
			if off != "" && (usage.ReasoningTokens > strayReasoning || err != nil) {
				c.llmPolicy().MarkAlwaysThinks(c.policyKey()) // it was told not to
			}
		}
		if errors.Is(err, ErrReasoningTruncated) && ctx.Err() == nil && (msg.Content == "" || onDelta == nil || opts.OnRetry != nil) {
			next, again, ok := opts, msgs, true
			if off != "" || c.switchesOff(opts) == "" {
				next, again, ok = c.nextAfterCut(msgs, tools, opts, err)
			} // else the model is now known to think, and the same call says not to
			if ok {
				if hook := c.usageObserver(); hook != nil && (usage.PromptTokens > 0 || usage.CompletionTokens > 0) {
					hook(usage)
				}
				if opts.OnRetry != nil {
					roomTry = min(roomTry+1, roomTries)
					opts.OnRetry(Retry{Attempt: roomTry, Of: roomTries, Err: err})
				}
				opts, msgs = next, again
				attempt--
				skipWait = true
				continue
			}
		}
		var cut *cutError
		if errors.As(err, &cut) {
			// No try is left: the reply counts for what it is.
			if err = cut.outcome; err == nil && cut.trace != nil {
				cut.trace()
			}
		}
		if asked.Thinking && !opts.Thinking && errors.Is(err, ErrTruncated) {
			err = nil // a thinking call hands over a cut answer
		}
		if hook := c.usageObserver(); hook != nil && (usage.PromptTokens > 0 || usage.CompletionTokens > 0) {
			hook(usage)
		}
		of := 0
		if err != nil {
			of = c.retriesFor(err)
		}
		if tries >= of || ctx.Err() != nil {
			c.observePrompt(msgs, usage)
			return msg, usage, err
		}
		tries++
		wait := c.retryPause(tries)
		if opts.OnRetry != nil {
			opts.OnRetry(Retry{Attempt: tries, Of: of, Wait: wait, Err: err})
		}
		if werr := pause(ctx, wait); werr != nil {
			return Message{}, Usage{}, werr
		}
		attempt-- // it does not use one of the other slots
		skipWait = true
	}
	c.observePrompt(msgs, usage)
	return msg, usage, err
}

// maxRateRetries is how many 429 retries one call takes while a limiter is set.
const maxRateRetries = 3

// isRateLimited reports a 429 answer, with or without a Retry-After.
func isRateLimited(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusTooManyRequests
}

// isTimeoutError reports a request that timed out: a deadline, the stream idle
// limit or a network timeout.
func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrIdleTimeout) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// noteLimiter adapts the endpoint limit to one attempt: a 429 or a timeout
// halves it, a success counts toward regrowing it.
func noteLimiter(lim *corestate.Limiter, err error) {
	switch {
	case err == nil:
		lim.Success()
	case isRateLimited(err) || isTimeoutError(err):
		lim.Shrink()
	}
}

// rateBackoff is the wait before the k-th 429 retry (k from 1): the provider's
// Retry-After when it named one, else the retry wait doubled per retry, plus a
// random jitter of up to half the base wait.
func (c *Client) rateBackoff(retryAfter, k int) time.Duration {
	base := c.retryWait
	if base <= 0 {
		base = defaultRetryWait
	}
	wait := time.Duration(retryAfter) * time.Second
	if wait <= 0 {
		wait = base << (k - 1)
	}
	jitter := c.jitter
	if jitter == nil {
		jitter = randomJitter
	}
	return wait + jitter(base/2)
}

// randomJitter returns a random duration in [0, max).
func randomJitter(max time.Duration) time.Duration {
	if max <= 0 {
		return 0
	}
	return time.Duration(rand.Int64N(int64(max)))
}

// waitRateLimit pauses for a 429 Retry-After. A test hook replaces the wait
// (it never sleeps); otherwise the wait ends early with the context's error
// when the context is cancelled.
func (c *Client) waitRateLimit(ctx context.Context, d time.Duration) error {
	if wait, _ := c.rateLimitHandlers(); wait != nil {
		wait(d)
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// isDeadHostError reports a connection that cannot work at all (refused host or
// unknown DNS name), as opposed to a temporary timeout or a 5xx.
func isDeadHostError(err error) bool {
	if err == nil {
		return false
	}
	var netErr *net.OpError
	if errors.As(err, &netErr) {
		if strings.Contains(strings.ToLower(netErr.Err.Error()), "connection refused") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") || strings.Contains(msg, "no such host")
}

// rateLimitSeconds reads the Retry-After value from the error or its message.
func rateLimitSeconds(err error) (int, bool) {
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusTooManyRequests {
		return 0, false
	}
	if he.RetryAfter > 0 {
		return he.RetryAfter, true
	}
	msg := strings.ToLower(he.Body)
	for _, pat := range []string{"retry in ", "retry after ", "try again in "} {
		if i := strings.Index(msg, pat); i >= 0 {
			rest := msg[i+len(pat):]
			var n int
			if _, scan := fmt.Sscanf(rest, "%d", &n); scan == nil && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

func toolChoiceKey(baseURL, model string) string {
	return strings.TrimRight(baseURL, "/") + "\x00" + model
}

func (c *Client) effectiveReasoningEffort(model string, hasTools bool) string {
	if hasTools {
		if v, ok := c.llmPolicy().ReasoningFallback(toolChoiceKey(c.baseURL, model)); ok {
			return v
		}
	}
	return c.reasoningEffort
}

// reasoningEffortRejection parses the provider 400 that names the value to
// use. Only HTTP 400 is handled: 401, 403 and 429 are never retried.
func reasoningEffortRejection(err error) (string, bool) {
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusBadRequest {
		return "", false
	}
	body := strings.ToLower(he.Body)
	if !strings.Contains(body, "reasoning_effort") {
		return "", false
	}
	for _, v := range []string{"none", "minimal", "low", "medium", "high"} {
		if strings.Contains(body, "'"+v+"'") || strings.Contains(body, "\""+v+"\"") || strings.Contains(body, " "+v+" ") || strings.HasSuffix(body, v) {
			return v, true
		}
	}
	return "none", true
}

// toolChoicePayload encodes the tool_choice field. "auto" (and a downgraded
// model) request nothing, so a provider that rejects tool_choice is not hit
// again. Empty keeps the historical "auto" field.
func toolChoicePayload(choice string, downgraded bool) json.RawMessage {
	switch strings.ToLower(strings.TrimSpace(choice)) {
	case "auto", "none":
		return nil
	case "required":
		if downgraded {
			return nil
		}
		return json.RawMessage(`"required"`)
	case "":
		return encodeToolChoice("")
	default:
		if downgraded {
			return nil
		}
		return encodeToolChoice(choice)
	}
}

// forcedToolChoiceOff reports whether this endpoint/model rejected a forced
// tool_choice earlier in this runtime.
func (c *Client) forcedToolChoiceOff(model string) bool {
	if c == nil || c.baseURL == "" {
		return false
	}
	return c.llmPolicy().ForcedToolChoiceOff(toolChoiceKey(c.baseURL, model))
}

// ForcedToolChoiceDisabled reports whether this endpoint/model rejected a
// forced tool_choice earlier in the process and is now on auto.
func (c *Client) ForcedToolChoiceDisabled() bool {
	return c != nil && c.forcedToolChoiceOff(c.ModelID())
}

// isToolChoiceRejection reports the provider 400 about a named or required
// tool_choice, which thinking-mode providers reject.
func isToolChoiceRejection(err error) bool {
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != http.StatusBadRequest {
		return false
	}
	body := strings.ToLower(he.Body)
	return strings.Contains(body, "tool_choice") || strings.Contains(body, "tool choice")
}

func encodeToolChoice(s string) json.RawMessage {
	switch s {
	case "", "auto":
		return json.RawMessage(`"auto"`)
	case "required":
		return json.RawMessage(`"required"`)
	default:
		b, err := json.Marshal(map[string]any{
			"type":     "function",
			"function": map[string]string{"name": s},
		})
		if err != nil {
			return json.RawMessage(`"auto"`)
		}
		return b
	}
}

func (c *Client) completeAttempt(ctx context.Context, msgs []Message, tools []ToolSpec, opts ChatOptions, onDelta func(string) error) (Message, Usage, error) {
	if policy := c.preRequestPolicy(); policy != nil {
		if err := policy(); err != nil {
			return Message{}, Usage{}, err
		}
	}
	model, err := c.resolveModel(ctx)
	if err != nil {
		return Message{}, Usage{}, err
	}
	maxTok := c.outputTokens(msgs, tools, opts)
	if opts.got != nil {
		opts.got.maxTokens = maxTok
	}
	if guard := c.spending(); guard != nil {
		done, err := guard(model, c.EstimatePromptTokens(msgs, tools), cmp.Or(maxTok, unknownOutput))
		if err != nil {
			return Message{}, Usage{}, err
		}
		defer done()
	}
	reqBody := chatRequest{
		Model:         model,
		Messages:      payloadMessages(msgs, len(tools) > 0),
		Stream:        true,
		Temperature:   opts.Temperature,
		TopP:          opts.TopP,
		MaxTokens:     maxTok,
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	if c.thinkingMode != "" {
		reqBody.Thinking = &thinkingToggle{Type: c.thinkingMode}
	}
	reqBody.ReasoningEffort = c.effectiveReasoningEffort(model, len(tools) > 0)
	if style := c.switchesOff(opts); style != "" {
		reqBody.Thinking, reqBody.ReasoningEffort = nil, ""
		switch style {
		case ThinkingOffToggle:
			reqBody.Thinking = &thinkingToggle{Type: "disabled"}
		case ThinkingOffReasoning:
			reqBody.Reasoning = &reasoningToggle{}
		case ThinkingOffEffort:
			reqBody.ReasoningEffort = "none"
		}
	} else if reqBody.reasoned = len(tools) > 0 && c.llmPolicy().WantsReasoning(c.policyKey()); opts.lastTry && reqBody.ReasoningEffort != "" && reqBody.ReasoningEffort != "none" && reqBody.ReasoningEffort != "minimal" {
		reqBody.ReasoningEffort = "low"
	}
	choice := toolChoicePayload(opts.ToolChoice, c.forcedToolChoiceOff(c.ModelID()))
	if len(tools) > 0 && choice != nil {
		reqBody.ToolChoice = choice
	}
	if c.sendThinkKwargs {
		kw := &chatTemplateKwargs{EnableThinking: opts.Thinking}
		if opts.Thinking && opts.ThinkingBudget > 0 {
			kw.ThinkingBudget = opts.ThinkingBudget
		}
		reqBody.ChatTemplateKwargs = kw
	}
	if len(tools) > 0 {
		reqBody.Tools = tools
	}
	if len(opts.ResponseSchema) > 0 {
		reqBody.ResponseFormat = &responseFormat{
			Type: "json_schema",
			JSONSchema: jsonSchemaSpec{
				Name:   "out",
				Schema: opts.ResponseSchema,
				Strict: true,
			},
		}
	}
	if slot, ok := c.idSlot(); ok {
		reqBody.IDSlot = &slot
	}
	payload, err := json.Marshal(c.chatPayload(reqBody))
	if err != nil {
		return Message{}, Usage{}, fmt.Errorf("llm: encode request: %w", err)
	}

	idle := opts.IdleTimeout
	if idle <= 0 {
		idle = c.idleTimeout
	}
	if idle <= 0 {
		idle = defaultIdleTimeout
	}
	tt := newTraceTiming(time.Now(), opts.Trace != nil)
	// emitTrace builds and delivers the measured trace of this attempt. A trace
	// must never change the call result, so an observer panic is recovered.
	emitTrace := func(msg Message, usage Usage) {
		if tt.t == nil || opts.Trace == nil {
			return
		}
		duration, first, generation, haveFirst, haveGeneration := tt.t.finish()
		defer func() { _ = recover() }()
		opts.Trace(CallTrace{
			Model:          model,
			StartedAt:      tt.t.start,
			Duration:       duration,
			FirstToken:     first,
			Generation:     generation,
			HaveFirst:      haveFirst,
			HaveGeneration: haveGeneration,
			Usage:          usage,
			ReasoningText:  msg.ReasoningContent,
			ToolCalls:      append([]ToolCall(nil), msg.ToolCalls...),
		})
	}
	reqCtx, stopIdle := context.WithCancel(ctx)
	timer := time.AfterFunc(idle, stopIdle)
	defer func() {
		timer.Stop()
		stopIdle()
	}()
	touch := func() { timer.Reset(idle) }

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return Message{}, Usage{}, fmt.Errorf("llm: build chat request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	key, err := c.authorize(req)
	if err != nil {
		return Message{}, Usage{}, err
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return Message{}, Usage{}, dropped(mapRequestError(ctx, reqCtx, err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Message{}, Usage{}, httpErrorKey(resp, key)
	}

	body := &touchReader{r: resp.Body, touch: touch}
	br := bufio.NewReader(body)
	preview, peekErr := br.Peek(5)
	if peekErr != nil && peekErr != io.EOF {
		return Message{}, Usage{}, dropped(mapRequestError(ctx, reqCtx, fmt.Errorf("llm: read stream: %w", peekErr)))
	}
	if !isSSE(preview) {
		msg, usage, err := decodeJSONCompletion(br, opts, c.TokensPerChar())
		err = mapRequestError(ctx, reqCtx, err)
		var cut *cutError
		if err == nil {
			emitTrace(msg, usage)
		} else if errors.As(err, &cut) {
			cut.trace = func() { emitTrace(msg, usage) }
		}
		return msg, usage, err
	}
	reasoningModel := reqBody.ReasoningEffort != "" && reqBody.ReasoningEffort != "none"
	opts.thoughtRoom = c.thoughtRoom(msgs, tools, opts)
	msg, usage, err := readSSE(ctx, reqCtx, br, opts, onDelta, c.TokensPerChar(), reasoningModel, tt)
	if errors.Is(err, errLongThought) {
		// The usage comes with the end, so it is estimated: the limits of the money count it.
		usage.PromptTokens = c.EstimatePromptTokens(msgs, tools)
	}
	var cut *cutError
	if err == nil {
		emitTrace(msg, usage)
	} else if errors.As(err, &cut) {
		cut.trace = func() { emitTrace(msg, usage) }
	}
	return msg, usage, err
}

func isSSE(preview []byte) bool {
	p := bytes.TrimSpace(preview)
	// A line that starts with a colon is a comment, sent to keep the connection open.
	return bytes.HasPrefix(p, []byte("data")) || bytes.HasPrefix(p, []byte(":"))
}

func decodeJSONCompletion(r io.Reader, opts ChatOptions, ratio float64) (Message, Usage, error) {
	data, err := io.ReadAll(io.LimitReader(r, 8<<20))
	if err != nil {
		return Message{}, Usage{}, dropped(fmt.Errorf("llm: decode completion: %w", err))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Message{}, Usage{}, &DroppedError{Err: errNoEnd}
	}
	var body completeResponse
	if err := json.Unmarshal(data, &body); err != nil {
		return Message{}, Usage{}, fmt.Errorf("llm: decode completion: %w", err)
	}
	if body.Error != nil {
		return Message{}, Usage{}, fmt.Errorf("llm: server error: %s", withoutPictures(body.Error.Message))
	}
	if len(body.Choices) == 0 {
		return Message{}, Usage{}, errors.New("llm: no choices")
	}
	msg := body.Choices[0].Message
	if opts.got != nil {
		opts.got.finish = body.Choices[0].FinishReason
	}
	msg.Role, msg.Pictures = RoleAssistant, nil
	usage := usageOf(body.Usage)
	// Reasoning is trace-only: it counts in think tokens and never becomes the
	// answer, which keeps a DeepSeek reasoning_content reply readable.
	if chars := reasoningContentChars(data); chars > 0 && usage.ReasoningTokens == 0 {
		usage.ReasoningTokens = estimateReasoningTokens(chars, ratio)
	}
	if opts.OnReasoning != nil {
		if text := reasoningContentText(data); text != "" {
			opts.OnReasoning(text)
		}
	}
	if opts.OnProgress != nil {
		opts.OnProgress(Progress{
			ReasoningTokens: usage.ReasoningTokens,
			ContentTokens:   len(msg.Content) / 4,
		})
	}
	return msg, usage, cutByReasoning(body.Choices[0].FinishReason, msg, usage, false, opts.Thinking, ratio)
}

// reasoningContentChars returns the reasoning characters of a non-streamed
// completion. DeepSeek uses reasoning_content; some servers use reasoning.
func reasoningContentChars(data []byte) int {
	return len(reasoningContentText(data))
}

// reasoningContentText returns the reasoning text of a non-streamed completion.
func reasoningContentText(data []byte) string {
	var body struct {
		Choices []struct {
			Message struct {
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &body); err != nil || len(body.Choices) == 0 {
		return ""
	}
	return body.Choices[0].Message.ReasoningContent + body.Choices[0].Message.Reasoning
}

func readSSE(parent, reqCtx context.Context, r io.Reader, opts ChatOptions, onDelta func(string) error, ratio float64, reasoningModel bool, tt traceTiming) (Message, Usage, error) {
	acc := newAccum()
	if opts.got != nil {
		opts.got.acc = acc
	}
	prog := newProgress(opts.OnProgress)
	defer prog.flush()

	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	ended := false // the stream said that the answer is complete
	for sc.Scan() {
		data, ok := bytes.CutPrefix(sc.Bytes(), []byte("data:"))
		if !ok {
			continue
		}
		data = bytes.TrimSpace(data)
		if bytes.Equal(data, []byte("[DONE]")) {
			ended = true
			break
		}
		var chunk streamChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			if !sc.Scan() {
				break // the connection ended inside this line
			}
			return Message{}, Usage{}, fmt.Errorf("llm: decode chunk: %w", err)
		}
		if chunk.Error != nil {
			return Message{}, Usage{}, fmt.Errorf("llm: server error: %s", withoutPictures(chunk.Error.Message))
		}
		if chunk.Usage != nil {
			acc.usage = usageOf(chunk.Usage)
		}
		for _, choice := range chunk.Choices {
			acc.saw = true
			if choice.FinishReason != "" {
				acc.finish = choice.FinishReason
			}
			d := choice.Delta
			if d.Content != "" || d.Reasoning != "" || d.ReasoningContent != "" || len(d.ToolCalls) > 0 {
				tt.token(time.Now())
			}
			if d.Content != "" {
				acc.content.WriteString(d.Content)
				prog.add(0, len(d.Content))
				if onDelta != nil {
					if err := onDelta(d.Content); err != nil {
						return Message{}, Usage{}, err
					}
				}
			}
			reason := d.Reasoning + d.ReasoningContent
			if reason != "" {
				acc.reasoning.WriteString(reason)
				acc.reasonChars += len(reason)
				prog.add(len(reason), 0)
				if opts.OnReasoning != nil {
					opts.OnReasoning(reason)
				}
			}
			for _, tc := range d.ToolCalls {
				acc.addTool(tc)
				if tc.Function.Arguments != "" {
					prog.add(0, len(tc.Function.Arguments))
				}
			}
		}
		if opts.thoughtRoom > 0 && acc.finish == "" && acc.content.Len() == 0 && len(acc.calls) == 0 {
			if thought := estimateReasoningTokens(acc.reasonChars, ratio); thought > opts.thoughtRoom {
				msg, _ := acc.message()
				return msg, Usage{CompletionTokens: thought, ReasoningTokens: thought}, errLongThought
			}
		}
	}
	// After the finish reason only the usage is missing.
	if !ended && acc.finish == "" {
		if err := sc.Err(); err != nil {
			return Message{}, Usage{}, dropped(mapRequestError(parent, reqCtx, fmt.Errorf("llm: read stream: %w", err)))
		}
		return Message{}, Usage{}, &DroppedError{Err: errNoEnd}
	}
	msg, err := acc.message()
	if acc.usage.ReasoningTokens == 0 && acc.reasonChars > 0 {
		acc.usage.ReasoningTokens = estimateReasoningTokens(acc.reasonChars, ratio)
	}
	if err != nil {
		return msg, acc.usage, err
	}
	if err := cutByReasoning(acc.finish, msg, acc.usage, reasoningModel, opts.Thinking, ratio); err != nil {
		return msg, acc.usage, err
	}
	if acc.finish == "length" && !opts.Thinking {
		return msg, acc.usage, ErrTruncated
	}
	if !acc.saw && msg.Content == "" && len(msg.ToolCalls) == 0 {
		return Message{}, acc.usage, errors.New("llm: no choices")
	}
	return msg, acc.usage, nil
}

type accum struct {
	content     strings.Builder
	reasoning   strings.Builder
	calls       map[int]*ToolCall
	finish      string
	usage       Usage
	saw         bool
	reasonChars int
}

func newAccum() *accum {
	return &accum{calls: make(map[int]*ToolCall)}
}

func (a *accum) addTool(d streamDeltaTool) {
	tc, ok := a.calls[d.Index]
	if !ok {
		tc = &ToolCall{Type: "function"}
		a.calls[d.Index] = tc
	}
	if d.ID != "" {
		tc.ID = d.ID
	}
	if d.Type != "" {
		tc.Type = d.Type
	}
	if d.Function.Name != "" {
		tc.Function.Name = d.Function.Name
	}
	if d.Function.Arguments != "" {
		tc.Function.Arguments += d.Function.Arguments
	}
}

func (a *accum) message() (Message, error) {
	msg := Message{Role: RoleAssistant, Content: a.content.String(), ReasoningContent: a.reasoning.String()}
	if len(a.calls) == 0 {
		return msg, nil
	}
	max := 0
	for i := range a.calls {
		if i > max {
			max = i
		}
	}
	for i := 0; i <= max; i++ {
		tc, ok := a.calls[i]
		if !ok {
			continue
		}
		_ = json.Valid([]byte(tc.Function.Arguments))
		msg.ToolCalls = append(msg.ToolCalls, *tc)
	}
	return msg, nil
}

type progressPub struct {
	fn           func(Progress)
	reasonChars  int
	contentChars int
	last         time.Time
	pending      bool
}

func newProgress(fn func(Progress)) *progressPub {
	return &progressPub{fn: fn}
}

func (p *progressPub) add(reason, content int) {
	p.reasonChars += reason
	p.contentChars += content
	if p.fn == nil {
		return
	}
	now := time.Now()
	if !p.last.IsZero() && now.Sub(p.last) < progressPeriod {
		p.pending = true
		return
	}
	p.emit()
}

func (p *progressPub) emit() {
	p.fn(Progress{ReasoningTokens: p.reasonChars / 4, ContentTokens: p.contentChars / 4})
	p.last = time.Now()
	p.pending = false
}

func (p *progressPub) flush() {
	if p.pending && p.fn != nil {
		p.emit()
	}
}

type touchReader struct {
	r     io.Reader
	touch func()
}

func (t *touchReader) Read(p []byte) (int, error) {
	n, err := t.r.Read(p)
	if n > 0 {
		t.touch()
	}
	return n, err
}

func mapRequestError(parent, reqCtx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if parent.Err() != nil {
		return parent.Err()
	}
	if reqCtx.Err() != nil {
		return ErrIdleTimeout
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ErrIdleTimeout
	}
	if _, ok := err.(*HTTPError); ok {
		return err
	}
	if strings.HasPrefix(err.Error(), "llm:") {
		return err
	}
	return fmt.Errorf("llm: chat: %w", err)
}

func httpError(resp *http.Response) error {
	return httpErrorKey(resp, "")
}

// httpErrorKey masks the bearer key if a server echoes it in the body.
func httpErrorKey(resp *http.Response, key string) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := string(b)
	if key != "" {
		body = strings.ReplaceAll(body, "Bearer "+key, "Bearer [REDACTED]")
		body = strings.ReplaceAll(body, key, "[REDACTED]")
	}
	he := &HTTPError{Status: resp.StatusCode, Body: withoutPictures(body)}
	if v := strings.TrimSpace(resp.Header.Get("Retry-After")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			he.RetryAfter = n
		} else if at, perr := http.ParseTime(v); perr == nil {
			// An HTTP-date: the whole seconds until then, rounded up.
			if d := time.Until(at); d > 0 {
				he.RetryAfter = int((d + time.Second - 1) / time.Second)
			}
		}
	}
	return he
}

func (c *Client) maxParallelValue() int {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.maxParallel
}
