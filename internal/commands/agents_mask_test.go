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

// TestAgentsCommandMasksTheTask: a stored scout row whose task holds a fake
// key and a fake database URL password (a row written before the task was
// masked) is listed by /agents with both masked.
func TestAgentsCommandMasksTheTask(t *testing.T) {
	ctx := context.Background()
	svc := session.NewMemory(session.MemoryOptions{})
	cwd := t.TempDir()
	env := &Env{Mem: memory.NewGuardService(svc, nil), Cwd: cwd}
	env.Profile.Name = "p"
	id, err := svc.CreateSession(ctx, store.NewSession{Profile: "p", CWD: cwd, Mode: "act", Title: "scouts"})
	if err != nil {
		t.Fatal(err)
	}
	key := "sk-" + strings.Repeat("Q7", 20)
	password := "qaFake" + "Passw0rd"
	started := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	if _, err := svc.RecordAgentRun(ctx, id, store.AgentRun{Turn: 1, Agent: "a1", Status: "done", StartedAt: started,
		Task: "use " + key + " on postgres://u:" + password + "@db.example.test/app"}); err != nil {
		t.Fatal(err)
	}
	res, err := agentsData(ctx, env, nil)
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("agents: %+v err=%v", res, err)
	}
	table, ok := res.Items[0].(result.Table)
	if !ok || len(table.Rows) != 1 {
		t.Fatalf("table %+v", res.Items[0])
	}
	task := table.Rows[0][4].Text
	if strings.Contains(task, key) || strings.Contains(task, password) {
		t.Fatalf("/agents shows the planted secret: %q", task)
	}
	if !strings.HasPrefix(task, "use ") {
		t.Fatalf("/agents task lost its text: %q", task)
	}
}
