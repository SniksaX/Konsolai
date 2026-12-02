package web

// WEB-24 Track T: the sidebar project-prefs contract and its safety (F4, Track
// E). GET/PUT /api/project-prefs and PUT /api/project-prefs/order carry the
// label/hidden/position/parent overlay for the sidebar; the folder on disk is
// never renamed, the rows are per-profile, the mutations are cookie+Origin only
// and the bodies are validated with the documented plain errors. The whole file
// skips with a clear reason until Track E merges the routes.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
)

// r24PrefsResponse is one project-prefs response.
type r24PrefsResponse struct {
	Profile  string        `json:"profile"`
	Projects []r24PrefsRow `json:"projects"`
}

// r24PrefsRow is one stored project preference.
type r24PrefsRow struct {
	Path     string `json:"path"`
	Label    string `json:"label"`
	Hidden   bool   `json:"hidden"`
	Position int    `json:"position"`
	Parent   string `json:"parent"`
}

// r24PrefsSite builds one authenticated server over the given session service
// and profile, so two sites can share one store for the isolation check.
func r24PrefsSite(t *testing.T, svc session.Service, profile string) *r5Site {
	t.Helper()
	home := r5Home(t)
	cwd := r5MustMkdir(t, filepath.Join(home, "project"))
	return r5Start(t, Options{
		Sessions: svc, CWD: cwd, Profile: profile,
		History: "not-saved", Approval: "ask",
		Models:    []Model{{Name: "main", Model: "test"}},
		LogWriter: io.Discard,
	})
}

// r24PrefsDo sends one project-prefs request with the loopback Origin.
func r24PrefsDo(t *testing.T, site *r5Site, method, target, body string) (int, []byte) {
	t.Helper()
	var raw []byte
	if body != "" {
		raw = []byte(body)
	}
	resp, out := w22Do(t, site, method, target, raw, w22LoopbackOrigin(site), "")
	return resp.StatusCode, out
}

// r24PrefsList GETs the prefs and decodes them.
func r24PrefsList(t *testing.T, site *r5Site) r24PrefsResponse {
	t.Helper()
	status, raw := r24PrefsDo(t, site, http.MethodGet, "/api/project-prefs", "")
	if status != http.StatusOK {
		t.Fatalf("GET /api/project-prefs: status %d body %s", status, raw)
	}
	var out r24PrefsResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode project-prefs: %v (body %s)", err, raw)
	}
	return out
}

// r24PrefsPath returns the stored row for one path.
func r24PrefsPath(t *testing.T, site *r5Site, path string) (r24PrefsRow, bool) {
	t.Helper()
	for _, row := range r24PrefsList(t, site).Projects {
		if row.Path == path {
			return row, true
		}
	}
	return r24PrefsRow{}, false
}

