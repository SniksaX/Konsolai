package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/memory"
)

// ConfigWiring connects the settings, models, secrets and about routes to the
// process configuration. The entry calls ConfigureConfig once before Serve;
// tests pass a temp-file service and a fake probe. A nil wiring still serves
// every route from the default config path with no live probe.
type ConfigWiring struct {
	// Service is the process config service (the same one the entry and the
	// turn runner use). Nil creates a service on the default config path.
	Service *configsvc.Service
	// Probe is the welcome-style model probe behind
	// POST /api/config/models/{name}/probe. Nil reports "checking".
	Probe func(ctx context.Context, name string, m config.Model) llm.ProbeResult
}

var configWiring atomic.Pointer[ConfigWiring]

// ConfigureConfig installs the process configuration wiring once.
func ConfigureConfig(w ConfigWiring) {
	cp := w
	configWiring.Store(&cp)
}

// ResetConfigWiring clears the wiring; tests use it to avoid shared state.
func ResetConfigWiring() { configWiring.Store(nil) }

var fallbackConfig struct {
	mu  sync.Mutex
	svc *configsvc.Service
}

// configService returns the process config service, or one over the default
// config path when the entry has not wired a service yet.
func (s *Server) configService() *configsvc.Service {
	if w := configWiring.Load(); w != nil && w.Service != nil {
		return w.Service
	}
	fallbackConfig.mu.Lock()
	defer fallbackConfig.mu.Unlock()
	if fallbackConfig.svc == nil {
		fallbackConfig.svc = configsvc.New(configsvc.Options{Profile: s.opts.Profile})
	}
	return fallbackConfig.svc
}

// loadConfig loads the effective profile through the wired service.
func (s *Server) loadConfig() (config.Config, *configsvc.Service, error) {
	svc := s.configService()
	cfg, err := svc.Load()
	return cfg, svc, err
}

// configLogWriter is the server log the config routes report changes to.
func (s *Server) configLogWriter() io.Writer {
	if s.opts.LogWriter != nil {
		return s.opts.LogWriter
	}
	return os.Stderr
}

// logConfigChange writes the one change log line; it carries the key name only.
func (s *Server) logConfigChange(key string) {
	fmt.Fprintf(s.configLogWriter(), "konsolai web: config change: %s\n", key)
}

// registerConfigRoutes mounts R9 (config, models, secrets, profiles, about).
func (s *Server) registerConfigRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/config", s.getConfig)
	mux.HandleFunc("POST /api/config", s.postConfig)
	mux.HandleFunc("GET /api/config/secrets", s.getConfigSecrets)
	mux.HandleFunc("POST /api/config/secrets", s.postConfigSecrets)
	mux.HandleFunc("DELETE /api/config/secrets/{name}", s.deleteConfigSecret)
	mux.HandleFunc("GET /api/config/models", s.getConfigModels)
	mux.HandleFunc("POST /api/config/models", s.postConfigModel)
	mux.HandleFunc("PATCH /api/config/models/{name}", s.patchConfigModel)
	mux.HandleFunc("DELETE /api/config/models/{name}", s.deleteConfigModel)
	mux.HandleFunc("POST /api/config/models/{name}/probe", s.probeConfigModel)
	mux.HandleFunc("GET /api/config/profiles", s.getConfigProfiles)
	mux.HandleFunc("POST /api/config/profiles", s.postConfigProfile)
	mux.HandleFunc("GET /api/about", s.getAbout)
}

// decodeJSONBody decodes one JSON body; the security middleware has already
// capped non-GET bodies at 1 MiB.
func decodeJSONBody(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes+1))
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

// configRequestRoots is the section order the settings page consumes: the
// contract order first, then the remaining key groups alphabetically, and the
// secret store last.
var configRequestRoots = []string{
	"models", "agent", "ui", "safety", "router", "memory", "rag",
	"database", "mcp", "privacy",
	"context", "docs", "fast", "language", "llm", "stats", "store", "tools",
}

