package web_test

import (
	"strings"
	"testing"
)

// WEB-28 Q13: the page keeps the strict CSP. index.html no longer carries an
// inline <style> or inline <script> (it uses the render-blocking app.css link),
// so the served policy must keep style-src 'self' and script-src 'self' with no
// 'unsafe-inline'. This is a regression guard: it passes before and after the
// index.html fix and fails if anyone loosens the policy to ship inline code.
func TestServedCSPHasNoUnsafeInline(t *testing.T) {
	server := startApprovalServer(t)
	resp, err := server.browser.Get(server.base + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("the served response has no Content-Security-Policy")
	}
	directives := map[string]string{}
	for _, part := range strings.Split(csp, ";") {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 {
			continue
		}
		directives[fields[0]] = strings.Join(fields[1:], " ")
	}
	for _, name := range []string{"style-src", "script-src"} {
		value, ok := directives[name]
		if !ok {
			t.Fatalf("the CSP has no %s directive: %q", name, csp)
		}
		if !strings.Contains(value, "'self'") {
			t.Fatalf("%s does not allow 'self': %q", name, value)
		}
		if strings.Contains(value, "unsafe-inline") {
			t.Fatalf("%s allows 'unsafe-inline': %q", name, value)
		}
		if strings.Contains(value, "unsafe-eval") {
			t.Fatalf("%s allows 'unsafe-eval': %q", name, value)
		}
		// img-src is the only directive that ships data:; the code directives
		// must not allow remote origins, a wildcard or inline data.
		for _, source := range []string{"http:", "https:", "*", "data:"} {
			if strings.Contains(value, source) {
				t.Fatalf("%s allows %q: %q", name, source, value)
			}
		}
	}
	if directives["style-src"] != "'self'" || directives["script-src"] != "'self'" {
		t.Fatalf("unexpected strict-CSP sources: style-src=%q script-src=%q", directives["style-src"], directives["script-src"])
	}
}
