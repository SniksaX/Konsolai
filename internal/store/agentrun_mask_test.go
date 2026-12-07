package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestRecordAgentRunMasksTaskAndError: a task and an error that hold a fake
// key and a fake database URL password are stored masked, whatever the caller
// passed.
func TestRecordAgentRunMasksTaskAndError(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id := newLLMCallSession(t, s, "masked scouts")
	key := "sk-" + strings.Repeat("Q7", 20)
	password := "qaFake" + "Passw0rd"
	dbURL := "postgres://qauser:" + password + "@db.example.test:5432/app"
	if _, err := s.RecordAgentRun(ctx, id, AgentRun{Turn: 1, Agent: "a1", Status: "failed", StartedAt: time.Now(),
		Task: "check where " + key + " and " + dbURL + " are used", Error: "dial " + dbURL + " with " + key}); err != nil {
		t.Fatal(err)
	}
	var task, errText string
	if err := s.pool.QueryRow(ctx, `SELECT task, COALESCE(error, '') FROM agent_runs WHERE session_id = $1::uuid`, id).Scan(&task, &errText); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"task": task, "error": errText} {
		if strings.Contains(text, key) || strings.Contains(text, password) {
			t.Errorf("agent_runs.%s stored the planted secret: %q", name, text)
		}
	}
	if !strings.HasPrefix(task, "check where ") || !strings.HasSuffix(task, " are used") {
		t.Errorf("task lost its text: %q", task)
	}
}
