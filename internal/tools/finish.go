package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
)

type finishTool struct {
	// tryFirst offers the check argument, startApps the start command, and look
	// the page that Konsolai opens in a try-first turn.
	tryFirst, startApps, look bool
}

func (t *finishTool) setView(v fileView) { t.tryFirst = !v.box.Off() && v.box.TryFirst }

// AnswerShape says how long the final answer is. The files, the commands and
// their results are on the screen already, so the answer does not repeat them.
const AnswerShape = "When something changed, write at most six short lines: what works now, how to start it, and what was not checked. " +
	"No list of files, no list of the commands that ran, no headings: the user sees those anyway. " +
	"An answer to a question is as long as it needs to be. Plain Markdown, no emojis, no em dashes."

// WithStartCommand changes AnswerShape in a text for a turn whose finish has
// start_command: the page has a button for it, and the terminal a line.
func WithStartCommand(text string) string {
	return strings.ReplaceAll(text, " how to start it,", " how to start it only when start_command cannot say it,")
}

// tryFirstFinish names the command that Konsolai runs again before it asks the
// user.
const tryFirstFinish = `,"check":{"type":"string","description":"The one command that shows best that the result works, exactly as you ran it with run_shell in this turn. One plain command or a chain with && only, so that its exit code shows whether it passed; 2>&1 | tail -20 at the end is fine. It runs once more on the final files, without network, before the user decides. Leave it out when nothing can be checked."}`

// startFinish names the command behind the button "Start it".
const startFinish = `,"start_command":{"type":"string","description":"Only for an app or a server that the user can start: the command that keeps it running, from the current directory, such as cd web && npm start, or python3 -m http.server 8000 --bind 127.0.0.1 for a folder with only an HTML page. The user starts it with one click, so the summary does not repeat it."},"start_port":{"type":"integer","description":"The port that start_command answers on, when you know it."}`

// lookFinish names the page that Konsolai looks at.
const lookFinish = `,"page":{"type":"string","description":"Only when you changed how a page looks or works, also one that the server writes: its address in the app, such as /cart, or / for the start page. When a server shows it, name start_command too. Konsolai opens it in a browser in the sandbox before the user decides."}`

// lookStart is startFinish for a turn that cannot start an app for the user.
const lookStart = `,"start_command":{"type":"string","description":"Only when you changed a page that a server of the project shows: the command that keeps this server running, from the current directory, such as npm start or cd web && npm start. Konsolai runs it in the sandbox to look at the page."},"start_port":{"type":"integer","description":"The port that start_command answers on, when you know it."}`

func (t *finishTool) looks() bool { return t.look && t.tryFirst }

func (t *finishTool) Spec() llm.ToolSpec {
	check := ""
	if t.tryFirst {
		check = tryFirstFinish
	}
	if t.looks() {
		check += lookFinish
		if !t.startApps {
			check += lookStart
		}
	}
	shape := AnswerShape
	if t.startApps {
		check += startFinish
		shape = WithStartCommand(shape)
	}
	return llm.ToolSpec{
		Type: "function",
		Function: llm.FunctionSpec{
			Name:        "finish",
			Description: "End the task. Call exactly once, after all work is done, with the final answer the user reads. " + shape,
			Parameters:  WithDescription(`{"type":"object","properties":{"summary":{"type":"string","description":"Final answer for the user."}` + check + `},"required":["summary"]}`),
		},
	}
}

type finishArgs struct {
	Described
	Summary string `json:"summary"`
	Check   string `json:"check"`
	Start   string `json:"start_command"`
	Port    int    `json:"start_port"`
	Page    string `json:"page"`
}

type finishAction struct {
	summary, check string
	start          *StartCommand
	look           *LookAt
}

// LookAt is how a finish call says to open the page that changed.
type LookAt struct {
	Page  string
	Start StartCommand // Command is "" when the call names none
}

func (t *finishTool) Prepare(rawArgs string) (Action, error) {
	var args finishArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode finish: %w", err)
	}
	if strings.TrimSpace(args.Summary) == "" {
		return nil, errors.New("tools: finish: summary is required")
	}
	a := &finishAction{summary: args.Summary, check: args.Check}
	start := StartCommand{Command: strings.TrimSpace(args.Start), Port: args.Port}
	if args.Port < 0 || args.Port > 65535 {
		start.Port = 0
	}
	if start.Command != "" && t.startApps {
		a.start = &start
	}
	if t.looks() {
		a.look = &LookAt{Page: strings.TrimSpace(args.Page), Start: start}
	}
	return a, nil
}

func (a *finishAction) Summary() string  { return "finish" }
func (a *finishAction) Preview() string  { return a.summary }
func (a *finishAction) Kind() ActionKind { return Final }

// CheckCommand is the command that the call names as the turn's check.
func (a *finishAction) CheckCommand() string { return a.check }

// CheckPlace splits the check that finish names as run_shell splits a command:
// the command without a leading cd, and the folder that it runs in. folder is
// empty when the check names none.
func CheckPlace(guard *safety.Guard, check string) (cmd, folder string) {
	cmd, dir, ok := rewriteLeadingCD(strings.TrimSpace(check), "")
	switch {
	case !ok:
		return cmd, ""
	case dir == ScratchCwd:
		return cmd, boxScratch
	case guard != nil:
		if abs, err := guard.ResolvePath(dir); err == nil {
			return cmd, abs
		}
	}
	return cmd, dir
}

func (a *finishAction) Run(ctx context.Context) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return Result{Output: a.summary, Final: true, Check: a.check, Start: a.start, Look: a.look}, nil
}
