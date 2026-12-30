package config

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/trace"
)

// Agents configures read-only scout agents (v0.8), which users know as
// sub-agents. A turn without them has no scout tool and no endpoint limiter, so
// it behaves exactly as in v0.7.5.
type Agents struct {
	Mode        string `yaml:"mode"`
	modeSet     bool   // Mode is from agents.mode, not the default or agents.enabled
	MaxPerTurn  int    `yaml:"max_per_turn"`
	Depth       int    `yaml:"depth"`
	Model       string `yaml:"model"`
	TokenBudget int    `yaml:"token_budget"`
	MaxParallel int    `yaml:"max_parallel"`
}

// The values of agents.mode. AgentsAuto offers scouts only in a project that is
// too big for one model.
const (
	AgentsAuto = "auto"
	AgentsOn   = "on"
	AgentsOff  = "off"
)

// ParseAgentsMode reads a value of agents.mode.
func ParseAgentsMode(s string) (string, bool) {
	switch v := strings.ToLower(strings.TrimSpace(s)); v {
	case AgentsAuto, AgentsOn, AgentsOff:
		return v, true
	}
	return "", false
}

// oldAgentsEnabled is the key before agents.mode. A file may still set it, and
// agents.mode wins when it is set too.
var oldAgentsEnabled = kb("agents.enabled", "", true, func(c *Config, v bool) {
	if c.Agents.modeSet {
		return
	}
	c.Agents.Mode = AgentsOff
	if v {
		c.Agents.Mode = AgentsOn
	}
}, nil)

// Scout defaults. They are proposals until measured on a real model server
// (docs/performance.md).
const (
	DefaultAgentsMaxPerTurn  = 4
	DefaultAgentsDepth       = 1
	DefaultAgentsTokenBudget = 100000
	// MaxAgentsDepth is the only depth 0.8 accepts: a scout cannot start scouts.
	MaxAgentsDepth = 1
	// DefaultMaxConcurrentLocal and DefaultMaxConcurrentPublic are the
	// concurrent requests allowed to a loopback or private endpoint and to a
	// public one when models.<name>.max_concurrent is unset.
	DefaultMaxConcurrentLocal  = 3
	DefaultMaxConcurrentPublic = 20
	// DefaultParallelLocal and DefaultParallelPublic size an endpoint's
	// request limiter when agents.max_parallel is unset and the server's slot
	// count is unknown (v0.9.0: the limit belongs to the endpoint, not a model).
	DefaultParallelLocal  = 3
	DefaultParallelPublic = 15
)

// AgentsMaxParallel is the explicit per-endpoint request limit
// (agents.max_parallel); 0 means unset.
func (c Config) AgentsMaxParallel() int {
	if c.Agents.MaxParallel > 0 {
		return c.Agents.MaxParallel
	}
	return 0
}

// maxConcurrentNoted is set once the deprecation of
// models.<name>.max_concurrent has been logged in this process.
var maxConcurrentNoted atomic.Bool

// EndpointParallel is the configured request limit of one endpoint:
// agents.max_parallel when set, else the smallest models.<name>.max_concurrent
// among the models on that endpoint (deprecated: one trace line per process
// says so). 0 leaves the limit to the server's slot count, then the host
// default (ParallelDefaultFor).
func (c Config) EndpointParallel(endpoint string) int {
	if n := c.AgentsMaxParallel(); n > 0 {
		return n
	}
	want := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	least := 0
	for _, m := range c.Models {
		if m.MaxConcurrent <= 0 || strings.TrimRight(strings.TrimSpace(m.Endpoint), "/") != want {
			continue
		}
		if least == 0 || m.MaxConcurrent < least {
			least = m.MaxConcurrent
		}
	}
	if least > 0 && maxConcurrentNoted.CompareAndSwap(false, true) {
		trace.Warn("config", "models.<name>.max_concurrent is deprecated; set agents.max_parallel", "limit", least)
	}
	return least
}

// ParallelDefaultFor is the endpoint limit used when agents.max_parallel is
// unset and the server's slots are unknown: 3 for a loopback or private host,
// 15 for a public one.
func ParallelDefaultFor(endpoint string) int {
	if URLIsRemote(endpoint) {
		return DefaultParallelPublic
	}
	return DefaultParallelLocal
}

// AgentsMode is agents.mode, auto when unset.
func (c Config) AgentsMode() string {
	if mode, ok := ParseAgentsMode(c.Agents.Mode); ok {
		return mode
	}
	return AgentsAuto
}

// AgentsMaxPerTurn is how many scouts one turn may start.
func (c Config) AgentsMaxPerTurn() int {
	if c.Agents.MaxPerTurn > 0 {
		return c.Agents.MaxPerTurn
	}
	return DefaultAgentsMaxPerTurn
}

// AgentsDepth is the scout depth; 0.8 fixes it at 1.
func (c Config) AgentsDepth() int {
	if c.Agents.Depth > 0 {
		return c.Agents.Depth
	}
	return DefaultAgentsDepth
}

// AgentsTokenBudget is the token budget of one scout.
func (c Config) AgentsTokenBudget() int {
	if c.Agents.TokenBudget > 0 {
		return c.Agents.TokenBudget
	}
	return DefaultAgentsTokenBudget
}

