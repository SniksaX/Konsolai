package web

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
)

type modelsResponse struct {
	Models []struct {
		Name           string   `json:"name"`
		Model          string   `json:"model"`
		Endpoint       string   `json:"endpoint"`
		Remote         bool     `json:"remote"`
		KeySet         bool     `json:"key_set"`
		Roles          []string `json:"roles"`
		PriceIn        float64  `json:"price_in"`
		PriceOut       float64  `json:"price_out"`
		ThinkingKwargs bool     `json:"thinking_kwargs"`
		Context        int      `json:"context"`
	} `json:"models"`
	Roles struct {
		Main string  `json:"main"`
		Fast *string `json:"fast"`
	} `json:"roles"`
	Providers []string `json:"providers"`
}

// getModels fetches and decodes the model list.
func getModels(t *testing.T, ss *settingsServer) modelsResponse {
	t.Helper()
	resp, raw := ss.do(t, http.MethodGet, "/api/config/models", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET models: %d %s", resp.StatusCode, raw)
	}
	return decode[modelsResponse](t, raw)
}

// TestConfigModelsGETListsNamesRolesAndNoKey checks the list shape and that no
// endpoint key crosses it.
func TestConfigModelsGETListsNamesRolesAndNoKey(t *testing.T) {
	ss := newSettingsServer(t, "")
	body := getModels(t, ss)
	if len(body.Models) != 1 || body.Models[0].Name != "default" {
		t.Fatalf("models %+v", body.Models)
	}
	if body.Roles.Main != "default" || body.Roles.Fast != nil {
		t.Fatalf("roles %+v", body.Roles)
	}
	if len(body.Providers) == 0 {
		t.Fatal("no provider list")
	}
	if strings.Contains(strings.Join(body.Providers, ","), "api_key") {
		t.Fatal("providers list looks like key material")
	}
}

// TestConfigModelsMasksEndpointPassword keeps an embedded endpoint password out
// of the page response.
func TestConfigModelsMasksEndpointPassword(t *testing.T) {
	ss := newSettingsServer(t, "defaults:\n  models:\n    default:\n      endpoint: http://user:endpoint-secret@127.0.0.1:8000/v1\n      model: m\n  roles:\n    main: default\n")
	resp, raw := ss.do(t, http.MethodGet, "/api/config/models", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET models: %d %s", resp.StatusCode, raw)
	}
	if strings.Contains(string(raw), "endpoint-secret") {
		t.Fatalf("response leaks the endpoint password: %s", raw)
	}
	var body modelsResponse
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Models[0].Endpoint, "***") {
		t.Fatalf("endpoint not masked: %q", body.Models[0].Endpoint)
	}
}

// TestConfigModelsAddEditDelete walks the whole model edit path and checks the
// roles and the file comments stay consistent.
func TestConfigModelsAddEditDelete(t *testing.T) {
	ss := newSettingsServer(t, "# keep me\ndefaults:\n  ui:\n    theme: amber   # inline\n")
	// Add a fast model.
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"work","endpoint":"http://127.0.0.1:9000/v1","model":"m","roles":["fast"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add model: %d %s", resp.StatusCode, raw)
	}
	var added struct {
		Name   string   `json:"name"`
		Roles  []string `json:"roles"`
		Remote bool     `json:"remote"`
	}
	if err := json.Unmarshal(raw, &added); err != nil {
		t.Fatal(err)
	}
	if added.Name != "work" || strings.Join(added.Roles, ",") != "fast" || added.Remote {
		t.Fatalf("added %+v", added)
	}
	list := getModels(t, ss)
	if list.Roles.Fast == nil || *list.Roles.Fast != "work" {
		t.Fatalf("roles after add %+v", list.Roles)
	}
	file, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), "# keep me") || !strings.Contains(string(file), "# inline") {
		t.Fatalf("comments lost:\n%s", file)
	}
	// Edit fields without touching the endpoint or the role.
	resp, raw = ss.do(t, http.MethodPatch, "/api/config/models/work", `{"context":8192,"price_in":0.5}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("edit model: %d %s", resp.StatusCode, raw)
	}
	cfg, err := ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Models["work"].Context != 8192 || cfg.Models["work"].PriceIn != 0.5 {
		t.Fatalf("edited model %+v", cfg.Models["work"])
	}
	if cfg.Roles.Fast != "work" {
		t.Fatalf("role cleared by edit: %+v", cfg.Roles)
	}
	for _, body := range []string{`{"context":100}`, `{"context":-1}`} {
		if resp, raw = ss.do(t, http.MethodPatch, "/api/config/models/work", body); resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "the context window is a number of tokens from 4096") {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, raw)
		}
	}
	// Delete the fast model: the role is unassigned in the same request.
	resp, raw = ss.do(t, http.MethodDelete, "/api/config/models/work", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete model: %d %s", resp.StatusCode, raw)
	}
	cfg, err = ss.svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Models["work"]; ok || cfg.Roles.Fast != "" {
		t.Fatalf("delete left %+v", cfg.Roles)
	}
	if !strings.Contains(ss.log.String(), "config change: models.work") {
		t.Errorf("model change not logged: %q", ss.log.String())
	}
}

// TestConfigModelsAddProviderPreset applies a provider preset on add.
func TestConfigModelsAddProviderPreset(t *testing.T) {
	ss := newSettingsServer(t, "")
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"cloud","provider":"openai"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("provider add: %d %s", resp.StatusCode, raw)
	}
	var row struct {
		Endpoint string `json:"endpoint"`
		Remote   bool   `json:"remote"`
		KeySet   bool   `json:"key_set"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.Endpoint, "openai.com") || !row.Remote || row.KeySet {
		t.Fatalf("provider row %+v", row)
	}
}

