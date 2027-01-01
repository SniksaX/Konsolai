package turn

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/quote"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// teamServers are the MCP servers that a team may have, and whether people that the user
// does not know can write what each shows.
func teamServers(prof config.Config) map[string]bool {
	out := map[string]bool{}
	for _, name := range prof.MCPServerNames() {
		if s, _ := prof.MCPServer(name); s.Enabled {
			out[name] = s.Strangers()
		}
	}
	return out
}

// TeamKnown is what the settings say about the tools and servers of a card.
func TeamKnown(prof config.Config, noFolder bool) team.Known {
	return team.Known{Servers: teamServers(prof), NoFolder: noFolder}
}

// teamServer gives a member the tools of one server. allow, deny and trust hold as in
// every turn, and a private server needs the yes of this chat for a remote model.
func (r *Runner) teamServer(ctx context.Context, name string, m team.Member) ([]tools.Tool, map[string]team.Reach, error) {
	rt := r.MCPRuntime
	if rt == nil {
		return nil, nil, errors.New("there are no MCP servers here")
	}
	rt.UseProfile(r.Profile)
	profile, bridge, _ := rt.profileSnapshot()
	server, ok := profile.MCPServer(name)
	if !ok || !server.Enabled || bridge == nil {
		return nil, nil, errors.New("it is not in the settings or is switched off")
	}
	if server.Private {
		r.teamAsk.Lock()
		// A team can use more than one provider, and a yes counts for the one in the question.
		asked := name
		if r.Profile.ModelRemote(m.Model) {
			asked += " (model at " + config.URLHost(r.Profile.Models[m.Model].Endpoint) + ")"
		}
		yes := rt.privateAllowed(r.chat(), asked, r.Profile.ModelRemote(m.Model), false, r.MCPPrivateConfirm)
		r.teamAsk.Unlock()
		if !yes {
			return nil, nil, errors.New("it is private, and you did not allow a model of another computer to use it")
		}
	}
	only := profile
	only.MCP.Servers = map[string]config.MCPServer{name: server}
	limited, stop := context.WithTimeout(ctx, time.Duration(server.Timeout())*time.Millisecond)
	defer stop()
	cat, err := bridge.WithProfile(only).CatalogAll(limited)
	if err != nil {
		return nil, nil, err
	}
	if slices.Contains(cat.Unloaded, name) {
		return nil, nil, fmt.Errorf("no answer in %d seconds, or it could not start", server.Timeout()/1000)
	}
	var list []tools.Tool
	reach := map[string]team.Reach{}
	for _, e := range cat.Exposed {
		kind := team.Acts
		if e.ReadOnly {
			kind = team.Reads
		}
		list = append(list, e.Tool)
		reach[e.Exposed] = team.Reach{Kind: kind, Private: true, Stranger: server.Strangers()}
	}
	return list, reach, nil
}

// teamShare gives the notes and the shared files of the project to the members that see
// it. The questions about remote models came before, see askTeamShared.
func (r *Runner) teamShare(tt teamTurn) func(context.Context, team.Member, *llm.Client, string) team.Shared {
	return func(ctx context.Context, m team.Member, client *llm.Client, text string) team.Shared {
		s := r.loadSharedFor(ctx, tt.mem, tt.sessionID, m.Model, client, quote.Without(text), false)
		if s == nil {
			return team.Shared{}
		}
		if m.Name == team.LeadName {
			tt.lead.s = s
			s.count(client, nil, false)
			if trace := r.trace.Load(); trace != nil {
				trace.shared = s.inCall
			}
		}
		return team.Shared{System: s.system(true, tt.guard != nil && s.hasFiles()), Before: s.around(nil), Tools: s.tools(), Files: s.forBox()}
	}
}

// askTeamShared asks about the shared files for each other computer whose model will see
// the project, one question after the other and before anybody works.
func (r *Runner) askTeamShared(ctx context.Context, tt teamTurn, card team.Card) {
	for _, name := range card.ProjectModels() {
		if r.Profile.ModelRemote(name) {
			client := llm.New(r.Profile.Models[name].Endpoint, r.Profile.Models[name].Model)
			r.loadSharedFor(ctx, tt.mem, tt.sessionID, name, client, "", true)
		}
	}
}

// teamLook lets the lead look at the page, like a normal turn that tries first. The user
// said yes to its provider when the team began.
func (r *Runner) teamLook(client *llm.Client, name string) *agent.LookOptions {
	o := &agent.LookOptions{Keys: r.keysToHide, NoPicture: func() string {
		if !client.ReadsPictures() {
			return "it cannot read pictures"
		}
		return ""
	}}
	o.Tools, o.Why = FindLook(r.Profile)
	if m := r.Profile.Models[name]; m.Remote() {
		o.To = config.URLHost(m.Endpoint)
	}
	return o
}
