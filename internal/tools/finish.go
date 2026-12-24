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
	// tryFirst offers the check argument.
	tryFirst bool
}

func (t *finishTool) setView(v fileView) { t.tryFirst = !v.box.Off() && v.box.TryFirst }

func newFinish() *finishTool { return &finishTool{} }

// tryFirstFinish names the command that Konsolai runs again before it asks the
// user.
const tryFirstFinish = `,"check":{"type":"string","description":"The one command that shows best that the result works, exactly as you ran it with run_shell in this turn. One plain command or a chain with && only, so that its exit code shows whether it passed; 2>&1 | tail -20 at the end is fine. It runs once more on the final files, without network, before the user decides. Leave it out when nothing can be checked."}`

func (t *finishTool) Spec() llm.ToolSpec {
	check := ""
	if t.tryFirst {
		check = tryFirstFinish
	}
	return llm.ToolSpec{
		Type: "function",
		Function: llm.FunctionSpec{
			Name:        "finish",
			Description: "End the task. Call exactly once, after all work is done, with the final answer the user reads: a short report with a one-line result, Changes bullets, Verification bullets and Notes (plain Markdown, no emojis, no em dashes). Do not start servers; put the command to run in the summary.",
			Parameters:  WithDescription(`{"type":"object","properties":{"summary":{"type":"string","description":"Final answer for the user: a short Markdown report with a one-line result, Changes, Verification and Notes."}` + check + `},"required":["summary"]}`),
		},
	}
}

type finishArgs struct {
	Described
	Summary string `json:"summary"`
	Check   string `json:"check"`
}

type finishAction struct {
	summary, check string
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
	return &finishAction{summary: args.Summary, check: args.Check}, nil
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
	return Result{Output: a.summary, Final: true, Check: a.check}, nil
}
