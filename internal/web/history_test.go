package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// The history adapter tests drive the real handlers through Server.Handler, so
// they exercise the phase-2 route registration inside the production security
// middleware (cookie, Host/Origin, CSP) exactly as the page does.

const histTestToken = "hist-test-token"

// histSite is one web server plus the two mounted handlers and an
// authenticated browser.
type histSite struct {
	t        *testing.T
	srv      *Server
	sessions session.Service
	real     *httptest.Server
	history  *httptest.Server
	browser  *http.Client
	cwd      string
}

// histStartSite builds one server over svc with the history routes mounted.
func histStartSite(t *testing.T, svc session.Service, start StartTurn, cwd, profile string) *histSite {
	t.Helper()
	srv, err := New(Options{
		Sessions: svc, CWD: cwd, Profile: profile, Version: "test", History: "saved",
		Approval: "ask", Models: []Model{{Name: "main", Model: "test"}},
		Token: histTestToken, StartTurn: start,
	})
	if err != nil {
		t.Fatal(err)
	}
	real := httptest.NewServer(srv.Handler())
	t.Cleanup(real.Close)
	t.Cleanup(srv.Shutdown)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := browser.Get(real.URL + "/?token=" + histTestToken)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("token exchange: %d", resp.StatusCode)
	}
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("token exchange cookies %+v", cookies)
	}
	u, err := url.Parse(real.URL)
	if err != nil {
		t.Fatal(err)
	}
	jar.SetCookies(u, cookies)
	// The CSRF rule requires the same-origin Origin header on state-changing
	// requests; the real page sends it, so the test browser must too.
	browser.Transport = originTransport{base: http.DefaultTransport, origin: u.Scheme + "://" + u.Host}
	// Only one handler exists now; keep the alias so every request helper stays
	// pointed at the shipped route table.
	return &histSite{t: t, srv: srv, sessions: svc, real: real, history: real, browser: browser, cwd: cwd}
}

// do sends one authenticated request to one mounted server.
func (h *histSite) do(server *httptest.Server, method, path string, body any) (*http.Response, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.browser.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		h.t.Fatal(err)
	}
	return resp, raw
}

// raw sends one authenticated request with a raw body.
func (h *histSite) raw(server *httptest.Server, method, path, body string) (*http.Response, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.browser.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		h.t.Fatal(err)
	}
	return resp, raw
}

func (h *histSite) deleteSession(id string) (int, []byte) {
	h.t.Helper()
	resp, raw := h.do(h.history, http.MethodDelete, "/api/sessions/"+id, nil)
	return resp.StatusCode, raw
}

func (h *histSite) patchSession(id, title string) (int, []byte) {
	h.t.Helper()
	resp, raw := h.do(h.history, http.MethodPatch, "/api/sessions/"+id, map[string]any{"title": title})
	return resp.StatusCode, raw
}

func (h *histSite) clear(body any) (int, []byte) {
	h.t.Helper()
	resp, raw := h.do(h.history, http.MethodPost, "/api/sessions/clear", body)
	return resp.StatusCode, raw
}

func (h *histSite) clearInfo() (int, []byte) {
	h.t.Helper()
	resp, raw := h.do(h.history, http.MethodGet, "/api/sessions/clear", nil)
	return resp.StatusCode, raw
}

// get reads one legacy GET route through the real handler.
func (h *histSite) get(path string) (int, []byte) {
	h.t.Helper()
	resp, raw := h.do(h.real, http.MethodGet, path, nil)
	return resp.StatusCode, raw
}

// histErrorBody is the standard error body.
type histErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// histDecode decodes one JSON body.
func histDecode(t *testing.T, raw []byte, dst any) {
	t.Helper()
	if err := json.Unmarshal(raw, dst); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
}

// histError decodes the standard error body.
func histError(t *testing.T, raw []byte) histErrorBody {
	t.Helper()
	var body histErrorBody
	histDecode(t, raw, &body)
	return body
}

