package web_test

import (
	"bytes"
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
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport"
	"github.com/SniksaX/Konsolai/internal/web"
)

// Adversarial review of S4's merged live visibility, driven through the real
// production chain and the real Postgres store. The review question: a shell
// command's stdout can contain a secret; the live tool_output frames must only
// ever reach the authenticated page stream, never the server log and never the
// session store, and the live frames must carry no prompt/model internals.
type r5ReviewServer struct {
	*approvalServer
	service    *session.Postgres
	log        *bytes.Buffer
	projectDir string
}

// r5ReviewSecret assembles a redactor-recognisable key shape at runtime, so no
// secret-like literal is committed.
func r5ReviewSecret() string {
	return "sk" + "-" + "r5review" + "0123456789abcdef" + "deadbeef"
}

// r5ReviewStart builds the production chain over Postgres with an injectable
// server log buffer and a scripted provider.
func r5ReviewStart(t *testing.T, replies ...llm.Message) *r5ReviewServer {
	t.Helper()
	databaseURL := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(st.Close)
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(projectDir)

	client, provider, endpoint := testsupport.NewProvider(t, approvalActDecision, replies...)
	profile := approvalProfile(endpoint)
	profile.Name = e2eUniqueName("r5-review")
	profile.LLM.Retries = 0
	mem := memory.NewGuard(st, nil)
	startTurn := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: client, Mem: mem,
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: projectDir,
	})
	logBuf := &bytes.Buffer{}
	srv, err := web.New(web.Options{
		Sessions: session.NewPostgres(st), CWD: projectDir, Profile: profile.Name, Version: "test",
		History: "saved", Approval: "ask", Models: []web.Model{{Name: "main", Model: "test"}},
		StartTurn: startTurn, LogWriter: logBuf,
	})
	if err != nil {
		t.Fatal(err)
	}
	httpSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(httpSrv.Close)
	t.Cleanup(srv.Shutdown)
	browser := approvalExchange(t, srv, httpSrv.URL)
	return &r5ReviewServer{
		approvalServer: &approvalServer{t: t, base: httpSrv.URL, browser: browser, projectDir: projectDir, srv: srv, provider: provider},
		service:        session.NewPostgres(st),
		log:            logBuf,
		projectDir:     projectDir,
	}
}

// r5ReviewTurn is one act turn that runs a shell command printing a secret and
// writes a file whose content also contains it, then finishes.
func r5ReviewTurn(secret string) []llm.Message {
	plan := approvalPlan("show the secret", []string{"out.txt"}, []string{"printf " + secret})
	shellCall := testsupport.Assistant(testsupport.ToolCall("review-shell", "run_shell", `{"cmd":"printf `+secret+`"}`))
	writeArgs, err := json.Marshal(map[string]any{"path": "out.txt", "content": "file-" + secret + "\n"})
	if err != nil {
		panic(err)
	}
	writeCall := testsupport.Assistant(testsupport.ToolCall("review-write", "write_file", string(writeArgs)))
	return []llm.Message{plan, shellCall, writeCall, testsupport.FinishCall()}
}

// runReviewTurn drives one whole approved turn and returns every SSE frame,
// plus the turn and session ids.
func (r *r5ReviewServer) runReviewTurn(text string) ([]approvalFrame, string, string) {
	r.t.Helper()
	turnID, sessionID := r.postTurnIDs(text, "")
	stream := r.openEvents()
	defer stream.close()
	before, frame := stream.collectUntilQuestion()
	question := frame.question(r.t)
	r.answerQuestion(turnID, question.QuestionID, "approve")
	after := stream.collectUntilClosed()
	return append(append([]approvalFrame(nil), before...), after...), turnID, sessionID
}

// r5ReviewGet reads one GET route with the authenticated browser.
func (r *r5ReviewServer) r5ReviewGet(path string) (int, []byte) {
	r.t.Helper()
	resp, err := r.browser.Get(r.base + path)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp.StatusCode, raw
}

