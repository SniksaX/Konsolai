package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

const keysConfig = `defaults:
  roles: {main: alpha}
  models:
    alpha: {endpoint: "http://127.0.0.1:9/v1"}
    beta: {endpoint: "http://127.0.0.1:9/v1"}
    both: {endpoint: "http://127.0.0.1:9/v1"}
    gamma: {endpoint: "http://127.0.0.1:9/v1"}
profiles:
  work:
    models:
      both: {endpoint: "http://127.0.0.1:9/v1"}
`

func newKeysServer(t *testing.T, stored ...string) *settingsServer {
	t.Helper()
	ss := newSettingsServer(t, keysConfig)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(ss.home, ".config"))
	for _, name := range stored {
		if err := config.WriteSecret(name, "value-of-"+name); err != nil {
			t.Fatal(err)
		}
	}
	return ss
}

func hasKey(name string) bool {
	_, ok := config.ReadSecret(name)
	return ok
}

func TestDeleteModelWithItsKey(t *testing.T) {
	ss := newKeysServer(t, "beta", "both", "gamma")
	for _, c := range []struct {
		target    string
		status    int
		key       string
		keyStays  bool
		modelStay bool
	}{
		{"both?key=delete", http.StatusConflict, "both", true, true},
		{"beta?key=yes", http.StatusBadRequest, "beta", true, true},
		{"beta?key=delete", http.StatusNoContent, "beta", false, false},
		{"gamma", http.StatusNoContent, "gamma", true, false},
	} {
		resp, raw := ss.do(t, http.MethodDelete, "/api/config/models/"+c.target, "")
		if resp.StatusCode != c.status || strings.Contains(string(raw), "value-of") {
			t.Fatalf("%s: %d %s", c.target, resp.StatusCode, raw)
		}
		cfg, err := ss.svc.Load()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := cfg.Models[c.key]; ok != c.modelStay || hasKey(c.key) != c.keyStays {
			t.Fatalf("%s: model %v, key %v", c.target, ok, hasKey(c.key))
		}
	}
}

func TestUnusedKeys(t *testing.T) {
	ss := newKeysServer(t, "alpha", "both", "old", config.SearchKeyName)
	unused := func() []string {
		t.Helper()
		resp, raw := ss.do(t, http.MethodGet, "/api/config/secrets", "")
		var body struct{ Unused []string }
		if err := json.Unmarshal(raw, &body); err != nil || resp.StatusCode != http.StatusOK || body.Unused == nil {
			t.Fatalf("%d %s %v", resp.StatusCode, raw, err)
		}
		if strings.Contains(string(raw), "value-of") {
			t.Fatal("the answer has a key")
		}
		return body.Unused
	}
	if got := unused(); len(got) != 1 || got[0] != "old" {
		t.Fatalf("unused %q", got)
	}
	for name, want := range map[string]int{
		"alpha": http.StatusConflict, "both": http.StatusConflict, config.SearchKeyName: http.StatusConflict,
		"nobody": http.StatusNotFound, "old": http.StatusNoContent,
	} {
		resp, raw := ss.do(t, http.MethodDelete, "/api/config/secrets/"+name, "")
		if resp.StatusCode != want || strings.Contains(string(raw), "value-of") {
			t.Fatalf("%s: %d %s", name, resp.StatusCode, raw)
		}
		if hasKey(name) != (want == http.StatusConflict) {
			t.Fatalf("%s: stored %v", name, hasKey(name))
		}
	}
	if got := unused(); len(got) != 0 {
		t.Fatalf("unused after the delete %q", got)
	}
	if strings.Contains(ss.log.String(), "value-of") {
		t.Fatal("the log has a key")
	}
}
