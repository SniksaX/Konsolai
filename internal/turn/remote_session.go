package turn

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// remoteSession is what the remote gate knows about the session of the running
// turn. In a terminal the answer for a host counts for the process, on the page
// for its chat; a session that ran on this machine has a question of its own.
type remoteSession struct {
	// ctx ends with a stop. A turn that goes on after one gets another.
	ctx context.Context
	id  string
	// turn stands for the id while the session has none, so that two chats never
	// share an answer. "" in a terminal.
	turn string
	// stopped says that the user stopped the turn at the question about the
	// shared files, so it asks and sends nothing more.
	stopped bool
	// pictures is the host that gets pictures with this turn, or "".
	pictures string
	// local says for a host whether earlier steps ran on this machine and
	// nothing went to that host yet. Read once in a turn.
	local map[string]bool
}

// applyRemote puts the remote gate on a client: the rules of the settings, then
// the question of this session, then the one of the process.
func (r *Runner) applyRemote(c *llm.Client, role, name string) {
	applyRemotePolicyConsent(c, r.Profile, role, name, r.remoteYes, r.AllowRemote, r.Runtime)
	if c == nil || !r.mayGoRemote(role, name) {
		return
	}
	process := r.Profile.RemoteCallPolicyIn(r.remoteScope(), role, name, r.remoteYes, r.AllowRemote)
	c.SetPolicy(func() error {
		if r.session.stopped {
			return context.Canceled
		}
		if err := r.askForSession(role, name); err != nil {
			return err
		}
		return process()
	})
}

var turnsWithoutSession atomic.Int64

// beginRemoteSession starts the turn of a session for the remote gate.
func (r *Runner) beginRemoteSession(ctx context.Context, id string) {
	r.session = remoteSession{ctx: ctx, id: id}
	if config.Runtime().Remote().PerChat() {
		r.session.turn = fmt.Sprintf("turn %d", turnsWithoutSession.Add(1))
	}
}

// chat names the chat that an answer counts for.
func (r *Runner) chat() string { return cmp.Or(r.session.id, r.session.turn) }

// remoteScope is the chat of the running turn, where chats run side by side.
func (r *Runner) remoteScope() config.RemoteScope {
	if !config.Runtime().Remote().PerChat() {
		return config.RemoteScope{}
	}
	return config.RemoteScope{Chat: r.chat, Ask: r.askHost}
}

// askHost asks in the chat of this turn whether its messages may go to host.
func (r *Runner) askHost(host string) (bool, error) {
	if r.AskRemote == nil {
		return false, corestate.ErrNoRemotePrompt
	}
	a, err := r.askHere(interaction.ChatRemoteQuestion(host, strings.EqualFold(r.session.pictures, host)))
	if err == nil && a.Choice == interaction.ChoiceAlways && !a.Cancelled {
		if serr := config.AllowAlways(r.Profile.Name, host); serr != nil && r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelWarn, Text: "Your answer \"Always for this host\" counts for this chat only, because it could not be saved: " + serr.Error()})
		}
	}
	return err == nil && a.Decision() == interaction.Approve, err
}

// webSearch is the web search of this turn, or nil for none.
func (r *Runner) webSearch() *tools.Search {
	s := tools.NewSearch(r.Profile)
	if s != nil {
		s.Chat = r.chat
	}
	return s
}

// askHere asks through AskRemote. A stop of the turn is an error, never a no.
func (r *Runner) askHere(q interaction.Question) (interaction.Answer, error) {
	ctx := cmp.Or(r.session.ctx, context.Background())
	a, err := r.AskRemote(ctx, q)
	if ctx.Err() != nil {
		return interaction.Answer{Cancelled: true}, ctx.Err()
	}
	if err == nil && a.Cancelled && config.Runtime().Remote().PerChat() {
		err = context.Canceled
	}
	return a, err
}

// mayGoRemote reports that the settings allow this role a remote model.
func (r *Runner) mayGoRemote(role, name string) bool {
	m, ok := r.Profile.Models[name]
	return ok && m.Remote() && strings.TrimSpace(m.Model) != "" && r.Profile.Privacy.AllowRemote && r.Profile.RemoteRoleAllowed(role)
}

