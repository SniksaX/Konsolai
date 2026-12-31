package turn

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/design"
	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/sysctx"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// ExitDoneWithWarnings is the exit code of a turn that stopped (stall rule or
// step limit) after its most recent check passed: the work is likely done, but
// the model never called finish. A turn that stopped early and whose changes the
// user kept ends with it too.
const ExitDoneWithWarnings = 7

type ThinkMode int

const (
	ThinkAuto ThinkMode = iota
	ThinkAlways
	ThinkNever
)

func ParseThinkMode(s string) (ThinkMode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on":
		return ThinkAlways, true
	case "off":
		return ThinkNever, true
	case "auto", "":
		return ThinkAuto, true
	default:
		return ThinkAuto, false
	}
}

type Runner struct {
	lastReason string
	// lastOutcome is Result.Outcome of the running turn.
	lastOutcome string
	// lastStart is Result.Start of the running turn.
	lastStart *tools.StartCommand
	// useModel is Result.UseModel of the running turn.
	useModel *UseModel
	// waited is the decision of the last turn when it waits for the user's yes.
	waited *intent.Decision
	// goOn is Result.GoOn of the running turn.
	goOn bool
	// windowSaid is the last session that sayWindowGuess spoke to.
	windowSaid string
	Profile    config.Profile
	// Config is the process config service. When set, every turn starts from
	// its immutable Snapshot(), so a file change during a turn cannot alter the
	// profile that turn is using.
	Config *configsvc.Service
	// ProfileSet says that the entry took Profile from Config for this turn and
	// built the clients from it, so the turn keeps it.
	ProfileSet bool
	// MainAnswers lets only the main model write answers. The fast one still
	// decides how to handle a message. The page sets it: its message box names
	// the model that answers.
	MainAnswers bool
	// NextProject is the project that the next new session goes into, or 0.
	NextProject int64
	// AskRemote asks before something of a session that runs on this machine
	// goes to a remote model. Nil uses the question about the host.
	AskRemote        func(ctx context.Context, q interaction.Question) (interaction.Answer, error)
	Client           *llm.Client
	FastClient       *llm.Client
	ThinkMode        ThinkMode
	RouterSource     string
	RouterModel      string
	Serving          agent.Model
	Mem              *memory.Guard
	Out              io.Writer
	Err              io.Writer
	OpenConfirm      func(yes bool) (agent.Confirmer, func(), error)
	Copy             func(ctx context.Context, text string) (backend string, err error)
	Version          string
	LastPromptTokens int
	LastWindow       int
	SlashHelp        string
	Ingest           *rag.Ingester
	Embed            *embed.Client
	MCPRuntime       *MCPRuntime
	// MCPPrivateConfirm asks before a remote main model sees a private MCP
	// server: once per chat, in a terminal once per process. Nil refuses by default; --yes skips the prompt.
	MCPPrivateConfirm func(server string) (bool, error)
	// AllowRemote is the entry's process-scoped --allow-remote consent: a
	// non-interactive run may send prompts to a remote main model without the
	// confirmation prompt. privacy.allow_remote, the role rules, the token cap
	// and an earlier explicit answer still win, and a TTY still asks.
	AllowRemote bool
	// AlsoAsks is an interactor beside the confirmer whose questions belong to a
	// turn too, or nil.
	AlsoAsks interaction.Watched
	// asked stores the questions of the running turn.
	asked *questionLog
	// Runtime is the core state this runner shares with its clients and the
	// MCP runtime. The entry creates one per process and passes it down; nil
	// keeps the historical package-level behaviour for tests that do not wire it.
	Runtime *corestate.Runtime
	// Sink is the typed frontend stream; the entry supplies it. Nil keeps the
	// legacy writer path for tests that have not wired a sink yet.
	Sink event.Sink
	// scoutBoard is the current turn's non-blocking agent task board (group
	// 4); nil while agents are disabled.
	scoutBoard *scout.Board
	// agentsActive says that the running turn has scouts, or can get them.
	agentsActive bool
	// Tools overrides the tool registry for an embedder or a test. Nil builds
	// the default registry from the profile, so production behavior is
	// unchanged.
	Tools *tools.Registry
	// Sandbox runs the model's shell commands. The entry creates one per
	// process. Nil runs them on the host, as tests of the host path need it.
	Sandbox sandbox.Engine
	// Apps keeps the apps of this process. The entry creates and closes it. nil
	// offers no start_app, as in a one-shot run.
	Apps *apps.Manager
	// ToolBusy and ToolQuiet are the frontend's tool progress hooks. Nil
	// draws nothing, so the core never imports the terminal adapter.
	ToolBusy  tools.Busy
	ToolQuiet tools.Quiet
	// runMu serializes turns on this runner; the fields below up to statMu
	// belong to the running turn.
	runMu sync.Mutex
	// shellMu guards shellOut: the REPL's /output reads it between turns.
	shellMu       sync.Mutex
	shellOut      []string
	lastCode      int
	lastIntent    intent.Intent
	lastLang      string
	lastEffort    intent.Effort
	lastTask      intent.Task
	lastUser      string
	lastAssistant string
	lastPromise   bool
	lastEscalate  intent.Intent
	answerCut     bool
	// lastChat is the last session that was a chat.
	lastChat string
	// stoppedPlan holds the arguments of the plan at which the user stopped the
	// last turn, and stoppedRequest what he had asked for.
	stoppedPlan    string
	stoppedRequest string
	escalated      bool
	RebindNext     bool
	remoteYes      bool
	// session is the running turn's session as far as the remote gate knows it.
	session remoteSession
	// ranLocal says that a turn without a stored session ran on a local model.
	ranLocal    bool
	statMu      sync.Mutex
	statOn      bool
	statIntent  string
	statSession string
	// trace is the deeper-trajectory recorder of the running turn (F9). Nil
	// records nothing; it is created after the session id is known. It is
	// read from the store hooks and client callbacks, hence atomic.
	trace atomic.Pointer[trajectoryTrace]
	// scoutMu guards the current turn's scouts and the last turn's results
	// (v0.8): the web stop route and /agents read them from other goroutines.
	scoutMu   sync.Mutex
	scoutTurn *scout.Turn
	scoutLast []scout.Result
	// teamAsk lets one question about a private server of a team stand at a time.
	teamAsk sync.Mutex
	// scoutIssued counts the scout names each session used in this runner, for
	// a session whose runs are not stored; scoutSession is the running turn's.
	scoutIssued  map[string]int
	scoutSession string
	// scoutNames holds each session's agent names (v0.9.0), in memory only.
	scoutNames map[string]*scout.AgentNames
	// sessionEffort is the /set effort preset (v0.9.0), in memory; "" is
	// medium. effort is the running turn's preset, for the status line.
	effortMu      sync.Mutex
	sessionEffort string
	nextEffort    string
	effort        string
}