// configSection maps a key path onto its settings section. The model entry keys
// live under roles.* in the file but belong to the models section on the page.
func configSection(path string) string {
	root := path
	if i := strings.IndexByte(root, '.'); i >= 0 {
		root = root[:i]
	}
	if root == "roles" {
		return "models"
	}
	return root
}

// keyWireType maps the key table kind onto the contract value type.
func keyWireType(k config.Key) string {
	switch {
	case k.Secret:
		return "secret"
	case k.Kind == config.KindBool:
		return "switch"
	case k.Kind == config.KindInt, k.Kind == config.KindDurationMS, k.Kind == config.KindFloat:
		return "number"
	case k.Kind == config.KindList:
		return "list"
	case k.Kind == config.KindEnum:
		return "select"
	}
	if k.Path == "ui.theme" || len(k.Allowed) > 0 {
		return "select"
	}
	return "text"
}

// keyOptions lists the choices of an enum key, themes included.
func keyOptions(k config.Key) []string {
	if k.Path == "ui.theme" {
		return append([]string(nil), config.ThemeNames...)
	}
	if len(k.Allowed) > 0 {
		return append([]string(nil), k.Allowed...)
	}
	return nil
}

// keyLimits returns the numeric bounds implied by the key's validation check.
func keyLimits(k config.Key) map[string]any {
	switch k.Check {
	case config.CheckPositive:
		return map[string]any{"min": 1}
	case config.CheckTeamRuns:
		return map[string]any{"min": 1, "max": config.MaxTeamRuns}
	case config.CheckNonNeg:
		return map[string]any{"min": 0}
	case config.CheckRatio, config.CheckRatioClosed, config.CheckTopP:
		return map[string]any{"min": 0, "max": 1}
	case config.CheckTemp:
		return map[string]any{"min": 0, "max": 2}
	case config.CheckWarnPct:
		return map[string]any{"min": 0, "max": 100}
	}
	return nil
}

// keyDefault returns the built-in value in its JSON shape.
func keyDefault(k config.Key) any {
	switch k.Kind {
	case config.KindBool:
		return k.Bool
	case config.KindInt, config.KindDurationMS:
		return k.Int
	case config.KindFloat:
		return k.Float
	case config.KindList:
		return append([]string{}, k.List...)
	case config.KindString, config.KindEnum:
		return k.Str
	}
	return nil
}

// keyValue returns the effective value in its JSON shape.
func keyValue(k config.Key, cfg config.Config) any {
	switch k.Kind {
	case config.KindBool:
		return k.GetBool(cfg)
	case config.KindInt, config.KindDurationMS:
		return k.GetInt(cfg)
	case config.KindFloat:
		return k.GetFloat(cfg)
	case config.KindList:
		return append([]string{}, k.GetList(cfg)...)
	case config.KindString, config.KindEnum:
		return k.GetStr(cfg)
	}
	return nil
}

// configKeyJSON builds one key row. A secret key never carries its value: it
// reports only whether a value is set.
func configKeyJSON(k config.Key, cfg config.Config, source string) map[string]any {
	row := map[string]any{
		"key":         k.Path,
		"type":        keyWireType(k),
		"description": k.Doc,
		"editable":    true,
		"source":      source,
	}
	if k.Apply == config.ApplyRestart {
		row["restart_needed"] = true
	} else {
		row["restart_needed"] = false
	}
	if source == "environment" || source == "flag" {
		row["editable"] = false
		if k.Env != "" {
			row["note"] = "set by " + k.Env
		} else {
			row["note"] = "set by a command-line flag"
		}
	}
	if opts := keyOptions(k); len(opts) > 0 {
		row["options"] = opts
	}
	if limits := keyLimits(k); limits != nil {
		row["limits"] = limits
	}
	if k.Secret {
		row["editable"] = false
		if source != "environment" && source != "flag" {
			row["note"] = "secret value; write it in the config file or through the secret store"
		}
		return row
	}
	row["value"] = keyValue(k, cfg)
	row["default"] = keyDefault(k)
	return row
}

