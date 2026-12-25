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

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/web"
)

func (p *pictureWeb) post(path, body string) (int, map[string]any) {
	p.t.Helper()
	resp, err := p.browser.Post(p.base+path, "application/json", strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (p *pictureWeb) getJSON(path string, into any) {
	p.t.Helper()
	status, raw := p.getRaw(path)
	if status != http.StatusOK {
		p.t.Fatalf("GET %s: %d %s", path, status, raw)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		p.t.Fatal(err)
	}
}

type listedChat struct{ ID, Kind string }

// A chat on the page goes through the whole server: nothing of the folder that
// the server runs in reaches the session, the lists or the model.
func TestChatOnThePage(t *testing.T) {
	p := startPictureServer(t, true)
	if err := os.WriteFile(filepath.Join(p.projectDir, "shot.png"), testPicture(t, 4, 3), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"text":"x","kind":"note"}`, `{"text":"x","kind":"chat","workspace":"` + p.projectDir + `"}`} {
		if status, _ := p.post("/api/turns", body); status != http.StatusBadRequest {
			t.Errorf("%s: %d", body, status)
		}
	}
	status, made := p.post("/api/turns", `{"text":"look at @shot.png","kind":"chat","intent":"act","approval":"all_safe"}`)
	if status != http.StatusCreated {
		t.Fatalf("%d %v", status, made)
	}
	p.waitEnd()
	id := made["session_id"].(string)
	sess, err := p.sessions.SessionByID(context.Background(), id)
	if err != nil || sess.Kind != store.KindChat || sess.CWD != "" || sess.ProjectID != nil {
		t.Fatalf("%+v %v", sess, err)
	}
	msgs, _ := p.sessions.LoadMessages(context.Background(), id)
	if msgs[0].Content != "look at @shot.png" || len(msgs[0].Attachments) != 0 {
		t.Errorf("a file of the server is in the message: %+v", msgs[0])
	}
	// The kind of a request does not change a stored session.
	if status, out := p.post("/api/turns", `{"text":"go on","kind":"code","session_id":"`+id+`"}`); status != http.StatusCreated {
		t.Fatalf("%d %v", status, out)
	}
	p.waitEnd()
	if status, out := p.post("/api/sessions/"+id+"/regenerate", `{"undo_files":true}`); status != http.StatusCreated {
		t.Fatalf("regenerate: %d %v", status, out)
	}
	p.waitEnd()
	sent := p.take()
	if strings.Contains(sent, p.projectDir) || strings.Contains(sent, `"run_shell"`) || !strings.Contains(sent, "belongs to no folder") {
		t.Errorf("the model got %.3000s", sent)
	}

	var workspaces struct {
		Workspaces []struct{ Sessions []listedChat }
		Chats      []listedChat
	}
	p.getJSON("/api/workspaces", &workspaces)
	if len(workspaces.Chats) != 1 || workspaces.Chats[0] != (listedChat{id, store.KindChat}) ||
		len(workspaces.Workspaces) != 1 || len(workspaces.Workspaces[0].Sessions) != 0 {
		t.Errorf("workspaces: %+v", workspaces)
	}
	var list struct {
		Projects []struct {
			Name     string
			Sessions []listedChat
		}
	}
	p.getJSON("/api/sessions?q=look", &list)
	if len(list.Projects) != 1 || list.Projects[0].Name != "Chats" || list.Projects[0].Sessions[0].Kind != store.KindChat {
		t.Errorf("sessions: %+v", list)
	}
	var detail struct{ Kind, Folder string }
	p.getJSON("/api/sessions/"+id, &detail)
	if detail.Kind != store.KindChat || detail.Folder != "" {
		t.Errorf("detail: %+v", detail)
	}
	if status, _ := p.getRaw("/api/sessions/" + id + "/trajectory"); status != http.StatusOK {
		t.Errorf("trajectory: %d", status)
	}
	if status, _ := p.getRaw("/api/sessions/" + id + "/file?path=shot.png"); status != http.StatusNotFound {
		t.Errorf("file: %d", status)
	}
	for _, path := range []string{"start-app", "bring-back"} {
		if status, _ := p.post("/api/sessions/"+id+"/"+path, `{}`); status != http.StatusConflict {
			t.Errorf("%s: %d", path, status)
		}
	}
}

func TestOpenChatInFolder(t *testing.T) {
	p := startPictureServer(t, true)
	_, made := p.post("/api/turns", `{"text":"hello there","kind":"chat"}`)
	p.waitEnd()
	id := made["session_id"].(string)
	open := func(id, workspace string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]string{"workspace": workspace})
		return p.post("/api/sessions/"+id+"/open-folder", string(body))
	}
	if status, _ := open("unknown", p.projectDir); status != http.StatusNotFound {
		t.Errorf("unknown session: %d", status)
	}
	for folder, want := range map[string]int{"": 400, "relative": 400, filepath.Join(p.projectDir, "none"): 400, "/etc": 403} {
		if status, _ := open(id, folder); status != want {
			t.Errorf("%q: %d, want %d", folder, status, want)
		}
	}
	status, row := open(id, p.projectDir)
	if status != http.StatusOK || row["id"] != id || row["kind"] != store.KindCode {
		t.Fatalf("%d %v", status, row)
	}
	sess, err := p.sessions.SessionByID(context.Background(), id)
	if err != nil || !sameDir(t, sess.CWD, p.projectDir) {
		t.Errorf("%+v %v", sess, err)
	}
	if msgs, _ := p.sessions.LoadMessages(context.Background(), id); len(msgs) != 2 {
		t.Errorf("%d messages are left", len(msgs))
	}
	if status, _ := open(id, p.projectDir); status != http.StatusConflict {
		t.Errorf("a second time: %d", status)
	}
	// Now it has the folder and its tools.
	p.take()
	if status, out := p.post("/api/turns", `{"text":"list the files","intent":"lookup","session_id":"`+id+`"}`); status != http.StatusCreated {
		t.Fatalf("%d %v", status, out)
	}
	p.waitEnd()
	if sent := p.take(); !strings.Contains(sent, `"read_file"`) || !strings.Contains(sent, "hello there") {
		t.Errorf("the model got %.2000s", sent)
	}
}

// A picture that the user added goes to the model of a chat too.
func TestChatWithAPicture(t *testing.T) {
	p := startPictureServer(t, true)
	if status, raw := p.postPictures(`{"text":"what is it?","kind":"chat"}`, upload{"shot.png", testPicture(t, 4, 3)}); status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	p.waitEnd()
	if sent := p.take(); !strings.Contains(sent, "belongs to no folder") || !strings.Contains(sent, "data:image/png;base64,") {
		t.Errorf("the model got %.2000s", sent)
	}
}

func TestOpenChatInFolderWaitsForItsTurn(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	started, end := make(chan web.TurnRequest, 1), make(chan struct{})
	srv, err := web.New(web.Options{Sessions: svc, CWD: t.TempDir(), Profile: "p", Version: "test", History: "not-saved", Approval: "ask",
		StartTurn: func(_ context.Context, req web.TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			started <- req
			<-end
			return turn.Result{}
		}})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	t.Cleanup(func() { close(end) })
	p := &pictureWeb{approvalServer: &approvalServer{t: t, base: h.URL, browser: approvalExchange(t, srv, h.URL)}}
	_, made := p.post("/api/turns", `{"text":"x","kind":"chat"}`)
	if req := <-started; req.Kind != store.KindChat || req.CWD != "" {
		t.Errorf("the turn got kind %q and folder %q", req.Kind, req.CWD)
	}
	id := made["session_id"].(string)
	if status, _ := p.post("/api/sessions/"+id+"/open-folder", `{"workspace":"`+t.TempDir()+`"}`); status != http.StatusConflict {
		t.Errorf("while a turn runs: %d", status)
	}
}

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}