type Request struct {
	Text   string
	Stdin  string
	Intent string
	// Model names the configured main-role model one frontend picked for this
	// turn. Empty keeps the profile's configured main role. The frontend owns
	// building the matching client (see turn.Runner.Client); the core only uses
	// the name for attribution and the remote gate.
	Model string
	// Effort is this turn's effort preset (v0.9.0): low, medium or max.
	// Empty uses the session's (/set effort), else medium.
	Effort string
	// SubAgents is this turn's agents.mode: auto, on or off. Empty uses the
	// config.
	SubAgents string
	// RouterEffort overrides the router's reasoning effort (none, low or
	// high) for this turn; /explain asks for high.
	RouterEffort string
	Yes          bool
	// Attended says a user is there although Yes is set, as after /yes in the
	// REPL. The questions that Yes never answers are then asked, not refused.
	Attended bool
	Trace    bool
	Plain    bool
	// NoBadge suppresses the intent/status badge. A frontend whose stdout is
	// not a TTY sets it so a pipe/redirect sees plain text only (B2).
	NoBadge       bool
	New           bool
	ResumeSession string
	// SessionID pins the turn to a session the frontend already created or
	// validated (the local web UI). Unlike ResumeSession it needs no recent
	// candidate: a new empty session keeps its id, and no other session is
	// resumed by cwd or idle time.
	SessionID string
	// UpdateRouting makes the turn write the routed intent, the serving model
	// and the project onto a session row the frontend pre-created before the
	// routing decision (the local web UI).
	UpdateRouting bool
	// FullHistory marks a frontend that supplies the complete conversation for
	// each turn (the local web UI): the turn never pastes a previous exchange
	// into the request, never routes from the previous turn's context and never
	// falls back to the local last-session file. A new session therefore starts
	// empty, and a continued one sees only its own stored messages.
	FullHistory bool
	// ReuseUserMessage marks a regenerated turn: the stored conversation already
	// ends with the user message being re-run, so the turn must not append a
	// second user row. The model prompt still carries that message once; only
	// the recorder write is suppressed.
	ReuseUserMessage bool
	KeepOpen         bool
	Cwd              string
	// Kind is store.KindCode or store.KindChat. Empty is what the session is,
	// and code without one. A chat never uses Cwd.
	Kind string
	// AfterStop lets a try-first turn go on after a stop by the user: it still
	// asks about the work so far. It returns a new context for the rest of the
	// turn, or false when nobody can or should be asked, as at the end of the
	// process. atQuestion says that the question about all changes was open. nil
	// ends a stopped turn at once. With it, work that the user does not keep can
	// come back, see HasHeld.
	AfterStop func(atQuestion bool) (context.Context, bool)
	// BringBack opens the question about such work of the session again. The
	// request has no text, and the model is not called for it.
	BringBack bool
	// StartApp asks about the start command of the session's last turn and starts
	// the app. The request has no text, and the model is not called for it.
	StartApp bool
	// StartAgain is with StartApp the id of an app that ended: that one is asked
	// about instead.
	StartAgain string
	// StartDev is with StartApp the id of an app whose dev version is asked about
	// instead.
	StartDev string
	// Team lets a team do the work instead of one agent, or is nil.
	Team *TeamRun
	// General lets the general lead of a project answer, in a chat, or is nil.
	General *GeneralRun
	// Pictures belong to the message. With ReuseUserMessage they may come
	// without their bytes.
	Pictures []llm.Picture
	held     *heldTurn
	// shared is the project of the session, or nil.
	shared *sharedTurn
	plan   planBefore
	// waits says that the message wants a yes before any code is written.
	waits bool
	// pick is the block of the picked element, which Run takes off Text.
	pick   string
	picked *design.Picked
}

