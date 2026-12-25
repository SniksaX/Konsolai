package turn

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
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
	"github.com/SniksaX/Konsolai/internal/pictures"
	"github.com/SniksaX/Konsolai/internal/session"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pictureServer answers every request and keeps the bodies.
type pictureServer struct {
	mu     sync.Mutex
	bodies []string
}

func (p *pictureServer) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.bodies
	p.bodies = nil
	return out
}

func pictureRunner(t *testing.T, vision bool) (*Runner, *pictureServer, *bytes.Buffer, string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	p := &pictureServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m", "max_model_len": 65536}}})
			return
		}
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.bodies = append(p.bodies, string(body))
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"a dark square"}}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)
	c := config.Builtin()
	c.Models = map[string]config.Model{
		"box":  {Endpoint: srv.URL + "/v1", Model: "m", Vision: &vision},
		"seer": {Endpoint: srv.URL + "/v1", Model: "deepseek-flash"},
	}
	c.Roles.Main, c.Roles.Fast = "box", ""
	c.Agents.Mode = config.AgentsOff // not about scouts, and the server counts requests
	r := testRunner(t, llm.New(srv.URL+"/v1", "m"), autoConfirm{})
	r.Profile = c
	var errB bytes.Buffer
	r.Err = &errB
	return r, p, &errB, t.TempDir()
}

func writeFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMentionedPictureGoesToTheModel(t *testing.T) {
	r, srv, errB, cwd := pictureRunner(t, true)
	mem := session.NewMemory(session.MemoryOptions{})
	r.Mem = memory.NewGuardService(mem, nil)
	data := testPNG(t, 4, 3)
	writeFile(t, cwd, "shot.png", data)
	writeFile(t, cwd, "notes.png", []byte("only text"))
	encoded := base64.StdEncoding.EncodeToString(data)

	res := r.RunTurn(context.Background(), Request{Text: "what is in @shot.png and @notes.png", Cwd: cwd, New: true, KeepOpen: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, errB)
	}
	bodies := srv.take()
	if len(bodies) < 2 {
		t.Fatalf("%d requests", len(bodies))
	}
	if router := bodies[0]; strings.Contains(router, encoded) || !strings.Contains(router, "[1 picture]") {
		t.Errorf("router got %.2000s", router)
	}
	last := bodies[len(bodies)-1]
	if !strings.Contains(last, `"url":"data:image/png;base64,`+encoded) || !strings.Contains(last, agent.PictureRule) || !strings.Contains(last, "only text") {
		t.Errorf("the model got %.3000s", last)
	}
	msgs, err := mem.LoadMessages(context.Background(), res.SessionID)
	if err != nil || len(msgs) == 0 || len(msgs[0].Attachments) != 1 {
		t.Fatalf("stored %+v %v", msgs, err)
	}
	if got := msgs[0].Attachments[0]; got.Name != "shot.png" || got.Width != 4 || got.Height != 3 {
		t.Errorf("attachment %+v", got)
	}
	if kept, err := pictures.Read(res.SessionID, msgs[0].Attachments[0].Hash); err != nil || !bytes.Equal(kept, data) {
		t.Errorf("file: %d bytes, %v", len(kept), err)
	}

	// A later message sends it again; a model that cannot read it gets a line.
	next := Request{Text: "explain the colors", Intent: "answer", Cwd: cwd, SessionID: res.SessionID, FullHistory: true, KeepOpen: true}
	if res := r.RunTurn(context.Background(), next); res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, errB)
	}
	if got := strings.Join(srv.take(), ""); !strings.Contains(got, encoded) || !strings.Contains(got, agent.PictureRule) {
		t.Errorf("later message: %.2000s", got)
	}
	r.Profile.Models["box"] = config.Model{Endpoint: r.Profile.Models["box"].Endpoint, Model: "m"}
	if res := r.RunTurn(context.Background(), next); res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, errB)
	}
	if got := strings.Join(srv.take(), ""); strings.Contains(got, encoded) || strings.Contains(got, agent.PictureRule) ||
		!strings.Contains(got, "[picture: shot.png, 4x3; this model cannot read pictures]") {
		t.Errorf("model without vision: %.2000s", got)
	}
}

// A picture from a folder loses what it says besides the pixels before it is stored
// or sent. One that cannot be cleaned stops the message.
func TestMentionedPictureIsCleaned(t *testing.T) {
	r, srv, errB, cwd := pictureRunner(t, true)
	r.Mem = memory.NewGuardService(session.NewMemory(session.MemoryOptions{}), nil)
	plain := testPNG(t, 4, 3)
	writeFile(t, cwd, "shot.png", append(bytes.Clone(plain), "taken at home"...))
	res := r.RunTurn(context.Background(), Request{Text: "what is in @shot.png", Cwd: cwd, New: true, KeepOpen: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, errB)
	}
	if sent := strings.Join(srv.take(), ""); !strings.Contains(sent, `base64,`+base64.StdEncoding.EncodeToString(plain)+`"`) {
		t.Errorf("the model got %.2000s", sent)
	}
	info, err := pictures.Check("shot.png", plain)
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := pictures.Read(res.SessionID, info.Hash); err != nil || !bytes.Equal(kept, plain) {
		t.Errorf("file: %d bytes, %v", len(kept), err)
	}
	writeFile(t, cwd, "cut.png", plain[:50])
	if res := r.RunTurn(context.Background(), Request{Text: "look at @cut.png", Cwd: cwd, New: true}); res.ExitCode != 2 || !strings.Contains(errB.String(), "cut.png: "+pictures.ErrClean.Error()) {
		t.Errorf("exit %d: %q", res.ExitCode, errB)
	}
	if sent := srv.take(); len(sent) != 0 {
		t.Errorf("%d requests", len(sent))
	}
}

