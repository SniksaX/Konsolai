package commands

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// agentsTaskWidth caps the task column of /agents.
const agentsTaskWidth = 60

// agentsRenameUsage is the /agents rename usage line.
const agentsRenameUsage = "usage: /agents rename <id> <name>"

// agentsData lists the read-only scouts (v0.8) of the current or last turn of
// this process; without any, the scouts of the latest turn of the most recent
// session. Stopping a scout is the page's per-agent Stop. "/agents rename
// <id> <name>" (v0.9.0) renames one agent of the session, in memory.
func agentsData(ctx context.Context, env *Env, args []string) (result.Result, error) {
	if len(args) > 0 {
		return agentsRename(env, args)
	}
	rows := runnerAgentRows(env)
	if len(rows) == 0 {
		rows = storedAgentRows(ctx, env)
	}
	if len(rows) == 0 {
		text := "no sub-agents yet"
		if env == nil || env.Profile.AgentsMode() == config.AgentsOff {
			text = "no sub-agents yet; they are off (/set agents auto)"
		}
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: text}}}, nil
	}
	items := []result.Item{agentsTable(rows)}
	if why := rows[0].why; why != "" { // the same for the whole turn
		items = append(items, result.Notice{Level: result.LevelMuted, Text: "why: " + why})
	}
	return result.Result{Items: items}, nil
}

// agentsRename serves /agents rename <id> <name>; the name may be several
// words, it is slugged.
func agentsRename(env *Env, args []string) (result.Result, error) {
	if len(args) < 3 || args[0] != "rename" || !agentIDArg.MatchString(args[1]) {
		return result.Result{Items: []result.Item{result.Error{Text: agentsRenameUsage}}, ExitCode: 2}, nil
	}
	var runner *turn.Runner
	if env != nil {
		runner = env.Runner
	}
	name, err := runner.RenameScout(args[1], strings.Join(args[2:], " "))
	if err != nil {
		return result.Result{Items: []result.Item{result.Error{Text: "konsolai: " + redact.String(err.Error())}}, ExitCode: 1}, nil
	}
	return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: args[1] + " is now " + name}}}, nil
}

// agentIDArg is the shape of an agent id ("a1", "a2", ...).
var agentIDArg = regexp.MustCompile(`^a[0-9]{1,4}$`)

// agentsTable is the /agents table. The NAME column (v0.9.0) shows only when
// a row has a name, so stored rows list exactly as before.
func agentsTable(rows []agentRow) result.Table {
	named := false
	for _, row := range rows {
		named = named || row.name != ""
	}
	cols := []result.Column{{Header: "AGENT"}}
	if named {
		cols = append(cols, result.Column{Header: "NAME"})
	}
	cols = append(cols, result.Column{Header: "STATUS"}, result.Column{Header: "TOKENS", Align: "right"},
		result.Column{Header: "TIME", Align: "right"}, result.Column{Header: "TASK"})
	table := result.Table{Columns: cols}
	for _, row := range rows {
		cells := []result.Cell{{Text: row.id}}
		if named {
			name := row.name
			if name == "" {
				name = "-"
			}
			cells = append(cells, result.Cell{Text: redact.String(name)})
		}
		cells = append(cells, result.Cell{Text: row.status}, result.Cell{Text: fmt.Sprint(row.tokens)},
			result.Cell{Text: row.elapsed}, result.Cell{Text: clipTask(redact.String(row.task))})
		table.Rows = append(table.Rows, cells)
	}
	return table
}

type agentRow struct {
	id, name, status, task, elapsed, why string
	tokens                               int
}

// runnerAgentRows are the running scouts, then the finished ones, of this
// process's runner.
func runnerAgentRows(env *Env) []agentRow {
	if env == nil || env.Runner == nil {
		return nil
	}
	running, finished := env.Runner.Scouts()
	out := make([]agentRow, 0, len(running)+len(finished))
	for _, r := range running {
		out = append(out, agentRow{id: r.ID, name: r.Name, status: "running", task: r.Task, elapsed: since(r.StartedAt, time.Time{}), why: r.Why, tokens: r.TokensIn + r.TokensOut})
	}
	for _, r := range finished {
		out = append(out, resultRow(r))
	}
	return out
}

func resultRow(r scout.Result) agentRow {
	return agentRow{id: r.ID, name: r.Name, status: r.Status, task: r.Task, elapsed: since(r.StartedAt, r.EndedAt), why: r.Why, tokens: r.TokensIn + r.TokensOut}
}

// storedAgentRows are the scouts of the latest turn of the most recent session
// that ran any.
func storedAgentRows(ctx context.Context, env *Env) []agentRow {
	if env == nil || env.Mem == nil || env.Mem.Service() == nil {
		return nil
	}
	svc := env.Mem.Service()
	sessions, err := svc.NumberedSessions(ctx, env.Profile.Name, projectIDOf(ctx, env), env.Cwd, 1, false)
	if err != nil || len(sessions) == 0 {
		return nil
	}
	runs, err := svc.ListAgentRuns(ctx, sessions[0].ID)
	if err != nil || len(runs) == 0 {
		return nil
	}
	acts, _ := svc.ListActions(ctx, sessions[0].ID)
	whys := turn.AgentWhys(runs, acts)
	last := runs[len(runs)-1].Turn
	out := make([]agentRow, 0, len(runs))
	for i, run := range runs {
		if run.Turn == last {
			row := storedRow(run)
			row.why = whys[i]
			out = append(out, row)
		}
	}
	return out
}

func storedRow(run store.AgentRun) agentRow {
	ended := time.Time{}
	if run.EndedAt != nil {
		ended = *run.EndedAt
	}
	return agentRow{id: run.Agent, name: run.Name, status: run.Status, task: run.Task, elapsed: since(run.StartedAt, ended), tokens: run.TokensIn + run.TokensOut}
}

// since is the wall time of a scout: to its end, or to now while it runs.
func since(start, end time.Time) string {
	if start.IsZero() {
		return "-"
	}
	if end.IsZero() {
		end = time.Now()
	}
	return end.Sub(start).Round(100 * time.Millisecond).String()
}

func clipTask(task string) string {
	task = strings.Join(strings.Fields(task), " ")
	runes := []rune(task)
	if len(runes) <= agentsTaskWidth {
		return task
	}
	return string(runes[:agentsTaskWidth-3]) + "..."
}
