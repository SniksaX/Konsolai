package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/store"
)

// F4 web contract: the sidebar project-preferences routes through the real
// Server.Handler chain (token exchange, cookie, Host/Origin, CSP). The session
// service is the in-memory backend here; the session contract tests cover the
// Postgres backend with the same observable shape.

type projectPrefsList struct {
	Profile  string `json:"profile"`
	Projects []struct {
		Path     string `json:"path"`
		Label    string `json:"label"`
		Hidden   bool   `json:"hidden"`
		Position int    `json:"position"`
		Parent   string `json:"parent"`
	} `json:"projects"`
}

type projectPrefsRow struct {
	Path     string `json:"path"`
	Label    string `json:"label"`
	Hidden   bool   `json:"hidden"`
	Position int    `json:"position"`
	Parent   string `json:"parent"`
}

// ePrefsSite starts one authenticated server with the given profile over the
// supplied session service.
func ePrefsSite(t *testing.T, svc session.Service, profile string) *r5Site {
	t.Helper()
	return r5Start(t, Options{
		Sessions: svc, Profile: profile, History: "not-saved", Approval: "ask",
	})
}

// ePrefsDo sends one mutation with the matching loopback Origin.
func ePrefsDo(t *testing.T, site *r5Site, method, target string, body []byte) (int, []byte) {
	t.Helper()
	resp, raw := site.r5Do(method, target, body, true)
	return resp.StatusCode, raw
}

// ePrefsJSON decodes one JSON object response body.
func ePrefsJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return out
}

// TestProjectPrefsRouteContract pins the documented shape and flow: empty list,
// upsert one row (trimmed label, defaults), edit with nil fields preserving,
// parent set/clear, order assigning 0..n-1 and materializing missing rows.
func TestProjectPrefsRouteContract(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	site := ePrefsSite(t, svc, "default")

	resp, raw := site.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET empty prefs: %d %s", resp.StatusCode, raw)
	}
	list := decodeProjectPrefsList(t, raw)
	if list.Profile != "default" || len(list.Projects) != 0 {
		t.Fatalf("empty prefs %+v", list)
	}

	status, raw := ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","label":"  Shop  "}`))
	if status != http.StatusOK {
		t.Fatalf("PUT pref: %d %s", status, raw)
	}
	row := decodeProjectPrefsRow(t, raw)
	if row.Path != "/work/shop" || row.Label != "Shop" || row.Hidden || row.Position != 0 || row.Parent != "" {
		t.Fatalf("created row %+v", row)
	}

	// nil fields keep the stored values; hidden and parent can change.
	status, raw = ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","hidden":true,"parent":"/work/root"}`))
	if status != http.StatusOK {
		t.Fatalf("PUT pref edit: %d %s", status, raw)
	}
	row = decodeProjectPrefsRow(t, raw)
	if row.Label != "Shop" || !row.Hidden || row.Parent != "/work/root" || row.Position != 0 {
		t.Fatalf("edited row %+v", row)
	}

	// An explicit null parent clears it.
	status, raw = ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","parent":null}`))
	if status != http.StatusOK {
		t.Fatalf("PUT clear parent: %d %s", status, raw)
	}
	if row = decodeProjectPrefsRow(t, raw); row.Parent != "" {
		t.Fatalf("cleared parent %+v", row)
	}

	// The order route assigns positions 0..n-1 and creates missing rows.
	status, raw = ePrefsDo(t, site, http.MethodPut, "/api/project-prefs/order", []byte(`{"paths":["/work/lab","/work/shop"]}`))
	if status != http.StatusOK {
		t.Fatalf("PUT order: %d %s", status, raw)
	}
	list = decodeProjectPrefsList(t, raw)
	positions := map[string]int{}
	for _, project := range list.Projects {
		positions[project.Path] = project.Position
	}
	if len(list.Projects) != 2 || positions["/work/lab"] != 0 || positions["/work/shop"] != 1 {
		t.Fatalf("order list %+v", list)
	}
	for _, project := range list.Projects {
		if project.Path == "/work/lab" && (project.Label != "" || project.Hidden || project.Parent != "") {
			t.Fatalf("created order row defaults %+v", project)
		}
	}

	// GET returns the same list.
	resp, raw = site.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET prefs: %d %s", resp.StatusCode, raw)
	}
	if got := decodeProjectPrefsList(t, raw); !reflect.DeepEqual(got, list) {
		t.Fatalf("GET after order %+v, want %+v", got, list)
	}
}