// getConfig serves GET /api/config: every key with its effective value, default,
// type, description, source and constraints, grouped by section. No secret
// value is ever included.
func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	sources, err := svc.Sources()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not read the configuration sources")
		return
	}
	type section struct {
		Name string           `json:"name"`
		Keys []map[string]any `json:"keys"`
	}
	bySection := map[string][]map[string]any{}
	for _, k := range config.Keys() {
		sectionName := configSection(k.Path)
		source := sources[k.Path]
		if source == "" {
			source = "default"
		}
		row := configKeyJSON(k, cfg, source)
		if k.Secret {
			row["set"] = configSecretSet(k.Path, cfg)
		}
		bySection[sectionName] = append(bySection[sectionName], row)
	}
	// The secret store: one entry per configured model; values are never sent.
	secretRows := make([]map[string]any, 0, len(cfg.Models))
	for _, name := range cfg.ModelNames() {
		secretRows = append(secretRows, map[string]any{
			"key":            "secrets." + name,
			"type":           "secret",
			"description":    "API key for model " + name,
			"source":         "default",
			"editable":       false,
			"restart_needed": false,
			"set":            modelKeySet(cfg, name),
			"note":           "write it through POST /api/config/secrets",
		})
	}
	if len(secretRows) > 0 {
		bySection["secrets"] = secretRows
	}
	out := make([]section, 0, len(bySection))
	seen := map[string]bool{}
	add := func(name string) {
		keys := bySection[name]
		if len(keys) == 0 || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, section{Name: name, Keys: keys})
	}
	for _, name := range configRequestRoots {
		add(name)
	}
	rest := make([]string, 0, len(bySection))
	for name := range bySection {
		if !seen[name] && name != "secrets" {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		add(name)
	}
	add("secrets")
	writeJSON(w, http.StatusOK, map[string]any{"sections": out})
}

// configSecretSet reports whether a config secret key has an effective value
// without returning it.
func configSecretSet(path string, cfg config.Config) bool {
	switch path {
	case "database.url":
		return strings.TrimSpace(cfg.Database.URL) != ""
	}
	return false
}

// configPostBody is one POST /api/config request.
type configPostBody struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

// postConfig serves POST /api/config: one validated, atomic, comment-preserving
// write through the same service /set uses, followed by one log line with the
// key name only.
func (s *Server) postConfig(w http.ResponseWriter, r *http.Request) {
	var body configPostBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown key")
		return
	}
	if strings.HasPrefix(key, "secrets.") {
		writeError(w, http.StatusForbidden, "forbidden", "secret values are written through the secrets route")
		return
	}
	k, ok := config.KeyByPath(key)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown key")
		return
	}
	if k.Secret {
		writeError(w, http.StatusForbidden, "forbidden", "secret values are not writable through this route")
		return
	}
	raw, err := configRawValue(k, body.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
		return
	}
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	if sources, err := svc.Sources(); err == nil {
		if src := sources[k.Path]; src == "environment" || src == "flag" {
			writeError(w, http.StatusBadRequest, "bad_request", "read only: set by the environment")
			return
		}
	}
	// Validate exactly like /set: apply the token to a copy and validate it.
	next := cfg
	var effect configsvc.Effect
	if k.Kind == config.KindList {
		if _, setErr := listValue(k, body.Value); setErr != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
			return
		}
		if err := k.SetString(&next, raw); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
			return
		}
	} else if err := k.SetString(&next, raw); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
		return
	}
	value := k.FileValue(next)
	if k.Kind == config.KindList {
		items, err := listValue(k, body.Value)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
			return
		}
		effect, next, err = svc.ApplyValue(k.Path, items)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
			return
		}
	} else {
		effect, next, err = svc.Apply(configsvc.Change{Key: k.Path, Value: value})
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", "invalid value")
			return
		}
	}
	s.logConfigChange(k.Path)
	sources, _ := svc.Sources()
	source := sources[k.Path]
	if source == "" {
		source = "file"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"key":            k.Path,
		"value":          keyValue(k, next),
		"source":         source,
		"restart_needed": effect == configsvc.ApplyRestart,
	})
}

