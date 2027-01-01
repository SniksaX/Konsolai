package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/pdftext/pdftest"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/testsupport/needpdf"
	"github.com/SniksaX/Konsolai/internal/turn"
)

type sharedSite struct {
	*r5Site
	svc *session.Postgres
}

// call sends one request and reads its answer.
func (s sharedSite) call(method, path, body string, want int, into any) string {
	s.t.Helper()
	var data []byte
	if body != "" {
		data = []byte(body)
	}
	resp, raw := s.r5Do(method, path, data, method != http.MethodGet)
	if resp.StatusCode != want {
		s.t.Fatalf("%s %s: %d %s, want %d", method, path, resp.StatusCode, raw, want)
	}
	if into != nil {
		if err := json.Unmarshal(raw, into); err != nil {
			s.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return string(raw)
}

func (s sharedSite) upload(project int64, want int, files ...[2]string) string {
	s.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for _, f := range files {
		part, err := form.CreateFormFile("file", f[0])
		if err != nil {
			s.t.Fatal(err)
		}
		_, _ = io.WriteString(part, f[1])
	}
	_ = form.Close()
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/projects/%d/files", s.base, project), &body)
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Origin", s.base)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := s.browser.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		s.t.Fatalf("upload: %d %s, want %d", resp.StatusCode, raw, want)
	}
	return string(raw)
}

func newSharedSite(t *testing.T, opts Options) sharedSite {
	t.Helper()
	svc := eOpenPostgresSession(t)
	r5Home(t)
	ConfigureConfig(ConfigWiring{Service: configsvc.New(configsvc.Options{Path: os.Getenv("KONSOLAI_CONFIG")})})
	t.Cleanup(ResetConfigWiring)
	opts.Sessions, opts.Profile = svc, "default"
	site := r5Start(t, opts)
	// A turn still reads the store after StartTurn returned, so the store of the
	// test closes only after the last one ended.
	t.Cleanup(func() {
		running := func() int {
			site.srv.turnMu.Lock()
			defer site.srv.turnMu.Unlock()
			return len(site.srv.turns)
		}
		for until := time.Now().Add(time.Minute); running() > 0; time.Sleep(time.Millisecond) {
			if time.Now().After(until) {
				t.Error("a turn still runs")
				return
			}
		}
	})
	return sharedSite{site, svc}
}

func TestSharedPDF(t *testing.T) {
	needpdf.Here(t)
	s := newSharedSite(t, Options{})
	var shop sharedProjectJSON
	s.call("POST", "/api/projects", `{"name":"Papers"}`, 201, &shop)
	raw := s.upload(shop.ID, 201, [2]string{"paper.pdf", string(pdftest.Make("The code word is heron."))}, [2]string{"scan.pdf", string(pdftest.Make(""))})
	if !strings.Contains(raw, `"name":"scan.pdf","message":"This PDF has no text`) {
		t.Errorf("%s", raw)
	}
	s.upload(shop.ID, 413, [2]string{"big.pdf", "%PDF-1.4" + strings.Repeat("a", session.MaxSharedFile)})
	var detail struct{ Files []sharedFileJSON }
	path := fmt.Sprintf("/api/projects/%d", shop.ID)
	s.call("GET", path, "", 200, &detail)
	if len(detail.Files) != 1 || !detail.Files[0].PDF || detail.Files[0].Use != "whole" {
		t.Fatalf("%+v", detail)
	}
	resp, body := s.r5Do("GET", fmt.Sprintf("%s/files/%d", path, detail.Files[0].ID), nil, false)
	if string(body) != "The code word is heron.\n" || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || !strings.HasSuffix(resp.Header.Get("Content-Disposition"), "paper.pdf.txt") {
		t.Errorf("%v %s", resp.Header, body)
	}
}

func TestNoteRoutes(t *testing.T) {
	s := newSharedSite(t, Options{})
	var p sharedProjectJSON
	if raw := s.call("POST", "/api/projects", `{"name":"Shop"}`, 201, &p); !strings.Contains(raw, `"notes":[]`) {
		t.Errorf("%s", raw)
	}
	path := fmt.Sprintf("/api/projects/%d", p.ID)
	want := func(rules string, notes ...string) {
		t.Helper()
		var now struct{ Project sharedProjectJSON }
		s.call("GET", path, "", 200, &now)
		if strings.Join(now.Project.Notes, "|") != strings.Join(notes, "|") || now.Project.Rules != rules || p.Rules != rules {
			t.Fatalf("%+v, the answer was %+v", now.Project, p)
		}
	}
	s.call("POST", path+"/notes", `{"text":" A shop.\nFor books. "}`, 201, &p)
	s.call("POST", path+"/notes", `{"text":"Use Bun."}`, 201, &p)
	want("A shop.\nFor books.\n\nUse Bun.", "A shop.\nFor books.", "Use Bun.")
	s.call("PATCH", path+"/notes/1", `{"was":"Use Bun.","text":"Use Go."}`, 200, &p)
	want("A shop.\nFor books.\n\nUse Go.", "A shop.\nFor books.", "Use Go.")

	// Another page was faster.
	for _, c := range [][3]string{
		{"PATCH", "/notes/1", `{"was":"Use Bun.","text":"Use Rust."}`},
		{"PATCH", "/notes/7", `{"was":"Use Go.","text":"Use Rust."}`},
		{"DELETE", "/notes/0", `{"was":"Use Go."}`},
	} {
		if raw := s.call(c[0], path+c[1], c[2], 409, nil); !strings.Contains(raw, `"conflict"`) {
			t.Errorf("%s", raw)
		}
	}
	for _, c := range [][3]string{
		{"POST", "/notes", `{"text":" \n"}`}, {"POST", "/notes", `{}`}, {"POST", "/notes", `{"text":"a","was":"b"}`},
		{"PATCH", "/notes/0", `{"text":"a"}`}, {"PATCH", "/notes/x", `{"was":"Use Go.","text":"a"}`},
		{"DELETE", "/notes/0", ``}, {"DELETE", "/notes/0", `{}`},
	} {
		s.call(c[0], path+c[1], c[2], 400, nil)
	}
	if raw := s.call("POST", path+"/notes", `{"text":"`+strings.Repeat("a", 7990)+`"}`, 400, nil); !strings.Contains(raw, "All notes of a project together can have at most 8,000 characters.") {
		t.Errorf("%s", raw)
	}
	s.call("POST", "/api/projects/999999/notes", `{"text":"a"}`, 404, nil)
	s.call("GET", path+"/notes", "", 405, nil)
	want("A shop.\nFor books.\n\nUse Go.", "A shop.\nFor books.", "Use Go.")

	s.call("DELETE", path+"/notes/0", `{"was":"A shop.\nFor books."}`, 200, &p)
	want("Use Go.", "Use Go.")
	s.call("POST", path+"/notes", `{"text":"the password: hunter2xx"}`, 201, &p)
	if strings.Contains(p.Rules+strings.Join(p.Notes, ""), "hunter2xx") {
		t.Errorf("%+v", p)
	}
	// The old field replaces all notes with one.
	s.call("PATCH", path, `{"rules":"One.\n\nTwo."}`, 200, &p)
	want("One.\n\nTwo.", "One.\n\nTwo.")
	s.call("PATCH", path, `{"rules":""}`, 200, &p)
	want("")
}

func TestProjectRoutes(t *testing.T) {
	s := newSharedSite(t, Options{})
	folder := t.TempDir()
	ctx := context.Background()
	code, err := s.svc.CreateSession(ctx, store.NewSession{Profile: "default", CWD: folder, Mode: "code", Title: "code"})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.svc.CreateSession(ctx, store.NewSession{Kind: store.KindChat, Profile: "default", Mode: "answer", Title: "chat"})
	if err != nil {
		t.Fatal(err)
	}

	// The folder is a project already.
	var list struct{ Projects []sharedProjectJSON }
	s.call("GET", "/api/projects", "", 200, &list)
	if len(list.Projects) != 1 || list.Projects[0].Named || list.Projects[0].Name != filepath.Base(folder) || list.Projects[0].Sessions != 1 {
		t.Fatalf("%+v", list)
	}

	var shop sharedProjectJSON
	s.call("POST", "/api/projects", `{"name":"Shop","rules":"Always use Bun."}`, 201, &shop)
	if shop.Name != "Shop" || !shop.Named || shop.Rules != "Always use Bun." || shop.Folder != "" || shop.RemoteHosts == nil {
		t.Fatalf("%+v", shop)
	}
	path := fmt.Sprintf("/api/projects/%d", shop.ID)
	for body, want := range map[string]int{
		`{"name":"shop"}`:                  409,
		`{"name":""}`:                      400,
		`{}`:                               400,
		`{"name":"a","folder":"/etc"}`:     403,
		`{"name":"a","folder":"relative"}`: 400,
		`{"name":"a","other":1}`:           400,
		`{"name":"b","rules":"` + strings.Repeat("a", 8001) + `"}`: 400,
	} {
		s.call("POST", "/api/projects", body, want, nil)
	}

	// Files.
	raw := s.upload(shop.ID, 201, [2]string{"notes.md", "The code word is heron."}, [2]string{"paper.docx", "PK\x03\x04\x00"}, [2]string{"page.html", "<script>alert(1)</script>"})
	if !strings.Contains(raw, `"name":"paper.docx","message":"Only text`) {
		t.Errorf("%s", raw)
	}
	s.upload(shop.ID, 400, [2]string{"paper.pdf", "%PDF-1.4"})
	s.upload(shop.ID, 413, [2]string{"big.txt", strings.Repeat("a", session.MaxSharedText+1)})
	s.upload(shop.ID+99, 404, [2]string{"a.md", "a"})
	var detail struct {
		Project  sharedProjectJSON
		Files    []sharedFileJSON
		Sessions []sessionRow
		Tokens   int `json:"message_tokens"`
	}
	s.call("GET", path, "", 200, &detail)
	if len(detail.Files) != 2 || detail.Files[0].Use != "whole" || detail.Tokens < 50 || detail.Files[1].Name != "page.html" || len(detail.Sessions) != 0 || detail.Project.Files != 2 {
		t.Fatalf("%+v", detail)
	}
	resp, body := s.r5Do("GET", fmt.Sprintf("%s/files/%d", path, detail.Files[1].ID), nil, false)
	if resp.StatusCode != 200 || string(body) != "<script>alert(1)</script>" || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%d %v %s", resp.StatusCode, resp.Header, body)
	}

	// Sessions in and out.
	for _, id := range []string{chat, code} {
		s.call("PUT", "/api/sessions/"+id+"/project", fmt.Sprintf(`{"project":%d}`, shop.ID), 200, nil)
	}
	s.call("GET", path, "", 200, &detail)
	if len(detail.Sessions) != 2 || detail.Sessions[0].ProjectID != shop.ID {
		t.Fatalf("%+v", detail.Sessions)
	}
	for _, row := range detail.Sessions {
		if (row.ProjectHome == list.Projects[0].ID) != (row.ID == code) {
			t.Errorf("where it goes back to: %+v", row)
		}
	}
	var one struct {
		Project *struct {
			ID   int64
			Name string
		}
	}
	if s.call("GET", "/api/sessions/"+chat, "", 200, &one); one.Project == nil || one.Project.Name != "Shop" {
		t.Errorf("%+v", one)
	}
	for _, url := range []string{"/api/sessions", "/api/workspaces"} {
		if raw := s.call("GET", url, "", 200, nil); !strings.Contains(raw, fmt.Sprintf(`"project_id":%d`, shop.ID)) {
			t.Errorf("%s: %s", url, raw)
		}
	}
	s.call("PUT", "/api/sessions/"+chat+"/project", `{"project":null}`, 200, nil)
	one.Project = nil
	if s.call("GET", "/api/sessions/"+chat, "", 200, &one); one.Project != nil {
		t.Errorf("%+v", one.Project)
	}
	s.call("PUT", "/api/sessions/"+chat+"/project", `{}`, 400, nil)
	s.call("PUT", "/api/sessions/"+chat+"/project", fmt.Sprintf(`{"project":%d}`, shop.ID+99), 404, nil)
	s.call("PUT", "/api/sessions/none/project", `{"project":null}`, 404, nil)

	// The consumption names the project and what the files took.
	n, part := 1000, 250
	usageCall(t, s.svc, code, store.LLMCall{Turn: 1, Model: "m", StartedAt: time.Now(), PromptTokens: &n, SharedTokens: &part})
	var used usageAnswer
	s.call("GET", "/api/usage", "", 200, &used)
	if len(used.Rows) != 1 || used.Rows[0].Project != "Shop" || used.Rows[0].SharedTokens != 250 {
		t.Errorf("%+v", used.Rows)
	}

	// Who may read the files. The API takes a yes back and never gives one.
	for _, host := range []string{"models.example", "2001:db8::1"} {
		if err := s.svc.AllowSharedHost(ctx, shop.ID, host); err != nil {
			t.Fatal(err)
		}
	}
	s.call("GET", path, "", 200, &detail)
	if len(detail.Project.RemoteHosts) != 2 {
		t.Errorf("%+v", detail.Project)
	}
	for _, host := range []string{"2001:db8::1", "models.example", "models.example"} {
		s.call("DELETE", path+"/hosts/"+url.PathEscape(host), "", 200, &shop)
	}
	if len(shop.RemoteHosts) != 0 {
		t.Errorf("%+v", shop)
	}
	for _, method := range []string{"POST", "PUT", "GET"} {
		s.call(method, path+"/hosts/models.example", "", 405, nil)
	}
	s.call("DELETE", fmt.Sprintf("/api/projects/%d/hosts/models.example", shop.ID+99), "", 404, nil)
	s.call("PATCH", path, `{"remote_hosts":["models.example"]}`, 400, nil)

	// Changes and the end.
	s.call("PATCH", path, `{"name":"The shop","rules":""}`, 200, &shop)
	if shop.Name != "The shop" || shop.Rules != "" {
		t.Errorf("%+v", shop)
	}
	s.call("DELETE", fmt.Sprintf("%s/files/%d", path, detail.Files[0].ID), "", 200, nil)
	s.call("DELETE", fmt.Sprintf("%s/files/%d", path, detail.Files[0].ID), "", 404, nil)
	s.call("DELETE", path, "", 200, nil)
	s.call("GET", path, "", 404, nil)
	s.call("GET", "/api/projects/x", "", 404, nil)
	s.call("PUT", path, "{}", 405, nil)
	if _, err := s.svc.SessionByID(ctx, code); err != nil {
		t.Error("a session went with its project:", err)
	}
	// A change needs the Origin of the page.
	if resp, _ := s.r5Do("POST", "/api/projects", []byte(`{"name":"x"}`), false); resp.StatusCode != 403 {
		t.Errorf("without an origin: %d", resp.StatusCode)
	}
}

