package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/team"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// Each call of a team is kept under the name of its member, also one that the server
// refused, and the calls go when the session is deleted.
func TestCallsOfATeamAreKept(t *testing.T) {
	st, _ := openLeakDB(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	trace.KeepCalls(true)
	t.Cleanup(func() { trace.KeepCalls(false) })

	var mu sync.Mutex
	scripts := map[string][]llm.Message{
		"lead": {
			matrixCall("1", "team_agree", `{"sections":[{"name":"n","text":"t"}]}`),
			matrixCall("2", "team_give", `{"tasks":[{"id":"look","worker":"reader","goal":"Look."}]}`),
			matrixCall("3", "team_wait", `{}`),
			matrixCall("4", "team_join", `{"task":"look"}`),
			finishAt("5", "All is done.", nil),
		},
		"reader": {finishAt("w1", "I looked.", nil)},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if !strings.HasSuffix(q.URL.Path, "/chat/completions") {
			_, _ = io.WriteString(w, `{"data":[{"id":"m","max_model_len":32768}]}`)
			return
		}
		raw, _ := io.ReadAll(q.Body)
		who := "lead"
		if strings.Contains(string(raw), "You are reader, a worker in a team") {
			who = "reader"
		}
		mu.Lock()
		defer mu.Unlock()
		if len(scripts[who]) == 0 {
			http.Error(w, "no script left", http.StatusBadRequest)
			return
		}
		m := scripts[who][0]
		scripts[who] = scripts[who][1:]
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": m, "finish_reason": "tool_calls"}}, "usage": map[string]int{"prompt_tokens": 9, "completion_tokens": 1}})
	}))
	defer srv.Close()
	r, _, folder := chatRunner(t, session.NewPostgres(st))
	r.Mem = memory.NewGuardService(session.NewPostgres(st), nil)
	r.Sandbox, r.Tools = boxEngine(t), nil
	r.Profile.Agent.Team, r.Profile.Agents.Mode = true, config.AgentsOff
	r.Profile.Models = map[string]config.Model{"m": {Endpoint: srv.URL + "/v1", Model: "m", Context: 32768}}
	r.Profile.Roles.Main = "m"
	r.OpenConfirm = func(bool) (agent.Confirmer, func(), error) { return &boxUser{t: t}, func() {}, nil }

	ctx := context.Background()
	id, err := st.CreateSession(ctx, store.NewSession{Profile: r.Profile.Name, Mode: "do", CWD: folder, Title: "t"})
	if err != nil {
		t.Fatal(err)
	}
	card := team.Card{Name: "t", Goal: "g", Lead: team.Member{Model: "m"}, Workers: []team.Member{{Name: "reader", Role: "You look.", Model: "m"}}, Limits: team.Limits{Money: 1, Workers: 1, Tries: 1}}
	res := r.RunTurn(ctx, Request{Text: "Look at it.", SessionID: id, Cwd: folder, Team: &TeamRun{Card: card}, Attended: true, NoBadge: true})

	file := filepath.Join(trace.CallsDir(), id+".jsonl")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v, %+v", err, res)
	}
	calls := map[string]int{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var one trace.Call
		if err := json.Unmarshal([]byte(line), &one); err != nil {
			t.Fatal(err)
		}
		calls[one.Who]++
	}
	if calls["lead"] < 5 || calls["reader"] < 1 || calls["main"] != 0 {
		t.Errorf("calls %v, %+v", calls, res)
	}
	has(t, "the calls", string(data), "I looked.", "All is done.", "Look at it.")

	if _, err := st.DeleteSessionHistory(ctx, r.Profile.Name, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the calls of a deleted session are still there: %v", err)
	}
}