// configRawValue converts the JSON value into the terminal token the /set
// validator works on.
func configRawValue(k config.Key, raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("config: missing value")
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	switch k.Kind {
	case config.KindBool:
		b, ok := v.(bool)
		if !ok {
			return "", errors.New("config: a bool is required")
		}
		return strconv.FormatBool(b), nil
	case config.KindInt, config.KindDurationMS:
		n, ok := v.(json.Number)
		if !ok {
			return "", errors.New("config: an integer is required")
		}
		i, err := strconv.ParseInt(n.String(), 10, 64)
		if err != nil {
			return "", err
		}
		return strconv.FormatInt(i, 10), nil
	case config.KindFloat:
		n, ok := v.(json.Number)
		if !ok {
			return "", errors.New("config: a number is required")
		}
		f, err := n.Float64()
		if err != nil {
			return "", err
		}
		return strconv.FormatFloat(f, 'g', -1, 64), nil
	case config.KindList:
		items, err := listValue(k, raw)
		if err != nil {
			return "", err
		}
		return strings.Join(items, ","), nil
	default:
		s, ok := v.(string)
		if !ok {
			return "", errors.New("config: a string is required")
		}
		return s, nil
	}
}

// listValue decodes a JSON string array for a list key.
func listValue(_ config.Key, raw json.RawMessage) ([]string, error) {
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, errors.New("config: a list of strings is required")
	}
	return items, nil
}

// modelKeySet reports whether a model has a key without reading it: an
// exported key environment variable or the stored secret counts as set.
func modelKeySet(cfg config.Config, name string) bool {
	m, ok := cfg.Models[name]
	if !ok {
		return false
	}
	if variable := strings.TrimSpace(m.APIKeyVariable()); variable != "" {
		if strings.TrimSpace(os.Getenv(variable)) != "" {
			return true
		}
	}
	key, ok := config.ReadSecret(name)
	return ok && strings.TrimSpace(key) != ""
}

// getConfigSecrets serves the write-only secret store listing. When it is not
// sure which stored keys have no model, unused is empty.
func (s *Server) getConfigSecrets(w http.ResponseWriter, r *http.Request) {
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	names := cfg.ModelNames()
	rows := make([]map[string]any, 0, len(names))
	for _, name := range names {
		rows = append(rows, map[string]any{"name": name, "set": modelKeySet(cfg, name)})
	}
	if cfg.WebSearch() == config.SearchExa {
		_, set := config.ReadSecret(config.SearchKeyName)
		rows = append(rows, map[string]any{"name": config.SearchKeyName, "set": set})
	}
	unused, err := config.UnusedSecrets(svc.Path())
	if err != nil || unused == nil {
		unused = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"secrets": rows, "unused": unused})
}

// deleteConfigSecret deletes a stored key that no model of any profile has.
func (s *Server) deleteConfigSecret(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := config.ReadSecret(name); !ok {
		writeError(w, http.StatusNotFound, "not_found", "no stored key of this name")
		return
	}
	unused, err := config.UnusedSecrets(s.configService().Path())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	if !slices.Contains(unused, name) {
		message := "a model still uses this key"
		if name == config.SearchKeyName {
			message = "the web search uses this key"
		}
		writeError(w, http.StatusConflict, "conflict", message)
		return
	}
	if _, err := config.DeleteSecret(name); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not delete the key")
		return
	}
	s.logConfigChange("secrets." + name)
	w.WriteHeader(http.StatusNoContent)
}

