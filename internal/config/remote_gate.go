package config

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// The remote gate keeps its call sites in this leaf package, but the mutable
// decision state lives in a corestate.Runtime. Entry points create one Runtime
// and install it here; until then a package default keeps the historical
// non-interactive refusal. The package functions below are delegates.
var (
	gateMu sync.Mutex
	// The default runtime is headless: no prompt hook and no terminal. Entry
	// points install their own runtime (cmd for one-shot runs, the REPL for its
	// editor) with the hooks this core can answer.
	defaultRuntime = corestate.New(corestate.Options{})
)

// SetRuntime installs the runtime that backs the package-level remote gate
// delegates. Nil restores a fresh default runtime with no prompt hook.
func SetRuntime(rt *corestate.Runtime) {
	gateMu.Lock()
	if rt == nil {
		rt = corestate.New(corestate.Options{})
	}
	defaultRuntime = rt
	gateMu.Unlock()
}

// Runtime returns the installed remote-gate runtime.
func Runtime() *corestate.Runtime {
	gateMu.Lock()
	defer gateMu.Unlock()
	return defaultRuntime
}

func remoteDecision() *corestate.RemoteDecision {
	gateMu.Lock()
	rt := defaultRuntime
	gateMu.Unlock()
	return rt.Remote()
}

// ResetRemoteState forgets the remote decision and the token total.
func ResetRemoteState() {
	remoteDecision().Reset()
}

// SetRemotePrompt replaces the y/n prompt (tests and entry wiring).
func SetRemotePrompt(fn func(host string) (bool, error)) {
	remoteDecision().SetPrompt(fn)
}

// SetRemoteInteractive overrides the terminal check used by the confirmation.
func SetRemoteInteractive(fn func() bool) {
	remoteDecision().SetInteractive(fn)
}

// NoteRemoteUsage adds tokens spent on remote calls to the runtime total.
func NoteRemoteUsage(n int) {
	remoteDecision().NoteTokens(n)
}

// SetRemoteGateHooks installs the before/after paint guards around the
// confirmation prompt (the REPL pauses its spinner there). Nil clears them.
func SetRemoteGateHooks(before, after func()) {
	remoteDecision().SetHooks(before, after)
}

// RemoteCallPolicy is the per-call gate for one remote model. assumeYes keeps
// the historical call signature (the turn entry's --yes flag); since C1 it no
// longer approves the remote-model confirmation: that consent is only given by
// an explicit answer, the configured privacy setting or an explicit
// process-scoped entry opt-in (see RemoteCallPolicyConsent).
func (c Config) RemoteCallPolicy(role, model string, assumeYes bool) func() error {
	return c.RemoteCallPolicyConsent(role, model, assumeYes, false)
}

// RemoteCallPolicyConsent is RemoteCallPolicy with the entry's explicit
// process-scoped consent (the --allow-remote flag). The consent is honored only
// for a non-interactive run: a TTY still asks the confirmation, and an earlier
// explicit decline for this process wins. It never overrides
// privacy.allow_remote=false, the role rules or the session token cap, is
// remembered for this process only, and answers no other question.
func (c Config) RemoteCallPolicyConsent(role, model string, assumeYes, allowRemote bool) func() error {
	return func() error { return c.remoteCallErrorConsent(role, model, assumeYes, allowRemote) }
}

// remoteCallError keeps the historical three-argument seam used by the C1
// characterization tests; it is RemoteCallPolicy without the entry consent.
func (c Config) remoteCallError(role, model string, assumeYes bool) error {
	return c.remoteCallErrorConsent(role, model, assumeYes, false)
}

func (c Config) remoteCallErrorConsent(role, model string, assumeYes, allowRemote bool) error {
	m, ok := c.Models[model]
	if !ok || !m.Remote() {
		return nil
	}
	host := URLHost(m.Endpoint)
	if !c.Privacy.AllowRemote {
		return fmt.Errorf("config: privacy.allow_remote is false; model %q is remote (%s) and cannot be used", model, host)
	}
	if !c.RemoteRoleAllowed(role) {
		return fmt.Errorf("config: privacy.remote_roles does not allow role %q to use remote model %q (%s)", role, model, host)
	}

	decision := remoteDecision()
	asked, agreed, tokens := decision.Snapshot()
	if cap := c.Privacy.SessionTokenCap; cap > 0 && tokens > cap {
		return fmt.Errorf("config: privacy.session_token_cap reached (%d > %d remote tokens); remote calls are stopped", tokens, cap)
	}
	if agreed {
		return nil
	}
	if asked {
		return fmt.Errorf("config: remote use declined for this process; model %q (%s) is refused; run /remote allow to reset", model, host)
	}
	// C1 privacy: --yes (approve-all) and the remembered /yes state never
	// answer the remote confirmation. The consent is explicit: a TTY asks, a
	// non-interactive run refuses, and a configured privacy setting still
	// decides before this point.
	_ = assumeYes
	// G2(a): --allow-remote is the entry's explicit consent for this process,
	// and only a non-interactive run needs it. A TTY still asks explicitly, and
	// the "asked" branch above keeps an earlier decline authoritative.
	if allowRemote && !decision.Interactive() {
		decision.Remember(true)
		return nil
	}
	if !decision.Interactive() {
		return fmt.Errorf("config: model %q is remote (%s); a non-interactive run cannot answer the remote confirmation; pass --allow-remote to send prompts to %s, or set privacy.allow_remote to decide", model, host, host)
	}

	okAsk, err := decision.Ask(host)
	if err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			decision.Remember(false)
			return fmt.Errorf("config: remote confirmation got no answer; remote use declined for this process; restart konsolai or run /remote allow to reset")
		}
		return fmt.Errorf("config: remote confirmation: %w", err)
	}
	decision.Remember(okAsk)
	if !okAsk {
		return fmt.Errorf("config: remote use declined; model %q (%s) is refused for this process; restart konsolai or run /remote allow to reset", model, host)
	}
	return nil
}
