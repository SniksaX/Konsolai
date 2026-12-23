package web

import (
	"net/http"
	"testing"
)

// TestSettingsPageSwitchesTheSandbox: "off" must reach the file as off, not
// with the quotes YAML text shows it in.
func TestSettingsPageSwitchesTheSandbox(t *testing.T) {
	ss := newSettingsServer(t, "defaults: {}\n")
	for value, off := range map[string]bool{"off": true, "auto": false} {
		if resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"safety.sandbox","value":"`+value+`"}`); resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", value, resp.StatusCode, raw)
		}
		if got := ss.svc.Snapshot(); got.SandboxOff() != off {
			t.Errorf("%s: %q", value, got.Safety.Sandbox)
		}
	}
	if resp, _ := ss.do(t, http.MethodPost, "/api/config", `{"key":"safety.sandbox","value":"of"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("of: %d", resp.StatusCode)
	}
}