// TestProjectPrefsRouteValidation pins every documented 400: unknown bodies,
// missing/relative paths, over-long labels, bad parents, bad order bodies.
func TestProjectPrefsRouteValidation(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	site := ePrefsSite(t, svc, "default")
	prefTarget := "/api/project-prefs"
	orderTarget := "/api/project-prefs/order"

	for _, tc := range []struct {
		name    string
		body    string
		message string
	}{
		{"missing path", `{}`, "invalid project request"},
		{"empty path", `{"path":"  "}`, "invalid project request"},
		{"relative path", `{"path":"relative/dir"}`, "invalid project request"},
		{"unknown field", `{"path":"/work/x","renamed":true}`, "invalid project request"},
		{"malformed json", `{"path":`, "invalid project request"},
		{"bad parent type", `{"path":"/work/x","parent":7}`, "invalid project request"},
		{"label too long", `{"path":"/work/x","label":"` + strings.Repeat("a", 81) + `"}`, "invalid project request"},
		{"self parent", `{"path":"/work/x","parent":"/work/x"}`, "invalid project parent"},
		{"relative parent", `{"path":"/work/x","parent":"relative/root"}`, "invalid project parent"},
	} {
		status, raw := ePrefsDo(t, site, http.MethodPut, prefTarget, []byte(tc.body))
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status %d body %s, want 400", tc.name, status, raw)
		}
		code, message := ePrefsError(t, raw)
		if code != "bad_request" || message != tc.message {
			t.Fatalf("%s: code %q message %q, want bad_request %q (%s)", tc.name, code, message, tc.message, raw)
		}
	}

	// One level only: a nested parent is refused.
	if status, raw := ePrefsDo(t, site, http.MethodPut, prefTarget, []byte(`{"path":"/work/parent","parent":"/work/root"}`)); status != http.StatusOK {
		t.Fatalf("top-level parent: %d %s", status, raw)
	}
	if status, raw := ePrefsDo(t, site, http.MethodPut, prefTarget, []byte(`{"path":"/work/child","parent":"/work/parent"}`)); status != http.StatusBadRequest {
		t.Fatalf("nested parent: %d %s, want 400", status, raw)
	} else if _, message := ePrefsError(t, raw); message != "invalid project parent" {
		t.Fatalf("nested parent message %q", message)
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"missing paths", `{}`},
		{"null paths", `{"paths":null}`},
		{"unknown field", `{"paths":["/work/a"],"extra":1}`},
		{"relative path", `{"paths":["relative"]}`},
		{"duplicate path", `{"paths":["/work/a","/work/a"]}`},
		{"malformed json", `{"paths":`},
	} {
		status, raw := ePrefsDo(t, site, http.MethodPut, orderTarget, []byte(tc.body))
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status %d body %s, want 400", tc.name, status, raw)
		}
		if code, message := ePrefsError(t, raw); code != "bad_request" || message != "invalid project order" {
			t.Fatalf("%s: code %q message %q (%s)", tc.name, code, message, raw)
		}
	}

	// An empty order is valid and changes nothing.
	if status, raw := ePrefsDo(t, site, http.MethodPut, orderTarget, []byte(`{"paths":[]}`)); status != http.StatusOK {
		t.Fatalf("empty order: %d %s", status, raw)
	}
}