// TestConfigModelsDeleteRules covers the last-model and main-role guards.
func TestConfigModelsDeleteRules(t *testing.T) {
	ss := newSettingsServer(t, "")
	if resp, raw := ss.do(t, http.MethodDelete, "/api/config/models/default", ""); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("delete only model: %d %s", resp.StatusCode, raw)
	}
	// A second model can exist next to the built-in default while the default
	// stays the main role.
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"work","endpoint":"http://127.0.0.1:9/v1"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("add model: %d %s", resp.StatusCode, raw)
	}
	if resp, raw := ss.do(t, http.MethodDelete, "/api/config/models/work", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete plain model: %d %s", resp.StatusCode, raw)
	}
	// Assign main to a file model, which retires the built-in default, then the
	// main model cannot be deleted.
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"main2","endpoint":"http://127.0.0.1:9/v1","roles":["main"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("add main: %d %s", resp.StatusCode, raw)
	}
	if resp, raw := ss.do(t, http.MethodDelete, "/api/config/models/main2", ""); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("delete main model: %d %s", resp.StatusCode, raw)
	}
}

// TestConfigModelsValidation refuses malformed add and edit bodies.
func TestConfigModelsValidation(t *testing.T) {
	ss := newSettingsServer(t, "")
	cases := []struct {
		method string
		target string
		body   string
		status int
	}{
		{"POST", "/api/config/models", `{"name":"bad.name","endpoint":"http://127.0.0.1:9/v1"}`, http.StatusBadRequest},
		{"POST", "/api/config/models", `{"name":"noendpoint"}`, http.StatusBadRequest},
		{"POST", "/api/config/models", `{"name":"default","endpoint":"http://127.0.0.1:9/v1"}`, http.StatusBadRequest},
		{"PATCH", "/api/config/models/missing", `{}`, http.StatusNotFound},
		{"POST", "/api/config/models", `{"name":"x","provider":"nope"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		resp, raw := ss.do(t, tc.method, tc.target, tc.body)
		if resp.StatusCode != tc.status {
			t.Errorf("%s %s: status %d, want %d (%s)", tc.method, tc.target, resp.StatusCode, tc.status, raw)
		}
	}
	// The main role cannot be unassigned by an edit.
	resp, raw := ss.do(t, http.MethodPatch, "/api/config/models/default", `{"roles":[]}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unassign main: %d %s", resp.StatusCode, raw)
	}
}

// The page can say how large the window is while it is not set: the provider's
// size comes with the row, the server's with the test of the model.
func TestConfigModelWindow(t *testing.T) {
	ss := newSettingsServer(t, "")
	add := func(body string) {
		t.Helper()
		if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", body); resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
			t.Fatalf("add: %d %s", resp.StatusCode, raw)
		}
	}
	add(`{"name":"ds","endpoint":"https://api.deepseek.com/v1","model":"deepseek-flash"}`)
	add(`{"name":"own","endpoint":"http://localhost:9/v1","model":"m"}`)
	_, raw := ss.do(t, http.MethodGet, "/api/config/models", "")
	var list struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	for _, m := range list.Models {
		n, known := m["provider_context"].(float64)
		if known != (m["name"] == "ds") || known && n < 100000 || m["context"] != 0.0 {
			t.Errorf("%s: context %v, provider_context %v", m["name"], m["context"], m["provider_context"])
		}
	}
	for want, res := range map[string]llm.ProbeResult{
		`"context":64000`: {Kind: llm.ProbeOK, Context: 64000}, `"context":0`: {Kind: llm.ProbeOK}, "": {Kind: llm.ProbeUnreachable},
	} {
		ConfigureConfig(ConfigWiring{Service: ss.svc, Probe: func(context.Context, string, config.Model) llm.ProbeResult { return res }})
		_, raw := ss.do(t, http.MethodPost, "/api/config/models/own/probe", "")
		if !strings.Contains(string(raw), want) || want == "" && strings.Contains(string(raw), "context") {
			t.Errorf("probe %s, want %q", raw, want)
		}
	}
}