// The detail of a session says which files its turns read, and what is gone.
func TestSessionNamesTheSharedFilesOfItsTurns(t *testing.T) {
	s := newSharedSite(t, Options{})
	ctx := context.Background()
	var shop sharedProjectJSON
	s.call("POST", "/api/projects", `{"name":"Shop"}`, 201, &shop)
	var saved struct{ Files []sharedFileJSON }
	if err := json.Unmarshal([]byte(s.upload(shop.ID, 201, [2]string{"a.md", "a"}, [2]string{"b.md", "b"})), &saved); err != nil {
		t.Fatal(err)
	}
	chat, err := s.svc.CreateSession(ctx, store.NewSession{Kind: store.KindChat, Profile: "default", Mode: "answer", Title: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	args := []string{
		fmt.Sprintf(`{"project":%d,"name":"Shop","read":[{"id":%d,"name":"a.md","how":"search"},{"id":%d,"name":"b.md","how":"whole"}]}`, shop.ID, saved.Files[0].ID, saved.Files[1].ID),
		"",
		fmt.Sprintf(`{"project":%d,"name":"Shop","refused":"models.example"}`, shop.ID),
	}
	for i, row := range args {
		for j, role := range []string{"user", "assistant"} {
			if err := s.svc.AppendMessage(ctx, chat, 3*i+j+1, store.Message{Role: role, Content: "text"}); err != nil {
				t.Fatal(err)
			}
		}
		if row == "" {
			continue
		}
		if err := s.svc.RecordAction(ctx, store.ActionIn{SessionID: chat, Seq: 3*i + 3, Tool: store.SharedTool, Args: json.RawMessage(row), Kind: "read_only", Decision: "auto", StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	s.call("DELETE", fmt.Sprintf("/api/projects/%d/files/%d", shop.ID, saved.Files[1].ID), "", 200, nil)
	var detail struct {
		Turns   []turnStatsJSON
		Actions []any
	}
	s.call("GET", "/api/sessions/"+chat, "", 200, &detail)
	if len(detail.Turns) != 3 || len(detail.Actions) != 0 || detail.Turns[1].Shared != nil {
		t.Fatalf("%+v", detail)
	}
	first, last := detail.Turns[0].Shared, detail.Turns[2].Shared
	if first == nil || first.Gone || len(first.Read) != 2 || first.Read[0].Gone || first.Read[0].How != "search" || !first.Read[1].Gone {
		t.Errorf("%+v", first)
	}
	if last == nil || last.Refused != "models.example" || last.Read != nil {
		t.Errorf("%+v", last)
	}
	s.call("DELETE", fmt.Sprintf("/api/projects/%d", shop.ID), "", 200, nil)
	s.call("GET", "/api/sessions/"+chat, "", 200, &detail)
	if first := detail.Turns[0].Shared; first == nil || !first.Gone || first.Name != "Shop" {
		t.Errorf("%+v", first)
	}
}

func TestProjectRoutesNeedADatabase(t *testing.T) {
	r5Home(t)
	s := sharedSite{r5Start(t, Options{Sessions: session.NewMemory(session.MemoryOptions{}), Profile: "default"}), nil}
	if raw := s.call("GET", "/api/projects", "", 501, nil); !strings.Contains(raw, `"no_database"`) {
		t.Error(raw)
	}
	s.call("GET", "/api/sessions", "", 200, nil)
}

// A new session starts in a project, and in its folder.
func TestTurnStartsInAProject(t *testing.T) {
	started := make(chan TurnRequest, 4)
	s := newSharedSite(t, Options{StartTurn: func(_ context.Context, req TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		started <- req
		return turn.Result{}
	}})
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	var shop sharedProjectJSON
	s.call("POST", "/api/projects", fmt.Sprintf(`{"name":"Shop","folder":%q}`, folder), 201, &shop)
	for _, kind := range []string{"chat", "code"} {
		var answer struct {
			SessionID string `json:"session_id"`
		}
		s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"hello","kind":%q,"project":%d}`, kind, shop.ID), 201, &answer)
		req := <-started
		if want := map[string]string{"chat": "", "code": folder}[kind]; req.CWD != want {
			t.Errorf("%s runs in %q", kind, req.CWD)
		}
		if p, ok, err := s.svc.SessionSharedProject(context.Background(), answer.SessionID); err != nil || !ok || p.ID != shop.ID {
			t.Errorf("%s: %+v %v", kind, p, err)
		}
		s.call("POST", "/api/turns", fmt.Sprintf(`{"text":"hello","session_id":%q,"project":%d}`, answer.SessionID, shop.ID), 400, nil)
	}
	s.call("POST", "/api/turns", `{"text":"hello","kind":"chat","project":99999}`, 404, nil)
	rows, err := s.svc.NumberedSessions(context.Background(), "default", nil, "", 50, false)
	if err != nil || len(rows) != 2 {
		t.Errorf("%d sessions %v", len(rows), err)
	}
}

// The page draws the card from the facts, so the question carries them.
func TestQuestionCarriesTheSharedFiles(t *testing.T) {
	q := interaction.SharedFilesQuestion("Calendar", "api.example.com", []string{"notes.md", "schema.sql"})
	raw, err := json.Marshal(questionFields(&pendingQuestion{id: "q1", q: q}))
	if err != nil {
		t.Fatal(err)
	}
	if want := `"shared":{"project":"Calendar","host":"api.example.com","files":["notes.md","schema.sql"]}`; !strings.Contains(string(raw), want) {
		t.Errorf("the question is %s, want %s in it", raw, want)
	}
	raw, err = json.Marshal(questionFields(&pendingQuestion{id: "q2", q: interaction.SearchQuestion("brave", "search.example.com", "tea")}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"shared"`) {
		t.Errorf("a question without shared files names some: %s", raw)
	}
}

// A sentence about signing in is saved as it is. A real value is not, and the
// answer has the mark that the page looks for.
func TestTextOfAProjectIsMasked(t *testing.T) {
	s := newSharedSite(t, Options{})
	var shop sharedProjectJSON
	s.call("POST", "/api/projects", `{"name":"Shop","rules":"Auth: custom email/password with sessions."}`, 201, &shop)
	if shop.Rules != "Auth: custom email/password with sessions." {
		t.Errorf("%q", shop.Rules)
	}
	s.call("PATCH", fmt.Sprintf("/api/projects/%d", shop.ID), `{"rules":"Auth: custom email/password with sessions.\npassword: hunter2"}`, 200, &shop)
	if shop.Rules != "Auth: custom email/password with sessions.\npassword: [REDACTED:kv]" {
		t.Errorf("%q", shop.Rules)
	}
}
