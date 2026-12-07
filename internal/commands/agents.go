package commands

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/scout"
	"github.com/SniksaX/Konsolai/internal/store"
)

// agentsTaskWidth caps the task column of /agents.
const agentsTaskWidth = 60

// agentsData lists the read-only scouts (v0.8) of the current or last turn of
// this process; without any, the scouts of the latest turn of the most recent
// session. It only reads: stopping a scout is the page's per-agent Stop.
func agentsData(ctx context.Context, env *Env, _ []string) (result.Result, error) {
	rows := runnerAgentRows(env)
	if len(rows) == 0 {
		rows = storedAgentRows(ctx, env)
	}
	if len(rows) == 0 {
		text := "no scouts yet"
		if env == nil || !env.Profile.AgentsOn() {
			text = "no scouts yet; scouts are off (/set agents on)"
		}
		return result.Result{Items: []result.Item{result.Notice{Level: result.LevelInfo, Text: text}}}, nil
	}
	table := result.Table{Columns: []result.Column{
		{Header: "AGENT"}, {Header: "STATUS"}, {Header: "TOKENS", Align: "right"}, {Header: "TIME", Align: "right"}, {Header: "TASK"},
	}}
	for _, row := range rows {
		table.Rows = append(table.Rows, []result.Cell{
			{Text: row.id}, {Text: row.status}, {Text: fmt.Sprint(row.tokens)}, {Text: row.elapsed}, {Text: clipTask(redact.String(row.task))},
		})
	}
	return result.Result{Items: []result.Item{table}}, nil
}

type agentRow struct {
	id, status, task, elapsed string
	tokens                    int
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
		out = append(out, agentRow{id: r.ID, status: "running", task: r.Task, elapsed: since(r.StartedAt, time.Time{}), tokens: r.TokensIn + r.TokensOut})
	}
	for _, r := range finished {
		out = append(out, resultRow(r))
	}
	return out
}

func resultRow(r scout.Result) agentRow {
	return agentRow{id: r.ID, status: r.Status, task: r.Task, elapsed: since(r.StartedAt, r.EndedAt), tokens: r.TokensIn + r.TokensOut}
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
	last := runs[len(runs)-1].Turn
	out := make([]agentRow, 0, len(runs))
	for _, run := range runs {
		if run.Turn == last {
			out = append(out, storedRow(run))
		}
	}
	return out
}

func storedRow(run store.AgentRun) agentRow {
	ended := time.Time{}
	if run.EndedAt != nil {
		ended = *run.EndedAt
	}
	return agentRow{id: run.Agent, status: run.Status, task: run.Task, elapsed: since(run.StartedAt, ended), tokens: run.TokensIn + run.TokensOut}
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
