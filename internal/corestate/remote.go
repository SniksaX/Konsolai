package corestate

import (
	"errors"
	"strings"
	"sync"
)

// ErrNoRemotePrompt is returned by Ask when the runtime has no prompt hook.
var ErrNoRemotePrompt = errors.New("corestate: no remote prompt hook")

// RemoteDecision is the remote-use state of one core: the answer the user gave
// for each host, the tokens already spent remotely, and
// the hooks used to ask. The privacy rules themselves stay in config; this type
// only remembers the answer and produces the prompt.
type RemoteDecision struct {
	mu     sync.Mutex
	hosts  map[string]bool // host -> agreed; absent means not asked
	tokens int
	// pictures counts the running turns that send pictures to a host.
	pictures map[string]int
	// sessions holds the answers for one session that runs on this machine.
	sessions map[sessionHost]bool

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

// Reset forgets every decision and the token total, keeping the hooks.
func (d *RemoteDecision) Reset() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.hosts, d.sessions, d.tokens = nil, nil, 0
	d.mu.Unlock()
}

// Snapshot returns the decision for one host and the tokens already spent on
// every remote host.
func (d *RemoteDecision) Snapshot(host string) (asked, agreed bool, tokens int) {
	if d == nil {
		return false, false, 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	agreed, asked = d.hosts[strings.ToLower(host)]
	return asked, agreed, d.tokens
}

// Remember records the decision for one host. A refusal is remembered too, so a
// later call to that host does not ask again in this runtime.
func (d *RemoteDecision) Remember(host string, agreed bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	if d.hosts == nil {
		d.hosts = map[string]bool{}
	}
	d.hosts[strings.ToLower(host)] = agreed
	d.mu.Unlock()
}

type sessionHost struct{ session, host string }

// maxSessionAnswers bounds the answers for sessions. Beyond it a session is
// asked again.
const maxSessionAnswers = 10000

// Session returns what the user said about sending a session that runs on this
// machine to a host.
func (d *RemoteDecision) Session(session, host string) (asked, agreed bool) {
	if d == nil {
		return false, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	agreed, asked = d.sessions[sessionHost{session, strings.ToLower(host)}]
	return asked, agreed
}

// RememberSession records the answer for one session and host.
func (d *RemoteDecision) RememberSession(session, host string, agreed bool) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sessions == nil || len(d.sessions) >= maxSessionAnswers {
		d.sessions = map[sessionHost]bool{}
	}
	d.sessions[sessionHost{session, strings.ToLower(host)}] = agreed
}

// MoveSession gives the answers of one session name to another one.
func (d *RemoteDecision) MoveSession(from, to string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for key, agreed := range d.sessions {
		if key.session == from {
			delete(d.sessions, key)
			d.sessions[sessionHost{to, key.host}] = agreed
		}
	}
}

// SendsPictures marks a turn whose requests to the host carry pictures. The
// returned func ends it.
func (d *RemoteDecision) SendsPictures(host string) (done func()) {
	if d == nil {
		return func() {}
	}
	host = strings.ToLower(host)
	add := func(n int) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.pictures == nil {
			d.pictures = map[string]int{}
		}
		d.pictures[host] += n
	}
	add(1)
	return func() { add(-1) }
}

// Pictures reports whether the question about this host must name pictures.
func (d *RemoteDecision) Pictures(host string) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pictures[strings.ToLower(host)] > 0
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