// postConfigSecrets serves the write-only secret route. The value is stored
// through the same function /set key uses; it is never returned, echoed or
// logged.
func (s *Server) postConfigSecrets(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	name := strings.TrimSpace(body.Name)
	value := strings.TrimSpace(body.Value)
	if name == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown model")
		return
	}
	if value == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "a key value is required")
		return
	}
	cfg, _, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	if _, ok := cfg.Models[name]; !ok && name != config.SearchKeyName {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown model")
		return
	}
	if err := config.WriteSecret(name, value); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not store the key")
		return
	}
	s.logConfigChange("secrets." + name)
	w.WriteHeader(http.StatusNoContent)
}

// modelRow is one GET /api/config/models row. It never carries a key.
type modelRow struct {
	Name           string   `json:"name"`
	Model          string   `json:"model"`
	Endpoint       string   `json:"endpoint"`
	Remote         bool     `json:"remote"`
	KeySet         bool     `json:"key_set"`
	Roles          []string `json:"roles"`
	PriceIn        float64  `json:"price_in"`
	PriceOut       float64  `json:"price_out"`
	PriceCached    *float64 `json:"price_cached"` // null: not set
	DayLimit       float64  `json:"day_limit"`    // USD, 0: none
	ThinkingKwargs bool     `json:"thinking_kwargs"`
	Context        int      `json:"context"`
	Vision         *bool    `json:"vision,omitempty"` // missing: not set
	// ProviderContext is the window of the provider's models, for a server that
	// does not say it. Missing: the provider is not known.
	ProviderContext int `json:"provider_context,omitempty"`
}

// modelRowFor builds the page row for one model.
func modelRowFor(cfg config.Config, name string) modelRow {
	m := cfg.Models[name]
	roles := []string{}
	if cfg.Roles.Main == name {
		roles = append(roles, "main")
	}
	if cfg.Roles.Fast == name {
		roles = append(roles, "fast")
	}
	return modelRow{
		Name:           name,
		Model:          m.Model,
		Endpoint:       maskPageEndpoint(m.Endpoint),
		Remote:         config.URLIsRemote(m.Endpoint),
		KeySet:         modelKeySet(cfg, name),
		Roles:          roles,
		PriceIn:        m.PriceIn,
		PriceOut:       m.PriceOut,
		PriceCached:    m.PriceCached,
		DayLimit:       m.DayLimit,
		ThinkingKwargs: m.ThinkingKwargs,
		Context:        m.Context,
		Vision:         m.Vision,

		ProviderContext: m.ProviderWindow(),
	}
}

// maskPageEndpoint hides an embedded password in an endpoint URL.
func maskPageEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, ok := u.User.Password(); !ok {
		return raw
	}
	// Build the mask by hand: url.String would percent-encode the asterisks.
	out := u.Scheme + "://" + u.User.Username() + ":***@" + u.Host
	if path := u.EscapedPath(); path != "" {
		out += path
	}
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	return out
}

// getConfigModels serves the model list and role assignments.
func (s *Server) getConfigModels(w http.ResponseWriter, r *http.Request) {
	cfg, _, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	names := cfg.ModelNames()
	rows := make([]modelRow, 0, len(names))
	for _, name := range names {
		rows = append(rows, modelRowFor(cfg, name))
	}
	roles := map[string]any{"main": cfg.Roles.Main}
	if cfg.Roles.Fast == "" {
		roles["fast"] = nil
	} else {
		roles["fast"] = cfg.Roles.Fast
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"models":    rows,
		"roles":     roles,
		"providers": config.ProviderNames(),
	})
}

