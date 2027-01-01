package tools

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/repo"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/staging"
)

type ActionKind int

const (
	ReadOnly ActionKind = iota
	Mutating
	Plan
	Final
)

type FileLister func(ctx context.Context) ([]string, error)

type FileChange struct {
	Path          string
	ExistedBefore bool
	Before        []byte
	AfterHash     string
	Diff          string
}

type WebCache interface {
	Get(ctx context.Context, url string) (title, text string, ok bool)
	Put(ctx context.Context, url, title, text string, ttl time.Duration) error
}

type NopWebCache struct{}

func (NopWebCache) Get(context.Context, string) (string, string, bool) { return "", "", false }
func (NopWebCache) Put(context.Context, string, string, string, time.Duration) error {
	return nil
}

type FactStore interface {
	Add(ctx context.Context, fact, scope string) error
}

// ErrNoFactStore says the process has no memory to store a fact in.
var ErrNoFactStore = errors.New("tools: memory is not configured")

type NopFactStore struct{}

func (NopFactStore) Add(context.Context, string, string) error { return ErrNoFactStore }

func (k ActionKind) String() string {
	switch k {
	case ReadOnly:
		return "readonly"
	case Mutating:
		return "mutating"
	case Plan:
		return "plan"
	case Final:
		return "final"
	default:
		return "unknown"
	}
}

type Tool interface {
	Spec() llm.ToolSpec
	Prepare(rawArgs string) (Action, error)
}

type Action interface {
	Summary() string
	Preview() string
	Kind() ActionKind
	Run(ctx context.Context) (Result, error)
}

type Result struct {
	Output  string
	IsError bool
	Final   bool
	Meta    string
	Change  *FileChange
	// Draft names a project file that was written in the sandbox only. Change
	// is then nil: the project did not change.
	Draft string
	// Check is the command a finish call names as the turn's check, or "".
	Check string
	// Start is how a finish call says that the user can start the app, or nil.
	Start *StartCommand
	// Look is the page that a finish call names, or nil in a turn without a look.
	Look *LookAt
	// ReadStart and ReadEnd are the 1-based inclusive lines a read_file
	// actually returned. They are zero for other tools and for a read that
	// showed no line, so a caller never treats an unshown range as read.
	ReadStart int
	ReadEnd   int
	// Bytes and Lines are typed display counts for the frontend. They never
	// replace Output, which stays the exact text the model sees.
	Bytes int
	Lines int
	// HiddenLines is how many live output lines the shell line limiter
	// withheld. The frontend prints the notice; the tool does not format it.
	HiddenLines int
	// ExitCode is the process exit status for a completed shell call (nil for
	// tools with no process and for old/unknown results). A killed process is a
	// negative code; a timeout carries the last known code.
	ExitCode *int
	// Dropped says that a command with network ran, but that nothing it wrote was
	// taken. ExitCode is its exit code when that is known.
	Dropped bool
	// NoTests says that the output of a shell call shows a test run that
	// executed no test. Cut says that it ended with "| tail" and that the end of
	// the output shows no test, so nobody knows whether one ran.
	NoTests, Cut bool
	// ErrorLine is the first meaningful stderr/output line of a failed shell
	// call (empty for success); the trace shows it truncated and redacted.
	ErrorLine string
}

type Options struct {
	ReadOnlyShell       bool
	DocsTask            bool
	Request             string
	OnWebFetch          func(url, title, text string)
	Recall              RecallFunc
	DisplayLines        int
	ShellDefaultTimeout time.Duration
	ShellMaxTimeout     time.Duration
	ShellWaitDelay      time.Duration
	DisableWeb          bool
	// AskHosts asks before every web_fetch, also of a host that is known to be public,
	// and lets no page send the call on to another host.
	AskHosts bool
	// Search is the web search of the turn, see NewSearch; nil offers none.
	Search *Search
	// Chat makes recall the one of a chat, see ChatRegistry.
	Chat bool
	// Busy draws a live spinner while one call runs; nil draws nothing.
	Busy Busy
	// Quiet draws a spinner only after the shell child stays silent; nil
	// passes the output through without one.
	Quiet Quiet
	// ExtraSensitive are project-relative globs that run code later and need
	// their own confirmation (config safety.extra_sensitive_paths). It is the
	// fallback when Config is nil; with a service the snapshot's list wins.
	ExtraSensitive []string
	// Config is the process ConfigService. When set, the protected file tools
	// ask it for protection, masking, shell checks and classifier inputs. A nil
	// service keeps the historical internal/config behaviour for tests and
	// frontends that never build one.
	Config *configsvc.Service
	// Scratch is the turn's scratch directory for run_shell cwd "scratch";
	// nil keeps "scratch" an ordinary project path.
	Scratch *Scratch
	// Box is the turn's sandbox for run_shell; nil runs commands on the host.
	Box *staging.Box
	// StartApps offers start_app, and the start command in finish. The caller sets
	// it only where a user can answer and the process stays.
	StartApps bool
	// Look offers the page in finish, for a turn that looks at it.
	Look bool
	// SessionID names the session, for what is remembered during it.
	SessionID string
}

const DocsSourceReject = "docs tasks may not create or modify source files; write Markdown and use export_doc for PDF/HTML"

func DocsPathAllowed(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown", ".txt", ".mmd", ".svg", ".png", ".csv", ".json", ".yaml", ".yml":
		return true
	}
	return false
}

type Registry struct {
	tools  []Tool
	byName map[string]Tool
}

