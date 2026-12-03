package corestate

import (
	"errors"
	"sync"
)

// ErrNoRemotePrompt is returned by Ask when the runtime has no prompt hook.
var ErrNoRemotePrompt = errors.New("corestate: no remote prompt hook")

// RemoteDecision is the remote-use state of one core: whether the user was
// asked, whether remote use was allowed, the tokens already spent remotely, and
// the hooks used to ask. The privacy rules themselves stay in config; this type
// only remembers the answer and produces the prompt.
type RemoteDecision struct {
	mu     sync.Mutex
	asked  bool
	agreed bool
	tokens int

	prompt      func(host string) (bool, error)
	interactive func() bool
	commandHint bool
	before      func()
	after       func()
}

// NewRemoteDecision creates the state with an optional prompt hook and
// interactive check. Both may be nil.
func NewRemoteDecision(prompt func(string) (bool, error), interactive func() bool) *RemoteDecision {
	return &RemoteDecision{prompt: prompt, interactive: interactive}
}

// SetPrompt replaces the y/n prompt hook; nil clears it.
func (d *RemoteDecision) SetPrompt(fn func(host string) (bool, error)) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.prompt = fn
	d.mu.Unlock()
}

// SetCommandHint records whether a decline message may suggest the REPL
// "/remote allow" command. One-shot runs leave it false.
func (d *RemoteDecision) SetCommandHint(on bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.commandHint = on
	d.mu.Unlock()
}

// CommandHint reports whether the REPL slash-command recovery hint applies.
func (d *RemoteDecision) CommandHint() bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.commandHint
}

// SetInteractive replaces the terminal check; nil clears it.
func (d *RemoteDecision) SetInteractive(fn func() bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.interactive = fn
	d.mu.Unlock()
}

// SetHooks installs the paint guards around the confirmation prompt (the REPL
// pauses its spinner there). Nil clears them.
func (d *RemoteDecision) SetHooks(before, after func()) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.before, d.after = before, after
	d.mu.Unlock()
}

// Reset forgets the decision and the token total, keeping the hooks.
func (d *RemoteDecision) Reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.asked, d.agreed, d.tokens = false, false, 0
	d.mu.Unlock()
}

// Snapshot returns the decision and the tokens already spent remotely.
func (d *RemoteDecision) Snapshot() (asked, agreed bool, tokens int) {
	if d == nil {
		return false, false, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.asked, d.agreed, d.tokens
}

// Remember records one decision. A refusal is remembered too, so a later call
// does not ask again in this runtime.
func (d *RemoteDecision) Remember(agreed bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.asked, d.agreed = true, agreed
	d.mu.Unlock()
}

// NoteTokens adds tokens spent on remote calls to this runtime's total.
func (d *RemoteDecision) NoteTokens(n int) {
	if d == nil || n <= 0 {
		return
	}
	d.mu.Lock()
	d.tokens += n
	d.mu.Unlock()
}

// Interactive reports whether a terminal can answer the prompt.
func (d *RemoteDecision) Interactive() bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	fn := d.interactive
	d.mu.Unlock()
	return fn != nil && fn()
}

// Ask runs the prompt hook (and its paint guards) for one host. It does not
// remember the answer; the caller decides with Remember. A nil hook fails with
// ErrNoRemotePrompt so a core without a frontend never silently allows a
// remote call.
func (d *RemoteDecision) Ask(host string) (bool, error) {
	if d == nil {
		return false, ErrNoRemotePrompt
	}
	d.mu.Lock()
	prompt, before, after := d.prompt, d.before, d.after
	d.mu.Unlock()
	if prompt == nil {
		return false, ErrNoRemotePrompt
	}
	if before != nil {
		before()
	}
	ok, err := prompt(host)
	if after != nil {
		after()
	}
	if err != nil {
		return false, err
	}
	return ok, nil
}