// TestProjectPrefsRoutePerProfile pins isolation: two servers sharing one
// session service each see only their configured profile, and an unknown
// profile starts empty.
func TestProjectPrefsRoutePerProfile(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	alpha := ePrefsSite(t, svc, "alpha")
	beta := ePrefsSite(t, svc, "beta")
	if status, raw := ePrefsDo(t, alpha, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","label":"Alpha shop"}`)); status != http.StatusOK {
		t.Fatalf("alpha PUT: %d %s", status, raw)
	}
	if status, raw := ePrefsDo(t, beta, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","label":"Beta shop"}`)); status != http.StatusOK {
		t.Fatalf("beta PUT: %d %s", status, raw)
	}
	resp, raw := alpha.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("alpha GET: %d %s", resp.StatusCode, raw)
	}
	list := decodeProjectPrefsList(t, raw)
	if list.Profile != "alpha" || len(list.Projects) != 1 || list.Projects[0].Label != "Alpha shop" {
		t.Fatalf("alpha rows %+v", list)
	}
	resp, raw = beta.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("beta GET: %d %s", resp.StatusCode, raw)
	}
	list = decodeProjectPrefsList(t, raw)
	if list.Profile != "beta" || len(list.Projects) != 1 || list.Projects[0].Label != "Beta shop" {
		t.Fatalf("beta rows %+v", list)
	}
	unknown := ePrefsSite(t, svc, "unknown")
	resp, raw = unknown.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unknown profile GET: %d %s", resp.StatusCode, raw)
	}
	if list = decodeProjectPrefsList(t, raw); list.Profile != "unknown" || len(list.Projects) != 0 {
		t.Fatalf("unknown profile rows %+v", list)
	}
}

// TestProjectPrefsRoutesUnwired pins the documented 501 when the server has no
// session service (same message as the other history routes).
func TestProjectPrefsRoutesUnwired(t *testing.T) {
	site := r5Start(t, Options{Profile: "default", History: "not-saved", Approval: "ask"})
	for _, tc := range []struct {
		method string
		target string
		body   []byte
	}{
		{http.MethodGet, "/api/project-prefs", nil},
		{http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop"}`)},
		{http.MethodPut, "/api/project-prefs/order", []byte(`{"paths":["/work/shop"]}`)},
	} {
		status, raw := ePrefsDo(t, site, tc.method, tc.target, tc.body)
		if status != http.StatusNotImplemented {
			t.Fatalf("%s %s unwired: %d %s, want 501", tc.method, tc.target, status, raw)
		}
		if code, message := ePrefsError(t, raw); code != "internal" || !strings.Contains(message, "history is not wired") {
			t.Fatalf("%s %s unwired: %q %q (%s)", tc.method, tc.target, code, message, raw)
		}
	}
}

// TestProjectPrefsNeverTouchesTheFolder pins the display-key rule: writing a
// label, hidden flag, parent and order never renames, moves or edits the folder.
func TestProjectPrefsNeverTouchesTheFolder(t *testing.T) {
	root := t.TempDir()
	shop := filepath.Join(root, "shop")
	if err := os.MkdirAll(filepath.Join(shop, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(shop, "src", "main.go")
	if err := os.WriteFile(marker, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, root)
	svc := session.NewMemory(session.MemoryOptions{})
	site := ePrefsSite(t, svc, "default")
	for _, body := range []string{
		`{"path":"` + shop + `","label":"Shop renamed in the page"}`,
		`{"path":"` + shop + `","hidden":true,"parent":"` + filepath.Join(root, "root") + `"}`,
	} {
		if status, raw := ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(body)); status != http.StatusOK {
			t.Fatalf("PUT pref: %d %s", status, raw)
		}
	}
	if status, raw := ePrefsDo(t, site, http.MethodPut, "/api/project-prefs/order", []byte(`{"paths":["`+shop+`"]}`)); status != http.StatusOK {
		t.Fatalf("PUT order: %d %s", status, raw)
	}
	if after := snapshotTree(t, root); !reflect.DeepEqual(after, before) {
		t.Fatalf("project prefs changed the folder tree: before %v after %v", before, after)
	}
	resp, raw := site.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET prefs: %d %s", resp.StatusCode, raw)
	}
	if list := decodeProjectPrefsList(t, raw); len(list.Projects) != 1 || list.Projects[0].Path != shop {
		t.Fatalf("stored path changed: %+v", list)
	}
}

// snapshotTree records the relative path and size of every file under root.
func snapshotTree(t *testing.T, root string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[rel] = info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// decodeProjectPrefsList decodes one list answer.
func decodeProjectPrefsList(t *testing.T, raw []byte) projectPrefsList {
	t.Helper()
	var out projectPrefsList
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode list %q: %v", raw, err)
	}
	return out
}

// decodeProjectPrefsRow decodes one row answer.
func decodeProjectPrefsRow(t *testing.T, raw []byte) projectPrefsRow {
	t.Helper()
	var out projectPrefsRow
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode row %q: %v", raw, err)
	}
	return out
}

