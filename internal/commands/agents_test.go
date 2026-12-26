package commands

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// TestAgentsCommandIsData pins /agents as a read-only Data command.
func TestAgentsCommandIsData(t *testing.T) {
	cmd := Default().Lookup("agents")
	if cmd == nil {
		t.Fatal("/agents is not registered")
	}
	if cmd.RunResult == nil || cmd.UseResult != nil || cmd.Run != nil || cmd.ReplOnly {
		t.Fatalf("/agents must be Data-class (RunResult only): %+v", cmd)
	}
}

// TestAgentsCommandListsTheLatestTurn lists the scouts of the latest turn of
// the most recent session, and says so when there are none.
func TestAgentsCommandListsTheLatestTurn(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	cwd := t.TempDir()
	env := &Env{Mem: memory.NewGuardService(svc, nil), Cwd: cwd}
	env.Profile.Name = "p"
	env.Profile.Agents.Mode = "off"

	res, err := agentsData(ctx, env, nil)
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("empty: %+v err=%v", res, err)
	}
	if notice, ok := res.Items[0].(result.Notice); !ok || !strings.Contains(notice.Text, "they are off") {
		t.Fatalf("empty notice %+v", res.Items[0])
	}

	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: cwd, Mode: "act", Title: "scouts"})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	ended := started.Add(1500 * time.Millisecond)
	for _, run := range []store.AgentRun{
		{Turn: 1, Agent: "a1", Task: "old turn", Status: "done", StartedAt: started, EndedAt: &ended},
		{Turn: 2, Agent: "a1", Task: "find   the\nmain package", Status: "done", TokensIn: 100, TokensOut: 20, StartedAt: started, EndedAt: &ended},
		{Turn: 2, Agent: "a2", Task: strings.Repeat("long task ", 10), Status: "stopped", StartedAt: started, EndedAt: &ended},
	} {
		if _, err := svc.RecordAgentRun(ctx, id, run); err != nil {
			t.Fatal(err)
		}
	}
	for i, why := range []string{"On", "Auto: this project has more than 16,000 tokens of code"} {
		at := started.Add(time.Duration(i-1) * time.Second)
		if err := svc.RecordAction(ctx, store.ActionIn{SessionID: id, Tool: "agent_spawn", Kind: "read_only", Decision: "auto",
			Meta: "a1 started (" + why + ")", StartedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	res, err = agentsData(ctx, env, nil)
	if err != nil || res.ExitCode != 0 || len(res.Items) != 2 {
		t.Fatalf("listed: %+v err=%v", res, err)
	}
	if why, ok := res.Items[1].(result.Notice); !ok || why.Text != "why: Auto: this project has more than 16,000 tokens of code" {
		t.Fatalf("why %+v", res.Items[1])
	}
	table, ok := res.Items[0].(result.Table)
	if !ok || len(table.Rows) != 2 {
		t.Fatalf("table %+v, want the 2 scouts of turn 2", res.Items[0])
	}
	first := table.Rows[0]
	if first[0].Text != "a1" || first[1].Text != "done" || first[2].Text != "120" || first[3].Text != "1.5s" || first[4].Text != "find the main package" {
		t.Fatalf("first row %+v", first)
	}
	if task := table.Rows[1][4].Text; len([]rune(task)) != agentsTaskWidth || !strings.HasSuffix(task, "...") {
		t.Fatalf("long task not clipped: %q", task)
	}
}
