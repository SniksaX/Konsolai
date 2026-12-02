package web_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/web"
)

// The WEB-24 F4 security pass: GET /api/project-prefs and both PUT routes are
// human-only, behind the cookie/Host/Origin middleware, a GET mutates nothing,
// validation refusals are plain and leak no path or secret, rows stay inside the
// configured profile, and a preference never renames a folder on disk.
const (
	r24PrefsInvalidRequest = "invalid project request"
	r24PrefsInvalidParent  = "invalid project parent"
	r24PrefsInvalidOrder   = "invalid project order"
	r24PrefsUnwired        = "history is not wired in this adapter yet"
)

// r24PrefsSite builds the real handler over the given session service and
// profile (or no service at all for the unwired case).
func r24PrefsSite(t *testing.T, svc session.Service, profile string) *approvalServer {
	t.Helper()
	return startApprovalSiteTuned(t, "ask", approvalActDecision, nil,
		func(opts *web.Options) {
			opts.Sessions = svc
			opts.Profile = profile
			opts.History = "not-saved"
		}, nil)
}

// r24PrefsRawClient sends requests without the approval helper's automatic
// loopback-Origin transport, so the CSRF rule can be exercised exactly.
var r24PrefsRawClient = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

// r24PrefsDo sends one request carrying the issued cookie, with the given
// Origin header (empty for none) and an optional Host override.
func r24PrefsDo(t *testing.T, server *approvalServer, method, target string, body []byte, originHeader, host string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req, err := http.NewRequest(method, server.base+target, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if originHeader != "" {
		req.Header.Set("Origin", originHeader)
	}
	if host != "" {
		req.Host = host
	}
	base, err := url.Parse(server.base)
	if err != nil {
		t.Fatal(err)
	}
	for _, cookie := range server.browser.Jar.Cookies(base) {
		req.AddCookie(cookie)
	}
	resp, err := r24PrefsRawClient.Do(req)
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

// r24PrefsLoopback is the matching loopback Origin of one server.
func r24PrefsLoopback(server *approvalServer) string {
	return "http://" + strings.TrimPrefix(server.base, "http://")
}

// r24PrefsError decodes the standard error body.
func r24PrefsError(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode error body %s: %v", raw, err)
	}
	return body.Error.Code, body.Error.Message
}

// r24PrefsList is one project-prefs list answer.
type r24PrefsList struct {
	Profile  string `json:"profile"`
	Projects []struct {
		Path     string `json:"path"`
		Label    string `json:"label"`
		Hidden   bool   `json:"hidden"`
		Position int    `json:"position"`
		Parent   string `json:"parent"`
	} `json:"projects"`
}

// r24PrefsGet reads and decodes the whole prefs list.
func r24PrefsGet(t *testing.T, server *approvalServer) r24PrefsList {
	t.Helper()
	status, raw := r24PrefsDo(t, server, http.MethodGet, "/api/project-prefs", nil, "", "")
	if status != http.StatusOK {
		t.Fatalf("GET prefs: %d %s", status, raw)
	}
	var list r24PrefsList
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode prefs %s: %v", raw, err)
	}
	return list
}

// r24PrefsPut sends one preference mutation with the loopback Origin.
func r24PrefsPut(t *testing.T, server *approvalServer, body map[string]any) (int, []byte) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return r24PrefsDo(t, server, http.MethodPut, "/api/project-prefs", raw, r24PrefsLoopback(server), "")
}

// r24PrefsWantError asserts one status and exact message, and that the body
// leaks no path or secret.
func r24PrefsWantError(t *testing.T, status int, raw []byte, wantStatus int, wantMessage string) {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("status %d body %s, want %d", status, raw, wantStatus)
	}
	code, message := r24PrefsError(t, raw)
	if code != "bad_request" && code != "internal" {
		t.Fatalf("error code %q body %s", code, raw)
	}
	if message != wantMessage {
		t.Fatalf("error message %q, want %q", message, wantMessage)
	}
	if leak := r24FindLeak(string(raw)); leak != "" {
		t.Fatalf("error body leaks %q: %s", leak, raw)
	}
	if strings.Contains(message, "/") || strings.Contains(message, "\n") {
		t.Fatalf("error message leaks a path: %q", message)
	}
}