// ePrefsError returns the {code,message} pair of an error body.
func ePrefsError(t *testing.T, raw []byte) (code, message string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode error %q: %v", raw, err)
	}
	return body.Error.Code, body.Error.Message
}

// eOpenPostgresSession opens the Postgres session service in a throwaway schema
// so the F4 route tests never share rows with another test or the dev database.
func eOpenPostgresSession(t *testing.T) *session.Postgres {
	t.Helper()
	url := os.Getenv("KONSOLAI_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KONSOLAI_TEST_DATABASE_URL not set; run scripts/test-db.sh up")
	}
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		t.Fatal(err)
	}
	schema := "webf4_" + hex.EncodeToString(raw[:])
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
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
	st, err := store.OpenWith(ctx, url, store.OpenOptions{SearchPath: schema})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return session.NewPostgres(st)
}

// TestProjectPrefsRoutePostgres repeats the page contract on the Postgres
// backend: the same shapes, the same per-profile isolation, and the rows are
// stored in the project_prefs table (verified through the store).
func TestProjectPrefsRoutePostgres(t *testing.T) {
	svc := eOpenPostgresSession(t)
	site := ePrefsSite(t, svc, "default")
	status, raw := ePrefsDo(t, site, http.MethodPut, "/api/project-prefs", []byte(`{"path":"/work/shop","label":"Shop","hidden":true}`))
	if status != http.StatusOK {
		t.Fatalf("PUT pref: %d %s", status, raw)
	}
	row := decodeProjectPrefsRow(t, raw)
	if row.Path != "/work/shop" || row.Label != "Shop" || !row.Hidden || row.Position != 0 {
		t.Fatalf("created row %+v", row)
	}
	status, raw = ePrefsDo(t, site, http.MethodPut, "/api/project-prefs/order", []byte(`{"paths":["/work/lab","/work/shop"]}`))
	if status != http.StatusOK {
		t.Fatalf("PUT order: %d %s", status, raw)
	}
	list := decodeProjectPrefsList(t, raw)
	if len(list.Projects) != 2 || list.Projects[0].Path != "/work/lab" || list.Projects[1].Position != 1 {
		t.Fatalf("order list %+v", list)
	}
	stored, err := svc.ProjectPrefs(context.Background(), "default")
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || stored[0].Path != "/work/lab" || stored[1].Label != "Shop" {
		t.Fatalf("stored rows %+v", stored)
	}
	// Another configured profile over the same store is isolated.
	other := ePrefsSite(t, svc, "work")
	resp, otherRaw := other.r5Do(http.MethodGet, "/api/project-prefs", nil, false)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other profile GET: %d %s", resp.StatusCode, otherRaw)
	}
	if list = decodeProjectPrefsList(t, otherRaw); len(list.Projects) != 0 {
		t.Fatalf("other profile rows %+v", list)
	}
}
