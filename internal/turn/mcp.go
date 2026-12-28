package turn

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// MCPRuntime owns the process MCP manager and the tool bridge. One runtime is
// built per process and shared by the REPL, one-shot turns and /mcp status.
//
// The trust and private labels are a config snapshot in Profile, re-read every
// turn, not session state. The only mutable MCP decisions are the private-server
// confirmations, which live in the corestate runtime so two cores never share
// them.
type MCPRuntime struct {
	Profile   config.Config
	Manager   *mcp.Manager
	Bridge    *tools.MCPBridge
	MaxInline int

	// projectDir and version build a manager later, when a profile that had no
	// servers at start gains one.
	projectDir string
	version    string

	// profileMu guards the live profile snapshot. The REPL can change MCP
	// policy mid-session through /set mcp, so every turn re-reads it instead of
	// filtering with the profile captured at process start.
	profileMu sync.RWMutex

	// stateMu guards the corestate runtime. The entry wiring installs one
	// process Runtime with SetRuntime; until then each MCPRuntime lazily keeps
	// its own, so two runtimes never share a private-server answer.
	stateMu sync.Mutex
	state   *corestate.Runtime
}

// SetRuntime installs the process corestate runtime. Nil detaches it and the
// next decision uses this MCPRuntime's own runtime again.
func (rt *MCPRuntime) SetRuntime(state *corestate.Runtime) {
	if rt == nil {
		return
	}
	rt.stateMu.Lock()
	rt.state = state
	rt.stateMu.Unlock()
}

// coreState returns the installed runtime, lazily creating a private one so a
// bare MCPRuntime stays safe in tests and before the entry wiring runs.
func (rt *MCPRuntime) coreState() *corestate.Runtime {
	if rt == nil {
		return nil
	}
	rt.stateMu.Lock()
	defer rt.stateMu.Unlock()
	if rt.state == nil {
		rt.state = corestate.New(corestate.Options{})
	}
	return rt.state
}

// privateAllowed applies the private-server rule for a remote main model: one
// confirmation per chat, in a terminal per runtime, remembered for both allow
// and refuse. A local main model needs none. --yes skips the prompt.
func (rt *MCPRuntime) privateAllowed(chat, server string, remoteMain, yes bool, confirm func(string) (bool, error)) bool {
	if !remoteMain {
		return true
	}
	return rt.coreState().MCP().ChatPrivateAllowed(chat, server, remoteMain, yes, confirm)
}

// NewMCPRuntime maps the profile servers to manager specs and builds the lazy
// manager plus the tool bridge. A profile without servers yields a runtime with
// no manager.
func NewMCPRuntime(profile config.Config, projectDir, version string) (*MCPRuntime, error) {
	rt := &MCPRuntime{Profile: profile, MaxInline: profile.MCP.MaxInlineTools, projectDir: projectDir, version: version}
	if rt.MaxInline <= 0 {
		rt.MaxInline = 15
	}
	specs := mcpSpecs(profile)
	if len(specs) == 0 {
		return rt, nil
	}
	mgr, err := mcp.NewManager(specs, mcp.Options{ProjectDir: projectDir, ClientVersion: version})
	if err != nil {
		return nil, err
	}
	rt.Manager = mgr
	rt.Bridge = tools.NewMCPBridge(mgr, profile)
	return rt, nil
}

// mcpSpecs maps the profile servers to manager specs.
func mcpSpecs(profile config.Config) []mcp.Spec {
	specs := make([]mcp.Spec, 0, len(profile.MCP.Servers))
	for _, name := range profile.MCPServerNames() {
		s, ok := profile.MCPServer(name)
		if !ok {
			continue
		}
		specs = append(specs, mcp.Spec{
			Name:          name,
			Transport:     s.Transport,
			Command:       s.Command,
			Args:          append([]string(nil), s.Args...),
			Env:           cloneStringMap(s.Env),
			URL:           s.URL,
			Headers:       cloneStringMap(s.Headers),
			Trust:         s.TrustMode(),
			Enabled:       s.Enabled,
			Private:       s.Private,
			Timeout:       time.Duration(s.Timeout()) * time.Millisecond,
			ReadOnlyTools: append([]string(nil), s.Tools.ReadOnly...),
		})
	}
	return specs
}

