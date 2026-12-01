package web_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// browserWithoutOrigin reuses the authenticated cookie jar but sends no Origin
// header, which is exactly what a malicious cross-site form POST can do.
func browserWithoutOrigin(server *approvalServer) *http.Client {
	return &http.Client{
		Jar: server.browser.Jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// doNoOrigin performs one request without an Origin header.
func doNoOrigin(t *testing.T, client *http.Client, method, target string, body []byte) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// assertForbiddenOrigin asserts the standard contract error for a missing
// Origin header.
func assertForbiddenOrigin(t *testing.T, status int, raw []byte) {
	t.Helper()
	if status != http.StatusForbidden {
		t.Fatalf("status %d body %s, want 403", status, raw)
	}
	var out struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, raw)
	}
	if out.Error.Code != "forbidden" || out.Error.Message != "origin header is required" {
		t.Fatalf("error body %+v (%s), want forbidden/origin header is required", out.Error, raw)
	}
}

// TestCSRFRequiresOriginOnMutations covers the CSRF rule: every state-changing
// route requires the cookie AND a matching loopback Origin; a missing Origin is
// a 403 before any handler, while the cookie is checked first (no cookie → 401)
// and GETs (including SSE) still need only the cookie.
func TestCSRFRequiresOriginOnMutations(t *testing.T) {
	server, ctrl := startControlledServer(t)
	anonymous := &http.Client{}
	authenticated := browserWithoutOrigin(server)

	// Cookie first: a request with neither cookie nor Origin is 401, not 403.
	if status, raw := doNoOrigin(t, anonymous, http.MethodPost, server.base+"/api/turns", []byte(`{"text":"x"}`)); status != http.StatusUnauthorized {
		t.Fatalf("no cookie and no origin: status %d body %s, want 401", status, raw)
	}

	// A state-changing request with a cookie but no Origin is refused.
	turnID, _ := server.postTurnIDs("hello", "")
	select {
	case <-ctrl.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the turn never started")
	}
	stream := server.openEventsForTurn(turnID)
	defer stream.close()

	for _, tc := range []struct {
		method string
		path   string
		body   []byte
	}{
		{http.MethodPost, "/api/turns", []byte(`{"text":"second"}`)},
		{http.MethodPost, "/api/turns/" + turnID + "/answer", []byte(`{"question_id":"q","decision":"approve"}`)},
		{http.MethodPost, "/api/turns/" + turnID + "/cancel", nil},
		{http.MethodPost, "/api/turns/active/cancel", nil},
		{http.MethodPatch, "/api/turns/active", []byte(`{}`)},
		{http.MethodDelete, "/api/turns/active", nil},
	} {
		status, raw := doNoOrigin(t, authenticated, tc.method, server.base+tc.path, tc.body)
		assertForbiddenOrigin(t, status, raw)
	}
	// Nothing was cancelled by the refused requests: the turn is still active
	// and can be stopped with a proper browser request.
	if status, active := server.getActiveTurn(); status != http.StatusOK || active.TurnID != turnID {
		t.Fatalf("active turn after refused requests: status %d %+v", status, active)
	}
	if status := postEmpty(t, server, "/api/turns/active/cancel"); status != http.StatusNoContent {
		t.Fatalf("browser cancel: status %d", status)
	}
	assertSingleAbort(t, stream.collectUntilClosed())

	// A foreign Origin is still refused with its own message.
	foreign, err := http.NewRequest(http.MethodPost, server.base+"/api/turns", strings.NewReader(`{"text":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	foreign.Header.Set("Origin", "http://evil.example")
	resp, err := server.browser.Do(foreign)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(raw), "origin is not allowed") {
		t.Fatalf("foreign origin: status %d body %s", resp.StatusCode, raw)
	}

	// GETs stay cookie-gated and Origin-free, including the SSE stream.
	bootstrap := browserWithoutOrigin(server)
	if status, raw := doNoOrigin(t, bootstrap, http.MethodGet, server.base+"/api/bootstrap", nil); status != http.StatusOK {
		t.Fatalf("GET bootstrap without origin: status %d body %s, want 200", status, raw)
	}
}
