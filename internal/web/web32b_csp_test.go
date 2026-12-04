package web_test

// WEB-32b (4): the file preview's image source against the strict CSP.
//
// FileView renders a raster preview from the `data:image/<type>;base64,…` URI
// the server's GET /api/sessions/{id}/file returns (no blob:, no remote URL).
// The CSP therefore needs exactly one image source beyond 'self': `data:`. The
// current header already ships `img-src 'self' data:` and never contains
// 'unsafe-*'; this test pins the exact allow-list and proves the preview
// payload uses the allowed scheme, so a later header refactor cannot widen it.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// cspDirectives parses one CSP header into directive -> sources.
func cspDirectives(header string) map[string][]string {
	out := map[string][]string{}
	for _, part := range strings.Split(header, ";") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		out[fields[0]] = fields[1:]
	}
	return out
}

// TestW32bCSPImagePreviewSource pins the served CSP: img-src is exactly
// 'self' + data:, style/script stay 'self', and no unsafe-* token exists.
func TestW32bCSPImagePreviewSource(t *testing.T) {
	server := startApprovalServer(t)
	resp, err := server.browser.Get(server.base + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	header := resp.Header.Get("Content-Security-Policy")
	if header == "" {
		t.Fatal("the served response has no Content-Security-Policy")
	}
	if strings.Contains(header, "unsafe-inline") || strings.Contains(header, "unsafe-eval") || strings.Contains(header, "unsafe-") {
		t.Fatalf("the CSP contains an unsafe source: %q", header)
	}
	directives := cspDirectives(header)
	imgSources := directives["img-src"]
	want := []string{"'self'", "data:"}
	if strings.Join(imgSources, " ") != strings.Join(want, " ") {
		t.Fatalf("img-src = %q, want exactly %q (the FileView data: preview)", imgSources, want)
	}
	for _, name := range []string{"style-src", "script-src"} {
		if got := directives[name]; strings.Join(got, " ") != "'self'" {
			t.Fatalf("%s = %q, want exactly 'self'", name, got)
		}
	}
	// The preview scheme is in the image allow-list; nothing remote was added.
	allowed := map[string]bool{}
	for _, source := range imgSources {
		allowed[source] = true
	}
	if !allowed["data:"] || !allowed["'self'"] {
		t.Fatalf("img-src %q does not allow the preview source", imgSources)
	}
	for _, remote := range []string{"blob:", "http:", "https:", "*"} {
		if allowed[remote] {
			t.Fatalf("img-src allows %q beyond the preview source: %q", remote, imgSources)
		}
	}
}

// servicePreviewResponse is the GET /file body subset the CSP test needs.
type servicePreviewResponse struct {
	Path     string `json:"path"`
	Binary   bool   `json:"binary"`
	Language string `json:"language"`
	Text     string `json:"text"`
}

// TestW32bImagePreviewPayloadUsesTheAllowedSource writes a real image into a
// session workspace, reads it through the production route and checks that the
// payload's only preview source is the CSP-allowed data: scheme.
func TestW32bImagePreviewPayloadUsesTheAllowedSource(t *testing.T) {
	server := startApprovalServer(t)
	ctx := context.Background()
	sessionID, err := server.sessions.CreateSession(ctx, store.NewSession{
		Profile: "web-approval", Title: "preview", CWD: server.projectDir, Mode: "answer",
	})
	if err != nil {
		t.Fatal(err)
	}
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02, 0x03}
	dir := filepath.Join(server.projectDir, "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dot.png"), png, 0o644); err != nil {
		t.Fatal(err)
	}
	resp, err := server.browser.Get(server.base + "/api/sessions/" + url.PathEscape(sessionID) + "/file?path=" + url.QueryEscape("assets/dot.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("file preview status %d", resp.StatusCode)
	}
	var payload servicePreviewResponse
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Binary || payload.Language != "image" {
		t.Fatalf("image payload binary=%v language=%q", payload.Binary, payload.Language)
	}
	if !strings.HasPrefix(payload.Text, "data:image/png;base64,") {
		t.Fatalf("image preview source %q is not the CSP-allowed data: URI", payload.Text)
	}
	if strings.Contains(payload.Text, "http://") || strings.Contains(payload.Text, "https://") || strings.Contains(payload.Text, "blob:") {
		t.Fatalf("image preview uses a remote/blob source: %q", payload.Text)
	}
	// The CSP from the same response allows exactly data: for images.
	csp := cspDirectives(resp.Header.Get("Content-Security-Policy"))
	allowedData := false
	for _, source := range csp["img-src"] {
		if source == "data:" {
			allowedData = true
		}
	}
	if !allowedData {
		t.Fatalf("img-src %q does not allow the payload source", csp["img-src"])
	}
}
