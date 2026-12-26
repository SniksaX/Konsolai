package web_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/design"
)

func (p *pictureWeb) write(name, text string) {
	p.t.Helper()
	file := filepath.Join(p.projectDir, name)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pictureWeb) send(request map[string]any) (int, string) {
	p.t.Helper()
	raw, err := json.Marshal(request)
	if err != nil {
		p.t.Fatal(err)
	}
	resp, err := p.browser.Post(p.base+"/api/turns", "application/json", strings.NewReader(string(raw)))
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	id, _ := out["session_id"].(string)
	return resp.StatusCode, id
}

func TestTurnWithPick(t *testing.T) {
	p := startPictureServer(t, false)
	p.write("src/App.tsx", "one\n  <button>Save</button>\n")
	p.write(".env", "KEY=x\n")
	p.write("secret.pem", "x\n")
	p.write("notes.txt", "the secret note")
	pick := design.Picked{Element: "button", Text: "Save @notes.txt", Components: []string{"App"}, File: "src/App.tsx", Line: 2, Code: "<button>Save</button>"}
	turn := func(pick design.Picked) map[string]any {
		return map[string]any{"text": "Make it red", "intent": "answer", "pick": pick}
	}

	// A pick that is not what the user saw stops the message before anything is stored.
	for name, change := range map[string]func(*design.Picked){
		"changed line": func(p *design.Picked) { p.Code = "<button>Send</button>" },
		"outside":      func(p *design.Picked) { p.File = "../App.tsx" },
		"hidden":       func(p *design.Picked) { p.File, p.Line, p.Code = ".env", 1, "KEY=x" },
		"key file":     func(p *design.Picked) { p.File, p.Line, p.Code = "secret.pem", 1, "x" },
	} {
		forged := pick
		change(&forged)
		if status, _ := p.send(turn(forged)); status != http.StatusConflict {
			t.Errorf("%s: %d", name, status)
		}
	}
	chat := turn(pick)
	chat["kind"] = "chat"
	if status, _ := p.send(chat); status != http.StatusBadRequest {
		t.Errorf("a chat: %d", status)
	}
	if n, sent := p.sessionCount(), p.take(); n != 0 || sent != "" {
		t.Fatalf("%d sessions, sent %.500s", n, sent)
	}

	status, id := p.send(turn(pick))
	if status != http.StatusCreated {
		t.Fatalf("turn: %d", status)
	}
	p.waitEnd()
	sent := p.take()
	if !strings.Contains(sent, `picked_element note=`) || !strings.Contains(sent, `Save @notes.txt`) || strings.Contains(sent, "the secret note") {
		t.Errorf("the model got %.3000s", sent)
	}
	var detail struct {
		Title    string
		Messages []struct {
			Content string
			Picked  *design.Picked
		}
	}
	_, raw := p.getRaw("/api/sessions/" + id)
	if err := json.Unmarshal(raw, &detail); err != nil || len(detail.Messages) != 2 {
		t.Fatalf("%v %s", err, raw)
	}
	first := detail.Messages[0]
	if first.Content != "Make it red" || first.Picked == nil || first.Picked.Line != 2 || first.Picked.Code != pick.Code || detail.Messages[1].Picked != nil || strings.Contains(string(raw), "picked_element") {
		t.Errorf("stored %s", raw)
	}
	if detail.Title != "Make it red" {
		t.Errorf("title %q", detail.Title)
	}
	if _, raw := p.getRaw("/api/sessions/" + id + "/regenerate"); strings.Contains(string(raw), "picked_element") {
		t.Errorf("regenerate shows %s", raw)
	}
	// Answering again has the same pick, also after the line changed: it is the message of then.
	p.write("src/App.tsx", "other\n")
	resp, err := p.browser.Post(p.base+"/api/sessions/"+id+"/regenerate", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	p.waitEnd()
	bodies := strings.Split(p.take(), "\n")
	for i, body := range bodies {
		if n := strings.Count(body, `picked_element note=`); n > 1 || i == len(bodies)-1 && n == 0 {
			t.Errorf("request %d has the pick %d times: %.3000s", i, n, body)
		}
	}
	if resp.StatusCode != http.StatusCreated {
		t.Errorf("again: %d", resp.StatusCode)
	}
}

// A session in a folder below the project gets the path from its own folder.
func TestPickInAFolderOfTheProject(t *testing.T) {
	p := startPictureServer(t, false)
	if err := os.Mkdir(filepath.Join(p.projectDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.write("web/src/App.tsx", "one\n")
	p.write("lib/a.js", "two\n")
	for file, want := range map[string]string{"web/src/App.tsx": "src/App.tsx", "lib/a.js": "../lib/a.js"} {
		code := strings.TrimSpace(map[string]string{"web/src/App.tsx": "one", "lib/a.js": "two"}[file])
		status, id := p.send(map[string]any{"text": "Make it red", "intent": "answer", "workspace": filepath.Join(p.projectDir, "web"),
			"pick": design.Picked{Element: "p", File: file, Line: 1, Code: code}})
		if status != http.StatusCreated {
			t.Fatalf("%s: %d", file, status)
		}
		p.waitEnd()
		if _, raw := p.getRaw("/api/sessions/" + id); !strings.Contains(string(raw), `"file":"`+want+`"`) {
			t.Errorf("%s: %s", file, raw)
		}
	}
}
