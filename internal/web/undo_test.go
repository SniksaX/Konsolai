package web_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/undo"
	"github.com/SniksaX/Konsolai/internal/web"
)

// postUndo calls the route and returns the status and the raw answer.
func (a *approvalServer) postUndo(id, body string) (int, []byte) {
	a.t.Helper()
	resp, err := a.browser.Post(a.base+"/api/sessions/"+id+"/undo", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// undoWants compares a 200 answer, without the sentence at its end.
func (a *approvalServer) undoWants(id, body, want string) {
	a.t.Helper()
	status, raw := a.postUndo(id, body)
	var got, wanted map[string]any
	if err := json.Unmarshal(raw, &got); err != nil || status != http.StatusOK {
		a.t.Fatalf("undo %s: %d %s", body, status, raw)
	}
	if got["not_covered"] != undo.Covers {
		a.t.Errorf("not_covered %v", got["not_covered"])
	}
	delete(got, "not_covered")
	if err := json.Unmarshal([]byte(want), &wanted); err != nil {
		a.t.Fatal(err)
	}
	for _, list := range []string{"changed", "restored", "removed", "already", "skipped"} {
		if wanted[list] == nil {
			wanted[list] = []any{}
		}
	}
	if !reflect.DeepEqual(got, wanted) {
		a.t.Errorf("undo %s:\n got %v\nwant %v", body, got, wanted)
	}
}

func (a *approvalServer) wantFile(rel, want string) {
	a.t.Helper()
	b, err := os.ReadFile(filepath.Join(a.projectDir, rel))
	if want == "" && err == nil || want != "" && (err != nil || string(b) != want) {
		a.t.Errorf("%s: %q %v, want %q", rel, b, err, want)
	}
}

// outcomes lists the session's messages about what became of the changes.
func (a *approvalServer) outcomes(id string) (out []string) {
	a.t.Helper()
	msgs, err := a.sessions.LoadMessages(context.Background(), id)
	if err != nil {
		a.t.Fatal(err)
	}
	for _, m := range msgs {
		if text, ok := strings.CutPrefix(m.Content, llm.Outcome("").Content); ok && m.Role == "system" {
			out = append(out, text)
		}
	}
	return out
}

func TestUndoTurn(t *testing.T) {
	a := startRegenerateServer(t, approvalAnswerDecision)
	id := a.createSession("undo")
	a.appendStoredMessage(id, "user", "question")
	a.seedConversationChange(id)
	writeProject(t, a, "new.txt", "n")
	a.recordStoredFileChange(id, "new.txt", false, nil, sha256Hex([]byte("n")), "d")
	a.recordStoredFileChange(id, "gone.txt", true, []byte("back"), "", "d")
	a.recordStoredFileChange(id, "never.txt", false, nil, sha256Hex([]byte("x")), "d")
	keepProjectFolder(t, a, id)
	writeProject(t, a, "secret.pem", "2")
	a.recordStoredFileChange(id, "secret.pem", true, []byte("1"), sha256Hex([]byte("2")), "d")
	// The second change of a file is one entry with the first.
	writeProject(t, a, "notes.txt", "newer content")
	a.recordStoredFileChange(id, "notes.txt", true, []byte("new content"), sha256Hex([]byte("newer content")), "d")

	a.undoWants(id, ``, `{"undone":true,"restored":["notes.txt","gone.txt"],
		"removed":[{"path":"new.txt"},{"path":".env","files":1}],"already":["never.txt"],
		"skipped":[{"path":"secret.pem","reason":"sensitive file"}]}`)
	for rel, want := range map[string]string{"notes.txt": "old content", "gone.txt": "back", "new.txt": "", ".env": "", "secret.pem": "2"} {
		a.wantFile(rel, want)
	}
	want := []string{"undone. These files are in the project as they were before: notes.txt, gone.txt. Removed: new.txt, .env. Left as they are: secret.pem (sensitive file)."}
	if got := a.outcomes(id); !reflect.DeepEqual(got, want) {
		t.Errorf("messages %q", got)
	}
	changes, _ := a.sessionDetail(id)["file_changes"].([]any)
	if len(changes) != 1 || changes[0].(map[string]any)["path"] != "secret.pem" {
		t.Errorf("changes left: %v", changes)
	}
	// The second time only the blocked file is there.
	a.undoWants(id, `{}`, `{"undone":false,"skipped":[{"path":"secret.pem","reason":"sensitive file"}]}`)
	if got := a.outcomes(id); len(got) != 1 {
		t.Errorf("messages %q", got)
	}
}

func TestUndoAsksAboutChangedFiles(t *testing.T) {
	a := startRegenerateServer(t, approvalAnswerDecision)
	id := a.createSession("undo")
	a.appendStoredMessage(id, "user", "question")
	a.seedConversationChange(id)
	keepProjectFolder(t, a, id)
	writeProject(t, a, "late.txt", "2")
	a.recordStoredFileChange(id, "late.txt", true, []byte("1"), sha256Hex([]byte("2")), "d")
	writeProject(t, a, "notes.txt", "by hand")
	writeProject(t, a, ".env/later", "2")

	const asks = `{"undone":false,"changed":[{"path":".env","folder":true},{"path":"notes.txt","folder":false}]}`
	a.undoWants(id, `{}`, asks)
	a.undoWants(id, `{"restore_changed":null}`, asks)
	a.wantFile("late.txt", "2")
	a.wantFile("notes.txt", "by hand")
	if got := a.outcomes(id); got != nil {
		t.Errorf("messages %q", got)
	}
	// late.txt changes only after the answer, so nobody agreed to it.
	writeProject(t, a, "late.txt", "mine")
	a.undoWants(id, `{"restore_changed":["notes.txt","other"]}`, `{"undone":true,"restored":["notes.txt"],
		"skipped":[{"path":".env","reason":"changed since"},{"path":"late.txt","reason":"changed since"}]}`)
	a.wantFile("notes.txt", "old content")
	a.wantFile("late.txt", "mine")
	a.undoWants(id, `{"restore_changed":[]}`, `{"undone":false,
		"skipped":[{"path":".env","reason":"changed since"},{"path":"late.txt","reason":"changed since"}]}`)
	a.undoWants(id, `{"restore_changed":[".env"]}`, `{"undone":true,"removed":[{"path":".env","files":1}],
		"skipped":[{"path":"late.txt","reason":"changed since"}]}`)
	a.wantFile(".env/later", "")
}

// TestUndoOfOneTurn: seq names the turn, and its changes end at the next user
// message. More changes than a page holds are all undone.
func TestUndoOfOneTurn(t *testing.T) {
	a := startRegenerateServer(t, approvalAnswerDecision)
	id := a.createSession("undo")
	first := a.appendStoredMessage(id, "user", "one")
	for i := 0; i < web.FileChangesMax+5; i++ {
		name := "many/" + strings.Repeat("x", i+1)
		writeProject(t, a, name, "n")
		a.recordStoredFileChange(id, name, false, nil, sha256Hex([]byte("n")), "d")
	}
	answer := a.appendStoredMessage(id, "assistant", "done")
	a.appendStoredMessage(id, "user", "two")
	a.seedConversationChange(id)
	a.appendStoredMessage(id, "user", "three")

	a.undoWants(id, `{}`, `{"undone":false,"nothing":true}`)
	if status, raw := a.postUndo(id, `{"seq":`+strconv.Itoa(first)+`}`); status != http.StatusOK {
		t.Fatalf("%d %s", status, raw)
	}
	if left, _ := os.ReadDir(filepath.Join(a.projectDir, "many")); len(left) != 0 {
		t.Errorf("%d files left", len(left))
	}
	a.wantFile("notes.txt", "new content")
	got := a.outcomes(id)
	if len(got) != 1 || !strings.HasPrefix(got[0], "an earlier turn was undone. Removed: many/x, ") || !strings.HasSuffix(got[0], " and 85 more.") {
		t.Errorf("messages %q", got)
	}
	for _, seq := range []int{answer, 9999, -1} {
		if status, raw := a.postUndo(id, `{"seq":`+strconv.Itoa(seq)+`}`); status != http.StatusNotFound || !strings.Contains(string(raw), "turn not found") {
			t.Errorf("seq %d: %d %s", seq, status, raw)
		}
	}
}

func TestUndoRefusals(t *testing.T) {
	a := startRegenerateServer(t, approvalAnswerDecision)
	id := a.createSession("undo")
	a.undoRefused("missing", `{}`, http.StatusNotFound, "session not found")
	a.undoRefused(id, `{}`, http.StatusNotFound, "turn not found")
	for _, body := range []string{`{`, `[]`, `{"seq":"1"}`, `{"restore_changed":"a"}`} {
		a.undoRefused(id, body, http.StatusBadRequest, "invalid undo request")
	}
	foreign, err := a.sessions.CreateSession(context.Background(), store.NewSession{Profile: "someone else", CWD: a.projectDir, Mode: "act", Model: "m", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	a.appendStoredMessage(foreign, "user", "question")
	a.seedConversationChange(foreign)
	a.undoRefused(foreign, `{}`, http.StatusNotFound, "session not found")
	a.wantFile("notes.txt", "new content")
	if status, raw := a.getRaw("/api/sessions/" + id + "/undo"); status != http.StatusMethodNotAllowed || !strings.Contains(string(raw), `"bad_request"`) {
		t.Errorf("GET: %d %s", status, raw)
	}
}

func (a *approvalServer) undoRefused(id, body string, status int, message string) {
	a.t.Helper()
	if got, raw := a.postUndo(id, body); got != status || !strings.Contains(string(raw), message) {
		a.t.Errorf("undo %s of %q: %d %s", body, id, got, raw)
	}
}

// TestUndoWhileATurnRuns: also while its question waits.
func TestUndoWhileATurnRuns(t *testing.T) {
	a := startRegenerateServer(t, approvalActDecision, writeMakefileTurn()...)
	turnID, id := a.postTurnIDs("write a Makefile", "")
	stream := a.openEvents()
	defer stream.close()
	nextQuestion(t, stream, "plan_approval")
	a.undoRefused(id, `{}`, http.StatusConflict, "a turn is running in this session; stop it first")
	a.cancelTurn(turnID)
	stream.collectUntilClosed()
}

// failingMarks is a store that is gone after the first marks.
type failingMarks struct {
	session.Service
	left int
}

func (f *failingMarks) MarkReverted(ctx context.Context, id int64) error {
	if f.left--; f.left < 0 {
		return errors.New("store at /private/place is gone")
	}
	return f.Service.MarkReverted(ctx, id)
}

// TestUndoStopsHalfway: the answer says how far it came, and what is done stays
// marked.
func TestUndoStopsHalfway(t *testing.T) {
	marks := &failingMarks{Service: session.NewMemory(session.MemoryOptions{}), left: 1}
	a := startR3Server(t, marks, &r3Turn{})
	id, err := marks.CreateSession(context.Background(), store.NewSession{Profile: "p", CWD: a.projectDir, Mode: "act", Model: "m", Title: "undo"})
	if err != nil {
		t.Fatal(err)
	}
	a.appendStoredMessage(id, "user", "question")
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		writeProject(t, a, name, "2")
		a.recordStoredFileChange(id, name, true, []byte("1"), sha256Hex([]byte("2")), "d")
	}
	status, raw := a.postUndo(id, `{}`)
	if status != http.StatusInternalServerError || !strings.Contains(string(raw), "the undo stopped after 2 files; the rest stays as it is") || strings.Contains(string(raw), "/") {
		t.Fatalf("%d %s", status, raw)
	}
	a.wantFile("a.txt", "2")
	a.wantFile("c.txt", "1")
	want := []string{"undone. These files are in the project as they were before: b.txt, c.txt. The undo stopped there; the other files stay as they are."}
	if got := a.outcomes(id); !reflect.DeepEqual(got, want) {
		t.Errorf("messages %q", got)
	}
	// The next one goes on: b.txt was undone and not marked.
	marks.left = 10
	a.undoWants(id, `{}`, `{"undone":true,"restored":["a.txt"],"already":["b.txt"]}`)
}
