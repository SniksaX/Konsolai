package web_test

import (
	"encoding/json"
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

// TestToolDescriptionReachesTheRowAndTheTrajectory: a write whose call
// carries a description (with a fake key) shows it masked on the live
// tool_started frame, the stored session detail action and the Trajectory
// event; the plan call without one carries none.
func TestToolDescriptionReachesTheRowAndTheTrajectory(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	st, _ := openR2PostgresStore(t)
	svc := session.NewPostgres(st)
	build := func(profile config.Profile, client *llm.Client, _ *testsupport.ScriptedProvider, dir string) web.StartTurn {
		return app.WebStarter(app.WebStarterOptions{
			Profile: profile, Client: client, Mem: memory.NewGuardService(svc, nil),
			Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
		})
	}
	tune := func(o *web.Options) { o.Sessions = svc }
	server := startApprovalSiteTuned(t, "ask", approvalActDecision, nil, tune, build,
		testsupport.PlanCall("write a file", "a.txt"),
		approvalToolCall("w1", "write_file", map[string]any{"path": "a.txt", "content": "hello", "description": "Write the greeting " + key}),
		testsupport.FinishCall(),
	)
	turnID, sessionID := server.postTurnIDs("write a file", "")
	stream := server.openEvents()
	defer stream.close()
	frames, frame := stream.collectUntilQuestion()
	q := frame.question(t)
	server.answerQuestion(turnID, q.QuestionID, "approve")
	frames = append(frames, stream.collectUntilClosed()...)
	server.waitTurnDone(sessionID)

	check := func(where, got string) {
		t.Helper()
		if !strings.HasPrefix(got, "Write the greeting ") || strings.Contains(got, key) {
			t.Fatalf("%s description %q, want the masked description", where, got)
		}
	}
	live := ""
	for _, f := range frames {
		if strings.Contains(string(f.Data), key) {
			t.Fatalf("live %s frame carries the key", f.Type)
		}
		if f.Type != "tool_started" {
			continue
		}
		var env struct {
			Data struct {
				ID          string `json:"id"`
				Description string `json:"description"`
			} `json:"data"`
		}
		if err := json.Unmarshal(f.Data, &env); err != nil {
			t.Fatal(err)
		}
		if env.Data.ID == "w1" {
			live = env.Data.Description
		} else if env.Data.Description != "" {
			t.Fatalf("%s carries a description it was not given: %q", env.Data.ID, env.Data.Description)
		}
	}
	check("tool_started", live)

	_, raw := server.getRaw("/api/sessions/" + sessionID)
	var detail struct {
		Actions []struct {
			Tool        string `json:"tool"`
			Description string `json:"description"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatal(err)
	}
	stored := ""
	for _, a := range detail.Actions {
		if a.Tool == "write_file" {
			stored = a.Description
		}
	}
	check("session detail action", stored)

	_, raw = server.getRaw("/api/sessions/" + sessionID + "/trajectory")
	var traj struct {
		Events []struct {
			Kind        string `json:"kind"`
			Schema      string `json:"schema"`
			Summary     string `json:"summary"`
			Description string `json:"description"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &traj); err != nil {
		t.Fatal(err)
	}
	event := ""
	for _, ev := range traj.Events {
		if ev.Kind == "TOOL" && ev.Schema == "write_file" {
			event = ev.Description
			if ev.Summary == "" {
				t.Fatal("the Trajectory summary fallback is gone")
			}
		}
	}
	check("trajectory", event)
}
