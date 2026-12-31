package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// StartAppName is the tool that starts an app on the user's machine. The agent
// asks the user and starts it; this package only checks the command.
const StartAppName = "start_app"

// StartCommand is how the user can start the app of a turn, as finish names it.
type StartCommand struct {
	Command string `json:"command"`
	Port    int    `json:"port"`
	// Cwd is the folder when an app starts again; finish names none.
	Cwd string `json:"cwd,omitempty"`
}

type startAppTool struct {
	shell *shellTool
	// pending says that changes wait in the sandbox: the page can be one of them. The
	// call is checked again before the app starts. It can be nil.
	pending func() bool
}

// newStartApp checks a command like one of run_shell on the host: it gets no
// box and no scratch folder.
func newStartApp(g *safety.Guard, docsTask bool, extra []string) *startAppTool {
	return &startAppTool{shell: newShell(g, io.Discard, false, docsTask).withExtraSensitive(extra)}
}

func (t *startAppTool) setView(v fileView) {
	if !v.box.Off() {
		t.pending = func() bool { return v.box.Waiting(context.Background()) > 0 }
	}
}

func (t *startAppTool) setConfig(p configPort) { t.shell.setConfig(p) }

func (t *startAppTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: StartAppName,
		Description: "Start the project's app or server on the user's machine and keep it running, so that the user can use it. The user is asked every time. " +
			"Only when the user asks to start, run or open the app; for a check use run_shell, and otherwise name start_command in finish. " +
			"A folder with only an HTML page is an app too: leave command out then, and Konsolai shows the folder. " +
			"It runs in the real project, with network, and one app runs for each project. Changes that wait in the sandbox come first: the app then starts after the user kept them.",
		Parameters: WithDescription(`{"type":"object","properties":{"command":{"type":"string","description":"The command that keeps the app running, in the foreground. It installs nothing. Leave it out only for a folder with an HTML page and no server."},"port":{"type":"integer","description":"The port it answers on. Leave it out when you do not know it."},"cwd":{"type":"string","description":"Folder of the project, relative to the current directory. Defaults to the current directory."}}}`),
	}}
}

type startAppArgs struct {
	Described
	Command string `json:"command"`
	Port    int    `json:"port"`
	Cwd     string `json:"cwd"`
}

// StartAppAction is a checked start_app call.
type StartAppAction struct {
	shell *shellAction
	port  int
}

func (t *startAppTool) Prepare(rawArgs string) (Action, error) {
	var args startAppArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode start_app: %w", err)
	}
	if args.Port < 0 || args.Port > 65535 {
		return nil, errors.New("tools: start_app: port must be between 1 and 65535")
	}
	page := strings.TrimSpace(args.Command) == ""
	if page {
		var ok bool
		if args.Command, args.Port, ok = pageServer(); !ok {
			return nil, errors.New("tools: start_app: command is required: nothing here can show the page by itself")
		}
	}
	raw, _ := json.Marshal(shellArgs{Cmd: args.Command, Cwd: args.Cwd})
	prepared, err := t.shell.Prepare(string(raw))
	if err != nil {
		return nil, errors.New(strings.Replace(err.Error(), "run_shell", StartAppName, 1))
	}
	a := prepared.(*shellAction)
	switch {
	case page && !onlyPages(a.cwd) && (t.pending == nil || !t.pending()):
		return nil, errors.New("tools: start_app: command is required: this is not a folder with only an HTML page")
	case a.createCwd || !within(a.guard.Root(), a.cwd):
		return nil, errors.New("tools: start_app: the app runs in a folder of the project that exists")
	case a.sensitive != "":
		return nil, fmt.Errorf("tools: start_app: the command writes a file that runs code later (%s); start_app only starts the app", a.sensitive)
	case safety.InstallNote(a.cmd) != "":
		return nil, errors.New("tools: start_app: install packages with run_shell first; start_app only starts the app")
	}
	return &StartAppAction{shell: a, port: args.Port}, nil
}

// StartAppCall are the arguments of a start_app call for a named start command.
func StartAppCall(c StartCommand) string {
	raw, _ := json.Marshal(struct {
		Command string `json:"command"`
		Port    int    `json:"port,omitempty"`
		Cwd     string `json:"cwd,omitempty"`
	}(c))
	return string(raw)
}

func (a *StartAppAction) Summary() string  { return "start the app: " + CommandHeadline(a.shell.cmd) }
func (a *StartAppAction) Preview() string  { return a.shell.cmd }
func (a *StartAppAction) Kind() ActionKind { return Mutating }

func (a *StartAppAction) PlanCommand() string  { return a.shell.cmd }
func (a *StartAppAction) EffectiveCwd() string { return a.shell.cwd }

// Port is where the app answers, or 0.
func (a *StartAppAction) Port() int { return a.port }

// Folder is where the app runs, relative to the project root.
func (a *StartAppAction) Folder() string {
	rel, err := filepath.Rel(a.shell.guard.Root(), a.shell.cwd)
	if err != nil {
		return "."
	}
	return filepath.ToSlash(rel)
}

// Env is the environment of a command on the host.
func (a *StartAppAction) Env() []string { return a.shell.hostEnv() }

func (a *StartAppAction) Run(context.Context) (Result, error) {
	return Result{}, errors.New("start_app needs the user's yes")
}