// modelWriteBody is the shared add/edit body. Pointer fields mark a PATCH field
// as present; POST requires name and endpoint.
type modelWriteBody struct {
	Name            string       `json:"name"`
	Model           string       `json:"model"`
	Endpoint        string       `json:"endpoint"`
	APIKeyEnv       string       `json:"api_key_env"`
	MaxTokensField  string       `json:"max_tokens_field"`
	SendTemperature *bool        `json:"send_temperature"`
	PriceIn         *float64     `json:"price_in"`
	PriceOut        *float64     `json:"price_out"`
	PriceCached     opt[float64] `json:"price_cached"`
	DayLimit        *float64     `json:"day_limit"`
	Vision          opt[bool]    `json:"vision"`
	ThinkingKwargs  *bool        `json:"thinking_kwargs"`
	Context         *int         `json:"context"`
	ToolChoiceMode  string       `json:"tool_choice_mode"`
	ThinkingMode    string       `json:"thinking_mode"`
	ReasoningEffort string       `json:"reasoning_effort"`
	Provider        string       `json:"provider"`
	Roles           *[]string    `json:"roles"`
	// Setup marks the first-run setup screen's save (add only): it creates the
	// config file with this model as the main one and makes it live at once.
	Setup bool `json:"setup"`
}

// opt tells a value that the body leaves out from an explicit null, which
// unsets it.
type opt[T any] struct {
	sent  bool
	value *T
}

func (p *opt[T]) UnmarshalJSON(raw []byte) error {
	p.sent = true
	return json.Unmarshal(raw, &p.value)
}

// applyModelBody folds a present field set onto a model. Fields are pointers so
// a PATCH can change one field without clearing the rest.
func applyModelBody(m *config.Model, b modelWriteBody) {
	if b.Model != "" {
		m.Model = b.Model
	}
	if b.Endpoint != "" {
		m.Endpoint = b.Endpoint
	}
	if b.APIKeyEnv != "" {
		m.APIKeyEnv = b.APIKeyEnv
	}
	if b.MaxTokensField != "" {
		m.MaxTokensField = b.MaxTokensField
	}
	if b.SendTemperature != nil {
		m.SendTemperature = b.SendTemperature
	}
	if b.PriceIn != nil {
		m.PriceIn = *b.PriceIn
	}
	if b.PriceOut != nil {
		m.PriceOut = *b.PriceOut
	}
	if b.PriceCached.sent {
		m.PriceCached = b.PriceCached.value
	}
	if b.DayLimit != nil {
		m.DayLimit = *b.DayLimit
	}
	if b.Vision.sent {
		m.Vision = b.Vision.value
	}
	if b.ThinkingKwargs != nil {
		m.ThinkingKwargs = *b.ThinkingKwargs
	}
	if b.Context != nil {
		m.Context = *b.Context
	}
	if b.ToolChoiceMode != "" {
		m.ToolChoiceMode = b.ToolChoiceMode
	}
	if b.ThinkingMode != "" {
		m.ThinkingMode = b.ThinkingMode
	}
	if b.ReasoningEffort != "" {
		m.ReasoningEffort = b.ReasoningEffort
	}
}

// applyModelProvider folds a provider preset when the body names one.
func applyModelProvider(m *config.Model, provider string) error {
	if strings.TrimSpace(provider) == "" {
		return nil
	}
	p, ok := config.Provider(provider)
	if !ok {
		return fmt.Errorf("unknown provider")
	}
	config.ApplyProvider(m, p)
	return nil
}

// roleAssignments reads the requested roles and updates the config roles. The
// main role may stay assigned or move to the edited model, never disappear.
func roleAssignments(cfg *config.Config, name string, roles []string) error {
	wantMain, wantFast := false, false
	for _, role := range roles {
		switch strings.ToLower(strings.TrimSpace(role)) {
		case "main":
			wantMain = true
			cfg.Roles.Main = name
		case "fast":
			wantFast = true
			cfg.Roles.Fast = name
		case "":
		default:
			return fmt.Errorf("unknown role")
		}
	}
	if !wantMain && cfg.Roles.Main == name {
		return fmt.Errorf("the main role must stay assigned to a model")
	}
	if !wantFast && cfg.Roles.Fast == name {
		cfg.Roles.Fast = ""
	}
	return nil
}