type Result struct {
	SessionID string
	Intent    string
	ExitCode  int
	// Reason is the specific, sanitized turn-end reason (checks failed, step
	// limit, model stopped without finishing); empty for a clean turn.
	Reason string
	// Outcome says what became of the changes of a try-first turn: kept,
	// dropped, stopped or no changes.
	Outcome string
	// Start is how the user can start the app of this turn, or nil.
	Start *tools.StartCommand
	// UseModel is set when the turn failed because the saved model id is not on
	// the server and one other is.
	UseModel *UseModel
	// GoOn is set when the turn failed because of the connection to the model, or
	// because the model only thought:
	// the work so far stays, and the same work can go on.
	GoOn         bool
	Answer       string
	PromptTokens int
	Window       int
}

type ResumeCandidate struct {
	ID       string
	Title    string
	LastUser string
	Age      time.Duration
	Messages []llm.Message
}

func (r *Runner) out() io.Writer {
	if r.Out != nil {
		return r.Out
	}
	return io.Discard
}

func (r *Runner) errw() io.Writer {
	if r.Err != nil {
		return r.Err
	}
	return io.Discard
}

// setRateLimitNotice prints the single 429 wait line on the turn's stderr.
func (r *Runner) setRateLimitNotice(c *llm.Client) {
	if c == nil {
		return
	}
	c.SetRateLimitHandlers(nil, func(n int) {
		fmt.Fprintf(r.errw(), "rate limited, retrying in %ds\n", n)
	})
}

func (r *Runner) client() *llm.Client {
	if r.Client == nil {
		c := llm.New(r.Profile.MainEndpoint(), r.Profile.MainModelID())
		applyModelOptions(c, r.Profile, r.Profile.Roles.Main)
		c.SetIdleTimeout(time.Duration(r.Profile.LLM.IdleTimeoutSeconds) * time.Second)
		c.SetThinkKwargs(r.Profile.MainThinking())
		if n := r.Profile.Main().Context; n > 0 {
			c.PinContext(n)
		}
		c.SetRetry(r.Profile.LLM.Retries, time.Duration(r.Profile.LLM.RetryWaitMS)*time.Millisecond)
		r.setRateLimitNotice(c)
		r.limitSpending(c, r.Profile.Roles.Main)
		r.Client = c
	}
	r.Client.SetRuntime(r.Runtime)
	// The endpoint limiter and shared transport run only while the turn has
	// agents (decision Q5); 0 keeps the v0.7.5 request path.
	r.Client.SetConcurrency(r.agentsConcurrency())
	r.Client.SetMaxParallel(r.endpointParallel())
	r.Client.SetStickySlots(r.Profile.StickySlotsMode())
	r.applyRemote(r.Client, "main", r.Profile.Roles.Main)
	r.attachStats(r.Client)
	return r.Client
}