// UseProfile refreshes the live profile snapshot used by the next turn. The
// process MCP manager keeps its sessions and its cached tool lists; only the
// trust, allow/deny, enabled, private and cap rules are re-read, so a trust
// change applies to the next request instead of a stale process catalog.
func (rt *MCPRuntime) UseProfile(profile config.Config) {
	if rt == nil {
		return
	}
	cap := profile.MCP.MaxInlineTools
	if cap <= 0 {
		cap = 15
	}
	rt.profileMu.Lock()
	defer rt.profileMu.Unlock()
	rt.Profile = profile
	rt.MaxInline = cap
	// A server added, changed or removed with /set mcp reaches the manager
	// here, so the next request needs no restart. A bad spec cannot get this
	// far (/set validates the config), but if one does the manager keeps its
	// current servers and the request goes on.
	rt.reconcileLocked(profile)
	switch {
	case rt.Manager != nil:
		rt.Bridge = tools.NewMCPBridge(rt.Manager, profile)
	case rt.Bridge != nil:
		rt.Bridge = rt.Bridge.WithProfile(profile)
	}
}

// reconcileLocked makes the manager's servers match the profile, building the
// manager the first time the profile has a server. The caller holds profileMu.
func (rt *MCPRuntime) reconcileLocked(profile config.Config) {
	specs := mcpSpecs(profile)
	if rt.Manager == nil {
		// A runtime given only a bridge (a test double) has nothing to build.
		if len(specs) == 0 || rt.Bridge != nil {
			return
		}
		mgr, err := mcp.NewManager(specs, mcp.Options{ProjectDir: rt.projectDir, ClientVersion: rt.version})
		if err != nil {
			return
		}
		rt.Manager = mgr
		return
	}
	_ = rt.Manager.Reconcile(specs)
}

// LiveManager returns the current manager, or nil while no server has ever been
// configured. The manager can appear after start (/set mcp add), so a reader
// takes it here instead of keeping the field.
func (rt *MCPRuntime) LiveManager() *mcp.Manager {
	if rt == nil {
		return nil
	}
	rt.profileMu.RLock()
	defer rt.profileMu.RUnlock()
	return rt.Manager
}

// profileSnapshot returns the live profile, bridge and inline cap together.
func (rt *MCPRuntime) profileSnapshot() (config.Config, *tools.MCPBridge, int) {
	rt.profileMu.RLock()
	defer rt.profileMu.RUnlock()
	return rt.Profile, rt.Bridge, rt.MaxInline
}

// PrivateConfirmed reports whether a private server was already confirmed for
// a remote main model in this runtime's corestate. It never prompts.
func (rt *MCPRuntime) PrivateConfirmed(server string) bool {
	if rt == nil {
		return false
	}
	return rt.coreState().MCP().PrivateConfirmed(server)
}