// persistRoles writes the role keys through the same configsvc write path /set
// model main|fast uses.
func persistRoles(svc *configsvc.Service, before, after config.Config) error {
	if after.Roles.Main != before.Roles.Main {
		if _, _, err := svc.Apply(configsvc.Change{Key: "roles.main", Value: after.Roles.Main}); err != nil {
			return err
		}
	}
	if after.Roles.Fast != before.Roles.Fast {
		change := configsvc.Change{Key: "roles.fast", Value: after.Roles.Fast}
		change.Remove = after.Roles.Fast == ""
		if _, _, err := svc.Apply(change); err != nil {
			return err
		}
	}
	return nil
}

// postConfigModel adds one model.
func (s *Server) postConfigModel(w http.ResponseWriter, r *http.Request) {
	var body modelWriteBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if !config.ValidModelName(name) {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model name")
		return
	}
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	if body.Setup && !s.requireSetup(w) {
		return
	}
	if _, exists := cfg.Models[name]; exists && !body.Setup {
		writeError(w, http.StatusBadRequest, "bad_request", "model already exists")
		return
	}
	m := config.Model{}
	if err := applyModelProvider(&m, body.Provider); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown provider")
		return
	}
	applyModelBody(&m, body)
	if strings.TrimSpace(m.Endpoint) == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "an endpoint is required")
		return
	}
	if body.PriceIn == nil && body.PriceOut == nil && !body.PriceCached.sent {
		config.FillPrices(&m)
	}
	if body.Setup {
		s.saveSetupModel(w, svc, name, m)
		return
	}
	next := cfg
	next.Models[name] = m
	if body.Roles != nil {
		if err := roleAssignments(&next, name, *body.Roles); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}
	if !config.ValidContext(m.Context) {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("the context window is a number of tokens from %d", config.MinContext))
		return
	}
	if err := config.Validate(next); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model")
		return
	}
	if _, err := svc.ApplyModel(name, m, false); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model")
		return
	}
	if err := persistRoles(svc, cfg, next); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not save the roles")
		return
	}
	s.logConfigChange("models." + name)
	cfg, _, err = s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	writeJSON(w, http.StatusOK, modelRowFor(cfg, name))
}

// patchConfigModel edits one model and its role assignments.
func (s *Server) patchConfigModel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body modelWriteBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	old, ok := cfg.Models[name]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "model not found")
		return
	}
	m := old
	if err := applyModelProvider(&m, body.Provider); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown provider")
		return
	}
	applyModelBody(&m, body)
	next := cfg
	next.Models[name] = m
	if body.Roles != nil {
		if err := roleAssignments(&next, name, *body.Roles); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
	}
	if m.Context != old.Context && !config.ValidContext(m.Context) {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("the context window is a number of tokens from %d", config.MinContext))
		return
	}
	if err := config.Validate(next); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model")
		return
	}
	if _, err := svc.ApplyModel(name, m, false); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model")
		return
	}
	if err := persistRoles(svc, cfg, next); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not save the roles")
		return
	}
	s.logConfigChange("models." + name)
	cfg, _, err = s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	writeJSON(w, http.StatusOK, modelRowFor(cfg, name))
}

