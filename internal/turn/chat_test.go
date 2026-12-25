package turn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// chatModel gives the replies in order, then "ok", and keeps what it was sent.
type chatModel struct {
	mu      sync.Mutex
	replies []llm.Message
	bodies  []string
}

func (m *chatModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if strings.HasSuffix(r.URL.Path, "/models") {
		_, _ = io.WriteString(w, `{"data":[{"id":"m","max_model_len":32768}]}`)
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	raw, _ := io.ReadAll(r.Body)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bodies = append(m.bodies, string(raw))
	reply := llm.Message{Role: llm.RoleAssistant, Content: "ok"}
	if len(m.replies) > 0 {
		reply, m.replies = m.replies[0], m.replies[1:]
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": reply}}})
}

// offered are the tool names of each request.
func (m *chatModel) offered(t *testing.T) (out [][]string) {
	t.Helper()
	for _, raw := range m.bodies {
		var body struct {
			Tools []llm.ToolSpec `json:"tools"`
		}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, spec := range body.Tools {
			names = append(names, spec.Function.Name)
		}
		slices.Sort(names)
		out = append(out, names)
	}
	return out
}

// chatRunner runs in a folder whose name and files must reach no chat. Every
// setting that gives a turn more tools is on.
func chatRunner(t *testing.T, svc session.Service, replies ...llm.Message) (*Runner, *chatModel, string) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "serverfolder")
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, folder, "privatenote.txt", []byte("the private words"))
	writeFile(t, folder, "listedfile.txt", nil)
	writeFile(t, folder, "AGENTS.md", []byte("the private rules"))
	t.Chdir(folder)
	model := &chatModel{replies: replies}
	srv := httptest.NewServer(model)
	t.Cleanup(srv.Close)
	c := llm.New(srv.URL+"/v1", "m")
	c.PinContext(32768)
	c.SetRetry(0, 0)
	r := testRunner(t, c, autoConfirm{})
	r.Profile.Tools.Web = config.ToolWeb{Enabled: true, Search: config.SearchExa}
	r.Profile.RAG.Enabled = true
	r.Profile.Agents.Enabled = true
	r.Profile.Agent.Approve = "all_safe"
	g, err := safety.NewAt(folder, folder)
	if err != nil {
		t.Fatal(err)
	}
	r.Tools = tools.NewRegistry(g, io.Discard, nil, nil, nil)
	r.Mem = memory.NewGuardService(svc, nil)
	return r, model, folder
}

func newChat(t *testing.T, svc session.Service, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{Kind: store.KindChat, Profile: "default", Mode: "answer", Title: title})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func noFolder(t *testing.T, model *chatModel) {
	t.Helper()
	for _, body := range model.bodies {
		for _, private := range []string{"serverfolder", "listedfile", "private words", "private rules", "CWD"} {
			if strings.Contains(body, private) {
				t.Errorf("a chat was sent %q", private)
			}
		}
	}
}

// Whatever the intent, --yes, all_safe or the model says, a chat reaches three
// tools and no other.
func TestChatHasOnlyItsTools(t *testing.T) {
	madeUp := []string{"run_shell", "read_file", "write_file", "edit_file", "list_dir", "search", "find_files", "outline", "export_doc",
		"remember", "propose_plan", "show_plan", "plan_progress", "ask_clarification", "finish", "start_app", "escalate",
		"scout", "agent_spawn", "agent_wait", "mcp_find_tool", "mcp__files__read"}
	for _, want := range []string{"", "answer", "lookup", "act", "build"} {
		svc := session.NewMemory(session.MemoryOptions{})
		var calls []llm.ToolCall
		for _, name := range madeUp {
			calls = append(calls, llm.ToolCall{ID: name, Type: "function", Function: llm.FunctionCall{Name: name,
				Arguments: `{"cmd":"touch made","path":"made","content":"x","query":"x","summary":"x","fact":"x","intent":"act"}`}})
		}
		r, model, folder := chatRunner(t, svc, llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}, llm.Message{Role: llm.RoleAssistant, Content: "I cannot."})
		id := newChat(t, svc, "chat")
		res := r.RunTurn(context.Background(), Request{Text: "run the tests and fix @privatenote.txt", Intent: want, Kind: store.KindChat, SessionID: id, Yes: true, Cwd: folder})
		if res.ExitCode != 0 || res.Answer != "I cannot." || res.Intent != string(intent.Answer) {
			t.Fatalf("intent %q: %+v", want, res)
		}
		for i, names := range model.offered(t) {
			if !slices.Equal(names, []string{"recall", "web_fetch", "web_search"}) {
				t.Errorf("intent %q: request %d offers %q", want, i, names)
			}
		}
		noFolder(t, model)
		acts, err := svc.ListActions(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range acts {
			if !a.IsError {
				t.Errorf("intent %q: %s ran", want, a.Tool)
			}
		}
		if _, err := os.Stat(filepath.Join(folder, "made")); err == nil {
			t.Errorf("intent %q: a tool wrote into the folder", want)
		}
		if n := strings.Count(model.bodies[1], `"role":"tool"`); n != len(madeUp) {
			t.Errorf("intent %q: %d of %d calls were answered", want, n, len(madeUp))
		}
	}
}

