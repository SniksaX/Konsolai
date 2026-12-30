package commands

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/clip"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
)

type Arg struct {
	Name     string
	Help     string
	Required bool
}

type Command struct {
	Name     string
	Aliases  []string
	Usage    string
	Summary  string
	Example  string
	Args     []Arg
	Tree     func(*Env) []Choice
	ReplOnly bool
	Run      func(ctx context.Context, env *Env, args []string) int
	// RunResult is the data path. When set, Dispatch renders the returned
	// result through the terminal frontend and returns its exit code; the
	// legacy Run stays for commands that are not migrated yet.
	RunResult func(ctx context.Context, env *Env, args []string) (result.Result, error)
	// UseResult picks the data path by arguments when both Run and RunResult
	// are set. A nil UseResult always prefers RunResult.
	UseResult func(ctx context.Context, env *Env, args []string) bool
}

func (c Command) HasRequiredArgs() bool {
	for _, a := range c.Args {
		if a.Required {
			return true
		}
	}
	return false
}

func (c Command) TakesArgs() bool {
	return len(c.Args) > 0
}

type Env struct {
	Runner  *turn.Runner
	Mem     *memory.Guard
	Profile config.Profile
	Copy    func(ctx context.Context, text string) (string, error)
	Out     io.Writer
	Err     io.Writer
	Cwd     string
	Yes     bool
	Version string
	Plain   bool
	Undo    func(ctx context.Context, ia interaction.Interactor) int
	// CurrentSession is the id of the session that is open, or "". It is nil outside
	// the REPL.
	CurrentSession func() string
	// OnSession hears in which session a turn of a command ran, or is nil.
	OnSession    func(id string)
	Remember     func(ctx context.Context, args []string) int
	Facts        func(ctx context.Context) int
	Forget       func(ctx context.Context, args []string) int
	Prune        func(ctx context.Context) int
	LoadHistory  func(ctx context.Context, limit int) []histItem
	RunTurn      func(ctx context.Context, req turn.Request) turn.Result
	CloseAll     func(ctx context.Context) error
	InRepl       bool
	OnCwd        func(dir string) error
	OnYes        func(on bool)
	OnTrace      func(on bool)
	OnNewSession func()
	OnCompact    func(ctx context.Context) int
	OnExit       func() int
	OnCmd        func() int
	OnCmdClear   func()
	OnClear      func()
	FailedShell  func() (cmd string, exit int, output string, ok bool)
	Embed        *embed.Client
	ProjectID    *int64
	ConfigPath   string
	// ConfigSvc is the process config service. When set, the read-only /config
	// forms use it; ConfigPath stays for frontends and tests without a service.
	ConfigSvc *configsvc.Service
	Session   map[string]string
	MCP       MCPManager
	// Apps are the apps that turns of this process started; nil has none.
	Apps *apps.Manager
	// Sandbox reports the shell sandbox; nil shows nothing.
	Sandbox *SandboxInfo
	seen    *serverSeen
	// Interactor is the typed confirmation seam. When set, commands that
	// confirm through the adapter ask it first and fall back to Confirm only
	// when it is nil.
	Interactor interaction.Interactor
}

func (e *Env) out() io.Writer {
	if e != nil && e.Out != nil {
		return e.Out
	}
	return os.Stdout
}

func (e *Env) errw() io.Writer {
	if e != nil && e.Err != nil {
		return e.Err
	}
	return os.Stderr
}

func (e *Env) copy(ctx context.Context, text string) (string, error) {
	if e != nil && e.Copy != nil {
		return e.Copy(ctx, text)
	}
	return clip.Copy(ctx, text)
}

type Registry struct {
	cmds []Command
}

// extra commands registered by build-tagged files; empty by default.
var extra []Command

// RegisterExtra adds a command, with its argument tree, to the registry that
// Default builds. Call it from an init in a build-tagged file.
func RegisterExtra(cmd Command) {
	extra = append(extra, cmd)
}

func New(cmds ...Command) *Registry {
	return &Registry{cmds: cmds}
}

func (r *Registry) SlashLines() string {
	if r == nil {
		return ""
	}
	var b strings.Builder
	for _, c := range r.cmds {
		fmt.Fprintf(&b, "/%s: %s\n", c.Name, c.Summary)
	}
	return b.String()
}

func (r *Registry) All() []Command { return r.cmds }

func (r *Registry) Lookup(name string) *Command {
	name = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "/")
	for i := range r.cmds {
		c := &r.cmds[i]
		if c.Name == name {
			return c
		}
		for _, a := range c.Aliases {
			if a == name {
				return c
			}
		}
	}
	return nil
}