func TestPictureRefusedBeforeAnythingIsSent(t *testing.T) {
	r, srv, errB, cwd := pictureRunner(t, false)
	writeFile(t, cwd, "shot.png", testPNG(t, 4, 3))
	res := r.RunTurn(context.Background(), Request{Text: "look at @shot.png", Cwd: cwd, New: true})
	if res.ExitCode != 2 || errB.String() != "konsolai: box cannot read pictures. seer can: /set model main seer\n" {
		t.Errorf("exit %d: %q", res.ExitCode, errB)
	}
	errB.Reset()
	writeFile(t, cwd, "big.png", append(testPNG(t, 4, 3), make([]byte, pictures.MaxBytes)...))
	if res := r.RunTurn(context.Background(), Request{Text: "look at @big.png", Cwd: cwd, New: true}); res.ExitCode != 2 || !strings.Contains(errB.String(), pictures.ErrSize.Error()) {
		t.Errorf("exit %d: %q", res.ExitCode, errB)
	}
	if sent := srv.take(); len(sent) != 0 {
		t.Errorf("%d requests", len(sent))
	}
}

func TestPictureMentionsCheckPathAndCount(t *testing.T) {
	cwd := t.TempDir()
	text := ""
	for i := range 7 {
		name := string(rune('a'+i)) + ".png"
		writeFile(t, cwd, name, testPNG(t, 4+i, 3))
		text += "@" + name + " "
	}
	_, found, err := PictureMentions(cwd, text)
	if err != nil || len(found) != 7 {
		t.Fatalf("%d %v", len(found), err)
	}
	if _, err := AddPictures(nil, found); err != pictures.ErrCount {
		t.Errorf("seven: %v", err)
	}
	if got, err := AddPictures(found[:6], found[:1]); err != nil || len(got) != 6 {
		t.Errorf("the same picture twice: %d %v", len(got), err)
	}
	outside := t.TempDir()
	writeFile(t, outside, "x.png", testPNG(t, 4, 3))
	if err := os.Mkdir(filepath.Join(cwd, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, cwd, ".ssh/id_rsa", testPNG(t, 4, 3))
	for _, tok := range []string{"@" + filepath.Join(outside, "x.png"), "@.ssh/id_rsa", `\@a.png`} {
		if text, found, err := PictureMentions(cwd, "see "+tok); err != nil || len(found) != 0 || text != "see "+tok {
			t.Errorf("%s: %q %d %v", tok, text, len(found), err)
		}
	}
}

// The newest pictures of a session go first, and a small window gets fewer.
func TestLoadPicturesIsBounded(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var history []llm.Message
	for i := range 8 {
		data := testPNG(t, 4+i, 3)
		info, err := pictures.Check("a.png", data)
		if err != nil {
			t.Fatal(err)
		}
		if err := pictures.Save("mem-1", info, data); err != nil {
			t.Fatal(err)
		}
		history = append(history, llm.Message{Role: llm.RoleUser, Pictures: []llm.Picture{{Info: info}}})
	}
	for window, want := range map[int]int{0: 1, 16384: 2, 1 << 20: 6} {
		got := loadPictures("mem-1", history, window)
		for i, m := range got {
			if has := len(m.Pictures[0].Data) > 0; has != (i >= 8-want) {
				t.Errorf("window %d, message %d: %v", window, i, has)
			}
		}
	}
	if agent.CarriesPictures(history) {
		t.Error("the stored history was changed")
	}
}

func TestRemoteQuestionNamesPictures(t *testing.T) {
	r, mainC, _, errB := remoteGreetingRunner(t)
	r.Client.PinContext(65536)
	yes := true
	m := r.Profile.Models["remote-main"]
	m.Vision = &yes
	r.Profile.Models["remote-main"] = m
	cwd := t.TempDir()
	writeFile(t, cwd, "shot.png", testPNG(t, 4, 3))
	var named []bool
	config.SetRemotePrompt(func(host string) (bool, error) {
		mainC.prompt.Store(true)
		named = append(named, config.Runtime().Remote().Pictures(host))
		return true, nil
	})
	for _, text := range []string{"hello @shot.png", "explain this error in the log"} {
		config.ResetRemoteState()
		if res := r.RunTurn(context.Background(), Request{Text: text, Intent: "answer", Cwd: cwd, New: true}); res.ExitCode != 0 {
			t.Fatalf("exit %d: %s", res.ExitCode, errB)
		}
	}
	if len(named) != 2 || !named[0] || named[1] {
		t.Errorf("asked %v, want pictures named only for the first", named)
	}
	if mainC.order.Load() {
		t.Error("a request left before the question")
	}
}
