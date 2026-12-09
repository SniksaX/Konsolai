package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// columnInfo reads one column's type, nullability and default.
func columnInfo(t *testing.T, s *Store, table, column string) (string, string, *string) {
	t.Helper()
	var dataType, nullable string
	var def *string
	if err := s.pool.QueryRow(context.Background(), `SELECT data_type, is_nullable, column_default FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, column).Scan(&dataType, &nullable, &def); err != nil {
		t.Fatalf("%s.%s: %v", table, column, err)
	}
	return dataType, nullable, def
}

// TestMigration0021AgentTasksAndColumns: on a database at 0020 with a stored
// scout run and model call, 0021 creates agent_tasks with its index and adds
// three nullable text columns with no default (agent_runs.name,
// agent_runs.effort, llm_calls.agent). Old rows keep NULL; new rows store the
// values; the schema check passes.
func TestMigration0021AgentTasksAndColumns(t *testing.T) {
	s := openSchema(t)
	applySchemaUpTo(t, s, 20)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Title: "agents"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := s.pool.Exec(ctx, `INSERT INTO agent_runs (session_id, turn_id, agent, started_at) VALUES ($1::uuid, 1, 'a1', $2)`, id, now); err != nil {
		t.Fatalf("agent run at 0020: %v", err)
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO llm_calls (session_id, seq, turn, step, started_at, duration_ms) VALUES ($1::uuid, 1, 1, 1, $2, 10)`, id, now); err != nil {
		t.Fatalf("llm call at 0020: %v", err)
	}
	if err := s.migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if ver, err := s.SchemaVersion(ctx); err != nil || ver < 21 {
		t.Fatalf("schema %d err=%v, want at least 21", ver, err)
	}
	for _, c := range [][2]string{{"agent_runs", "name"}, {"agent_runs", "effort"}, {"llm_calls", "agent"}} {
		if typ, null, def := columnInfo(t, s, c[0], c[1]); typ != "text" || null != "YES" || def != nil {
			t.Fatalf("%s.%s is %s nullable=%s default=%v, want nullable text with no default", c[0], c[1], typ, null, def)
		}
	}
	for col, want := range map[string]string{
		"id": "bigint", "session_id": "uuid", "turn_id": "integer", "task_key": "text", "title": "text", "brief": "text",
		"owner": "text", "effort": "text", "targets": "jsonb", "depends_on": "jsonb", "acceptance": "text", "status": "text",
		"agent_run_id": "bigint", "created_at": "timestamp with time zone", "updated_at": "timestamp with time zone",
	} {
		if typ, _, _ := columnInfo(t, s, "agent_tasks", col); typ != want {
			t.Fatalf("agent_tasks.%s is %s, want %s", col, typ, want)
		}
	}
	var indexDef string
	if err := s.pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'agent_tasks_session_turn_idx'`).Scan(&indexDef); err != nil {
		t.Fatalf("index: %v", err)
	}
	if !strings.Contains(indexDef, "(session_id, turn_id, id)") {
		t.Fatalf("index %s", indexDef)
	}
	if err := s.VerifySchema(ctx); err != nil {
		t.Fatal(err)
	}
	var name, effort, agent *string
	if err := s.pool.QueryRow(ctx, `SELECT name, effort FROM agent_runs WHERE session_id = $1::uuid`, id).Scan(&name, &effort); err != nil || name != nil || effort != nil {
		t.Fatalf("old agent run name %v effort %v err %v, want NULL", name, effort, err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT agent FROM llm_calls WHERE session_id = $1::uuid`, id).Scan(&agent); err != nil || agent != nil {
		t.Fatalf("old llm call agent %v err %v, want NULL", agent, err)
	}
	// New rows: a scout run with its name and effort, a scout call with its
	// agent, a lead call with NULL.
	if _, err := s.RecordAgentRun(ctx, id, AgentRun{Turn: 1, Agent: "a2", Name: "repo-scan", Effort: "max", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListAgentRuns(ctx, id)
	if err != nil || len(runs) != 2 || runs[0].Name != "" || runs[1].Name != "repo-scan" || runs[1].Effort != "max" {
		t.Fatalf("runs %+v err %v", runs, err)
	}
	for _, a := range []string{"a2", ""} {
		if _, err := s.RecordLLMCall(ctx, id, LLMCall{Turn: 1, Step: 2, StartedAt: now, DurationMS: 5, Agent: a}); err != nil {
			t.Fatal(err)
		}
	}
	calls, err := s.ListLLMCalls(ctx, id)
	if err != nil || len(calls) != 3 || calls[0].Agent != "" || calls[1].Agent != "a2" || calls[2].Agent != "" {
		t.Fatalf("calls %+v err %v", calls, err)
	}
	var nulls int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM llm_calls WHERE session_id = $1::uuid AND agent IS NULL`, id).Scan(&nulls); err != nil || nulls != 2 {
		t.Fatalf("lead calls with NULL agent %d err %v, want 2", nulls, err)
	}
}

// TestAgentTasksMaskedCascadeAndRegenerate: a task's title, brief and
// acceptance are masked on write; regenerating the last turn removes its
// tasks; deleting the session removes the rest.
func TestAgentTasksMaskedCascadeAndRegenerate(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/work/app", Mode: "act", Model: "m", Title: "tasks"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []Message{{Role: "user", Content: "one"}, {Role: "assistant", Content: "ok"}, {Role: "user", Content: "two"}} {
		seq, err := s.NextSeq(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.AppendMessage(ctx, id, seq, m); err != nil {
			t.Fatal(err)
		}
	}
	key := "sk-" + strings.Repeat("Q7", 20)
	for _, turn := range []int{1, 2} {
		if _, err := s.RecordAgentTask(ctx, id, AgentTask{Turn: turn, Key: "t1", Title: "use " + key, Brief: "token " + key,
			Acceptance: "no " + key, Owner: "a1", Effort: "medium", Status: "pending", Targets: []byte(`["internal/x.go"]`)}); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := s.ListAgentTasks(ctx, id)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("tasks %+v err %v", tasks, err)
	}
	for _, task := range tasks {
		if strings.Contains(task.Title+task.Brief+task.Acceptance, key) {
			t.Fatalf("a task kept the key: %+v", task)
		}
		if task.Owner != "a1" || task.Effort != "medium" || string(task.Targets) != `["internal/x.go"]` || task.AgentRunID != nil {
			t.Fatalf("task %+v", task)
		}
	}
	if _, err := s.DeleteRegenerateTail(ctx, "p", id); err != nil {
		t.Fatal(err)
	}
	if tasks, _ := s.ListAgentTasks(ctx, id); len(tasks) != 1 || tasks[0].Turn != 1 {
		t.Fatalf("after regenerate %+v, want only turn 1", tasks)
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM agent_tasks WHERE session_id = $1::uuid`, id).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d tasks left after the session delete (err %v)", left, err)
	}
}