// setRemoteSession names the session once it is known. An answer that the user
// gave before belongs to it.
func (r *Runner) setRemoteSession(id string) {
	if id == r.session.id {
		return
	}
	if r.session.id == "" {
		config.Runtime().Remote().MoveSession(r.session.turn, id)
	}
	r.session.id, r.session.local = id, nil
}

// askForSession asks before something of a session that runs on this machine
// goes to the remote model name. A run that cannot ask keeps the rule of the
// process, which refuses without --allow-remote.
func (r *Runner) askForSession(role, name string) error {
	state := config.Runtime().Remote()
	m := r.Profile.Models[name]
	host := config.URLHost(m.Endpoint)
	hostAsked, hostYes, _ := state.ChatSnapshot(r.chat(), host)
	if !state.Interactive() || hostAsked && !hostYes || !r.localSession(role, name, host) {
		return nil
	}
	refused := func() error {
		if role == interaction.RemoteMain {
			return config.NewRemoteRefusal("config: nothing was sent to %s; this session ran on this machine. Choose a model on this machine to go on", host)
		}
		return config.NewRemoteRefusal("config: the user did not allow %s for this session", host)
	}
	if asked, yes := state.Session(r.chat(), host); asked {
		if yes {
			return nil
		}
		return refused()
	}
	yes := false
	if r.AskRemote != nil {
		pictures := state.Pictures(host)
		if state.PerChat() {
			pictures = strings.EqualFold(r.session.pictures, host)
		}
		a, err := r.askHere(interaction.SessionRemoteQuestion(role, m.Model, host, pictures))
		if errors.Is(err, context.Canceled) {
			return err
		}
		if err != nil {
			return refused()
		}
		yes = a.Decision() == interaction.Approve
	} else {
		ok, err := state.Ask(host)
		if err != nil {
			return refused()
		}
		yes = ok
	}
	if yes {
		state.RememberChat(r.chat(), host, true)
	}
	// A no to the model that the user chose himself is asked again next time.
	if yes || role != interaction.RemoteMain {
		state.RememberSession(r.chat(), host, yes)
	}
	if !yes {
		return refused()
	}
	return nil
}

// localSession reports whether the session runs on this machine as far as host
// is concerned: its model is a local one, or its earlier steps ran on one and
// nothing went to that host yet.
func (r *Runner) localSession(role, name, host string) bool {
	if role != interaction.RemoteMain && !r.Profile.ModelRemote(r.Profile.Roles.Main) {
		return true
	}
	key := strings.ToLower(host)
	if local, known := r.session.local[key]; known {
		return local
	}
	local := r.ranHere(host)
	if r.session.local == nil {
		r.session.local = map[string]bool{}
	}
	r.session.local[key] = local
	return local
}

// ranHere reads it from the stored model calls. They have the id of the model
// and no address: a call counts as sent to the host only when its id belongs to
// an entry there and to no local one.
func (r *Runner) ranHere(host string) bool {
	svc := r.mem().Service()
	if svc == nil || r.session.id == "" {
		return r.session.id == "" && r.ranLocal
	}
	ctx, cancel := r.mem().Isolated(cmp.Or(r.session.ctx, context.Background()))
	defer cancel()
	calls, err := svc.ListLLMCalls(ctx, r.session.id)
	if err != nil {
		return false
	}
	here := false
	for _, call := range calls {
		there, local := false, true
		for _, m := range r.Profile.Models {
			if m.Model == "" || m.Model != call.Model {
				continue
			}
			if !m.Remote() {
				there, local = false, true
				break
			}
			local = false
			there = there || strings.EqualFold(config.URLHost(m.Endpoint), host)
		}
		if there {
			return false
		}
		here = here || local
	}
	return here
}

// declinedFast reports a no to a remote fast model for this session: the turn
// goes on without a fast one.
func (r *Runner) declinedFast() bool {
	m, ok := r.Profile.FastModel()
	if !ok || !m.Remote() {
		return false
	}
	asked, yes := config.Runtime().Remote().Session(r.chat(), config.URLHost(m.Endpoint))
	return asked && !yes
}

// agentsMayGoRemote asks once for a session that runs on this machine and has
// sub-agents on a remote model. They never ask themselves.
func (r *Runner) agentsMayGoRemote() bool {
	name := r.Profile.AgentsModel()
	if !r.mayGoRemote("main", name) || r.Profile.ModelRemote(r.Profile.Roles.Main) {
		return true
	}
	return r.askForSession(interaction.RemoteAgents, name) == nil
}