// TestConfigModelProbe checks the injected probe mapping and the nil-probe
// checking state.
func TestConfigModelProbe(t *testing.T) {
	ss := newSettingsServer(t, "")
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models/default/probe", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("probe: %d %s", resp.StatusCode, raw)
	}
	var online struct {
		Status    string `json:"status"`
		LatencyMS *int64 `json:"latency_ms"`
	}
	if err := json.Unmarshal(raw, &online); err != nil {
		t.Fatal(err)
	}
	if online.Status != "online" || online.LatencyMS == nil || *online.LatencyMS != 7 {
		t.Fatalf("probe result %s", raw)
	}
	if strings.Contains(string(raw), "localhost:8000") {
		t.Fatalf("probe response leaks the endpoint: %s", raw)
	}
	// A failing probe maps to offline without exposing the error.
	ConfigureConfig(ConfigWiring{Service: ss.svc, Probe: func(context.Context, string, config.Model) llm.ProbeResult {
		return llm.ProbeResult{Kind: llm.ProbeUnreachable}
	}})
	resp, raw = ss.do(t, http.MethodPost, "/api/config/models/default/probe", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("failing probe: %d %s", resp.StatusCode, raw)
	}
	var offline struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(raw, &offline); err != nil {
		t.Fatal(err)
	}
	if offline.Status != "offline" {
		t.Fatalf("failing probe status %q", offline.Status)
	}
	// Without a probe the page sees checking and a null latency.
	ConfigureConfig(ConfigWiring{Service: ss.svc})
	resp, raw = ss.do(t, http.MethodPost, "/api/config/models/default/probe", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("checking probe: %d %s", resp.StatusCode, raw)
	}
	var checking struct {
		Status    string `json:"status"`
		LatencyMS *int64 `json:"latency_ms"`
	}
	if err := json.Unmarshal(raw, &checking); err != nil {
		t.Fatal(err)
	}
	if checking.Status != "checking" || checking.LatencyMS != nil {
		t.Fatalf("checking probe %s", raw)
	}
	// Unknown model is 404.
	if resp, _ := ss.do(t, http.MethodPost, "/api/config/models/nope/probe", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown model probe status %d", resp.StatusCode)
	}
}

