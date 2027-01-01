package web_test

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/web"
)

// TestConfigRoutesStayBehindTheSecurityMiddleware is Q2-style per-route coverage
// for R9/R11: no key is 401, a foreign Host or Origin is 403, a state change
// needs the loopback Origin, and every mutating route is behind the 1 MiB cap.
func TestConfigRoutesStayBehindTheSecurityMiddleware(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	web.ConfigureConfig(web.ConfigWiring{Service: svc})
	t.Cleanup(web.ResetConfigWiring)

	fixture := newSecurityFixture(t)
	body := func() io.Reader {
		return strings.NewReader(`{"key":"ui.theme","value":"jade"}`)
	}
	routes := []securityRoute{
		{http.MethodGet, "/api/config"},
		{http.MethodPost, "/api/config"},
		{http.MethodGet, "/api/config/secrets"},
		{http.MethodPost, "/api/config/secrets"},
		{http.MethodDelete, "/api/config/secrets/old"},
		{http.MethodGet, "/api/config/models"},
		{http.MethodPost, "/api/config/models"},
		{http.MethodPatch, "/api/config/models/default"},
		{http.MethodDelete, "/api/config/models/default"},
		{http.MethodPost, "/api/config/models/default/probe"},
		{http.MethodGet, "/api/config/profiles"},
		{http.MethodPost, "/api/config/profiles"},
		{http.MethodGet, "/api/about"},
	}
	for _, route := range routes {
		label := route.method + " " + route.target
		// 1. No key: 401 before any handler.
		resp := fixture.do(route.method, route.target, body(), nil)
		assertSecurityHeaders(t, resp, label+" no key")
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without key: status %d, want 401", label, resp.StatusCode)
		}
		// 2. Foreign Host is refused before the key check.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			req.Host = "evil.example:8080"
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign host: status %d, want 403", label, resp.StatusCode)
		}
		// 3. Issued key with a foreign Origin is refused.
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withKey(req)
			req.Header.Set("Origin", "http://evil.example")
		})
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s foreign origin: status %d, want 403", label, resp.StatusCode)
		}
		// 4. State-changing requests need a loopback Origin; GET/HEAD do not.
		if route.method != http.MethodGet {
			resp = fixture.doWithoutOrigin(route.method, route.target, body(), func(req *http.Request) {
				fixture.withKey(req)
			})
			resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("%s without Origin: status %d, want 403", label, resp.StatusCode)
			}
		}
		// 5. Key + loopback Origin reaches the handler (never 401/403).
		resp = fixture.do(route.method, route.target, body(), func(req *http.Request) {
			fixture.withKey(req)
		})
		assertSecurityHeaders(t, resp, label+" accepted")
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			t.Fatalf("%s with key: status %d, want a handler answer", label, resp.StatusCode)
		}
	}
}

// TestConfigRoutesRejectOversizedBodies pins the 1 MiB cap on the JSON routes:
// a huge valid-JSON body is a 4xx, never a 5xx, and changes nothing.
func TestConfigRoutesRejectOversizedBodies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	web.ConfigureConfig(web.ConfigWiring{Service: svc})
	t.Cleanup(web.ResetConfigWiring)
	fixture := newSecurityFixture(t)
	oversized := func() io.Reader {
		return strings.NewReader(`{"key":"ui.theme","value":"` + strings.Repeat("x", securityBodyCap+1) + `"}`)
	}
	for _, route := range []securityRoute{
		{http.MethodPost, "/api/config"},
		{http.MethodPost, "/api/config/secrets"},
		{http.MethodPost, "/api/config/models"},
		{http.MethodPatch, "/api/config/models/default"},
		{http.MethodPost, "/api/config/profiles"},
	} {
		resp := fixture.do(route.method, route.target, oversized(), func(r *http.Request) {
			fixture.withKey(r)
		})
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%s oversized: status %d, want 4xx (%s)", route.target, resp.StatusCode, raw)
		}
		if strings.Contains(string(raw), "xxxxxxxxxx") {
			t.Errorf("%s oversized: error echoes the body", route.target)
		}
	}
	cfg, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Theme != "amber" {
		t.Fatalf("oversized body changed the config: theme %q", cfg.UI.Theme)
	}
}