// histSessionList is the GET /api/sessions body.
type histSessionList struct {
	Projects []struct {
		ID       string `json:"id"`
		Sessions []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"sessions"`
	} `json:"projects"`
}

// contains reports whether one session id appears in the list.
func (l histSessionList) contains(id string) bool {
	for _, p := range l.Projects {
		for _, s := range p.Sessions {
			if s.ID == id {
				return true
			}
		}
	}
	return false
}

// histClearInfoBody is the GET /api/sessions/clear metadata body.
type histClearInfoBody struct {
	Scopes []struct {
		Scope   string `json:"scope"`
		Confirm string `json:"confirm"`
	} `json:"scopes"`
	IncludeFactsDefault bool `json:"include_facts_default"`
}

// histClearResponse is one clear success body.
type histClearResponse struct {
	Scope        string `json:"scope"`
	IncludeFacts bool   `json:"include_facts"`
	Deleted      struct {
		Sessions     int64 `json:"sessions"`
		Messages     int64 `json:"messages"`
		Actions      int64 `json:"actions"`
		FileChanges  int64 `json:"file_changes"`
		TurnStats    int64 `json:"turn_stats"`
		UserFacts    int64 `json:"user_facts"`
		ProjectFacts int64 `json:"project_facts"`
	} `json:"deleted"`
}

// histCreate creates one session in the site's service.
func histCreate(t *testing.T, svc session.Service, profile string, pid *int64, cwd, title string) string {
	t.Helper()
	id, err := svc.CreateSession(context.Background(), store.NewSession{
		Profile: profile, ProjectID: pid, CWD: cwd, Mode: "answer", Model: "test", Title: title,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// histMessage appends one user message.
func histMessage(t *testing.T, svc session.Service, id, text string) {
	t.Helper()
	seq, err := svc.NextSeq(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AppendMessage(context.Background(), id, seq, store.Message{Role: "user", Content: text}); err != nil {
		t.Fatal(err)
	}
}

// histProjectRoot makes a throwaway git work tree so the project scope has a
// root to resolve.
func histProjectRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(root+string(os.PathSeparator)+".git", 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// histOpenPostgres opens one throwaway schema for the Postgres history tests.
func histOpenPostgres(t *testing.T) *store.Store {
	t.Helper()
	raw := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set")
	}
	var tok [6]byte
	if _, err := rand.Read(tok[:]); err != nil {
		t.Fatal(err)
	}
	schema := "kwh_" + hex.EncodeToString(tok[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	ident := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+ident); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+ident+" CASCADE")
		admin.Close()
	})
	st, err := store.OpenWith(ctx, raw, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func TestHistoryDeleteSessionMemory(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	cwd := t.TempDir()
	site := histStartSite(t, svc, nil, cwd, "p1")
	ctx := context.Background()
	pid, err := svc.UpsertProject(ctx, cwd, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := histCreate(t, svc, "p1", &pid, cwd, "delete me")
	other := histCreate(t, svc, "p1", &pid, cwd, "keep me")
	foreign := histCreate(t, svc, "p2", &pid, cwd, "other profile")
	histMessage(t, svc, target, "hello")
	histMessage(t, svc, other, "other session")
	if _, err := svc.AddUserFact(ctx, "p1", "uses tabs", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddProjectFact(ctx, pid, "project fact", &target); err != nil {
		t.Fatal(err)
	}

	status, raw := site.deleteSession(target)
	if status != http.StatusNoContent {
		t.Fatalf("DELETE status %d body %s", status, raw)
	}
	if len(raw) != 0 {
		t.Fatalf("DELETE body %s, want empty", raw)
	}
	if _, err := svc.SessionByID(ctx, target); err == nil {
		t.Fatal("deleted session still resolves")
	}
	if _, err := svc.SessionByID(ctx, other); err != nil {
		t.Fatalf("other session: %v", err)
	}
	if _, err := svc.SessionByID(ctx, foreign); err != nil {
		t.Fatalf("foreign profile session: %v", err)
	}
	user, project, err := svc.ListFacts(ctx, "p1", &pid)
	if err != nil || len(user) != 1 || len(project) != 1 {
		t.Fatalf("facts after delete: user %+v project %+v err %v", user, project, err)
	}
	if status, raw := site.get("/api/sessions/" + target); status != http.StatusNotFound {
		t.Fatalf("detail of deleted session: %d %s", status, raw)
	}
	status, raw = site.get("/api/sessions")
	if status != http.StatusOK {
		t.Fatalf("sessions list: %d %s", status, raw)
	}
	var list histSessionList
	histDecode(t, raw, &list)
	if list.contains(target) || !list.contains(other) {
		t.Fatalf("sessions list after delete: %+v", list)
	}

	for _, id := range []string{"00000000-0000-0000-0000-000000000000", "not-a-session", foreign} {
		status, raw = site.deleteSession(id)
		if status != http.StatusNotFound {
			t.Fatalf("DELETE %q: %d %s", id, status, raw)
		}
		if body := histError(t, raw); body.Error.Code != "not_found" || body.Error.Message != "session not found" {
			t.Fatalf("DELETE %q error %+v", id, body)
		}
	}
	if _, err := svc.SessionByID(ctx, foreign); err != nil {
		t.Fatalf("foreign session deleted: %v", err)
	}
}

func TestHistoryDeleteActiveTurn(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	cwd := t.TempDir()
	started := make(chan struct{}, 1)
	done := make(chan struct{})
	start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		close(done)
		return turn.Result{ExitCode: 130}
	}
	site := histStartSite(t, svc, start, cwd, "p1")
	ctx := context.Background()
	other := histCreate(t, svc, "p1", nil, cwd, "other session")

	resp, raw := site.do(site.real, http.MethodPost, "/api/turns", map[string]any{"text": "blocking turn"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/turns: %d %s", resp.StatusCode, raw)
	}
	var startedBody struct {
		SessionID string `json:"session_id"`
	}
	histDecode(t, raw, &startedBody)
	if startedBody.SessionID == "" {
		t.Fatalf("turn session missing: %s", raw)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not start")
	}

	status, raw := site.deleteSession(startedBody.SessionID)
	if status != http.StatusConflict {
		t.Fatalf("DELETE active session: %d %s", status, raw)
	}
	if body := histError(t, raw); body.Error.Code != "busy" ||
		body.Error.Message != "a turn is running in this session; stop it before deleting" {
		t.Fatalf("DELETE active session error %+v", body)
	}
	// A turn on another session does not block this delete.
	if status, raw := site.deleteSession(other); status != http.StatusNoContent {
		t.Fatalf("DELETE idle session during a turn: %d %s", status, raw)
	}
	if resp, raw := site.do(site.real, http.MethodPost, "/api/turns/active/cancel", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("cancel active turn: %d %s", resp.StatusCode, raw)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("turn did not stop after cancel")
	}
	if _, err := svc.SessionByID(ctx, other); err == nil {
		t.Fatal("deleted idle session still resolves")
	}
}

func TestHistoryRenameSession(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	cwd := t.TempDir()
	site := histStartSite(t, svc, nil, cwd, "p1")
	ctx := context.Background()
	id := histCreate(t, svc, "p1", nil, cwd, "before")
	histMessage(t, svc, id, "hello")
	foreign := histCreate(t, svc, "p2", nil, cwd, "other profile")
	before, err := svc.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	status, raw := site.patchSession(id, "  Renamed — ünïcode  ")
	if status != http.StatusOK {
		t.Fatalf("PATCH: %d %s", status, raw)
	}
	var renamed struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	histDecode(t, raw, &renamed)
	if renamed.ID != id || renamed.Title != "Renamed — ünïcode" {
		t.Fatalf("PATCH response %+v", renamed)
	}
	after, err := svc.SessionByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Title != "Renamed — ünïcode" {
		t.Fatalf("stored title %q", after.Title)
	}
	if !after.LastActivity.Equal(before.LastActivity) || after.Mode != before.Mode || after.Status != before.Status {
		t.Fatalf("rename changed another column: before %+v after %+v", before, after)
	}
	if msgs, err := svc.LoadMessages(ctx, id); err != nil || len(msgs) != 1 {
		t.Fatalf("rename changed messages: %d %v", len(msgs), err)
	}

	// The list and the detail route read the same row.
	status, raw = site.get("/api/sessions")
	if status != http.StatusOK {
		t.Fatalf("sessions list: %d %s", status, raw)
	}
	var list histSessionList
	histDecode(t, raw, &list)
	found := false
	for _, p := range list.Projects {
		for _, s := range p.Sessions {
			if s.ID == id && s.Title == "Renamed — ünïcode" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("renamed title missing from /api/sessions: %+v", list)
	}
	status, raw = site.get("/api/sessions/" + id)
	if status != http.StatusOK {
		t.Fatalf("session detail: %d %s", status, raw)
	}
	var detail struct {
		Title string `json:"title"`
	}
	histDecode(t, raw, &detail)
	if detail.Title != "Renamed — ünïcode" {
		t.Fatalf("detail title %q", detail.Title)
	}

	// Control characters are stripped, never rejected.
	status, raw = site.patchSession(id, "\x01a\tb\nc\x02")
	if status != http.StatusOK {
		t.Fatalf("control title: %d %s", status, raw)
	}
	histDecode(t, raw, &renamed)
	if renamed.Title != "abc" {
		t.Fatalf("control-stripped title %q", renamed.Title)
	}

	for _, tc := range []struct {
		name string
		body any
		want string
	}{
		{name: "empty", body: map[string]any{"title": " \t\n "}, want: "title is required (1-120 characters)"},
		{name: "too long", body: map[string]any{"title": strings.Repeat("é", session.MaxSessionTitleRunes+1)}, want: "title is too long (max 120 characters)"},
		{name: "missing", body: map[string]any{}, want: "invalid title request"},
	} {
		resp, raw := site.do(site.history, http.MethodPatch, "/api/sessions/"+id, tc.body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", tc.name, resp.StatusCode, raw)
		}
		if body := histError(t, raw); body.Error.Code != "bad_request" || body.Error.Message != tc.want {
			t.Fatalf("%s: error %+v, want %q", tc.name, body, tc.want)
		}
	}
	if resp, raw := site.raw(site.history, http.MethodPatch, "/api/sessions/"+id, "{"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid json: %d %s", resp.StatusCode, raw)
	}

	for _, target := range []string{"00000000-0000-0000-0000-000000000000", foreign} {
		if status, raw := site.patchSession(target, "x"); status != http.StatusNotFound {
			t.Fatalf("PATCH %q: %d %s", target, status, raw)
		}
	}
	if now, err := svc.SessionByID(ctx, id); err != nil || now.Title != "abc" {
		t.Fatalf("title changed through a rejected rename: %q %v", now.Title, err)
	}
}

func TestHistoryClearSessionMemory(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	root := histProjectRoot(t)
	site := histStartSite(t, svc, nil, root, "p1")
	ctx := context.Background()
	pid, err := svc.UpsertProject(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	one := histCreate(t, svc, "p1", &pid, root, "project one")
	two := histCreate(t, svc, "p1", &pid, root+"/sub", "project two")
	outside := histCreate(t, svc, "p1", nil, t.TempDir(), "outside")
	foreign := histCreate(t, svc, "p2", &pid, root, "other profile")
	for _, id := range []string{one, two, outside, foreign} {
		histMessage(t, svc, id, "hello")
	}
	if _, err := svc.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddProjectFact(ctx, pid, "project fact", nil); err != nil {
		t.Fatal(err)
	}

	// GET metadata never mutates.
	status, raw := site.clearInfo()
	if status != http.StatusOK {
		t.Fatalf("clear metadata: %d %s", status, raw)
	}
	var info histClearInfoBody
	histDecode(t, raw, &info)
	if len(info.Scopes) != 2 || info.Scopes[0].Scope != "project" || info.Scopes[0].Confirm != "clear project history" ||
		info.Scopes[1].Scope != "all" || info.Scopes[1].Confirm != "clear all history" || info.IncludeFactsDefault {
		t.Fatalf("clear metadata %+v", info)
	}
	for _, id := range []string{one, two, outside, foreign} {
		if _, err := svc.SessionByID(ctx, id); err != nil {
			t.Fatalf("GET metadata deleted %s: %v", id, err)
		}
	}

	// Bad requests never mutate.
	for _, tc := range []struct {
		name string
		body any
		want string
	}{
		{name: "scope", body: map[string]any{"scope": "everything", "confirm": "clear all history"}, want: `scope must be "project" or "all"`},
		{name: "confirm", body: map[string]any{"scope": "project", "confirm": "clear all history"}, want: `confirmation phrase does not match; type "clear project history"`},
		{name: "empty confirm", body: map[string]any{"scope": "all"}, want: `confirmation phrase does not match; type "clear all history"`},
	} {
		status, raw := site.clear(tc.body)
		if status != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", tc.name, status, raw)
		}
		if body := histError(t, raw); body.Error.Code != "bad_request" || body.Error.Message != tc.want {
			t.Fatalf("%s: error %+v, want %q", tc.name, body, tc.want)
		}
	}
	if resp, raw := site.raw(site.history, http.MethodPost, "/api/sessions/clear", "{"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid clear json: %d %s", resp.StatusCode, raw)
	}
	if _, err := svc.SessionByID(ctx, one); err != nil {
		t.Fatalf("bad clear deleted a session: %v", err)
	}

	// Project scope clears the project sessions only and keeps facts by default.
	status, raw = site.clear(map[string]any{"scope": "project", "confirm": "clear project history"})
	if status != http.StatusOK {
		t.Fatalf("clear project: %d %s", status, raw)
	}
	var cleared histClearResponse
	histDecode(t, raw, &cleared)
	if cleared.Scope != "project" || cleared.IncludeFacts || cleared.Deleted.Sessions != 2 ||
		cleared.Deleted.Messages != 2 || cleared.Deleted.UserFacts != 0 || cleared.Deleted.ProjectFacts != 0 {
		t.Fatalf("clear project response %+v", cleared)
	}
	for _, id := range []string{one, two} {
		if _, err := svc.SessionByID(ctx, id); err == nil {
			t.Fatalf("project session %s survived", id)
		}
	}
	for _, id := range []string{outside, foreign} {
		if _, err := svc.SessionByID(ctx, id); err != nil {
			t.Fatalf("kept session %s: %v", id, err)
		}
	}
	user, project, err := svc.ListFacts(ctx, "p1", &pid)
	if err != nil || len(user) != 1 || len(project) != 1 {
		t.Fatalf("facts after clear without include_facts: user %+v project %+v err %v", user, project, err)
	}
}

func TestHistoryClearSessionFactsAndActive(t *testing.T) {
	t.Run("project scope with facts", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		root := histProjectRoot(t)
		site := histStartSite(t, svc, nil, root, "p1")
		ctx := context.Background()
		pid, err := svc.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		id := histCreate(t, svc, "p1", &pid, root, "project session")
		histMessage(t, svc, id, "hello")
		if _, err := svc.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddProjectFact(ctx, pid, "project fact", &id); err != nil {
			t.Fatal(err)
		}
		status, raw := site.clear(map[string]any{"scope": "project", "confirm": "clear project history", "include_facts": true})
		if status != http.StatusOK {
			t.Fatalf("clear project with facts: %d %s", status, raw)
		}
		var cleared histClearResponse
		histDecode(t, raw, &cleared)
		if !cleared.IncludeFacts || cleared.Deleted.Sessions != 1 ||
			cleared.Deleted.ProjectFacts != 1 || cleared.Deleted.UserFacts != 0 {
			t.Fatalf("clear project with facts %+v", cleared)
		}
		user, project, err := svc.ListFacts(ctx, "p1", &pid)
		if err != nil || len(user) != 1 || len(project) != 0 {
			t.Fatalf("facts after project clear with facts: user %+v project %+v err %v", user, project, err)
		}
	})

	t.Run("all scope with facts", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		root := histProjectRoot(t)
		site := histStartSite(t, svc, nil, root, "p1")
		ctx := context.Background()
		pid, err := svc.UpsertProject(ctx, root, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		one := histCreate(t, svc, "p1", &pid, root, "project session")
		two := histCreate(t, svc, "p1", nil, t.TempDir(), "outside session")
		foreign := histCreate(t, svc, "p2", &pid, root, "other profile")
		histMessage(t, svc, one, "hello")
		if _, err := svc.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.AddProjectFact(ctx, pid, "project fact", &one); err != nil {
			t.Fatal(err)
		}
		status, raw := site.clear(map[string]any{"scope": "all", "confirm": "clear all history", "include_facts": true})
		if status != http.StatusOK {
			t.Fatalf("clear all with facts: %d %s", status, raw)
		}
		var cleared histClearResponse
		histDecode(t, raw, &cleared)
		// The in-memory backend has no profile column on user facts, so it
		// removes every in-memory user fact with scope "all".
		if cleared.Deleted.Sessions != 2 || cleared.Deleted.UserFacts != 1 || cleared.Deleted.ProjectFacts != 1 {
			t.Fatalf("clear all with facts %+v", cleared)
		}
		for _, id := range []string{one, two} {
			if _, err := svc.SessionByID(ctx, id); err == nil {
				t.Fatalf("p1 session %s survived", id)
			}
		}
		if _, err := svc.SessionByID(ctx, foreign); err != nil {
			t.Fatalf("other profile session cleared: %v", err)
		}
	})

	t.Run("active turn blocks clear", func(t *testing.T) {
		svc := session.NewMemory(session.MemoryOptions{})
		root := histProjectRoot(t)
		started := make(chan struct{}, 1)
		done := make(chan struct{})
		start := func(ctx context.Context, _ TurnRequest, _ event.Sink, _ interaction.Interactor) turn.Result {
			select {
			case started <- struct{}{}:
			default:
			}
			<-ctx.Done()
			close(done)
			return turn.Result{ExitCode: 130}
		}
		site := histStartSite(t, svc, start, root, "p1")
		resp, raw := site.do(site.real, http.MethodPost, "/api/turns", map[string]any{"text": "blocking"})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /api/turns: %d %s", resp.StatusCode, raw)
		}
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("turn did not start")
		}
		status, raw := site.clear(map[string]any{"scope": "all", "confirm": "clear all history"})
		if status != http.StatusConflict {
			t.Fatalf("clear during turn: %d %s", status, raw)
		}
		if body := histError(t, raw); body.Error.Code != "busy" ||
			body.Error.Message != "a turn is active in this process; stop it before clearing history" {
			t.Fatalf("clear during turn error %+v", body)
		}
		if resp, raw := site.do(site.real, http.MethodPost, "/api/turns/active/cancel", nil); resp.StatusCode != http.StatusNoContent {
			t.Fatalf("cancel: %d %s", resp.StatusCode, raw)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("turn did not stop after cancel")
		}
	})
}

func TestHistoryPostgresDelete(t *testing.T) {
	st := histOpenPostgres(t)
	svc := session.NewPostgres(st)
	cwd := t.TempDir()
	site := histStartSite(t, svc, nil, cwd, "p1")
	ctx := context.Background()
	pid, err := st.UpsertProject(ctx, cwd, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := histCreate(t, svc, "p1", &pid, cwd, "delete me")
	other := histCreate(t, svc, "p1", &pid, cwd, "keep me")
	histMessage(t, svc, target, "hello")
	histMessage(t, svc, other, "other session")
	if err := st.RecordAction(ctx, store.ActionIn{
		SessionID: target, Seq: 2, Tool: "read_file", Args: []byte(`{"path":"a"}`),
		Kind: "read", Decision: "auto", Output: "ok",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordFileChange(ctx, store.FileChangeIn{
		SessionID: target, Seq: 3, Path: "a.txt", AfterHash: "abc", Diff: "+hi",
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{target, other} {
		if err := st.RecordTurnStat(ctx, store.TurnStat{
			SessionID: id, Intent: "answer", Model: "test", Endpoint: "http://127.0.0.1:9/v1",
			PromptTokens: 1, CompletionTokens: 1, ModelMS: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AddUserFact(ctx, "p1", "user fact", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectFact(ctx, pid, "project fact", &target); err != nil {
		t.Fatal(err)
	}
	before, err := st.UsageReport(ctx, nil)
	if err != nil || before.Totals.Turns != 2 {
		t.Fatalf("stats before delete: %+v %v", before.Totals, err)
	}

	if status, raw := site.deleteSession(target); status != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", status, raw)
	}
	if _, err := svc.SessionByID(ctx, target); err == nil {
		t.Fatal("deleted session still resolves")
	}
	if msgs, err := svc.LoadMessages(ctx, target); err != nil || len(msgs) != 0 {
		t.Fatalf("deleted messages: %d %v", len(msgs), err)
	}
	if acts, err := svc.ListActions(ctx, target); err != nil || len(acts) != 0 {
		t.Fatalf("deleted actions: %v %v", acts, err)
	}
	if changes, err := svc.ListFileChanges(ctx, target); err != nil || len(changes) != 0 {
		t.Fatalf("deleted file changes: %v %v", changes, err)
	}
	after, err := st.UsageReport(ctx, nil)
	if err != nil || after.Totals.Turns != 1 {
		t.Fatalf("turn stats after delete: %+v %v", after.Totals, err)
	}
	if _, err := svc.SessionByID(ctx, other); err != nil {
		t.Fatalf("other session: %v", err)
	}
	if msgs, err := svc.LoadMessages(ctx, other); err != nil || len(msgs) != 1 {
		t.Fatalf("other messages: %d %v", len(msgs), err)
	}
	if acts, err := svc.ListActions(ctx, other); err != nil || len(acts) != 0 {
		t.Fatalf("other actions: %v %v", acts, err)
	}
	user, project, err := svc.ListFacts(ctx, "p1", &pid)
	if err != nil || len(user) != 1 || len(project) != 1 {
		t.Fatalf("facts after delete: user %+v project %+v err %v", user, project, err)
	}
}

func TestHistoryPostgresClearProject(t *testing.T) {
	st := histOpenPostgres(t)
	svc := session.NewPostgres(st)
	root := histProjectRoot(t)
	site := histStartSite(t, svc, nil, root, "p1")
	ctx := context.Background()
	pid, err := st.UpsertProject(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	one := histCreate(t, svc, "p1", &pid, root, "project one")
	two := histCreate(t, svc, "p1", &pid, root+"/sub", "project two")
	outside := histCreate(t, svc, "p1", nil, t.TempDir(), "outside")
	for _, id := range []string{one, two, outside} {
		histMessage(t, svc, id, "hello")
	}
	status, raw := site.clear(map[string]any{"scope": "project", "confirm": "clear project history"})
	if status != http.StatusOK {
		t.Fatalf("clear project: %d %s", status, raw)
	}
	var cleared histClearResponse
	histDecode(t, raw, &cleared)
	if cleared.Deleted.Sessions != 2 || cleared.Deleted.Messages != 2 {
		t.Fatalf("clear project response %+v", cleared)
	}
	for _, id := range []string{one, two} {
		if _, err := svc.SessionByID(ctx, id); err == nil {
			t.Fatalf("project session %s survived", id)
		}
	}
	if _, err := svc.SessionByID(ctx, outside); err != nil {
		t.Fatalf("outside session: %v", err)
	}
}

func TestHistoryPostgresClearAllWithFacts(t *testing.T) {
	st := histOpenPostgres(t)
	svc := session.NewPostgres(st)
	root := histProjectRoot(t)
	site := histStartSite(t, svc, nil, root, "p1")
	ctx := context.Background()
	pid, err := st.UpsertProject(ctx, root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	one := histCreate(t, svc, "p1", &pid, root, "p1 project")
	two := histCreate(t, svc, "p1", nil, t.TempDir(), "p1 outside")
	foreign := histCreate(t, svc, "p2", &pid, root, "p2 project")
	if _, err := st.AddUserFact(ctx, "p1", "p1 fact", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddUserFact(ctx, "p2", "p2 fact", "explicit"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddProjectFact(ctx, pid, "project fact", &one); err != nil {
		t.Fatal(err)
	}
	status, raw := site.clear(map[string]any{"scope": "all", "confirm": "clear all history", "include_facts": true})
	if status != http.StatusOK {
		t.Fatalf("clear all with facts: %d %s", status, raw)
	}
	var cleared histClearResponse
	histDecode(t, raw, &cleared)
	if cleared.Deleted.Sessions != 2 || cleared.Deleted.UserFacts != 1 || cleared.Deleted.ProjectFacts != 1 {
		t.Fatalf("clear all with facts %+v", cleared)
	}
	for _, id := range []string{one, two} {
		if _, err := svc.SessionByID(ctx, id); err == nil {
			t.Fatalf("p1 session %s survived", id)
		}
	}
	if _, err := svc.SessionByID(ctx, foreign); err != nil {
		t.Fatalf("p2 session cleared: %v", err)
	}
	user, project, err := svc.ListFacts(ctx, "p1", &pid)
	if err != nil || len(user) != 0 || len(project) != 0 {
		t.Fatalf("p1 facts after clear: user %+v project %+v err %v", user, project, err)
	}
	user, _, err = svc.ListFacts(ctx, "p2", nil)
	if err != nil || len(user) != 1 {
		t.Fatalf("p2 facts after clear: %+v %v", user, err)
	}
}
