package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// scoutEveryTurnClient answers a scout with one finish call and the main agent
// with a two-task scout call when the last message is the user's, then finish.
func scoutEveryTurnClient(t *testing.T) (*llm.Client, string) {
	t.Helper()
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
		var reply llm.Message
		switch {
		case strings.Contains(string(raw), "You are a Konsolai scout"):
			reply = matrixCall("f1", "finish", `{"summary":"found it"}`)
		case len(req.Messages) > 0 && req.Messages[len(req.Messages)-1].Role == llm.RoleUser:
			reply = matrixCall("call-scout", "scout", `{"tasks":["find main","list files"]}`)
		default:
			reply = matrixCall("fin", "finish", `{"summary":"done"}`)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": reply}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5},
		})
	}))
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "test")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	return c, srv.URL + "/v1"
}

// TestScoutNamesAreUniqueAcrossTurnsOfASession: two turns of one session start
// two scouts each; the four stored runs carry four different names.
func TestScoutNamesAreUniqueAcrossTurnsOfASession(t *testing.T) {
	model := &scoutModel{}
	r, svc, dir := scoutRunner(t, model, &countConfirm{}, true)
	client, url := scoutEveryTurnClient(t)
	r.Client = client
	prof := r.Profile
	prof.Models["main"] = prof.Models["main"]
	m := prof.Models["main"]
	m.Endpoint = url
	prof.Models["main"] = m
	r.Profile = prof

	first := r.RunTurn(context.Background(), Request{Text: "map the project with scouts", Intent: "act", Yes: true, Cwd: dir, New: true})
	if first.ExitCode != 0 {
		t.Fatalf("first turn exit %d", first.ExitCode)
	}
	second := r.RunTurn(context.Background(), Request{Text: "and again with scouts", Intent: "act", Yes: true, Cwd: dir, SessionID: first.SessionID})
	if second.ExitCode != 0 || second.SessionID != first.SessionID {
		t.Fatalf("second turn exit %d session %q want %q", second.ExitCode, second.SessionID, first.SessionID)
	}
	runs, err := svc.ListAgentRuns(context.Background(), first.SessionID)
	if err != nil || len(runs) != 4 {
		t.Fatalf("stored runs %+v err=%v, want 4", runs, err)
	}
	seen := map[string]bool{}
	for _, run := range runs {
		if seen[run.Agent] {
			t.Fatalf("scout name %q used twice: %+v", run.Agent, runs)
		}
		seen[run.Agent] = true
	}
}
