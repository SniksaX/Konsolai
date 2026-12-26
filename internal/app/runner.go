// Package app builds the shared turn runner. The one-shot and REPL entry points
// and the local web server construct the same runner here.
package app

import (
	"io"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// RunnerOptions constructs one turn.Runner. Callers supply the frontend pieces:
// writers for the legacy paths, a sink for the typed events and a confirmer /
// open-confirm hook for the questions.
type RunnerOptions struct {
	Profile    config.Profile
	Config     *configsvc.Service
	Client     *llm.Client
	FastClient *llm.Client
	Mem        *memory.Guard
	Runtime    *corestate.Runtime
	Out        io.Writer
	Err        io.Writer
	Version    string
	SlashHelp  string

	// AllowRemote is the entry's process-scoped --allow-remote consent for
	// non-interactive remote-model use (G2(a)). It answers no other question.
	AllowRemote bool

	// Sandbox is the process's sandbox engine. Every production entry sets it:
	// without one the model's shell commands run on the host.
	Sandbox sandbox.Engine
	// Apps keeps the apps that the user lets a turn start. Only an entry that
	// stays and that closes it sets it.
	Apps *apps.Manager

	// MCPRuntime is the process MCP runtime (turn.NewMCPRuntime). The terminal
	// and the web entry point build it once and pass it here so the runner and
	// the MCP tool bridge share the process corestate.
	MCPRuntime *turn.MCPRuntime
	// MCPPrivateConfirm asks once per process before a remote main model sees a
	// private MCP server. Nil refuses by default; --yes skips the prompt.
	MCPPrivateConfirm func(server string) (bool, error)
	OpenConfirm       func(bool) (agent.Confirmer, func(), error)
	ToolBusy          func(label string) func()
	ToolQuiet         func(label string, silence time.Duration) tools.QuietSink
}

// NewRunner returns a runner wired with the shared fields. Frontend-specific
// fields (sink, per-turn confirmer) are set by the caller when they are known.
func NewRunner(o RunnerOptions) *turn.Runner {
	r := &turn.Runner{
		Profile:    o.Profile,
		Config:     o.Config,
		Client:     o.Client,
		FastClient: o.FastClient,
		Mem:        o.Mem,
		Out:        o.Out,
		Err:        o.Err,
		Version:    o.Version,
		SlashHelp:  o.SlashHelp,
		Sandbox:    o.Sandbox,
		Apps:       o.Apps,
	}
	if o.AllowRemote {
		r.AllowRemote = true
	}
	if o.MCPRuntime != nil {
		r.MCPRuntime = o.MCPRuntime
	}
	if o.MCPPrivateConfirm != nil {
		r.MCPPrivateConfirm = o.MCPPrivateConfirm
	}
	if o.OpenConfirm != nil {
		r.OpenConfirm = o.OpenConfirm
	}
	if o.ToolBusy != nil {
		r.ToolBusy = o.ToolBusy
	}
	if o.ToolQuiet != nil {
		r.ToolQuiet = o.ToolQuiet
	}
	if o.Runtime != nil {
		r.Runtime = o.Runtime
	}
	return r
}