// TestR24ProjectPrefsContractSkip pins the project-prefs route contract, the
// validations and the pointers that must not change with it.
func TestR24ProjectPrefsContractSkip(t *testing.T) {
	svc := session.NewMemory(session.MemoryOptions{})
	alpha := r24PrefsSite(t, svc, "r24-prefs-alpha")
	beta := r24PrefsSite(t, svc, "r24-prefs-beta")

	status, raw := r24PrefsDo(t, alpha, http.MethodGet, "/api/project-prefs", "")
	if status == http.StatusNotFound {
		t.Skip("the /api/project-prefs routes have not merged yet (Track E)")
	}
	if status != http.StatusOK {
		t.Fatalf("GET /api/project-prefs: status %d body %s", status, raw)
	}
	initial := r24PrefsList(t, alpha)
	if initial.Profile != "r24-prefs-alpha" {
		t.Fatalf("prefs profile %q, want the server profile", initial.Profile)
	}
	if len(initial.Projects) != 0 {
		t.Fatalf("fresh prefs are not empty: %+v", initial.Projects)
	}

	home := r5MustMkdir(t, os.Getenv("HOME"))
	projA := r5MustMkdir(t, filepath.Join(home, "proj-a"))
	projB := r5MustMkdir(t, filepath.Join(home, "proj-b"))
	projC := r5MustMkdir(t, filepath.Join(home, "proj-c"))
	diskBefore := r24Tree(t, home)

	// Create and update one row; label is trimmed, hidden persists.
	status, raw = r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs",
		fmt.Sprintf(`{"path":%q,"label":"  Alpha Shop  ","hidden":false}`, projA))
	if status != http.StatusOK {
		t.Fatalf("PUT project prefs: status %d body %s", status, raw)
	}
	row, ok := r24PrefsPath(t, alpha, projA)
	if !ok || row.Label != "Alpha Shop" || row.Hidden {
		t.Fatalf("stored row %+v, want the trimmed label and hidden=false", row)
	}
	status, raw = r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs",
		fmt.Sprintf(`{"path":%q,"hidden":true}`, projA))
	if status != http.StatusOK {
		t.Fatalf("PUT hidden: status %d body %s", status, raw)
	}
	if row, ok = r24PrefsPath(t, alpha, projA); !ok || !row.Hidden || row.Label != "Alpha Shop" {
		t.Fatalf("stored row %+v, want hidden=true and the label kept", row)
	}

	// A second project and the explicit order route.
	for _, path := range []string{projB, projC} {
		if status, raw := r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs", fmt.Sprintf(`{"path":%q}`, path)); status != http.StatusOK {
			t.Fatalf("PUT project prefs: status %d body %s", status, raw)
		}
	}
	orderBody, err := json.Marshal(map[string]any{"paths": []string{projC, projA, projB}})
	if err != nil {
		t.Fatal(err)
	}
	status, raw = r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs/order", string(orderBody))
	if status != http.StatusOK {
		t.Fatalf("PUT project order: status %d body %s", status, raw)
	}
	var ordered struct {
		Projects []r24PrefsRow `json:"projects"`
	}
	if err := json.Unmarshal(raw, &ordered); err != nil {
		t.Fatalf("decode order response: %v (%s)", err, raw)
	}
	wantOrder := []string{projC, projA, projB}
	if len(ordered.Projects) != len(wantOrder) {
		t.Fatalf("order response %+v", ordered.Projects)
	}
	for index, want := range wantOrder {
		if ordered.Projects[index].Path != want || ordered.Projects[index].Position != index {
			t.Fatalf("order position %d is %+v, want %q at %d", index, ordered.Projects[index], want, index)
		}
	}
	if listed := r24PrefsList(t, alpha).Projects; len(listed) != 3 || listed[0].Path != projC {
		t.Fatalf("GET prefs do not keep the stored order: %+v", listed)
	}

	// parent: one level only, never itself, never a cycle.
	if status, raw := r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs",
		fmt.Sprintf(`{"path":%q,"parent":%q}`, projA, projB)); status != http.StatusOK {
		t.Fatalf("set parent: status %d body %s", status, raw)
	}
	for _, body := range []string{
		fmt.Sprintf(`{"path":%q,"parent":%q}`, projB, projA), // cycle
		fmt.Sprintf(`{"path":%q,"parent":%q}`, projB, projB), // itself
		fmt.Sprintf(`{"path":%q,"parent":%q}`, projC, projB), // parent already has a parent
	} {
		status, raw := r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs", body)
		if status != http.StatusBadRequest {
			t.Fatalf("invalid parent body %s: status %d body %s, want 400", body, status, raw)
		}
		code, message := r5ErrorCode(t, raw)
		if code != "bad_request" || message != "invalid project parent" {
			t.Fatalf("invalid parent error %q %q", code, message)
		}
	}

	// Body validation: invalid path, long label, unknown fields, malformed
	// order. The 1 MiB cap is the middleware limit and still answers JSON.
	for _, body := range []string{
		`{"path":"relative/path"}`,
		`{"path":123}`,
		fmt.Sprintf(`{"path":%q,"label":%q}`, projA, strings.Repeat("x", 81)),
		fmt.Sprintf(`{"path":%q,"bogus":true}`, projA),
		`{"paths":"not-an-array"}`,
	} {
		status, raw := r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs", body)
		if status != http.StatusBadRequest {
			t.Fatalf("invalid body %s: status %d body %s, want 400", body, status, raw)
		}
	}
	huge := fmt.Sprintf(`{"path":%q,"label":%q}`, projA, strings.Repeat("x", 1<<20+16))
	status, raw = r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs", huge)
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized prefs body: status %d, want the body-cap refusal", status)
	}
	if status, raw := r24PrefsDo(t, alpha, http.MethodPut, "/api/project-prefs/order",
		`{"paths":["relative/a"]}`); status != http.StatusBadRequest {
		t.Fatalf("malformed order: status %d body %s, want 400", status, raw)
	}

	// Mutations are cookie+Origin only.
	noOrigin, noOriginRaw := w22Do(t, alpha, http.MethodPut, "/api/project-prefs",
		[]byte(fmt.Sprintf(`{"path":%q}`, projA)), "", "")
	r5WantError(t, noOrigin.StatusCode, noOriginRaw, http.StatusForbidden, "forbidden")
	foreign, foreignRaw := w22Do(t, alpha, http.MethodPut, "/api/project-prefs",
		[]byte(fmt.Sprintf(`{"path":%q}`, projA)), "http://evil.example", "")
	r5WantError(t, foreign.StatusCode, foreignRaw, http.StatusForbidden, "forbidden")

	// Per-profile isolation: the second profile never sees alpha's rows.
	if betaList := r24PrefsList(t, beta); len(betaList.Projects) != 0 || betaList.Profile != "r24-prefs-beta" {
		t.Fatalf("profile beta sees %+v", betaList)
	}

	// The page overlay never renames a folder on disk.
	if diskAfter := r24Tree(t, home); strings.Join(diskAfter, "\n") != strings.Join(diskBefore, "\n") {
		t.Fatalf("project prefs changed the home tree:\nbefore %v\nafter  %v", diskBefore, diskAfter)
	}

	// An unwired server (no session service) keeps the history-route 501.
	unwired := r5Start(t, Options{CWD: t.TempDir(), Profile: "r24-prefs-unwired",
		History: "not-saved", Approval: "ask", Models: []Model{{Name: "main", Model: "test"}}, LogWriter: io.Discard})
	status, raw = r24PrefsDo(t, unwired, http.MethodGet, "/api/project-prefs", "")
	if status != http.StatusNotImplemented {
		t.Fatalf("unwired project-prefs: status %d body %s, want 501", status, raw)
	}
}
