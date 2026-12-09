package commands

import (
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
)

// TestAgentsStoredRowsKeepName (v0.9.0): a stored run carries its name since
// migration 0021, so /agents after a restart shows the NAME column with it and
// the stored tokens; a row stored before 0021 (no name) lists as before.
func TestAgentsStoredRowsKeepName(t *testing.T) {
	start := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	ended := start.Add(4 * time.Second)
	named := storedRow(store.AgentRun{Agent: "a1", Name: "repo-scan", Status: "done", Task: "scan",
		TokensIn: 1200, TokensOut: 300, StartedAt: start, EndedAt: &ended})
	table := agentsTable([]agentRow{named})
	if len(table.Columns) != 6 || table.Columns[1].Header != "NAME" {
		t.Fatalf("columns %+v", table.Columns)
	}
	if table.Rows[0][1].Text != "repo-scan" || table.Rows[0][3].Text != "1500" || table.Rows[0][4].Text != "4s" {
		t.Fatalf("row %+v", table.Rows[0])
	}
	old := agentsTable([]agentRow{storedRow(store.AgentRun{Agent: "a1", Status: "done", StartedAt: start})})
	if len(old.Columns) != 5 {
		t.Fatalf("an unnamed stored row grew a NAME column: %+v", old.Columns)
	}
}
