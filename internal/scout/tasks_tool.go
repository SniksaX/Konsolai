package scout

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The lead's non-blocking agent tools (group 4). They replace the blocking
// scout tool in the offered list when agents are enabled; the stored scout
// actions stay readable for old sessions and recordings.
const (
	SpawnToolName = "agent_spawn"
	WaitToolName  = "agent_wait"
)

// UseRule says when scouts are worth it. It is in the descriptions of the tools
// that start scouts and in the prompt of a turn that offers them.
const UseRule = "Use scouts when the job touches three or more separate parts of the project, or when you have questions that do not depend on each other. " +
	"Not for a file you can name, and not for one search."

const spawnDescription = "Start one scout, a read-only sub-agent that answers one question while you go on. The call returns at once with its task and agent id. " +
	UseRule + " Call this once for each question. Give a short name, the effort preset, a brief " +
	"(what to find and why), optional targets (paths/areas), optional depends_on task ids, optional acceptance " +
	"criteria, and continue with an existing agent id to send it a follow-up. Agents cannot change files or run " +
	"changing commands."

const waitDescription = "Wait for the listed agent tasks (all of this turn's tasks when empty) to finish or for the " +
	"timeout, then return each task's status, short result and token cost. A timeout returns the partial results " +
	"instead of an error."

var spawnParameters = tools.WithDescription(`{"type":"object","properties":{` +
	`"name":{"type":"string","description":"short unique agent name"},` +
	`"effort":{"type":"string","enum":["low","medium","max"]},` +
	`"brief":{"type":"string","description":"what to find and why, one short paragraph"},` +
	`"targets":{"type":"array","items":{"type":"string"},"description":"paths or areas to look at"},` +
	`"depends_on":{"type":"array","items":{"type":"string"},"description":"task ids that must finish first"},` +
	`"acceptance":{"type":"string","description":"what a good result must answer"},` +
	`"continue":{"type":"string","description":"existing agent id to continue with this brief instead of a new agent"}},` +
	`"required":["name","brief"]}`)

var waitParameters = tools.WithDescription(`{"type":"object","properties":{` +
	`"tasks":{"type":"array","items":{"type":"string"},"description":"task ids to wait for; empty means every task of this turn"},` +
	`"timeout_s":{"type":"integer","minimum":1,"maximum":600,"description":"seconds to wait; partial results on timeout"}},` +
	`"required":[]}`)

// SpawnTool is the lead's non-blocking agent_spawn tool.
type SpawnTool struct{ Board *Board }

func (t *SpawnTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: SpawnToolName, Description: spawnDescription, Parameters: spawnParameters}}
}

type spawnArgs struct {
	tools.Described
	Name       string   `json:"name"`
	Effort     string   `json:"effort"`
	Brief      string   `json:"brief"`
	Targets    []string `json:"targets"`
	DependsOn  []string `json:"depends_on"`
	Acceptance string   `json:"acceptance"`
	Continue   string   `json:"continue"`
}

func (t *SpawnTool) Prepare(raw string) (tools.Action, error) {
	var args spawnArgs
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("agent_spawn: decode arguments: %w", err)
	}
	if strings.TrimSpace(args.Name) == "" || strings.TrimSpace(args.Brief) == "" {
		return nil, fmt.Errorf("agent_spawn needs a name and a brief")
	}
	switch strings.ToLower(strings.TrimSpace(args.Effort)) {
	case "", "low", "medium", "max":
	default:
		return nil, fmt.Errorf("agent_spawn effort must be low, medium or max")
	}
	return &spawnAction{tool: t, args: args}, nil
}

type spawnAction struct {
	tool *SpawnTool
	args spawnArgs
}

func (a *spawnAction) Summary() string { return "agent_spawn " + a.args.Name }
func (a *spawnAction) Preview() string {
	return "spawn an agent: " + a.args.Name + "\n" + a.args.Brief
}
func (a *spawnAction) Kind() tools.ActionKind { return tools.ReadOnly }
func (a *spawnAction) Run(ctx context.Context) (tools.Result, error) {
	if depthOf(ctx) >= MaxDepth {
		return tools.Result{Output: "error: " + ErrDepth.Error(), IsError: true}, nil
	}
	task, err := a.tool.Board.Spawn(ctx, SpawnRequest{
		Name: a.args.Name, Effort: strings.ToLower(strings.TrimSpace(a.args.Effort)), Brief: a.args.Brief,
		Targets: a.args.Targets, DependsOn: a.args.DependsOn, Acceptance: a.args.Acceptance, Continue: a.args.Continue,
	})
	if err != nil {
		return tools.Result{Output: "error: " + err.Error(), IsError: true}, nil
	}
	return tools.Result{Meta: startedMeta(task.Agent, a.tool.Board.cfg.Base.Why), Output: fmt.Sprintf("spawned %s agent %s (pending in the task board); continue your own work, then call agent_wait", task.Key, task.Agent) + a.tool.Board.cfg.Base.waitingNote(ctx)}, nil
}