// CachedToolCount reports the tool count already known for one server without
// connecting it, so the status displays stay lazy.
func (rt *MCPRuntime) CachedToolCount(server string) (int, bool) {
	mgr := rt.LiveManager()
	if mgr == nil {
		return 0, false
	}
	list, ok := mgr.CachedTools(server)
	if !ok {
		return 0, false
	}
	return len(list), true
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// Close releases every MCP session.
func (rt *MCPRuntime) Close() {
	if mgr := rt.LiveManager(); mgr != nil {
		_ = mgr.CloseAll()
	}
}

// mcpWarmTimeout is how long routing waits for a server the request does not
// name. A server the request names is waited for up to its own timeout.
var mcpWarmTimeout = 10 * time.Second

// mcpStatusDelay is how long routing waits for a server before it says so.
var mcpStatusDelay = time.Second

// WarmCatalogNotify connects every enabled server at the same time and reads its tool
// list, so the router and the tool builder see the catalog a warm session has.
// It waits mcpWarmTimeout for a server the request does not name and the
// server's own timeout for one it names; a server still starting is left to
// finish in the background (the turn's tool builder joins that same connect),
// never cut off. A server that did not answer a moment ago costs nothing: the
// manager leaves it alone for some minutes, unless the request names it. It never prompts: with a remote main model a private server is
// listed only after it was confirmed in this chat. remoteMain is the caller's:
// the profile here can be the one of another chat by now. It returns the tools
// loaded so far.
//
// It calls notify(servers, false) once when routing has waited longer than
// mcpStatusDelay for those servers, and notify(servers, true) when the wait
// ends. A short wait never calls it.
func (rt *MCPRuntime) WarmCatalogNotify(ctx context.Context, chat string, remoteMain bool, request string, notify func(servers []string, done bool)) []tools.MCPExposed {
	if rt == nil {
		return nil
	}
	profile, bridge, _ := rt.profileSnapshot()
	if bridge == nil {
		return nil
	}
	if remoteMain {
		filtered := profile
		filtered.MCP.Servers = map[string]config.MCPServer{}
		for name, server := range profile.MCP.Servers {
			if server.Private && !rt.coreState().MCP().ChatPrivateConfirmed(chat, name) {
				continue
			}
			filtered.MCP.Servers[name] = server
		}
		bridge = bridge.WithProfile(filtered)
		profile = filtered
	}
	type warming struct {
		done  chan struct{}
		bound time.Duration
	}
	var announced []string
	started := map[string]warming{}
	for _, name := range profile.MCPServerNames() {
		server, ok := profile.MCPServer(name)
		if !ok || !server.Enabled {
			continue
		}
		bound := mcpWarmTimeout
		if namesServer(request, name) {
			bridge.Retry(name)
			bound = time.Duration(server.Timeout()) * time.Millisecond
		}
		w := warming{done: make(chan struct{}), bound: bound}
		started[name] = w
		go func(name string) {
			defer close(w.done)
			bridge.Warm(ctx, name)
		}(name)
	}
	begun := time.Now()
	if notify != nil {
		all := make(chan struct{})
		go func() {
			for _, w := range started {
				<-w.done
			}
			close(all)
		}()
		timer := time.NewTimer(mcpStatusDelay)
		select {
		case <-all:
		case <-timer.C:
			for name, w := range started {
				select {
				case <-w.done:
				default:
					if w.bound > mcpStatusDelay {
						announced = append(announced, name)
					}
				}
			}
			sort.Strings(announced)
			if len(announced) > 0 {
				notify(announced, false)
			}
		case <-ctx.Done():
		}
		timer.Stop()
	}
	for _, w := range started {
		if left := w.bound - time.Since(begun); left > 0 {
			t := time.NewTimer(left)
			select {
			case <-w.done:
			case <-t.C:
			case <-ctx.Done():
			}
			t.Stop()
		}
	}
	if len(announced) > 0 {
		notify(announced, true)
	}
	return bridge.CachedCatalog(ctx).Exposed
}

// ToolsFor returns the MCP tools one intent may see: none for answer, only the
// read-only ones for lookup, the whole allowed catalog for act/build. Above the
// inline cap it returns the single find meta-tool instead of every schema.
func (rt *MCPRuntime) ToolsFor(ctx context.Context, intent string, remoteMain, yes bool, confirm func(string) (bool, error)) ([]tools.Tool, error) {
	extra, _, err := rt.ToolsForWithHidden(ctx, intent, remoteMain, yes, confirm)
	return extra, err
}

// ToolsForWithHidden is ToolsFor plus what the turn does not offer and why: the
// tools trust read_only hides in every intent, and the tools no read-only
// (lookup) turn may call because nothing classifies them read-only. When
// nothing is offered but something is hidden, the find meta-tool is offered so
// the model can ask why.
func (rt *MCPRuntime) ToolsForWithHidden(ctx context.Context, intent string, remoteMain, yes bool, confirm func(string) (bool, error)) ([]tools.Tool, []tools.MCPHidden, error) {
	extra, hidden, _, err := rt.ToolsForCatalog(ctx, "", intent, remoteMain, yes, confirm)
	return extra, hidden, err
}

// ToolsForCatalog is ToolsForWithHidden plus the enabled servers whose tools
// could not be listed. With such a server the find meta-tool is offered even
// when nothing else is, so the model can learn the catalog is not loaded yet
// instead of concluding the server has no such tool. chat is where an answer
// about a private server counts, "" in a terminal.
func (rt *MCPRuntime) ToolsForCatalog(ctx context.Context, chat, intent string, remoteMain, yes bool, confirm func(string) (bool, error)) ([]tools.Tool, []tools.MCPHidden, []string, error) {
	if rt == nil {
		return nil, nil, nil, nil
	}
	profile, bridge, maxInline := rt.profileSnapshot()
	if bridge == nil {
		return nil, nil, nil, nil
	}
	if intent == "answer" {
		return nil, nil, nil, nil
	}
	if remoteMain {
		// A private server must be confirmed before it is even asked for its
		// tool list: nothing is sent to it before the answer.
		filtered := profile
		filtered.MCP.Servers = map[string]config.MCPServer{}
		for name, server := range profile.MCP.Servers {
			filtered.MCP.Servers[name] = server
		}
		for name, server := range filtered.MCP.Servers {
			if server.Private && !rt.privateAllowed(chat, name, remoteMain, yes, confirm) {
				delete(filtered.MCP.Servers, name)
			}
		}
		bridge = bridge.WithProfile(filtered)
	}
	cat, err := bridge.CatalogAll(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	exposed, hidden, unloaded := cat.Exposed, cat.Hidden, cat.Unloaded
	filtered := exposed[:0]
	lookupHidden := map[string]int{}
	var lookupOrder []string
	for _, e := range exposed {
		if intent == "lookup" && !e.ReadOnly {
			if lookupHidden[e.Server] == 0 {
				lookupOrder = append(lookupOrder, e.Server)
			}
			lookupHidden[e.Server]++
			continue
		}
		filtered = append(filtered, e)
	}
	for _, server := range lookupOrder {
		hidden = append(hidden, tools.MCPHidden{Server: server, Count: lookupHidden[server], Reason: tools.MCPLookupHiddenReason})
	}
	find := func(entries []tools.MCPExposed) tools.Tool {
		return bridge.FindToolForCatalog(tools.MCPCatalog{Exposed: entries, Hidden: hidden, Unloaded: unloaded})
	}
	if len(filtered) == 0 {
		if len(hidden) == 0 && len(unloaded) == 0 {
			return nil, nil, nil, nil
		}
		return []tools.Tool{find(nil)}, hidden, unloaded, nil
	}
	if len(filtered) > maxInline {
		return []tools.Tool{find(filtered)}, hidden, unloaded, nil
	}
	out := make([]tools.Tool, 0, len(filtered)+1)
	for _, e := range filtered {
		out = append(out, e.Tool)
	}
	if len(unloaded) > 0 {
		out = append(out, find(filtered))
	}
	return out, hidden, unloaded, nil
}

// failing reports that a server did not answer and is left alone, and for how long.
func (rt *MCPRuntime) failing(name string) (time.Duration, bool) {
	mgr := rt.LiveManager()
	if mgr == nil {
		return 0, false
	}
	return mgr.Failing(name)
}

// Known reports a server state without connecting or listing tools. It is the
// cheap accessor the welcome uses on every repaint.
func (rt *MCPRuntime) Known(name string) string {
	if rt == nil {
		return "not connected"
	}
	profile, _, _ := rt.profileSnapshot()
	if server, ok := profile.MCPServer(name); ok && !server.Enabled {
		return "disabled"
	}
	mgr := rt.LiveManager()
	if mgr == nil {
		return "not connected"
	}
	return mgr.Known(name)
}

// mcpRouterLines renders one safe line per configured MCP server for the
// intent router: name and policy metadata only, never schemas, commands,
// arguments, env values, headers or URLs.
func mcpRouterLines(profile config.Config) []string {
	names := profile.MCPServerNames()
	lines := make([]string, 0, len(names))
	for _, name := range names {
		server, ok := profile.MCPServer(name)
		if !ok {
			continue
		}
		state := "enabled"
		if !server.Enabled {
			state = "disabled"
		}
		line := fmt.Sprintf("%s: %s, trust %s, %s", name, server.Transport, server.TrustMode(), state)
		if server.Private {
			line += ", private"
		}
		if n := len(server.Tools.Allow); n > 0 {
			line += fmt.Sprintf(", %d allow globs", n)
		}
		if n := len(server.Tools.Deny); n > 0 {
			line += fmt.Sprintf(", %d deny globs", n)
		}
		lines = append(lines, line)
	}
	return lines
}

// MCPStatus is one display-only live row for /mcp, /status and /doctor.
type MCPStatus struct {
	State      string
	Tools      int
	ToolsKnown bool
	ToolNames  []string
	Err        string
	MissingEnv []string
}

// Status probes one server for the status commands. It is the only place that
// connects a server merely to display it. The user asked, so it also tries one
// that did not answer before.
func (rt *MCPRuntime) Status(ctx context.Context, name string) MCPStatus {
	profile, _, _ := rt.profileSnapshot()
	server, ok := profile.MCPServer(name)
	if !ok {
		return MCPStatus{State: "not connected"}
	}
	st := MCPStatus{MissingEnv: missingEnvRefs(server)}
	if !server.Enabled {
		st.State = "disabled"
		return st
	}
	mgr := rt.LiveManager()
	if mgr == nil {
		st.State = "not connected"
		return st
	}
	mgr.Retry(name)
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	list, err := mgr.Tools(cctx, name)
	if err != nil {
		st.State = "down"
		st.Err = redact.String(err.Error())
		return st
	}
	st.State = "connected"
	st.ToolsKnown = true
	st.Tools = len(list)
	names := make([]string, 0, len(list))
	for _, t := range list {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	st.ToolNames = names
	return st
}

func missingEnvRefs(s config.MCPServer) []string {
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		for {
			i := strings.Index(v, "${")
			if i < 0 {
				return
			}
			rest := v[i+2:]
			j := strings.Index(rest, "}")
			if j < 0 {
				return
			}
			name := rest[:j]
			if name != "" && os.Getenv(name) == "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
			v = rest[j+1:]
		}
	}
	keys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(s.Env[k])
	}
	hkeys := make([]string, 0, len(s.Headers))
	for k := range s.Headers {
		hkeys = append(hkeys, k)
	}
	sort.Strings(hkeys)
	for _, k := range hkeys {
		add(s.Headers[k])
	}
	sort.Strings(out)
	return out
}