func NewRegistry(g *safety.Guard, out io.Writer, files FileLister, cache WebCache, facts FactStore, opts ...Options) *Registry {
	var o Options
	if len(opts) > 0 {
		o = opts[0]
	}
	if files == nil {
		files = func(context.Context) ([]string, error) { return nil, nil }
	}
	if cache == nil {
		cache = NopWebCache{}
	}
	if facts == nil {
		facts = NopFactStore{}
	}
	view := fileView{guard: g, box: o.Box}
	files = view.files(files, repo.Ignored)
	shell := newShellLimit(g, out, o.ReadOnlyShell, o.DocsTask, o.DisplayLines).withLimits(o.ShellDefaultTimeout, o.ShellMaxTimeout, o.ShellWaitDelay).withExtraSensitive(o.ExtraSensitive)
	shell.quiet = o.Quiet
	shell.scratch = o.Scratch
	shell.box = o.Box
	shell.session = o.SessionID
	export := newExportDoc(g).withExtraSensitive(o.ExtraSensitive)
	export.busy = o.Busy
	list := []Tool{
		shell,
		newWriteFile(g, o.DocsTask).withExtraSensitive(o.ExtraSensitive),
		newReadFile(g),
		newListDir(g),
		newSearch(g, files),
		newFindFiles(g, files),
		newEditFile(g, o.DocsTask).withExtraSensitive(o.ExtraSensitive),
		newProposePlan(o.DocsTask, o.Request).withGuard(g).withExtraSensitive(configPort{svc: o.Config}.classifierExtra(o.ExtraSensitive)),
		newRemember(facts),
	}
	if !o.DisableWeb {
		web := newWebFetch(cache, o.OnWebFetch)
		web.busy, web.askHosts = o.Busy, o.AskHosts
		list = append(list, web)
		if o.Search != nil && !o.Search.off.Load() {
			list = append(list, &webSearchTool{search: o.Search, busy: o.Busy})
		}
	}
	list = append(list,
		newRecall(o.Recall, o.Chat),
		export,
		newOutline(g, files),
		&finishTool{startApps: o.StartApps, look: o.Look},
	)
	if o.StartApps {
		list = append(list, newStartApp(g, o.DocsTask, o.ExtraSensitive))
	}
	port := configPort{svc: o.Config}
	for _, t := range list {
		if c, ok := t.(interface{ setConfig(configPort) }); ok {
			c.setConfig(port)
		}
		if c, ok := t.(interface{ setView(fileView) }); ok {
			c.setView(view)
		}
	}
	byName := make(map[string]Tool, len(list))
	for _, t := range list {
		byName[t.Spec().Function.Name] = t
	}
	return &Registry{tools: list, byName: byName}
}

func (r *Registry) Specs() []llm.ToolSpec {
	specs := make([]llm.ToolSpec, len(r.tools))
	for i, t := range r.tools {
		specs[i] = t.Spec()
	}
	return specs
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.byName[name]
	return t, ok
}

// Without returns a registry that does not offer the named tool.
func (r *Registry) Without(name string) *Registry {
	if r == nil {
		return nil
	}
	var list []Tool
	byName := make(map[string]Tool, len(r.tools))
	for _, t := range r.tools {
		n := t.Spec().Function.Name
		if n == name {
			continue
		}
		list = append(list, t)
		byName[n] = t
	}
	return &Registry{tools: list, byName: byName}
}

func (r *Registry) Named(names ...string) *Registry {
	keep := make(map[string]bool, len(names))
	for _, n := range names {
		keep[n] = true
	}
	var list []Tool
	byName := make(map[string]Tool)
	for _, t := range r.tools {
		n := t.Spec().Function.Name
		if keep[n] {
			list = append(list, t)
			byName[n] = t
		}
	}
	return &Registry{tools: list, byName: byName}
}

// IsReadOnlyTool reports a tool that declares every call read-only (an MCP
// tool classified read-only, or the MCP catalog search). A tool without the
// declaration is not read-only.
func IsReadOnlyTool(t Tool) bool {
	ro, ok := t.(interface{ ReadOnlyTool() bool })
	return ok && ro.ReadOnlyTool()
}

// Map returns a registry with every tool replaced by fn(tool); fn must keep
// the tool's name. The receiver is unchanged.
func (r *Registry) Map(fn func(Tool) Tool) *Registry {
	if r == nil {
		return nil
	}
	list := make([]Tool, 0, len(r.tools))
	byName := make(map[string]Tool, len(r.tools))
	for _, t := range r.tools {
		t = fn(t)
		list = append(list, t)
		byName[t.Spec().Function.Name] = t
	}
	return &Registry{tools: list, byName: byName}
}

// Hide keeps the named tool callable but removes it from the offered specs
// (group 4: the legacy blocking scout stays decodable for old calls, yet the
// model no longer sees it when the non-blocking agent tools are offered).
func (r *Registry) Hide(name string) *Registry {
	if r == nil {
		return r
	}
	list := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		if t.Spec().Function.Name == name {
			continue
		}
		list = append(list, t)
	}
	byName := make(map[string]Tool, len(r.byName))
	for k, v := range r.byName {
		byName[k] = v
	}
	return &Registry{tools: list, byName: byName}
}

// Replace swaps the named tool, keeping its place in the offered order (no
// tool is added: a missing name is a no-op). It is used to wrap finish with the
// lead's agent-task guard.
func (r *Registry) Replace(name string, tool Tool) *Registry {
	if r == nil || tool == nil {
		return r
	}
	list := make([]Tool, len(r.tools))
	copy(list, r.tools)
	byName := make(map[string]Tool, len(r.byName))
	for k, v := range r.byName {
		byName[k] = v
	}
	for i, existing := range list {
		if existing.Spec().Function.Name == name {
			list[i] = tool
			byName[name] = tool
			return &Registry{tools: list, byName: byName}
		}
	}
	return r
}