func (r *Runner) fastClient() *llm.Client {
	if r.declinedFast() {
		return nil
	}
	if r.FastClient != nil {
		r.attachStats(r.FastClient)
		return r.FastClient
	}
	if !r.Profile.FastOn() {
		return nil
	}
	ep := r.Profile.FastEndpoint()
	if ep == "" {
		return nil
	}
	c := llm.NewFast(ep, r.Profile.FastModelID())
	applyModelOptions(c, r.Profile, r.Profile.Roles.Fast)
	c.SetIdleTimeout(time.Duration(r.Profile.LLM.IdleTimeoutSeconds) * time.Second)
	c.SetThinkKwargs(r.Profile.FastThinking())
	if fm, ok := r.Profile.FastModel(); ok && fm.Context > 0 {
		c.PinContext(fm.Context)
	}
	c.SetRetry(r.Profile.LLM.Retries, time.Duration(r.Profile.LLM.RetryWaitMS)*time.Millisecond)
	r.setRateLimitNotice(c)
	r.limitSpending(c, r.Profile.Roles.Fast)
	r.FastClient = c
	c.SetRuntime(r.Runtime)
	r.applyRemote(c, "fast", r.Profile.Roles.Fast)
	r.attachStats(c)
	return c
}

// setLiveOptions gives a client the options of one model that /set can change
// between turns.
func setLiveOptions(c *llm.Client, prof config.Profile, name string) {
	c.SetReasoningHeadroom(prof.ThinkingMaxTokens(), prof.ReasoningHeadroomFor(name) > 0)
	c.SetThinkingOff(prof.Models[name].ThinkingOff())
	c.SetVision(prof.ReadsPictures(name))
}

// applyModelOptions copies one model's auth and request quirks onto a client.
func applyModelOptions(c *llm.Client, prof config.Profile, name string) {
	if c == nil {
		return
	}
	setLiveOptions(c, prof, name)
	m, ok := prof.Models[name]
	if !ok {
		return
	}
	c.SetAPIKey(prof.APIKeyResolver(name))
	c.SetModelName(name)
	c.SetProviderWindow(m.ProviderWindow())
	c.SetMaxTokensField(m.TokensField())
	c.SetSendTemperature(m.SendsTemperature())
	c.SetRemoteProbeTimeout(prof.RemoteProbeTimeout())
	c.SetThinkingMode(m.ChatThinking())
	c.SetReasoningEffort(m.ChatReasoningEffort())
}

func (r *Runner) routerClient(ctx context.Context) *llm.Client {
	if fc := r.fastClient(); fc != nil && fc.Reachable(ctx) {
		r.RouterSource = "fast"
		return fc
	}
	r.RouterSource = "main"
	return r.client()
}

func (r *Runner) mem() *memory.Guard {
	if r.Mem != nil {
		return r.Mem
	}
	return memory.NewGuard(nil, nil)
}

func (r *Runner) confirm(ctx context.Context, yes bool) (agent.Confirmer, func(), error) {
	if r.OpenConfirm == nil {
		return nil, func() {}, fmt.Errorf("turn: no confirmation prompt configured")
	}
	conf, closeConf, err := r.OpenConfirm(yes)
	if err != nil {
		return nil, func() {}, err
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			if c, ok := conf.(interface{ Cancel() }); ok {
				c.Cancel()
			}
		case <-stop:
		}
	}()
	unwatch := r.watchQuestions(ctx, conf)
	return conf, func() { close(stop); unwatch(); closeConf() }, nil
}

var thinkPrefixes = []string{"think hard", "réfléchis bien"}

