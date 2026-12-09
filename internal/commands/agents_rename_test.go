package commands

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/result"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// TestAgentsRenameArgs: /agents rename needs an id and a name, refuses an
// unknown agent, and leaves the plain listing untouched.
func TestAgentsRenameArgs(t *testing.T) {
	ctx := context.Background()
	env := &Env{Runner: &turn.Runner{}}
	for _, args := range [][]string{{"rename"}, {"rename", "a1"}, {"rename", "x1", "name"}, {"bogus"}} {
		res, err := agentsData(ctx, env, args)
		if err != nil || res.ExitCode != 2 {
			t.Fatalf("%v: exit %d err %v", args, res.ExitCode, err)
		}
		if e, ok := res.Items[0].(result.Error); !ok || !strings.Contains(e.Text, "usage: /agents rename <id> <name>") {
			t.Fatalf("%v: %+v", args, res.Items)
		}
	}
	res, _ := agentsData(ctx, env, []string{"rename", "a1", "loader"})
	if res.ExitCode != 1 {
		t.Fatalf("unknown agent: exit %d %+v", res.ExitCode, res.Items)
	}
}

// TestAgentsTableNameColumn: the NAME column shows only when a row has a
// name, so the stored rows (no names) list exactly as before.
func TestAgentsTableNameColumn(t *testing.T) {
	plain := agentsTable([]agentRow{{id: "a1", status: "done", task: "t"}})
	if len(plain.Columns) != 5 || plain.Columns[0].Header != "AGENT" {
		t.Fatalf("plain columns %+v", plain.Columns)
	}
	named := agentsTable([]agentRow{{id: "a1", name: "config-loader", status: "done", task: "t"}, {id: "a2", status: "done"}})
	if len(named.Columns) != 6 || named.Columns[1].Header != "NAME" {
		t.Fatalf("named columns %+v", named.Columns)
	}
	if named.Rows[0][1].Text != "config-loader" || named.Rows[1][1].Text != "-" {
		t.Fatalf("named rows %+v", named.Rows)
	}
}
