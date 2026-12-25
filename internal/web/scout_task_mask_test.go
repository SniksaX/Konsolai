package web_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/web"
)

// plantedTaskSecrets are a fake key and a fake database URL password, built at
// run time so no key literal sits in the source.
func plantedTaskSecrets() (key, password, task string) {
	key = "sk-" + strings.Repeat("Q7", 20)
	password = "qaFake" + "Passw0rd"
	task = "check where " + key + " and postgres://qauser:" + password + "@db.example.test:5432/app are used"
	return key, password, task
}

// TestScoutTaskIsMaskedEverywhere: the main agent starts one scout whose task
// holds a key and a database URL password. Neither reaches the live agent
// frames, the trace, the session detail route or the stored agent_runs row.
func TestScoutTaskIsMaskedEverywhere(t *testing.T) {
	st, pool := openR2PostgresStore(t)
	svc := session.NewPostgres(st)
	key, password, task := plantedTaskSecrets()
	taskJSON, err := json.Marshal(map[string]any{"tasks": []string{task}})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"test","max_model_len":32768}]}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []llm.Message `json:"messages"`
		}
		_ = json.Unmarshal(raw, &req)
		results := 0
		for _, msg := range req.Messages {
			if msg.Role == llm.RoleTool {
				results++
			}
		}
		var reply llm.Message
		switch {
		case strings.Contains(string(raw), "You are a Konsolai scout"):
			reply = testsupport.Assistant(testsupport.ToolCall("f1", "finish", `{"summary":"main.go defines main"}`))
		case results == 0:
			reply = testsupport.Assistant(testsupport.ToolCall("call-scout", "scout", string(taskJSON)))
		default:
			reply = testsupport.Assistant(testsupport.ToolCall("fin", "finish", `{"summary":"done"}`))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	endpoint := srv.URL + "/v1"

	var traced lockedBuffer
	logger, err := trace.Open(t.TempDir(), &traced)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() {
		trace.Install(nil)
		logger.Close()
	})

	build := func(profile config.Profile, _ *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		profile.SetMain(endpoint, "test", false)
		profile.Agents.Mode = config.AgentsOn
		client := llm.New(endpoint, "test")
		client.PinContext(32768)
		client.SetRetry(0, 0)
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
		})
	}
	tune := func(o *web.Options) { o.Sessions = svc }
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune, build)
	_, sessionID := server.postTurnIDs("map the project with a scout", "act")
	stream := server.openEvents()
	defer stream.close()
	frames := stream.collectUntilClosed()
	assertTurnEnd(t, frames, 0, "finished")
	server.waitTurnDone(sessionID)

	leaks := func(where, text string) {
		t.Helper()
		if strings.Contains(text, key) || strings.Contains(text, password) {
			t.Errorf("%s carries the planted secret: %s", where, text)
		}
	}
	started := 0
	for _, f := range frames {
		if f.Type != "agent_started" && f.Type != "agent_ended" {
			continue
		}
		leaks("live "+f.Type, string(f.Data))
		if f.Type == "agent_started" {
			started++
			var env struct {
				Data struct {
					Task string `json:"task"`
					Why  string `json:"why"`
				} `json:"data"`
			}
			if err := json.Unmarshal(f.Data, &env); err != nil {
				t.Fatal(err)
			}
			if env.Data.Why != "On" {
				t.Errorf("agent_started why %q", env.Data.Why)
			}
			if !strings.Contains(env.Data.Task, "check where") || !strings.Contains(env.Data.Task, "are used") {
				t.Errorf("agent_started task lost its text: %q", env.Data.Task)
			}
		}
	}
	if started != 1 {
		t.Fatalf("%d agent_started frames, want 1", started)
	}
	leaks("trace", traced.String())

	status, detail := server.getRaw("/api/sessions/" + sessionID)
	if status != http.StatusOK {
		t.Fatalf("session detail: %d %s", status, detail)
	}
	if !strings.Contains(string(detail), `"why":"On"`) {
		t.Errorf("the reloaded session does not say why: %s", detail)
	}
	if !strings.Contains(string(detail), `"agent_runs"`) || !strings.Contains(string(detail), "check where") {
		t.Fatalf("session detail misses the scout run: %s", detail)
	}
	leaks("GET /api/sessions/{id}", string(detail))

	rows, err := pool.Query(context.Background(),
		`SELECT task, COALESCE(error, ''), COALESCE(summary, ''), COALESCE(transcript::text, '') FROM agent_runs`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stored := 0
	for rows.Next() {
		var taskCol, errCol, summary, transcript string
		if err := rows.Scan(&taskCol, &errCol, &summary, &transcript); err != nil {
			t.Fatal(err)
		}
		stored++
		leaks("agent_runs.task", taskCol)
		leaks("agent_runs.error", errCol)
		leaks("agent_runs.summary", summary)
		leaks("agent_runs.transcript", transcript)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Fatalf("%d agent_runs rows, want 1", stored)
	}
}