// AgentsModel is the configured model name scouts use: agents.model, or the
// main role when it is empty.
func (c Config) AgentsModel() string {
	if name := strings.TrimSpace(c.Agents.Model); name != "" {
		return name
	}
	return strings.TrimSpace(c.Roles.Main)
}

// DefaultMaxConcurrentFor is the max_concurrent value /set model add stores
// for an endpoint: 3 for a loopback or private host, 20 for a public one.
func DefaultMaxConcurrentFor(endpoint string) int {
	if URLIsRemote(endpoint) {
		return DefaultMaxConcurrentPublic
	}
	return DefaultMaxConcurrentLocal
}

// MaxConcurrentFor is the concurrent request limit of one model's endpoint:
// models.<name>.max_concurrent, or the host default when it is unset.
func (c Config) MaxConcurrentFor(name string) int {
	m, ok := c.Models[name]
	if !ok {
		return DefaultMaxConcurrentLocal
	}
	if m.MaxConcurrent > 0 {
		return m.MaxConcurrent
	}
	return DefaultMaxConcurrentFor(m.Endpoint)
}

// ScoutModelError checks the scout model rule (decision Q3): the model must be
// configured, and must share the host of the main model or point at a
// loopback or private host. A scout on another public host would ride the
// remote consent given for the main host, so it is refused.
func (c Config) ScoutModelError(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		name = strings.TrimSpace(c.Roles.Main)
	}
	m, ok := c.Models[name]
	if !ok {
		return fmt.Errorf("config: agents.model %q is not a configured model", name)
	}
	if !m.Remote() {
		return nil
	}
	main, ok := c.Models[strings.TrimSpace(c.Roles.Main)]
	if ok && strings.EqualFold(URLHost(main.Endpoint), URLHost(m.Endpoint)) {
		return nil
	}
	return fmt.Errorf("config: agents.model %q is on %s; a sub-agent model must share the main model's host or be a loopback or private host", name, URLHost(m.Endpoint))
}

// RemoteCallPolicyNoPrompt is the remote gate of a scout. A child never asks
// the remote question: a call to a remote model is allowed only when the chat of
// scope, or the process of a terminal, already agreed to its host, or the user always allows it, and the privacy setting, the role rules, the session
// token cap and the scout host rule (Q3) apply as for the parent. Anything
// else is refused, so the refusal reaches the scout as a failed call.
func (c Config) RemoteCallPolicyNoPrompt(scope RemoteScope, role, model string) func() error {
	return func() error { return c.remoteCallErrorNoPrompt(scope, role, model) }
}

func (c Config) remoteCallErrorNoPrompt(scope RemoteScope, role, model string) error {
	m, ok := c.Models[model]
	if !ok || !m.Remote() {
		return nil
	}
	host := URLHost(m.Endpoint)
	if !c.Privacy.AllowRemote {
		return newRemoteRefusal("config: privacy.allow_remote is false; model %q is remote (%s) and cannot be used", model, host)
	}
	if !c.RemoteRoleAllowed(role) {
		return newRemoteRefusal("config: privacy.remote_roles does not allow role %q to use remote model %q (%s)", role, model, host)
	}
	if err := c.ScoutModelError(model); err != nil {
		return newRemoteRefusal("%s", err.Error())
	}
	asked, agreed, tokens := remoteDecision().ChatSnapshot(scope.chat(), host)
	if cap := c.Privacy.SessionTokenCap; cap > 0 && tokens > cap {
		return newRemoteRefusal("config: privacy.session_token_cap reached (%d > %d remote tokens); remote calls are stopped", tokens, cap)
	}
	if !agreed && (asked || !c.alwaysAllowed(host)) {
		return newRemoteRefusal("config: a sub-agent never asks the remote question; model %q (%s) is refused until remote use of that host is confirmed here", model, host)
	}
	return nil
}

// RemoteCallPolicyTeam is the remote gate of a member of a team. A team asks the user
// about each provider of its card before the first call, and that yes counts for this
// team only. So a member can be on another host than the main model, and nothing is
// asked or remembered here. The privacy setting, the role rules and the session token
// cap apply as for the main model, and a host that the user declined stays refused.
func (c Config) RemoteCallPolicyTeam(model string) func() error {
	return func() error {
		m, ok := c.Models[model]
		if !ok || !m.Remote() {
			return nil
		}
		host := URLHost(m.Endpoint)
		if !c.Privacy.AllowRemote {
			return newRemoteRefusal("config: privacy.allow_remote is false; model %q is remote (%s) and cannot be used", model, host)
		}
		if !c.RemoteRoleAllowed("main") {
			return newRemoteRefusal("config: privacy.remote_roles does not allow role %q to use remote model %q (%s)", "main", model, host)
		}
		asked, agreed, tokens := remoteDecision().Snapshot(host)
		if cap := c.Privacy.SessionTokenCap; cap > 0 && tokens > cap {
			return newRemoteRefusal("config: privacy.session_token_cap reached (%d > %d remote tokens); remote calls are stopped", tokens, cap)
		}
		if asked && !agreed {
			return newRemoteRefusal("config: remote use of %s was declined for this process; model %q is refused", host, model)
		}
		return nil
	}
}

// StickySlotsMode is llm.sticky_slots, auto when unset.
func (c Config) StickySlotsMode() string {
	if c.LLM.StickySlots == "" {
		return "auto"
	}
	return c.LLM.StickySlots
}