func StripThinkPrefix(s string) (string, bool) {
	t := strings.TrimSpace(s)
	lower := strings.ToLower(t)
	for _, p := range thinkPrefixes {
		if strings.HasPrefix(lower, p) {
			rest := strings.TrimSpace(t[len(p):])
			rest = strings.TrimLeft(rest, ",:;- ")
			if rest == "" {
				return s, true
			}
			return rest, true
		}
	}
	return s, false
}

func answerThink(dec *intent.Decision, policy string, mode ThinkMode) bool {
	if mode == ThinkNever {
		return false
	}
	if mode == ThinkAlways {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "on":
		return true
	case "off":
		return false
	default:
		return dec != nil && dec.EffectiveEffort() == intent.EffortHigh
	}
}

func policyFor(dec intent.Decision, prof config.Profile, mode ThinkMode) agent.ThinkingPolicy {
	if mode == ThinkAlways {
		return agent.ThinkOn
	}
	if mode == ThinkNever {
		return agent.ThinkOff
	}
	switch dec.Intent {
	case intent.Build:
		return parseThink(prof.BuildThink(), agent.ThinkPlanStep)
	case intent.Act:
		return parseThink(prof.ActThinking(), agent.ThinkPlanStep)
	case intent.Lookup:
		return parseThink(prof.LookupThinking(), agent.ThinkLookup)
	default:
		if answerThink(&dec, prof.AnswerThinking(), ThinkAuto) {
			return agent.ThinkOn
		}
		return agent.ThinkOff
	}
}

func parseThink(policy string, fallback agent.ThinkingPolicy) agent.ThinkingPolicy {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "on":
		return agent.ThinkOn
	case "off":
		return agent.ThinkOff
	case "until_plan":
		return agent.ThinkUntilPlan
	case "plan_step":
		return agent.ThinkPlanStep
	case "auto", "":
		return fallback
	default:
		return agent.ParseBuildThinking(policy)
	}
}

func ThinkingFor(dec intent.Decision, buildThinking string, mode ThinkMode) agent.ThinkingPolicy {
	if mode == ThinkAlways {
		return agent.ThinkOn
	}
	if mode == ThinkNever {
		return agent.ThinkOff
	}
	switch dec.Intent {
	case intent.Build, intent.Act:
		return agent.ParseBuildThinking(buildThinking)
	case intent.Lookup:
		return agent.ThinkLookup
	case intent.Answer:
		if dec.EffectiveEffort() == intent.EffortHigh {
			return agent.ThinkOn
		}
		return agent.ThinkOff
	default:
		if dec.Reasoning {
			return agent.ThinkOn
		}
		return agent.ThinkOff
	}
}

const (
	maxShellKept  = 5
	maxShellBytes = 256 * 1024
)

func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func (r *Runner) RememberShell(output string) {
	if r == nil {
		return
	}
	output = clipBytes(output, maxShellBytes)
	r.shellMu.Lock()
	defer r.shellMu.Unlock()
	r.shellOut = append(r.shellOut, output)
	if len(r.shellOut) > maxShellKept {
		r.shellOut = append([]string(nil), r.shellOut[len(r.shellOut)-maxShellKept:]...)
	}
}

func (r *Runner) ShellOutput(n int) (string, bool) {
	if r == nil {
		return "", false
	}
	r.shellMu.Lock()
	defer r.shellMu.Unlock()
	if n < 0 || n >= len(r.shellOut) {
		return "", false
	}
	return r.shellOut[len(r.shellOut)-1-n], true
}

// applyRemotePolicy gates a remote client and feeds its usage into the cap. It is
// the consent-less historical seam; the turn entry uses
// applyRemotePolicyConsent so its --allow-remote option reaches the gate.
func applyRemotePolicy(c *llm.Client, prof config.Profile, role, name string, yes bool, rt *corestate.Runtime) {
	applyRemotePolicyConsent(c, prof, role, name, yes, false, rt)
}

