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

	"github.com/SniksaX/Konsolai/internal/llm"
)

// lookupScoutModel is one endpoint for a lookup parent and its scouts. The
// parent's first reply is first (a scout call, optionally with a read-only
// shell call in the same batch); after the results it finishes. A scout
// finishes at once with a fixed summary.
type lookupScoutModel struct {
	mu        sync.Mutex
	first     llm.Message
	mainTools [][]string
	results   []string
}

func (m *lookupScoutModel) client(t *testing.T) (*llm.Client, string) {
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
		m.mu.Lock()
		if strings.Contains(string(raw), "You are a Konsolai scout") {
			reply = matrixCall("f1", "finish", `{"summary":"web turns start in internal/web/live.go"}`)
		} else {
			m.mainTools = append(m.mainTools, toolNamesOf(raw))
			var tool []string
			for _, msg := range req.Messages {
				if msg.Role == llm.RoleTool {
					tool = append(tool, msg.Content)
				}
			}
			if len(tool) == 0 {
				reply = m.first
			} else {
				m.results = tool
				reply = matrixCall("fin", "finish", `{"summary":"mapped"}`)
			}
		}
		m.mu.Unlock()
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

func lookupScoutRunner(t *testing.T, m *lookupScoutModel, enabled bool) (*Runner, string) {
	t.Helper()
	sm := &scoutModel{}
	r, _, dir := scoutRunner(t, sm, &countConfirm{}, enabled)
	client, url := m.client(t)
	r.Client = client
	prof := r.Profile
	prof.Models["main"] = prof.Models["main"]
	m2 := prof.Models["main"]
	m2.Endpoint = url
	prof.Models["main"] = m2
	r.Profile = prof
	return r, dir
}

// TestLookupTurnRunsScouts: with agents on, a lookup turn whose model calls
// scout (alone, or next to a read-only shell call in one batch) finishes, and
// the fenced scout result reaches the parent.
func TestLookupTurnRunsScouts(t *testing.T) {
	scoutCall := matrixCall("call-scout", "scout", `{"tasks":["map how a web turn flows"]}`)
	batch := matrixCall("sh1", "run_shell", `{"cmd":"wc -l main.go | grep -v total | sort -n | head"}`)
	batch.ToolCalls = append(batch.ToolCalls, scoutCall.ToolCalls...)
	for name, first := range map[string]llm.Message{"scout alone": scoutCall, "shell and scout": batch} {
		t.Run(name, func(t *testing.T) {
			m := &lookupScoutModel{first: first}
			r, dir := lookupScoutRunner(t, m, true)
			res := r.RunTurn(context.Background(), Request{Text: "map how a web turn flows from the server to the page", Intent: "lookup", Cwd: dir, New: true})
			if res.ExitCode != 0 || res.Intent != "lookup" {
				t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
			}
			m.mu.Lock()
			defer m.mu.Unlock()
			got := strings.Join(m.results, "\n")
			if !strings.Contains(got, `<scout_result agent="a1" status="done">`) || !strings.Contains(got, "internal/web/live.go") {
				t.Fatalf("the scout result did not reach the parent: %q", got)
			}
		})
	}
}

// TestLookupTurnWithAgentsOffHasNoScout: with agents off, a lookup turn does
// not offer scout and runs as before.
func TestLookupTurnWithAgentsOffHasNoScout(t *testing.T) {
	m := &lookupScoutModel{first: matrixCall("fin0", "finish", `{"summary":"done"}`)}
	r, dir := lookupScoutRunner(t, m, false)
	res := r.RunTurn(context.Background(), Request{Text: "where is main", Intent: "lookup", Cwd: dir, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d", res.ExitCode)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	offered := strings.Join(m.mainTools[0], " ")
	if len(m.mainTools) == 0 || strings.Contains(offered, "scout") || strings.Contains(offered, "agent_spawn") {
		t.Fatalf("tools offered %v", m.mainTools)
	}
}

// TestAnswerToLookupToAct: an answer turn steps up to lookup, where the model
// asks for something that changes files. That step does not use up the one to
// act. The attempt itself never runs in the lookup, also for a tool that a lookup
// does not offer.
func TestAnswerToLookupToAct(t *testing.T) {
	for name, attempt := range map[string]llm.Message{
		"command": matrixCall("s1", "run_shell", `{"cmd":"touch made.txt"}`),
		"write":   matrixCall("s1", "write_file", `{"path":"made.txt","content":"x"}`),
		"edit":    matrixCall("s1", "edit_file", `{"path":"made.txt"}`),
	} {
		t.Run(name, func(t *testing.T) { answerToAct(t, attempt) })
	}
}

func answerToAct(t *testing.T, attempt llm.Message) {
	dir := t.TempDir()
	rec := &matrixRecorder{reps: []llm.Message{
		matrixCall("e1", "escalate", `{"intent":"lookup","reason":"needs the files"}`),
		attempt,
		matrixCall("f1", "finish", `{"summary":"looked"}`),
	}}
	r := testRunner(t, rec.client(t), autoConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "what is in this folder", Intent: "answer", Yes: true, Cwd: dir, New: true})
	if res.ExitCode != 0 || res.Intent != "act" {
		t.Fatalf("exit %d intent %q reason %q", res.ExitCode, res.Intent, res.Reason)
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); err == nil {
		t.Fatal("the mutating command ran in a lookup turn")
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.seen) != 3 {
		t.Fatalf("%d model requests, want 3 (answer, lookup, act): %v", len(rec.seen), rec.seen)
	}
}

// TestDirectLookupStillEscalatesAMutatingCommand: a lookup turn chosen at the
// start still escalates to act on a mutating command (the v0.7.x rule).
func TestDirectLookupStillEscalatesAMutatingCommand(t *testing.T) {
	dir := t.TempDir()
	rec := &matrixRecorder{reps: []llm.Message{
		matrixCall("s1", "run_shell", `{"cmd":"touch made.txt"}`),
		matrixCall("f1", "finish", `{"summary":"done"}`),
	}}
	buf := installTurnTrace(t)
	r := testRunner(t, rec.client(t), autoConfirm{})
	res := r.RunTurn(context.Background(), Request{Text: "make a file", Intent: "lookup", Yes: true, Cwd: dir, New: true})
	if res.ExitCode != 0 || res.Intent != "act" {
		t.Fatalf("exit %d intent %q", res.ExitCode, res.Intent)
	}
	// The refused lookup call is traced once with its name and reason, never
	// its arguments.
	var lines []string
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, " tool rejected ") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "name=run_shell") || !strings.Contains(lines[0], "lookup can only run read-only commands") {
		t.Fatalf("rejected trace lines %q", lines)
	}
	if strings.Contains(lines[0], "touch") || strings.Contains(lines[0], "made.txt") {
		t.Fatalf("the rejected trace line carries the arguments: %s", lines[0])
	}
}
