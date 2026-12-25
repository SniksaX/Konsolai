package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/session"
	"github.com/SniksaX/Konsolai/internal/turn"
)

// settingsServer is one real web server over httptest with a temp config file,
// a temp HOME for the secrets file, and a change log buffer.
type settingsServer struct {
	srv    *Server
	base   string
	client *http.Client
	log    *bytes.Buffer
	svc    *configsvc.Service
	path   string
	home   string
	probe  func(context.Context, string, config.Model) llm.ProbeResult
}

// newSettingsServer builds the server and wires a temp config service. A nil
// probe keeps the fake model probe answering online at a fixed latency.
func newSettingsServer(t *testing.T, body string) *settingsServer {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	svc := configsvc.New(configsvc.Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatalf("load config: %v", err)
	}
	home := filepath.Join(dir, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	ss := &settingsServer{path: path, home: home, svc: svc}
	ss.probe = func(context.Context, string, config.Model) llm.ProbeResult {
		return llm.ProbeResult{Kind: llm.ProbeOK, Latency: 7 * time.Millisecond}
	}
	ConfigureConfig(ConfigWiring{Service: svc, Probe: ss.probe})
	t.Cleanup(ResetConfigWiring)
	logw := &bytes.Buffer{}
	srv, err := New(Options{
		Sessions: session.NewMemory(session.MemoryOptions{}), CWD: dir, Profile: "default",
		History: "not-saved", Approval: "ask", Port: 0, Token: "exchange-token",
		Dist: distFS(), LogWriter: logw,
		StartTurn: func(context.Context, TurnRequest, event.Sink, interaction.Interactor) turn.Result {
			return turn.Result{}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ss.srv = srv
	ss.log = logw
	ss.client, ss.base = exchange(t, srv.Handler())
	return ss
}

// do performs one request and returns the response and body.
func (ss *settingsServer) do(t *testing.T, method, target string, body string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	resp, err := ss.client.Do(mustRequest(t, method, ss.base+target, reader))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return resp, raw
}

func mustRequest(t *testing.T, method, url string, body io.Reader) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

// decode unmarshals a JSON response body.
func decode[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return v
}

type configResponse struct {
	Sections []struct {
		Name string `json:"name"`
		Keys []struct {
			Key           string          `json:"key"`
			Value         json.RawMessage `json:"value"`
			Default       json.RawMessage `json:"default"`
			Type          string          `json:"type"`
			Description   string          `json:"description"`
			Source        string          `json:"source"`
			Editable      bool            `json:"editable"`
			RestartNeeded bool            `json:"restart_needed"`
			Limits        map[string]any  `json:"limits"`
			Options       []string        `json:"options"`
			Set           *bool           `json:"set"`
			Note          string          `json:"note"`
		} `json:"keys"`
	} `json:"sections"`
}

// TestConfigGETListsEverySchemaKey pins the response to the config key table:
// every key appears exactly once, with its description, default, type and a
// source, and no secret value is ever present.
func TestConfigGETListsEverySchemaKey(t *testing.T) {
	ss := newSettingsServer(t, "")
	resp, raw := ss.do(t, http.MethodGet, "/api/config", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/config: %d %s", resp.StatusCode, raw)
	}
	body := decode[configResponse](t, raw)
	if len(body.Sections) == 0 {
		t.Fatal("no sections")
	}
	rows := map[string]json.RawMessage{}
	for _, section := range body.Sections {
		if section.Name == "" || len(section.Keys) == 0 {
			t.Errorf("empty section %q", section.Name)
		}
		for _, row := range section.Keys {
			if _, dup := rows[row.Key]; dup {
				t.Errorf("duplicate key %q", row.Key)
			}
			rows[row.Key] = row.Value
			if row.Description == "" {
				t.Errorf("%s: empty description", row.Key)
			}
			if row.Source == "" {
				t.Errorf("%s: empty source", row.Key)
			}
			if row.Value == nil && row.Set == nil {
				t.Errorf("%s: neither a value nor a set flag", row.Key)
			}
		}
	}
	for _, k := range config.Keys() {
		if _, ok := rows[k.Path]; !ok {
			t.Errorf("schema key %s missing from /api/config", k.Path)
		}
	}
	// The model roles belong to the models section, not a "roles" one.
	if _, ok := rows["roles.main"]; !ok {
		t.Error("roles.main missing")
	}
}

// TestConfigGETValuesDefaultsAndConstraints checks one ordinary key and the
// database secret row in detail.
func TestConfigGETValuesDefaultsAndConstraints(t *testing.T) {
	ss := newSettingsServer(t, "")
	_, raw := ss.do(t, http.MethodGet, "/api/config", "")
	body := decode[configResponse](t, raw)
	rows := map[string]struct {
		Value    json.RawMessage
		Default  json.RawMessage
		Type     string
		Editable bool
		Options  []string
		Set      *bool
		Limits   map[string]any
	}{}
	for _, section := range body.Sections {
		for _, row := range section.Keys {
			rows[row.Key] = struct {
				Value    json.RawMessage
				Default  json.RawMessage
				Type     string
				Editable bool
				Options  []string
				Set      *bool
				Limits   map[string]any
			}{row.Value, row.Default, row.Type, row.Editable, row.Options, row.Set, row.Limits}
		}
	}
	theme := rows["ui.theme"]
	if theme.Type != "select" {
		t.Errorf("ui.theme type %q, want select", theme.Type)
	}
	if string(theme.Value) != `"amber"` || string(theme.Default) != `"amber"` {
		t.Errorf("ui.theme value/default %s/%s", theme.Value, theme.Default)
	}
	if len(theme.Options) != len(config.ThemeNames) {
		t.Errorf("ui.theme options %v", theme.Options)
	}
	db := rows["database.url"]
	if db.Type != "secret" {
		t.Errorf("database.url type %q, want secret", db.Type)
	}
	if db.Value != nil {
		t.Errorf("database.url leaked its value: %s", db.Value)
	}
	if db.Set == nil || db.Editable {
		t.Errorf("database.url set=%v editable=%v", db.Set, db.Editable)
	}
	lines := rows["ui.display_lines"]
	if lines.Type != "number" || string(lines.Value) != "60" {
		t.Errorf("ui.display_lines %q %s", lines.Type, lines.Value)
	}
	if lines.Limits == nil || lines.Limits["min"] == nil {
		t.Errorf("ui.display_lines limits %v", lines.Limits)
	}
	if rows["ui.banner"].Type != "switch" {
		t.Errorf("ui.banner type %q, want switch", rows["ui.banner"].Type)
	}
	if rows["safety.extra_read_deny"].Type != "list" {
		t.Errorf("safety.extra_read_deny type %q, want list", rows["safety.extra_read_deny"].Type)
	}
}

// TestConfigGETReportsFileSourceAndEnvironmentReadOnly checks source tracking and
// the read-only note on an environment-overridden key.
func TestConfigGETReportsFileSourceAndEnvironmentReadOnly(t *testing.T) {
	t.Setenv("KONSOLAI_BUILD_THINKING", "until_plan")
	ss := newSettingsServer(t, "# header defaults:\ndefaults:\n  ui:\n    theme: jade   # inline\n")
	_, raw := ss.do(t, http.MethodGet, "/api/config", "")
	body := decode[configResponse](t, raw)
	sources := map[string]struct {
		Source   string
		Editable bool
		Note     string
	}{}
	for _, section := range body.Sections {
		for _, row := range section.Keys {
			sources[row.Key] = struct {
				Source   string
				Editable bool
				Note     string
			}{row.Source, row.Editable, row.Note}
		}
	}
	if got := sources["ui.theme"]; got.Source != "file" || !got.Editable {
		t.Errorf("ui.theme source %+v, want file and editable", got)
	}
	if got := sources["agent.build_thinking"]; got.Source != "environment" || got.Editable || !strings.Contains(got.Note, "KONSOLAI_BUILD_THINKING") {
		t.Errorf("agent.build_thinking source %+v, want environment read-only note", got)
	}
}

// TestConfigPOSTWritesThroughTheService checks a successful write, the response
// shape and comment preservation.
func TestConfigPOSTWritesThroughTheService(t *testing.T) {
	ss := newSettingsServer(t, "# keep me\ndefaults:\n  ui:\n    theme: amber   # inline\n")
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"ui.theme","value":"jade"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST config: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Key           string `json:"key"`
		Value         string `json:"value"`
		Source        string `json:"source"`
		RestartNeeded bool   `json:"restart_needed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Key != "ui.theme" || out.Value != "jade" || out.Source != "file" || out.RestartNeeded {
		t.Fatalf("response %+v", out)
	}
	file, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), "# keep me") || !strings.Contains(string(file), "# inline") {
		t.Fatalf("comments lost:\n%s", file)
	}
	cfg, err := ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UI.Theme != "jade" {
		t.Fatalf("saved theme %q", cfg.UI.Theme)
	}
	if !strings.Contains(ss.log.String(), "config change: ui.theme") {
		t.Errorf("change not logged: %q", ss.log.String())
	}
	if strings.Contains(ss.log.String(), "jade") {
		t.Errorf("log carries the value: %q", ss.log.String())
	}
}

// TestConfigPOSTValidation covers unknown keys, invalid values, invalid types
// and role writes through the ordinary key table.
func TestConfigPOSTValidation(t *testing.T) {
	ss := newSettingsServer(t, "")
	cases := []struct {
		name   string
		body   string
		status int
	}{
		{"unknown key", `{"key":"nope.key","value":1}`, http.StatusBadRequest},
		{"invalid range", `{"key":"ui.ctx_warn_pct","value":500}`, http.StatusBadRequest},
		{"wrong type", `{"key":"ui.banner","value":"yes"}`, http.StatusBadRequest},
		{"invalid enum", `{"key":"agent.approve","value":"sometimes"}`, http.StatusBadRequest},
		{"malformed body", `{"key":`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		resp, raw := ss.do(t, http.MethodPost, "/api/config", tc.body)
		if resp.StatusCode != tc.status {
			t.Errorf("%s: status %d, want %d (%s)", tc.name, resp.StatusCode, tc.status, raw)
		}
	}
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"agent.approve","value":"all_safe"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("valid role write: %d %s", resp.StatusCode, raw)
	}
	cfg, err := ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agent.Approve != "all_safe" {
		t.Fatalf("approval %q", cfg.Agent.Approve)
	}
	// The model role choices are ordinary key-table writes.
	resp, raw = ss.do(t, http.MethodPost, "/api/config", `{"key":"roles.fast","value":"default"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("role write: %d %s", resp.StatusCode, raw)
	}
	cfg, err = ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Roles.Fast != "default" {
		t.Fatalf("roles.fast %q, want default", cfg.Roles.Fast)
	}
}

// TestConfigPOSTReadOnlyEnvironment refuses a write to an environment-held key
// without touching the file.
func TestConfigPOSTReadOnlyEnvironment(t *testing.T) {
	t.Setenv("KONSOLAI_BUILD_THINKING", "until_plan")
	ss := newSettingsServer(t, "# header\ndefaults:\n  agent:\n    approve: ask\n")
	before, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"agent.build_thinking","value":"plan_step"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("environment key write: %d %s", resp.StatusCode, raw)
	}
	if !strings.Contains(string(raw), "read only") {
		t.Errorf("message %s, want read only", raw)
	}
	after, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("file changed:\nbefore:%s\nafter:%s", before, after)
	}
}

// TestConfigPOSTSecretKeysAreForbidden keeps every secret write off the ordinary
// config route.
func TestConfigPOSTSecretKeysAreForbidden(t *testing.T) {
	ss := newSettingsServer(t, "")
	for _, key := range []string{"database.url", "secrets.default"} {
		resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"`+key+`","value":"postgres://`+`u:p@localhost/db"}`)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403 (%s)", key, resp.StatusCode, raw)
		}
		if strings.Contains(string(raw), "postgres://") {
			t.Errorf("%s: body echoes the value: %s", key, raw)
		}
	}
}

// TestConfigPOSTListWritesSequence covers the JSON list path (the terminal's
// scalar writer cannot express it).
func TestConfigPOSTListWritesSequence(t *testing.T) {
	ss := newSettingsServer(t, "# keep\ndefaults:\n  ui:\n    theme: amber\n")
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"language.languages","value":["en","fr","de"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list write: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		Value []string `json:"value"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Join(out.Value, ",") != "en,fr,de" {
		t.Fatalf("value %v", out.Value)
	}
	file, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), "# keep") || !strings.Contains(string(file), "- de") {
		t.Fatalf("file after list write:\n%s", file)
	}
	cfg, err := ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.Language.Languages, ",") != "en,fr,de" {
		t.Fatalf("saved languages %v", cfg.Language.Languages)
	}
}