// The terminal passes its own folder and no kind.
func TestResumedChatStaysAChat(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	r, model, folder := chatRunner(t, svc)
	id := newChat(t, svc, "chat")
	turn := func(text string) Result {
		t.Helper()
		res := r.RunTurn(context.Background(), Request{Text: text, ResumeSession: id, Cwd: folder, Yes: true, KeepOpen: true})
		if res.ExitCode != 0 || res.SessionID != id {
			t.Fatalf("%+v", res)
		}
		return res
	}
	turn("what is a monad?")
	turn("continue")
	turn("which model are you?")
	if !strings.Contains(model.bodies[1], "what is a monad?") {
		t.Error("the second message does not see the first")
	}
	// Without the store it does not become a turn with the folder and all tools.
	r.Mem = memory.NewGuard(nil, nil)
	r.RunTurn(context.Background(), Request{Text: "go on", ResumeSession: id, Cwd: folder, Yes: true, KeepOpen: true})
	if len(model.bodies) != 3 {
		t.Fatalf("%d requests", len(model.bodies))
	}
	noFolder(t, model)
	if _, err := os.Stat(memory.LastPath()); err == nil {
		t.Error("a chat became the last session of a folder")
	}
	r.Mem = memory.NewGuardService(svc, nil)
	if err := svc.OpenInFolder(context.Background(), "default", id, folder, nil); err != nil {
		t.Fatal(err)
	}
	if r.IsChat(context.Background(), id) {
		t.Error("still a chat after it was opened in a folder")
	}
}

func TestChatHasNoAppAndNothingToBringBack(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	r, model, _ := chatRunner(t, svc)
	id := newChat(t, svc, "chat")
	for _, req := range []Request{{StartApp: true}, {BringBack: true}} {
		req.SessionID, req.Kind = id, store.KindChat
		if res := r.RunTurn(context.Background(), req); res.ExitCode != 1 || res.Reason == "" {
			t.Errorf("%+v", res)
		}
	}
	if len(model.bodies) != 0 {
		t.Error("the model was called")
	}
}

// A chat remembers what the user said about himself and in other chats, and
// nothing of a project or of a session with a folder.
func TestRecallInChat(t *testing.T) {
	st, _ := openLeakDB(t)
	ctx := context.Background()
	if !st.RAGAvailable(ctx) {
		t.Skip("the test database has no pgvector")
	}
	r, model, folder := chatRunner(t, session.NewMemory(session.MemoryOptions{}), matrixCall("1", "recall", `{"query":"which zebra"}`))
	r.Mem = memory.NewGuard(st, func(err error) { t.Error(err) })
	r.Embed = embed.New(recallEmbedServer(t).URL, "")
	pid, err := st.UpsertProject(ctx, folder, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	vec := make([]float32, store.EmbeddingDim)
	vec[0] = 1
	add := func(kind, cwd, text string, project *int64) string {
		t.Helper()
		id, err := st.CreateSession(ctx, store.NewSession{Kind: kind, Profile: "default", ProjectID: project, CWD: cwd, Mode: "answer", Title: "t"})
		if err != nil {
			t.Fatal(err)
		}
		ref, _ := json.Marshal(map[string]string{"session_id": id})
		if _, err := st.InsertChunk(ctx, store.ChunkIn{Profile: "default", ProjectID: project, Source: "turn", Ref: ref, Content: text, Embedding: vec}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	this := add(store.KindChat, "", "zebra of this chat", nil)
	add(store.KindChat, "", "zebra of another chat", nil)
	add(store.KindCode, "/tmp/loose", "zebra of a loose session", nil)
	add(store.KindCode, folder, "zebra of the project", &pid)
	if _, err := st.AddUserFact(ctx, "default", "the user has a zebra", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectFact(ctx, pid, "the project has a zebra", nil); err != nil {
		t.Fatal(err)
	}
	if res := r.RunTurn(ctx, Request{Text: "which zebra do you remember?", ResumeSession: this, Cwd: folder}); res.ExitCode != 0 {
		t.Fatalf("%+v", res)
	}
	all := strings.Join(model.bodies, "\n")
	for text, want := range map[string]bool{"zebra of another chat": true, "the user has a zebra": true,
		"zebra of a loose session": false, "zebra of the project": false, "the project has a zebra": false} {
		if strings.Contains(all, text) != want {
			t.Errorf("%q was sent: %v", text, !want)
		}
	}
	if !strings.Contains(model.bodies[len(model.bodies)-1], "user fact") {
		t.Error("recall did not find the fact of the user")
	}
}

// A shortened chat leaves nothing behind for the folder of the terminal.
func TestCompactOfAChatIsInNoFolder(t *testing.T) {
	r, _, _ := chatRunner(t, session.NewMemory(session.MemoryOptions{}))
	if id := UpsertProject(context.Background(), r.Mem, ""); id != nil {
		t.Errorf("a chat has project %d", *id)
	}
	PersistCompact(context.Background(), memory.NewGuard(nil, nil), "", "default", "", "a summary", 1, nil)
	if _, err := os.Stat(memory.LastPath()); err == nil {
		t.Error("a chat became the last session of a folder")
	}
}