func (r *Registry) Dispatch(ctx context.Context, env *Env, name string, args []string) int {
	c := r.Lookup(name)
	if c == nil {
		msg := "unknown command /" + strings.TrimPrefix(name, "/") + "; see /help"
		if sug := r.suggest(name); sug != "" {
			msg += "\ndid you mean /" + sug + "?"
		}
		fmt.Fprintln(env.errw(), msg)
		return 2
	}
	if c.ReplOnly && (env == nil || !env.InRepl) {
		fmt.Fprintln(env.errw(), "/"+c.Name+" is only available in the REPL")
		return 2
	}
	useResult := c.RunResult != nil
	if useResult && c.UseResult != nil {
		useResult = c.UseResult(ctx, env, args)
	}
	if useResult {
		res, err := c.RunResult(ctx, env, args)
		if err != nil {
			fmt.Fprintln(env.errw(), err)
			return 1
		}
		ui.ApplyResultEffects(env.out(), res.SideEffects)
		renderer := ui.NewResultRenderer(ui.ResultOptions{Out: env.out(), Err: env.errw(), Plain: env.Plain})
		if err := renderer.Render(res); err != nil {
			fmt.Fprintln(env.errw(), err)
			return 1
		}
		return res.ExitCode
	}
	if c.Run == nil {
		fmt.Fprintln(env.errw(), "command /"+c.Name+" has no implementation")
		return 1
	}
	return c.Run(ctx, env, args)
}

func (r *Registry) suggest(name string) string {
	name = strings.TrimPrefix(strings.ToLower(name), "/")
	best := ""
	bestD := 3
	for _, c := range r.cmds {
		d := editDist(name, c.Name)
		if d < bestD {
			bestD = d
			best = c.Name
		}
		for _, a := range c.Aliases {
			d := editDist(name, a)
			if d < bestD {
				bestD = d
				best = c.Name
			}
		}
	}
	if bestD <= 2 {
		return best
	}
	return ""
}