// TestR24ProjectPrefsSecurity covers the middleware, no-mutation, validation,
// isolation and leak rules in one real-server pass.
func TestR24ProjectPrefsSecurity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KONSOLAI_CONFIG", filepath.Join(home, ".config", "konsolai", "config.yaml"))
	svc := session.NewMemory(session.MemoryOptions{})
	server := r24PrefsSite(t, svc, "r24p")
	folder := filepath.Join(home, "shop")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(folder, "keep.txt")
	if err := os.WriteFile(marker, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Cookie for GET; authenticated GET twice changes nothing.
	noCookie := &http.Client{}
	resp, err := noCookie.Get(server.base + "/api/project-prefs")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("cookie-less GET prefs: %d", resp.StatusCode)
	}
	first := r24PrefsGet(t, server)
	second := r24PrefsGet(t, server)
	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) {
		t.Fatalf("two GETs differ: %s vs %s", firstJSON, secondJSON)
	}
	if len(first.Projects) != 0 {
		t.Fatalf("GET mutated prefs: %+v", first.Projects)
	}

	// A mutation needs the cookie AND the matching loopback Origin.
	body := map[string]any{"path": folder, "label": "shop"}
	raw, _ := json.Marshal(body)
	if status, raw := r24PrefsDo(t, server, http.MethodPut, "/api/project-prefs", raw, "", ""); status != http.StatusForbidden {
		t.Fatalf("PUT without Origin: %d %s", status, raw)
	} else {
		_, message := r24PrefsError(t, raw)
		if message != "origin header is required" {
			t.Fatalf("PUT without Origin message %q", message)
		}
	}
	if got := r24PrefsGet(t, server); len(got.Projects) != 0 {
		t.Fatalf("a CSRF-refused PUT changed prefs: %+v", got.Projects)
	}
	// Foreign Host and Origin are refused too.
	foreignBody, _ := json.Marshal(map[string]any{"path": folder})
	if status, raw := r24PrefsDo(t, server, http.MethodPut, "/api/project-prefs", foreignBody, r24PrefsLoopback(server), "evil.example"); status != http.StatusForbidden {
		t.Fatalf("PUT foreign Host: %d %s", status, raw)
	}
	if status, raw := r24PrefsDo(t, server, http.MethodPut, "/api/project-prefs", foreignBody, "http://evil.example", ""); status != http.StatusForbidden {
		t.Fatalf("PUT foreign Origin: %d %s", status, raw)
	}

	// Validation: label runes, relative path, self/nested parent, order bodies.
	status, raw := r24PrefsPut(t, server, map[string]any{"path": folder, "label": strings.Repeat("x", 81)})
	r24PrefsWantError(t, status, raw, http.StatusBadRequest, r24PrefsInvalidRequest)
	if status, raw := r24PrefsPut(t, server, map[string]any{"path": "relative/shop"}); status != http.StatusBadRequest {
		t.Fatalf("relative path PUT: %d %s", status, raw)
	} else {
		_, message := r24PrefsError(t, raw)
		if message != r24PrefsInvalidRequest {
			t.Fatalf("relative path message %q", message)
		}
	}
	if status, raw := r24PrefsPut(t, server, map[string]any{"path": folder, "hidden": "yes"}); status != http.StatusBadRequest {
		t.Fatalf("bad hidden type PUT: %d %s", status, raw)
	}
	if status, raw := r24PrefsPut(t, server, map[string]any{"path": folder, "parent": folder}); status != http.StatusBadRequest {
		t.Fatalf("self parent PUT: %d %s", status, raw)
	} else if _, message := r24PrefsError(t, raw); message != r24PrefsInvalidParent {
		t.Fatalf("self parent message %q", message)
	}
	// Order: malformed, duplicate and relative bodies are refused; the empty
	// order is valid and changes nothing.
	orderPut := func(value any) (int, []byte) {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return r24PrefsDo(t, server, http.MethodPut, "/api/project-prefs/order", raw, r24PrefsLoopback(server), "")
	}
	for _, value := range []any{
		map[string]any{"paths": "not-a-list"},
		map[string]any{"paths": []string{folder, folder}},
		map[string]any{"paths": []string{"relative"}},
		map[string]any{"other": []string{folder}},
	} {
		status, raw := orderPut(value)
		if status != http.StatusBadRequest {
			t.Fatalf("order %v: %d %s", value, status, raw)
		}
		if _, message := r24PrefsError(t, raw); message != r24PrefsInvalidOrder {
			t.Fatalf("order %v message %q", value, message)
		}
	}
	if status, raw := orderPut(map[string]any{"paths": []string{}}); status != http.StatusOK {
		t.Fatalf("empty order: %d %s", status, raw)
	}

	// A valid PUT stores the trimmed label, the GET/order list use the shipped
	// {"profile","projects"} wrapper, and no folder is ever renamed.
	status, raw = r24PrefsPut(t, server, map[string]any{"path": folder, "label": "  My Shop  ", "hidden": true})
	if status != http.StatusOK {
		t.Fatalf("valid PUT: %d %s", status, raw)
	}
	var row struct {
		Path     string `json:"path"`
		Label    string `json:"label"`
		Hidden   bool   `json:"hidden"`
		Position int    `json:"position"`
		Parent   string `json:"parent"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatalf("decode row %s: %v", raw, err)
	}
	if row.Path != folder || row.Label != "My Shop" || !row.Hidden {
		t.Fatalf("stored row %+v", row)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the preference renamed/lost the folder contents: %v", err)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 1 {
		t.Fatalf("folder changed: %v %v", entries, err)
	}
	list := r24PrefsGet(t, server)
	if list.Profile != "r24p" || len(list.Projects) != 1 || list.Projects[0].Path != folder {
		t.Fatalf("list after PUT: %+v", list)
	}

	// Per-profile isolation: another profile never sees or leaks this row.
	other := r24PrefsSite(t, svc, "r24q")
	otherList := r24PrefsGet(t, other)
	if otherList.Profile != "r24q" || len(otherList.Projects) != 0 {
		t.Fatalf("other profile sees: %+v", otherList)
	}
	if strings.Contains(r24MustJSON(t, otherList), folder) {
		t.Fatalf("other profile leaks the r24p path: %s", r24MustJSON(t, otherList))
	}

	// No path or secret in any validation refusal collected above was already
	// asserted; the known session 501 stays consistent when unwired.
	unwired := r24PrefsSite(t, nil, "r24p")
	for _, route := range []struct {
		method string
		target string
		body   []byte
	}{
		{http.MethodGet, "/api/project-prefs", nil},
		{http.MethodPut, "/api/project-prefs", []byte(`{"path":"/tmp/x"}`)},
		{http.MethodPut, "/api/project-prefs/order", []byte(`{"paths":[]}`)},
	} {
		originHeader := ""
		if route.method != http.MethodGet {
			originHeader = r24PrefsLoopback(unwired)
		}
		status, raw := r24PrefsDo(t, unwired, route.method, route.target, route.body, originHeader, "")
		if status != http.StatusNotImplemented {
			t.Fatalf("%s %s unwired: %d %s", route.method, route.target, status, raw)
		}
		if _, message := r24PrefsError(t, raw); message != r24PrefsUnwired {
			t.Fatalf("%s %s unwired message %q", route.method, route.target, message)
		}
	}

	// No model tool exposes the preferences.
	registry := tools.NewRegistry(nil, io.Discard, nil, nil, nil)
	for _, name := range []string{"project_prefs", "project_prefs_order", "set_project_pref"} {
		if tool, ok := registry.Get(name); ok && tool != nil {
			t.Fatalf("a model tool named %q exists", name)
		}
	}
}

// mustJSON marshals one value for a test assertion message.
// r24MustJSON marshals one value for a test assertion message.
func r24MustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
