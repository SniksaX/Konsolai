package web_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/app"
	"github.com/SniksaX/Konsolai/internal/corestate"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
	"github.com/SniksaX/Konsolai/internal/web"
)

type pictureWeb struct {
	*approvalServer
	mu   sync.Mutex
	sent []string // the bodies that the model got
}

func (p *pictureWeb) take() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := strings.Join(p.sent, "\n")
	p.sent = nil
	return out
}

func startPictureServer(t *testing.T, vision bool) *pictureWeb {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	t.Chdir(dir)
	p := &pictureWeb{}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "test", "max_model_len": 65536}}})
			return
		}
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.sent = append(p.sent, string(body))
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"a dark square"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
	}))
	t.Cleanup(model.Close)
	profile := approvalProfile(model.URL + "/v1")
	main := profile.Models[profile.Roles.Main]
	main.Vision = &vision
	profile.Models[profile.Roles.Main] = main
	svc := session.NewMemory(session.MemoryOptions{})
	start := app.WebStarter(app.WebStarterOptions{
		Profile: profile, Client: llm.New(model.URL+"/v1", "test"), Mem: memory.NewGuardService(svc, nil),
		Runtime: corestate.New(corestate.Options{}), Version: "test", CWD: dir,
	})
	srv, err := web.New(web.Options{
		Sessions: svc, CWD: dir, Profile: profile.Name, Version: "test", History: "not-saved",
		Approval: "ask", Models: []web.Model{{Name: "main", Model: "test", Vision: vision}}, StartTurn: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(srv.Handler())
	t.Cleanup(h.Close)
	t.Cleanup(srv.Shutdown)
	p.approvalServer = &approvalServer{t: t, base: h.URL, browser: approvalExchange(t, srv, h.URL), projectDir: dir, srv: srv, sessions: svc}
	return p
}

type upload struct {
	name string
	data []byte
}

func (p *pictureWeb) postPictures(request string, files ...upload) (int, string) {
	p.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("request", request)
	for _, f := range files {
		part, err := form.CreateFormFile("picture", f.name)
		if err != nil {
			p.t.Fatal(err)
		}
		_, _ = part.Write(f.data)
	}
	_ = form.Close()
	resp, err := p.browser.Post(p.base+"/api/turns", form.FormDataContentType(), &body)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (p *pictureWeb) waitEnd() {
	p.t.Helper()
	stream := p.openEvents()
	defer stream.close()
	assertTurnEnd(p.t, stream.collectUntilClosed(), 0, "finished")
}

func (p *pictureWeb) sessionCount() int {
	p.t.Helper()
	rows, err := p.sessions.NumberedSessions(context.Background(), "web-approval", nil, "", 10, false)
	if err != nil {
		p.t.Fatal(err)
	}
	return len(rows)
}

func testPicture(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestTurnWithPictures(t *testing.T) {
	p := startPictureServer(t, true)
	var traced bytes.Buffer
	logger, err := trace.Open(t.TempDir(), &traced)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(logger)
	t.Cleanup(func() { trace.Install(nil) })
	data := testPicture(t, 4, 3)
	encoded := base64.StdEncoding.EncodeToString(data)

	// Without what the second file says besides the pixels, both are the same.
	status, raw := p.postPictures(`{"text":"what is this"}`, upload{"shot.png", data}, upload{"again.png", append(bytes.Clone(data), "taken at home"...)})
	if status != http.StatusCreated {
		t.Fatalf("%d %s", status, raw)
	}
	var ids struct {
		Session string `json:"session_id"`
	}
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		t.Fatal(err)
	}
	p.waitEnd()
	if got := p.take(); strings.Count(got, "data:image/png;base64,"+encoded) != 1 {
		t.Fatalf("the model got %.3000s", got)
	}

	_, detail := p.getRaw("/api/sessions/" + ids.Session)
	var body struct {
		Messages []struct {
			Role        string          `json:"role"`
			Attachments []pictures.Info `json:"attachments"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(detail, &body); err != nil || len(body.Messages) != 2 || len(body.Messages[0].Attachments) != 1 {
		t.Fatalf("%v %s", err, detail)
	}
	if strings.Count(string(detail), `"attachments"`) != 1 {
		t.Error("a message without pictures has attachments")
	}
	shot := body.Messages[0].Attachments[0]
	if shot.Name != "shot.png" || shot.Type != "image/png" || shot.Width != 4 || shot.Height != 3 {
		t.Errorf("%+v", shot)
	}

	resp, err := p.browser.Get(p.base + "/api/sessions/" + ids.Session + "/pictures/" + shot.Hash)
	if err != nil {
		t.Fatal(err)
	}
	served, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if h := resp.Header; !bytes.Equal(served, data) || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Cache-Control"), "private") {
		t.Errorf("served %d bytes, %v", len(served), h)
	}
	if resp, err := http.Get(p.base + "/api/sessions/" + ids.Session + "/pictures/" + shot.Hash); err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a cookie: %v %v", resp.Status, err)
	}

	for _, path := range []string{"/api/sessions/" + ids.Session + "/trajectory", "/api/sessions/" + ids.Session} {
		if _, got := p.getRaw(path); strings.Contains(string(got), encoded) || strings.HasSuffix(path, "trajectory") && !strings.Contains(string(got), "[picture: shot.png, 4x3; image/png, "+shot.Hash[:12]+"]") {
			t.Errorf("%s: %s", path, got)
		}
	}
	if !strings.Contains(traced.String(), shot.Hash) || strings.Contains(traced.String(), encoded) || strings.Contains(traced.String(), string(data)) {
		t.Errorf("trace: %.2000s", traced.String())
	}

	// Retry sends the picture again and keeps one message.
	if status, _, _, raw := p.postRegenerate(ids.Session, `{}`); status != http.StatusCreated {
		t.Fatalf("regenerate %d %s", status, raw)
	}
	p.waitEnd()
	if got := p.take(); strings.Count(got, encoded) != 1 {
		t.Errorf("regenerate sent %.3000s", got)
	}

	// Another session and another profile cannot read it.
	other := p.createSession("other")
	foreign, err := p.sessions.CreateSession(context.Background(), store.NewSession{Profile: "somebody", CWD: p.projectDir, Mode: "answer", Title: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := pictures.Save(foreign, shot, data); err != nil {
		t.Fatal(err)
	}
	if err := p.sessions.AppendMessage(context.Background(), foreign, 1, store.Message{Role: "user", Content: "x", Attachments: []pictures.Info{shot}}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{other, foreign, "nope"} {
		if status, raw := p.getRaw("/api/sessions/" + id + "/pictures/" + shot.Hash); status != http.StatusNotFound {
			t.Errorf("%s: %d %.80s", id, status, raw)
		}
	}
	if status, _ := p.getRaw("/api/sessions/" + ids.Session + "/pictures/" + strings.Repeat("0", 64)); status != http.StatusNotFound {
		t.Errorf("a hash that no message has: %d", status)
	}

	req, _ := http.NewRequest(http.MethodDelete, p.base+"/api/sessions/"+ids.Session, nil)
	if resp, err := p.browser.Do(req); err != nil || resp.StatusCode >= 300 {
		t.Fatalf("delete: %v %v", resp, err)
	}
	if _, err := pictures.Read(ids.Session, shot.Hash); err == nil {
		t.Error("the file outlives its session")
	}
}

func TestPictureUploadRefusals(t *testing.T) {
	p := startPictureServer(t, true)
	shot := upload{"shot.png", testPicture(t, 4, 3)}
	seven := []upload{shot, shot, shot, shot, shot, shot, shot}
	for name, c := range map[string]struct {
		request string
		files   []upload
		status  int
		want    string
	}{
		"svg":      {`{"text":"x"}`, []upload{{"a.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}}, 400, pictures.ErrType.Error()},
		"text":     {`{"text":"x"}`, []upload{shot, {"a.png", []byte("only text")}}, 400, pictures.ErrType.Error()},
		"seven":    {`{"text":"x"}`, seven, 400, pictures.ErrCount.Error()},
		"large":    {`{"text":"x"}`, []upload{{"a.png", append(testPicture(t, 4, 3), make([]byte, pictures.MaxBytes)...)}}, 413, pictures.ErrSize.Error()},
		"no text":  {`{"text":" "}`, []upload{shot}, 400, "invalid turn request"},
		"no files": {`{"text":"x"}`, nil, 400, "invalid turn request"},
		"no json":  {`x`, []upload{shot}, 400, "invalid turn request"},
	} {
		if status, raw := p.postPictures(c.request, c.files...); status != c.status || !strings.Contains(raw, c.want) {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
	// The larger limit is for this form only.
	big := `{"text":"` + strings.Repeat("x", 2<<20) + `"}`
	if resp, err := p.browser.Post(p.base+"/api/turns", "application/json", strings.NewReader(big)); err == nil && resp.StatusCode < 400 {
		t.Errorf("a large JSON body passed: %d", resp.StatusCode)
	}
	if n := p.sessionCount(); n != 0 {
		t.Errorf("%d sessions were stored", n)
	}
	if got := p.take(); got != "" {
		t.Errorf("the model got %.200s", got)
	}
}

func TestPictureNeedsAModelWithVision(t *testing.T) {
	p := startPictureServer(t, false)
	data := testPicture(t, 4, 3)
	if err := os.WriteFile(filepath.Join(p.projectDir, "shot.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	status, raw := p.postPictures(`{"text":"x"}`, upload{"shot.png", data})
	if status != http.StatusBadRequest || !strings.Contains(raw, `"no_vision"`) || !strings.Contains(raw, "test cannot read pictures") {
		t.Errorf("%d %s", status, raw)
	}
	if status, raw := p.postTurnRaw("look at @shot.png", ""); status != http.StatusBadRequest || !strings.Contains(string(raw), `"no_vision"`) {
		t.Errorf("mention: %d %s", status, raw)
	}
	if n := p.sessionCount(); n != 0 {
		t.Errorf("%d sessions were stored", n)
	}
}

// A picture that the text names with @ is stored like one that was added.
func TestMentionedPictureOnThePage(t *testing.T) {
	p := startPictureServer(t, true)
	data := testPicture(t, 4, 3)
	if err := os.WriteFile(filepath.Join(p.projectDir, "shot.png"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	_, id := p.postTurnIDs("look at @shot.png", "")
	p.waitEnd()
	msgs, err := p.sessions.LoadMessages(context.Background(), id)
	if err != nil || msgs[0].Content != "look at shot.png" || len(msgs[0].Attachments) != 1 {
		t.Fatalf("%+v %v", msgs, err)
	}
	if got := p.take(); !strings.Contains(got, base64.StdEncoding.EncodeToString(data)) {
		t.Errorf("the model got %.2000s", got)
	}
}