// A daily limit is saved with the prices it needs, and taken away with 0.
func TestConfigModelsDayLimit(t *testing.T) {
	ss := newSettingsServer(t, "")
	add := `{"name":"work","endpoint":"https://203.0.113.9/v1","model":"m"}`
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", add); resp.StatusCode != http.StatusOK {
		t.Fatalf("add: %d %s", resp.StatusCode, raw)
	}
	for _, step := range []struct {
		body string
		code int
		want float64
	}{
		{`{"day_limit":2}`, http.StatusBadRequest, 0},
		{`{"day_limit":2,"price_in":1}`, http.StatusOK, 2},
		{`{"price_out":3}`, http.StatusOK, 2},
		{`{"price_in":0,"price_out":0}`, http.StatusBadRequest, 2},
		{`{"day_limit":-1}`, http.StatusBadRequest, 2},
		{`{"day_limit":0}`, http.StatusOK, 0},
	} {
		resp, raw := ss.do(t, http.MethodPatch, "/api/config/models/work", step.body)
		if resp.StatusCode != step.code {
			t.Fatalf("%s: %d %s", step.body, resp.StatusCode, raw)
		}
		if cfg, err := ss.svc.Load(); err != nil || cfg.Models["work"].DayLimit != step.want {
			t.Fatalf("%s: saved %+v %v", step.body, cfg.Models["work"], err)
		}
	}
}

// TestConfigModelsPriceCached: a body without the price keeps it, null unsets it.
func TestConfigModelsPriceCached(t *testing.T) {
	ss := newSettingsServer(t, "")
	value := func(raw []byte) string {
		t.Helper()
		row := decode[map[string]json.RawMessage](t, raw)
		return string(row["price_cached"])
	}
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"work","endpoint":"http://127.0.0.1:9000/v1","price_cached":0.07}`)
	if resp.StatusCode != http.StatusOK || value(raw) != "0.07" {
		t.Fatalf("add: %d %s", resp.StatusCode, raw)
	}
	for _, step := range []struct{ body, want string }{
		{`{"price_in":1}`, "0.07"},
		{`{"price_cached":0}`, "0"},
		{`{"price_cached":null}`, "null"},
		{`{"price_cached":0.5}`, "0.5"},
	} {
		if resp, raw := ss.do(t, http.MethodPatch, "/api/config/models/work", step.body); resp.StatusCode != http.StatusOK || value(raw) != step.want {
			t.Fatalf("%s: %d %s", step.body, resp.StatusCode, raw)
		}
	}
	for _, bad := range []string{`{"price_cached":-1}`, `{"price_cached":"cheap"}`} {
		if resp, raw := ss.do(t, http.MethodPatch, "/api/config/models/work", bad); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", bad, resp.StatusCode, raw)
		}
	}
	if cfg, err := ss.svc.Load(); err != nil || cfg.Models["work"].PriceCached == nil || *cfg.Models["work"].PriceCached != 0.5 {
		t.Fatalf("after refused bodies: %+v %v", cfg.Models["work"], err)
	}
}

func TestConfigModelsVision(t *testing.T) {
	ss := newSettingsServer(t, "")
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"work","endpoint":"http://127.0.0.1:9000/v1","vision":true}`); resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"vision":true`) {
		t.Fatalf("add: %d %s", resp.StatusCode, raw)
	}
	for _, step := range []struct{ body, want string }{
		{`{"price_in":1}`, `"vision":true`},
		{`{"vision":false}`, `"vision":false`},
		{`{"vision":null}`, ""},
	} {
		resp, raw := ss.do(t, http.MethodPatch, "/api/config/models/work", step.body)
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), step.want) || step.want == "" && strings.Contains(string(raw), "vision") {
			t.Fatalf("%s: %d %s", step.body, resp.StatusCode, raw)
		}
	}
}

// A model that is added without a price has the known one, and a price in the body counts.
func TestAddedModelHasTheKnownPrice(t *testing.T) {
	ss := newKeysServer(t)
	for body, want := range map[string]float64{
		`{"name":"known","endpoint":"https://api.deepseek.com/v1","model":"deepseek-flash"}`:                0.30,
		`{"name":"own","endpoint":"https://api.deepseek.com/v1","model":"deepseek-flash","price_in":2}`:     2,
		`{"name":"free","endpoint":"https://api.deepseek.com/v1","model":"deepseek-flash","price_in":0}`:    0,
		`{"name":"other","endpoint":"https://models.example/v1","model":"deepseek-flash","roles":["fast"]}`: 0,
	} {
		resp, raw := ss.do(t, http.MethodPost, "/api/config/models", body)
		var row struct {
			PriceIn float64 `json:"price_in"`
		}
		if err := json.Unmarshal(raw, &row); err != nil || resp.StatusCode != http.StatusOK || row.PriceIn != want {
			t.Errorf("%s: %d %s", body, resp.StatusCode, raw)
		}
	}
}