func editDist(a, b string) int {
	if a == b {
		return 0
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 {
		return len(rb)
	}
	if len(rb) == 0 {
		return len(ra)
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			cur[j] = del
			if ins < cur[j] {
				cur[j] = ins
			}
			if sub < cur[j] {
				cur[j] = sub
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func commandNames(c Command) string {
	s := "/" + c.Name
	for _, a := range c.Aliases {
		s += ", /" + a
	}
	return s
}

func (c Command) DisplayNames() string { return commandNames(c) }

// runHelp is the compatibility wrapper for the legacy Run field; the data path
// is helpData and Dispatch prefers Command.RunResult.
func runHelp(ctx context.Context, env *Env, args []string) int {
	res, err := helpData(ctx, env, args)
	return renderCommandResult(env, res, err)
}

// helpArgs lists a command's arguments as " <required> [optional]".
func helpArgs(c Command) string {
	var b strings.Builder
	for _, a := range c.Args {
		if a.Required {
			b.WriteString(" <" + a.Name + ">")
		} else {
			b.WriteString(" [" + a.Name + "]")
		}
	}
	return b.String()
}

func Default() *Registry {
	cmds := []Command{
		Command{Name: "help", Usage: "help", Summary: "Show this list of commands", Example: "/help", Run: runHelp, RunResult: helpData},
		Command{Name: "copy", Usage: "copy answer|all|code|cmd [n]", Summary: "Copy the last answer, pair, code block or command",
			Args: []Arg{{Name: "what", Help: "answer, all, code or cmd", Required: true}, {Name: "n", Help: "how many (max 5)"}},
			Tree: copyTree, Example: "/copy code", Run: runCopy},
		Command{Name: "history", Usage: "history [n] [--here]", Summary: "List recent sessions",
			Args: []Arg{{Name: "n", Help: "how many sessions"}, {Name: "here", Help: "current project only"}},
			Tree: nTree("<n>  sessions, default 10, max 50", 1, 50), Example: "/history 5", Run: runHistory, RunResult: historyData},
		Command{Name: "show", Usage: "show <n>", Summary: "Reprint a session's prompts and answers",
			Args: []Arg{{Name: "n", Help: "session index", Required: true}}, Tree: nTree("<n>", 1, 50), Example: "/show 1", RunResult: showData},
		Command{Name: "resume", Usage: "resume <n> \"<request>\"", Summary: "Continue session n with a new request",
			Args: []Arg{{Name: "n", Help: "session index", Required: true}, {Name: "request", Help: "the next prompt", Required: true}},
			Tree: resumeTree, Example: "/resume 1 \"continue\"", Run: runResume},
		Command{Name: "new", Usage: "new", Summary: "Close resumable sessions so the next request starts fresh", Example: "/new", Run: runNew, RunResult: newData},
		Command{Name: "exit", Aliases: []string{"quit"}, Usage: "exit", Summary: "Leave the REPL", Example: "/exit", ReplOnly: true, Run: runExit},
		Command{Name: "clear", Usage: "clear", Summary: "Clear the screen", Example: "/clear", ReplOnly: true, Run: runClear},
		Command{Name: "cd", Usage: "cd <dir>", Summary: "Change the working directory",
			Args: []Arg{{Name: "dir", Help: "directory to enter", Required: true}}, Tree: cdTree, Example: "/cd ..", ReplOnly: true, Run: runCD},
		Command{Name: "cmd", Usage: "cmd [clear|forget]", Summary: "Toggle shell mode",
			Args: []Arg{{Name: "clear", Help: "clear the screen"}, {Name: "forget", Help: "drop the shell context"}},
			Tree: cmdTree, Example: "/cmd", ReplOnly: true, Run: runCmd},
		Command{Name: "remote", Usage: "remote allow", Summary: "Forget a declined remote confirmation",
			Args: []Arg{{Name: "action", Help: "allow", Required: true}},
			Tree: func(*Env) []Choice {
				return []Choice{{Value: "allow", Description: "forget a declined remote confirmation"}}
			},
			Example: "/remote allow", ReplOnly: true, Run: runRemote},
		Command{Name: "yes", Usage: "yes on|off", Summary: "Auto-approve for this REPL session",
			Args: []Arg{{Name: "mode", Help: "on or off", Required: true}}, Tree: onOffTree("Auto-approve for this session", "Ask before mutating actions"), Example: "/yes on", ReplOnly: true, Run: runYes},
		Command{Name: "trace", Usage: "trace on|off", Summary: "Toggle per-call traces",
			Args: []Arg{{Name: "mode", Help: "on or off", Required: true}}, Tree: onOffTree("Print per-call traces", "Hide per-call traces"), Example: "/trace on", ReplOnly: true, Run: runTrace},
		Command{Name: "think", Usage: "think on|off|auto", Summary: "Override thinking for this session",
			Args: []Arg{{Name: "mode", Help: "on, off or auto", Required: true}}, Tree: thinkCmdTree, Example: "/think auto", ReplOnly: true, Run: runThink},
		Command{Name: "model", Usage: "model", Summary: "Show model, window and endpoint", Example: "/model", ReplOnly: true, Run: runModel},
		Command{Name: "compact", Usage: "compact", Summary: "Summarize earlier messages in this session", Example: "/compact", ReplOnly: true, Run: runCompact},
		Command{Name: "undo", Usage: "undo", Summary: "Restore files changed in recent sessions", Example: "/undo", Run: runUndo},
		Command{Name: "diff", Usage: "diff [n]", Summary: "Show file diffs from a session",
			Args: []Arg{{Name: "n", Help: "session index"}}, Tree: nTree("<n>  session, default 1, max 50", 1, 50), Example: "/diff", RunResult: diffData},
		Command{Name: "run", Usage: "run [k]", Summary: "Run a bash/sh block from the last answer",
			Args: []Arg{{Name: "k", Help: "block index"}}, Tree: nTree("<k>  block index", 1, 50), Example: "/run", Run: runRun},
		Command{Name: "output", Usage: "output [n]", Summary: "Reprint the full output of a recent command",
			Args: []Arg{{Name: "n", Help: "how many lines"}}, Tree: nTree("<n>  how many, max 5", 1, 5), Example: "/output", RunResult: outputData},
		Command{Name: "status", Usage: "status", Summary: "Show version, model, database and environment", Example: "/status", RunResult: statusData},
		Command{Name: "config", Usage: "config path|show|validate|diff|init [--force|--from-current]", Summary: "Show or write the YAML config",
			Args: []Arg{{Name: "action", Help: "path, show, validate, diff or init", Required: true}}, Tree: configTree, Example: "/config validate", Run: runConfig, RunResult: configData},
		Command{Name: "set", Usage: "set [name] [value] [--session]", Summary: "Show or change a setting",
			Args: []Arg{{Name: "name", Help: "setting name or path"}, {Name: "value", Help: "value, or default"}}, Tree: setTree, Example: "/set theme glacier", Run: runSet, RunResult: runSetData, UseResult: setUsesData},
		Command{Name: "mcp", Usage: "mcp [list|tools <name>|test <name>]", Summary: "List, inspect or test MCP servers",
			Args: []Arg{{Name: "action", Help: "list, tools or test"}}, Tree: mcpTree, Example: "/mcp tools files", Run: runMCP},
		Command{Name: "models", Usage: "models", Summary: "Show configured models", Example: "/models", Run: runModels, RunResult: modelsData},
		Command{Name: "theme", Usage: "theme [name]", Summary: "List palettes or apply one",
			Args: []Arg{{Name: "name", Help: "theme name"}}, Tree: themeCmdTree, Example: "/theme glacier", Run: runTheme},
		Command{Name: "index", Usage: "index [path]|status|clear", Summary: "Index the project for recall",
			Args: []Arg{{Name: "action", Help: "path, status or clear"}}, Tree: indexTree, Example: "/index status", Run: runIndex},
		Command{Name: "recall", Usage: "recall \"<query>\" [--scope X]", Summary: "Search indexed memory without calling the model",
			Args: []Arg{{Name: "query", Help: "search text", Required: true}}, Tree: recallTree, Example: "/recall \"auth\"", RunResult: recallData},
		Command{Name: "remember", Usage: "remember [--project] \"<fact>\"", Summary: "Store a fact",
			Args: []Arg{{Name: "fact", Help: "the fact to store", Required: true}}, Tree: rememberTree, Example: "/remember \"use gofmt\"", Run: runRemember, RunResult: rememberData},
		Command{Name: "facts", Usage: "facts", Summary: "List remembered facts", Example: "/facts", RunResult: factsData},
		Command{Name: "effort", Usage: "effort [low|medium|max]", Summary: "Set the effort of the next turn",
			Args: []Arg{{Name: "preset", Help: "low, medium or max"}}, Tree: effortTree, Example: "/effort max", ReplOnly: true, Run: runEffort},
		Command{Name: "agents", Usage: "agents", Summary: "List the sub-agents of the last turn", Example: "/agents", RunResult: agentsData},
		Command{Name: "apps", Usage: "apps [stop|start [id]]", Summary: "List the apps that Konsolai started, stop one, or start one again",
			Args: []Arg{{Name: "action", Help: "stop or start"}, {Name: "id", Help: "the app, when it is not of this project"}}, Tree: appsTree, Example: "/apps stop", RunResult: appsData},
		Command{Name: "project", Usage: "project [action] [...]", Summary: "Share files and rules between sessions",
			Args: []Arg{{Name: "action", Help: "show, new, use, leave, add, remove, note, rules, rename, folder or delete"}}, Tree: projectTree, Example: "/project add notes.md", Run: runProject},
		Command{Name: "team", Usage: "team [card] [job] | team drop <card>", Summary: "Let a team do a job, or list the team cards and open runs",
			Args: []Arg{{Name: "card", Help: "the name of a team card, or drop"}, {Name: "job", Help: "what the team should do"}}, Tree: teamTree, Example: "/team shop add a search page", Run: runTeam},
		Command{Name: "forget", Usage: "forget user|project <id>", Summary: "Delete a fact",
			Args: []Arg{{Name: "scope", Help: "user or project", Required: true}, {Name: "id", Help: "fact id", Required: true}},
			Tree: forgetTree, Example: "/forget user 3", Run: runForget, RunResult: forgetData},
		Command{Name: "prune", Usage: "prune", Summary: "Prune old sessions now", Example: "/prune", Run: runPrune, RunResult: pruneData},
		Command{Name: "stats", Usage: "stats [today|week|all]", Summary: "Show calls, tokens, and latency",
			Args: []Arg{{Name: "window", Help: "today, week, or all"}}, Tree: statsTree, Example: "/stats week", Run: runStats, RunResult: statsData},
		Command{Name: "doctor", Usage: "doctor", Summary: "Check config, endpoints, database, and local tools", Example: "/doctor", Run: runDoctor, RunResult: doctorData},
		Command{Name: "save", Usage: "save [file] [--force]", Summary: "Write the last answer to a Markdown file",
			Args: []Arg{{Name: "file", Help: "output path"}}, Tree: fileTree, Example: "/save", Run: runSave, RunResult: saveData},
		Command{Name: "pdf", Usage: "pdf [file] [--force]", Summary: "Render the last answer to a PDF",
			Args: []Arg{{Name: "file", Help: "output path"}}, Tree: fileTree, Example: "/pdf", Run: runPDF, RunResult: pdfData},
		Command{Name: "explain", Usage: "explain", Summary: "Explain the last failed shell command (set PROMPT_COMMAND=\"history -a\")",
			Example: "/explain", Run: runExplain},
	}
	return New(append(cmds, extra...)...)
}

func NoteUseSlash(w io.Writer, name string) {
	fmt.Fprintln(w, ui.Current().Muted("note: use /"+name))
}