// TestConfigPOSTRestartNeeded reports the restart flag for a restart-only key.
func TestConfigPOSTRestartNeeded(t *testing.T) {
	ss := newSettingsServer(t, "")
	resp, raw := ss.do(t, http.MethodPost, "/api/config", `{"key":"memory.enabled","value":false}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart key write: %d %s", resp.StatusCode, raw)
	}
	var out struct {
		RestartNeeded bool `json:"restart_needed"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if !out.RestartNeeded {
		t.Fatal("memory.enabled is restart-only but restart_needed is false")
	}
}

// TestConfigSecretsAreWriteOnly stores one key under a temp HOME and checks the
// listing, the response and the logs never carry it.
func TestConfigSecretsAreWriteOnly(t *testing.T) {
	ss := newSettingsServer(t, "")
	secret := "sk-" + "test-only-secret-value"
	resp, raw := ss.do(t, http.MethodPost, "/api/config/secrets", `{"name":"default","value":"`+secret+`"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST stored credential: %d %s", resp.StatusCode, raw)
	}
	if len(raw) != 0 {
		t.Errorf("credential response body %q", raw)
	}
	if strings.Contains(string(raw), secret) || strings.Contains(ss.log.String(), secret) {
		t.Fatalf("credential echoed in response or log: body=%q log=%q", raw, ss.log.String())
	}
	// The stored file is under the temp HOME, never the real one.
	secretsPath := filepath.Join(ss.home, ".config", "konsolai", "secrets")
	stored, err := os.ReadFile(secretsPath)
	if err != nil {
		t.Fatalf("secrets file: %v", err)
	}
	if !strings.Contains(string(stored), "default="+secret) {
		t.Fatalf("secrets file missing the key: %q", stored)
	}
	_, listRaw := ss.do(t, http.MethodGet, "/api/config/secrets", "")
	var list struct {
		Secrets []struct {
			Name string `json:"name"`
			Set  bool   `json:"set"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(listRaw, &list); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, entry := range list.Secrets {
		if strings.Contains(entry.Name, secret) {
			t.Fatal("secret leaked into the name")
		}
		if entry.Name == "default" {
			seen = true
			if !entry.Set {
				t.Error("default key reports set=false after a write")
			}
		}
	}
	if !seen {
		t.Fatalf("default model missing from the listing: %s", listRaw)
	}
	// Invalid names and empty values are refused.
	for _, body := range []string{
		`{"name":"nope","value":"x"}`,
		`{"name":"default","value":""}`,
		`{"name":"","value":"x"}`,
	} {
		resp, _ := ss.do(t, http.MethodPost, "/api/config/secrets", body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", body, resp.StatusCode)
		}
	}
	// The key of the web search is no model, and is listed too.
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/secrets", `{"name":"exa_search","value":"`+secret+`"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("search key: %d %s", resp.StatusCode, raw)
	}
	if _, raw := ss.do(t, http.MethodGet, "/api/config/secrets", ""); !strings.Contains(string(raw), `{"name":"exa_search","set":true}`) || strings.Contains(string(raw), secret) {
		t.Errorf("listing %s", raw)
	}
}

// TestConfigProfilesListsWritesAndRefuses checks the conservative profile
// switch.
func TestConfigProfilesListsWritesAndRefuses(t *testing.T) {
	ss := newSettingsServer(t, `# keep
default_profile: alpha
profiles:
  alpha:
    ui:
      theme: jade
  beta:
    ui:
      theme: mono
`)
	resp, raw := ss.do(t, http.MethodGet, "/api/config/profiles", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET profiles: %d %s", resp.StatusCode, raw)
	}
	var got struct {
		Current  string   `json:"current"`
		Profiles []string `json:"profiles"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Current != "alpha" || strings.Join(got.Profiles, ",") != "default,alpha,beta" {
		t.Fatalf("profiles %+v", got)
	}
	resp, raw = ss.do(t, http.MethodPost, "/api/config/profiles", `{"name":"beta"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST profile: %d %s", resp.StatusCode, raw)
	}
	var switched struct {
		Current       string `json:"current"`
		RestartNeeded bool   `json:"restart_needed"`
	}
	if err := json.Unmarshal(raw, &switched); err != nil {
		t.Fatal(err)
	}
	if switched.Current != "beta" || !switched.RestartNeeded {
		t.Fatalf("switch %+v", switched)
	}
	file, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), "# keep") || !strings.Contains(string(file), "default_profile: beta") {
		t.Fatalf("file after switch:\n%s", file)
	}
	// Unknown profile and environment-fixed profile are refused.
	if resp, _ := ss.do(t, http.MethodPost, "/api/config/profiles", `{"name":"nope"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown profile status %d", resp.StatusCode)
	}
	t.Setenv("KONSOLAI_PROFILE", "alpha")
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/profiles", `{"name":"beta"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("environment-fixed profile status %d (%s)", resp.StatusCode, raw)
	}
}

// TestAboutReportsPathsOnly checks the About payload and that no credential
// crosses it.
func TestAboutReportsPathsOnly(t *testing.T) {
	dsn := "postgres://" + "user:secret-pass@localhost:5432/db"
	ss := newSettingsServer(t, "defaults:\n  database:\n    url: "+dsn+"\n")
	resp, raw := ss.do(t, http.MethodGet, "/api/about", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/about: %d %s", resp.StatusCode, raw)
	}
	var about struct {
		Version        string `json:"version"`
		ConfigPath     string `json:"config_path"`
		StatePath      string `json:"state_path"`
		SecretsPath    string `json:"secrets_path"`
		DatabaseURLSet bool   `json:"database_url_set"`
	}
	if err := json.Unmarshal(raw, &about); err != nil {
		t.Fatal(err)
	}
	if about.ConfigPath != ss.path {
		t.Errorf("config_path %q, want %q", about.ConfigPath, ss.path)
	}
	if !strings.Contains(about.StatePath, "konsolai") {
		t.Errorf("state_path %q", about.StatePath)
	}
	if !strings.HasPrefix(about.SecretsPath, ss.home) {
		t.Errorf("secrets_path %q, want under %q", about.SecretsPath, ss.home)
	}
	if !about.DatabaseURLSet {
		t.Error("database_url_set false with a DSN configured")
	}
	if strings.Contains(string(raw), "secret-pass") || strings.Contains(string(raw), "postgres://") {
		t.Fatalf("about leaks the DSN: %s", raw)
	}
}