// applyRemotePolicyConsent is applyRemotePolicy plus the entry's process-scoped
// --allow-remote consent (G2(a)).
func applyRemotePolicyConsent(c *llm.Client, prof config.Profile, role, name string, yes, allowRemote bool, rt *corestate.Runtime) {
	if c == nil {
		return
	}
	m, ok := prof.Models[name]
	if !ok || !m.Remote() {
		return
	}
	if !prof.Privacy.AllowRemote {
		host := config.URLHost(m.Endpoint)
		c.SetPolicy(func() error {
			return config.NewRemoteRefusal("config: privacy.allow_remote is false; model %q is remote (%s) and cannot be used", name, host)
		})
		return
	}
	if !prof.RemoteRoleAllowed(role) {
		host := config.URLHost(m.Endpoint)
		c.SetPolicy(func() error {
			return config.NewRemoteRefusal("config: privacy.remote_roles does not allow role %q to use remote model %q (%s)", role, name, host)
		})
		return
	}
	if strings.TrimSpace(m.Model) == "" {
		// A remote model needs an explicit id: the confirmation prompt is
		// pointless when the turn would fail right after it, because a remote
		// probe cannot pick the id for the user.
		c.SetPolicy(func() error { return remoteModelIDError(name) })
		return
	}
	c.SetPolicy(prof.RemoteCallPolicyConsent(role, name, yes, allowRemote))
	c.SetUsageHook(func(u llm.Usage) {
		n := u.PromptTokens + u.CompletionTokens
		if rt != nil {
			rt.Remote().NoteTokens(n)
			return
		}
		config.NoteRemoteUsage(n)
	})
}

// remoteModelIDError is the actionable failure for a remote model with no id.
func remoteModelIDError(name string) error {
	return fmt.Errorf("llm: remote model %q has no model id; run: /set model id %s <model-id>", name, name)
}

// turnPricing is the serving model's cost inputs. mainServed is false when a
// fast answer carried the turn.
func (r *Runner) turnPricing(mainServed bool) agent.Pricing {
	name := strings.TrimSpace(r.Profile.Roles.Main)
	if !mainServed {
		name = strings.TrimSpace(r.Profile.Roles.Fast)
	}
	m, ok := r.Profile.Models[name]
	if !ok || !m.Remote() {
		return agent.Pricing{}
	}
	return ModelPricing(m)
}

// ModelPricing is the location and the prices of one configured model.
func ModelPricing(m config.Model) event.Pricing {
	return event.Pricing{Remote: m.Remote(), PriceIn: m.PriceIn, PriceOut: m.PriceOut, PriceCached: m.PriceCached}
}

// modelFacts describes the configured models and the role answering this call.
// It is the single source of the identity block in every system context.
func (r *Runner) modelFacts(role string) sysctx.ModelFacts {
	c := r.Profile
	mainName := strings.TrimSpace(c.Roles.Main)
	if mainName == "" {
		mainName = "default"
	}
	facts := sysctx.ModelFacts{
		MainName:   mainName,
		MainID:     c.MainModelID(),
		MainHost:   EndpointHost(c.MainEndpoint()),
		MainRemote: c.ModelRemote(mainName),
		Role:       role,
	}
	if c.FastOn() {
		fastName := strings.TrimSpace(c.Roles.Fast)
		facts.FastName = fastName
		facts.FastID = c.FastModelID()
		facts.FastHost = EndpointHost(c.FastEndpoint())
		facts.FastRemote = c.ModelRemote(fastName)
		facts.HasFast = true
	}
	return facts
}

// servingModel is the attribution of one call: the configured model name, the
// id the client resolved (else its configured id), the role, and its locality.
// role is main, fast, or local for an answer built from the configured facts.
func (r *Runner) servingModel(ctx context.Context, client *llm.Client, role string) agent.Model {
	c := r.Profile
	name := strings.TrimSpace(c.Roles.Main)
	switch role {
	case "fast":
		name = strings.TrimSpace(c.Roles.Fast)
	case "local":
		return agent.Model{Name: "facts", Role: "local"}
	}
	if name == "" {
		name = "default"
	}
	id := ""
	// Never probe a remote host just to label a call: the attribution must not
	// trigger the confirmation or a request. Use the configured id.
	remote := c.ModelRemote(name)
	if client != nil {
		if !remote {
			if got, err := client.ResolveModel(ctx); err == nil {
				id = got
			}
		}
		if id == "" {
			id = client.ModelID()
		}
	}
	if id == "" {
		if m, ok := c.Models[name]; ok {
			id = m.Model
		}
	}
	return agent.Model{Name: name, ID: id, Role: role, Remote: c.ModelRemote(name)}
}