// startedMeta is the short result of agent_spawn for the user. It is stored with
// the call, and WhyOf reads it back.
func startedMeta(agent, why string) string {
	if why == "" {
		return agent + " started"
	}
	return agent + " started (" + why + ")"
}

// WhyOf returns why a turn had scouts, from the stored meta of a call that
// started some, and the agent that an agent_spawn started.
func WhyOf(tool, meta string) (agent, why string) {
	switch tool {
	case SpawnToolName:
		agent, why, _ = strings.Cut(meta, " started (")
	case ToolName:
		_, why, _ = strings.Cut(meta, " (")
	}
	return agent, strings.TrimSuffix(why, ")")
}

// WaitTool is the lead's agent_wait tool.
type WaitTool struct{ Board *Board }

func (t *WaitTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{Name: WaitToolName, Description: waitDescription, Parameters: waitParameters}}
}

type waitArgs struct {
	tools.Described
	Tasks    []string `json:"tasks"`
	TimeoutS int      `json:"timeout_s"`
}

func (t *WaitTool) Prepare(raw string) (tools.Action, error) {
	var args waitArgs
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("agent_wait: decode arguments: %w", err)
	}
	if args.TimeoutS < 0 || args.TimeoutS > 600 {
		return nil, fmt.Errorf("agent_wait timeout_s must be 1 to 600 seconds")
	}
	return &waitAction{tool: t, args: args}, nil
}

type waitAction struct {
	tool *WaitTool
	args waitArgs
}

func (a *waitAction) Summary() string {
	if len(a.args.Tasks) > 0 {
		return "agent_wait " + strings.Join(a.args.Tasks, ", ")
	}
	return "agent_wait"
}
func (a *waitAction) Preview() string        { return a.Summary() }
func (a *waitAction) Kind() tools.ActionKind { return tools.ReadOnly }
func (a *waitAction) Run(ctx context.Context) (tools.Result, error) {
	timeout := a.args.TimeoutS
	if timeout <= 0 {
		timeout = 120
	}
	output := a.tool.Board.Wait(ctx, a.args.Tasks, time.Duration(timeout)*time.Second)
	return tools.Result{Output: output + a.tool.Board.cfg.Base.waitingNote(ctx)}, nil
}

// FinishTool wraps the finish action: a lead may not finish while spawned
// tasks are unfinished. It waits briefly, then cancels the leftovers and adds
// a clear note with the outcome to the finish output.
func FinishTool(inner tools.Tool, board *Board) tools.Tool {
	if inner == nil || board == nil {
		return inner
	}
	return &finishTool{inner: inner, board: board}
}

type finishTool struct {
	inner tools.Tool
	board *Board
}

func (t *finishTool) Spec() llm.ToolSpec { return t.inner.Spec() }

func (t *finishTool) Prepare(raw string) (tools.Action, error) {
	action, err := t.inner.Prepare(raw)
	if err != nil {
		return nil, err
	}
	return &finishAction{inner: action, board: t.board}, nil
}

type finishAction struct {
	inner tools.Action
	board *Board
}

func (a *finishAction) Summary() string        { return a.inner.Summary() }
func (a *finishAction) Preview() string        { return a.inner.Preview() }
func (a *finishAction) Kind() tools.ActionKind { return a.inner.Kind() }
func (a *finishAction) Run(ctx context.Context) (tools.Result, error) {
	note := a.board.Finalize(ctx)
	res, err := a.inner.Run(ctx)
	if note != "" {
		if strings.TrimSpace(res.Output) != "" {
			res.Output += "\n\n"
		}
		res.Output += "unfinished agent tasks: " + note
	}
	return res, err
}

// Tools returns the non-blocking task tools of one turn.
func (b *Board) Tools() []tools.Tool {
	return []tools.Tool{&SpawnTool{Board: b}, &WaitTool{Board: b}}
}