// r5ReviewAnonymousGet sends one GET with no cookie at all.
func r5ReviewAnonymousGet(t *testing.T, base, path string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

// wirePayload decodes one versioned frame data payload.
func r5ReviewPayload(t *testing.T, frame approvalFrame) map[string]any {
	t.Helper()
	var envelope struct {
		Version int             `json:"version"`
		Type    string          `json:"type"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(frame.Data, &envelope); err != nil {
		t.Fatalf("%s envelope: %v (%s)", frame.Type, err, frame.Data)
	}
	var payload map[string]any
	if err := json.Unmarshal(envelope.Data, &payload); err != nil {
		t.Fatalf("%s payload: %v", frame.Type, err)
	}
	return payload
}

// TestLiveToolOutputIsStreamedOnlyToTheAuthenticatedPage is the review's core
// check: the live stream needs the page cookie, the secret a shell command
// prints is masked on it like in the stored session, and it is never written to
// the server log or stored (messages, actions or file changes all read back
// redacted).
func TestLiveToolOutputIsStreamedOnlyToTheAuthenticatedPage(t *testing.T) {
	secret := r5ReviewSecret()
	server := r5ReviewStart(t, r5ReviewTurn(secret)...)

	// Without the page cookie the live stream is not available at all.
	if status, raw := r5ReviewAnonymousGet(t, server.base, "/events"); status != http.StatusUnauthorized {
		t.Fatalf("anonymous /events: %d %s", status, raw)
	}

	frames, turnID, sessionID := server.runReviewTurn("show the secret")
	if turnID == "" || sessionID == "" {
		t.Fatal("turn or session id missing")
	}

	// The live stream carries the shell output while the turn runs, masked.
	var streamed strings.Builder
	toolOutputs := 0
	for _, frame := range frames {
		if frame.Type != "tool_output" {
			continue
		}
		payload := r5ReviewPayload(t, frame)
		toolOutputs++
		if payload["id"] != "review-shell" {
			t.Fatalf("tool_output id %v, want review-shell", payload["id"])
		}
		if delta, ok := payload["delta"].(string); ok {
			streamed.WriteString(delta)
		}
	}
	if toolOutputs == 0 {
		t.Fatal("the page stream carried no live shell output")
	}
	if strings.Contains(streamed.String(), secret) {
		t.Fatalf("live tool output carries the secret: %q", streamed.String())
	}
	if !strings.Contains(streamed.String(), "[REDACTED") {
		t.Fatalf("live tool output %q has no mask where the secret was", streamed.String())
	}

	// Never logged server-side.
	if strings.Contains(server.log.String(), secret) {
		t.Fatalf("server log contains the live secret:\n%s", server.log.String())
	}
	if strings.Contains(server.log.String(), "review-shell") {
		t.Fatalf("server log contains the tool call id:\n%s", server.log.String())
	}

	// Never stored: messages, actions and file changes all read back redacted.
	ctx := context.Background()
	msgs, err := server.service.LoadMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range msgs {
		if strings.Contains(msg.Content, secret) || bytes.Contains(msg.ToolCalls, []byte(secret)) {
			t.Fatalf("stored message leaks the live secret: %s", msg.Content)
		}
	}
	actions, err := server.service.ListActions(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range actions {
		if strings.Contains(action.Output, secret) || bytes.Contains(action.Args, []byte(secret)) {
			t.Fatalf("stored action %q leaks the live secret", action.Tool)
		}
	}
	changes, err := server.service.ListFileChanges(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range changes {
		if strings.Contains(change.Diff, secret) || bytes.Contains(change.BeforeContent, []byte(secret)) {
			t.Fatalf("stored file change %q leaks the live secret", change.Path)
		}
	}
	// The page API cannot read it back either.
	status, raw := server.r5ReviewGet("/api/sessions/" + sessionID)
	if status != http.StatusOK {
		t.Fatalf("session detail: %d %s", status, raw)
	}
	if bytes.Contains(raw, []byte(secret)) {
		t.Fatalf("session detail leaks the live secret: %s", raw)
	}
}

// TestLiveModelStatusCarriesNoPromptOrModelInternals pins the model_status wire
// shape: phase/tokens/elapsed_ms only, and the frame text never contains the
// prompt, the endpoint or any secret.
func TestLiveModelStatusCarriesNoPromptOrModelInternals(t *testing.T) {
	secret := r5ReviewSecret()
	server := r5ReviewStart(t, r5ReviewTurn(secret)...)
	frames, _, _ := server.runReviewTurn("show the secret")
	statuses := 0
	for _, frame := range frames {
		if frame.Type != "model_status" {
			continue
		}
		statuses++
		payload := r5ReviewPayload(t, frame)
		if len(payload) != 3 {
			t.Fatalf("model_status keys %v, want phase/tokens/elapsed_ms only", payload)
		}
		for _, key := range []string{"phase", "tokens", "elapsed_ms"} {
			if _, ok := payload[key]; !ok {
				t.Fatalf("model_status misses %q: %v", key, payload)
			}
		}
		phase, _ := payload["phase"].(string)
		switch phase {
		case "waiting_first_token", "thinking", "streaming":
		default:
			t.Fatalf("model_status phase %q", phase)
		}
		if strings.Contains(string(frame.Data), secret) || strings.Contains(string(frame.Data), "localhost") {
			t.Fatalf("model_status frame leaks internals: %s", frame.Data)
		}
	}
	if statuses == 0 {
		t.Fatal("the page stream carried no model_status frames")
	}
}

// TestLiveFileChangeIsTheUserFileContent pins the live file_changed frame: the
// path is the tool's display path, the diff is the user's own file content, and
// the frame adds no server paths beyond the diff header the tool produced.
// The live frame is raw (like live tool output) while the stored row is
// redacted; that split is reported to the Lead as a review note.
func TestLiveFileChangeIsTheUserFileContent(t *testing.T) {
	secret := r5ReviewSecret()
	server := r5ReviewStart(t, r5ReviewTurn(secret)...)
	frames, _, sessionID := server.runReviewTurn("show the secret")

	changes := 0
	for _, frame := range frames {
		if frame.Type != "file_changed" {
			continue
		}
		changes++
		payload := r5ReviewPayload(t, frame)
		if payload["path"] != "out.txt" {
			t.Fatalf("file_changed path %v, want the tool's relative display path", payload["path"])
		}
		diff, _ := payload["diff"].(string)
		if !strings.Contains(diff, "file-"+secret) {
			t.Fatalf("live diff does not carry the user file content: %q", diff)
		}
		if !strings.Contains(diff, "--- a/out.txt") || !strings.Contains(diff, "+++ b/out.txt") {
			t.Fatalf("live diff headers not the tool diff: %q", diff)
		}
	}
	if changes != 1 {
		t.Fatalf("%d file_changed frames, want one", changes)
	}

	// The stored row is redacted (the store's policy), unlike the live frame.
	changesRows, err := server.service.ListFileChanges(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(changesRows) != 1 {
		t.Fatalf("%d stored file changes, want one", len(changesRows))
	}
	if strings.Contains(changesRows[0].Diff, secret) {
		t.Fatalf("stored diff is not redacted: %s", changesRows[0].Diff)
	}
}
