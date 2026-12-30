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
// RemoteRefusalError marks a remote-model use refused by the consent gate (the
// privacy setting, the role rules, the token cap, an earlier decline or the
// confirmation itself). The turn runner maps it to the documented refusal exit
// code 6 so a script can tell a refusal from a provider failure.
type RemoteRefusalError struct{ msg string }

func (e *RemoteRefusalError) Error() string { return e.msg }

func newRemoteRefusal(format string, args ...any) error {
	return &RemoteRefusalError{msg: fmt.Sprintf(format, args...)}
}

// NewRemoteRefusal builds a remote-consent refusal error (exit code 6).
func NewRemoteRefusal(format string, args ...any) error {
	return newRemoteRefusal(format, args...)
}

// IsRemoteRefusal reports whether err is a remote-consent refusal.
func IsRemoteRefusal(err error) bool {
	var r *RemoteRefusalError
	return errors.As(err, &r)
}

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
	return c.RemoteCallPolicyIn(RemoteScope{}, role, model, assumeYes, allowRemote)
}

// RemoteScope is the chat that a remote call belongs to. The zero value is for
// a terminal, which has one chat at a time: the runtime asks and remembers.
type RemoteScope struct {
	// Chat names the chat at the time of the call.
	Chat func() string
	// Ask asks in that chat. An error that is context.Canceled says that the
	// user stopped there, which is no answer.
	Ask func(host string) (bool, error)
}

func (s RemoteScope) chat() string {
	if s.Chat == nil {
		return ""
	}
	return s.Chat()
}

// RemoteCallPolicyIn is RemoteCallPolicyConsent for the call of one chat.
func (c Config) RemoteCallPolicyIn(scope RemoteScope, role, model string, assumeYes, allowRemote bool) func() error {
	return func() error { return c.remoteCallErrorConsent(scope, role, model, assumeYes, allowRemote) }
}

// remoteCallError keeps the historical three-argument seam used by the C1
// characterization tests; it is RemoteCallPolicy without the entry consent.
func (c Config) remoteCallError(role, model string, assumeYes bool) error {
	return c.remoteCallErrorConsent(RemoteScope{}, role, model, assumeYes, false)
}

func (c Config) remoteCallErrorConsent(scope RemoteScope, role, model string, assumeYes, allowRemote bool) error {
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

	decision := remoteDecision()
	chat, where := scope.chat(), "process"
	asked, agreed, tokens := decision.ChatSnapshot(chat, host)
	declineHint := ""
	switch {
	case decision.PerChat():
		where, declineHint = "chat", "; a new chat asks again"
	case decision.CommandHint():
		declineHint = "; run /remote allow to reset"
	default:
		declineHint = "; restart konsolai to ask again"
	}
	if cap := c.Privacy.SessionTokenCap; cap > 0 && tokens > cap {
		return newRemoteRefusal("config: privacy.session_token_cap reached (%d > %d remote tokens); remote calls are stopped", tokens, cap)
	}
	if agreed {
		return nil
	}
	if asked {
		return newRemoteRefusal("config: remote use declined for this %s; model %q (%s) is refused%s", where, model, host, declineHint)
	}
	// "Always for this host" on the web page. A no of this chat is above it.
	if c.alwaysAllowed(host) {
		return nil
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
		decision.RememberChat(chat, host, true)
		return nil
	}
	if !decision.Interactive() {
		return newRemoteRefusal("config: model %q is remote (%s); this run cannot read an answer (stdin is not a terminal); pass --allow-remote to send prompts to %s, or set privacy.allow_remote", model, host, host)
	}

	ask := decision.Ask
	if scope.Ask != nil {
		ask = scope.Ask
	}
	okAsk, err := ask(host)
	if err != nil {
		if decision.PerChat() && errors.Is(err, context.Canceled) {
			return err // stopped at the question: the turn ends, and the next message asks again
		}
		if errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
			if !decision.Interactive() {
				// The run could not have been answered where the question reads
				// its answer; this is the non-interactive refusal, not a remembered
				// decline.
				return newRemoteRefusal("config: model %q is remote (%s); this run cannot read an answer (stdin is not a terminal); pass --allow-remote to send prompts to %s, or set privacy.allow_remote", model, host, host)
			}
			decision.RememberChat(chat, host, false)
			return newRemoteRefusal("config: remote confirmation got no answer; remote use declined for this %s%s", where, declineHint)
		}
		return fmt.Errorf("config: remote confirmation: %w", err)
	}
	decision.RememberChat(chat, host, okAsk)
	if !okAsk {
		return newRemoteRefusal("config: remote use declined; model %q (%s) is refused for this %s%s", model, host, where, declineHint)
	}
	return nil
}