// deleteConfigModel removes one model unless it is the last one or the main
// role. A fast role model is unassigned in the same request. With key=delete its
// stored key goes too. When another profile or config file still has a model of this name,
// the key stays and the answer says so.
func (s *Server) deleteConfigModel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cfg, svc, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	if _, ok := cfg.Models[name]; !ok {
		writeError(w, http.StatusNotFound, "not_found", "model not found")
		return
	}
	if len(cfg.Models) <= 1 {
		writeError(w, http.StatusBadRequest, "bad_request", "the only model cannot be removed")
		return
	}
	if cfg.Roles.Main == name {
		writeError(w, http.StatusBadRequest, "bad_request", "the main role model cannot be removed")
		return
	}
	withKey, keyStays := false, false
	switch r.URL.Query().Get("key") {
	case "":
	case "delete":
		stays, err := config.ModelStays(svc.Path(), cfg.Name, name)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
			return
		}
		withKey, keyStays = !stays, stays
	default:
		writeError(w, http.StatusBadRequest, "bad_request", "invalid key")
		return
	}
	if cfg.Roles.Fast == name {
		if _, _, err := svc.Apply(configsvc.Change{Key: "roles.fast", Value: "", Remove: true}); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "could not unassign the fast role")
			return
		}
	}
	if _, err := svc.ApplyModel(name, config.Model{}, true); err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not remove the model")
		return
	}
	s.logConfigChange("models." + name)
	if withKey {
		deleted, err := config.DeleteSecret(name)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "the model is removed, but its key could not be deleted")
			return
		}
		if deleted {
			s.logConfigChange("secrets." + name)
		}
	}
	if keyStays {
		writeJSON(w, http.StatusOK, map[string]string{"note": "The model " + name + " is deleted. Its key stays: another profile or config file has a model of this name and needs it."})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// probeTimeout bounds one settings-page model probe.
const probeTimeout = 15 * time.Second

// probeConfigModel probes one model with the welcome-style probe.
func (s *Server) probeConfigModel(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	cfg, _, err := s.loadConfig()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not load the configuration")
		return
	}
	m, ok := cfg.Models[name]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "model not found")
		return
	}
	wiring := configWiring.Load()
	if wiring == nil || wiring.Probe == nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "checking", "latency_ms": nil})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()
	res := wiring.Probe(ctx, name, m)
	latency := res.Latency.Milliseconds()
	var latencyJSON any
	if latency > 0 {
		latencyJSON = latency
	}
	out := map[string]any{
		"status":     statusLabel(res),
		"latency_ms": latencyJSON,
	}
	if res.Kind == llm.ProbeOK {
		out["context"] = res.Context // 0: the server does not say it
	}
	writeJSON(w, http.StatusOK, out)
}

// getConfigProfiles serves the profile list and the active profile.
func (s *Server) getConfigProfiles(w http.ResponseWriter, r *http.Request) {
	svc := s.configService()
	current, all, err := svc.Profiles()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "could not read the profiles")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": current, "profiles": all})
}

// postConfigProfile writes the file's default profile and reports that the
// running process needs a restart to use it.
func (s *Server) postConfigProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown profile")
		return
	}
	svc := s.configService()
	err := svc.SetDefaultProfile(name)
	switch {
	case errors.Is(err, configsvc.ErrProfileFixedByEnvironment):
		writeError(w, http.StatusBadRequest, "bad_request", "the profile is fixed by KONSOLAI_PROFILE")
		return
	case errors.Is(err, configsvc.ErrUnknownProfile):
		writeError(w, http.StatusBadRequest, "bad_request", "unknown profile")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", "could not save the profile")
		return
	}
	s.logConfigChange("default_profile")
	writeJSON(w, http.StatusOK, map[string]any{"current": name, "restart_needed": true})
}

// getAbout serves the settings About card: versions and paths, never a DSN or
// credential.
func (s *Server) getAbout(w http.ResponseWriter, r *http.Request) {
	svc := s.configService()
	cfg, err := svc.Load()
	if err != nil {
		cfg = config.Config{}
	}
	secretsPath := ""
	if p, err := config.SecretPath(); err == nil {
		secretsPath = p
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":          s.opts.Version,
		"config_path":      svc.Path(),
		"state_path":       memory.StateDir(),
		"secrets_path":     secretsPath,
		"database_url_set": strings.TrimSpace(cfg.Database.URL) != "",
	})
}
