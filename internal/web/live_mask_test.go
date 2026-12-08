package web_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestToolArgumentsAndOutputAreMaskedInLiveFramesAndLLMCalls: the model calls
// two tools with a fake key in the arguments, and one of them prints the key.
// The key reaches neither a live frame nor a stored llm_calls row, while the
// frames still carry the rest of the text.
func TestToolArgumentsAndOutputAreMaskedInLiveFramesAndLLMCalls(t *testing.T) {
	st, pool := openR2PostgresStore(t)
	svc := session.NewPostgres(st)
	key := "sk-" + strings.Repeat("Q7", 20)
	echoArgs, _ := json.Marshal(map[string]string{"cmd": "echo marker-one " + key})
	searchArgs, _ := json.Marshal(map[string]string{"pattern": key})

	build := func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("deploy token "+key+" marker-two\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
		})
	}
	tune := func(o *web.Options) { o.Sessions = svc }
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune, build,
		testsupport.Assistant(testsupport.ToolCall("c1", "run_shell", string(echoArgs))),
		testsupport.Assistant(testsupport.ToolCall("c2", "search", string(searchArgs))),
		testsupport.Assistant(testsupport.ToolCall("f1", "finish", `{"summary":"checked"}`)),
	)
	_, sessionID := server.postTurnIDs("check the deploy notes", "act")
	stream := server.openEvents()
	defer stream.close()
	frames := stream.collectUntilClosed()
	assertTurnEnd(t, frames, 0, "finished")
	server.waitTurnDone(sessionID)

	sawOne := false
	for _, f := range frames {
		text := string(f.Data)
		if strings.Contains(text, key) {
			t.Errorf("live frame %s carries the planted secret: %.200s", f.Type, text)
		}
		sawOne = sawOne || strings.Contains(text, "marker-one")
	}
	if !sawOne {
		t.Error("the frames lost the unmasked text of the command output")
	}

	rows, err := pool.Query(context.Background(), `SELECT COALESCE(reasoning_text, ''), COALESCE(tool_calls::text, '') FROM llm_calls`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stored := 0
	for rows.Next() {
		var reasoning, calls string
		if err := rows.Scan(&reasoning, &calls); err != nil {
			t.Fatal(err)
		}
		stored++
		if strings.Contains(reasoning, key) || strings.Contains(calls, key) {
			t.Errorf("an llm_calls row carries the planted secret: %.200s", calls)
		}
	}
	if stored == 0 {
		t.Fatal("no llm_calls rows were stored")
	}
}
