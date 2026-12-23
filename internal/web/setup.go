package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
)

const (
	// setupDetectTimeout bounds one loopback GET /v1/models.
	setupDetectTimeout = 1500 * time.Millisecond
	// setupTestTimeout bounds the test message: a local server may have to load
	// the model from disk first.
	setupTestTimeout = 90 * time.Second
	setupBodyLimit   = 1 << 20
	setupMaxModels   = 500
	setupMaxModelID  = 256
)

// SetupOptions connects the first-run setup screen to the process.
type SetupOptions struct {
	// Test asks one model for a short reply and returns nil once it answers.
	Test func(ctx context.Context, m config.Model) error
	// Reload makes the saved configuration live and returns the new model rows.
	Reload func(cfg config.Config) []Model
	// servers and detectTimeout replace the defaults in tests.
	servers       []setupServer
	detectTimeout time.Duration
}

// setupServer is one well-known local model server. The address is built here
// from the port, never from a request, so detection stays on loopback.
type setupServer struct {
	ID    string
	Name  string
	Port  int
	Start string
}

func (s setupServer) endpoint() string { return fmt.Sprintf("http://127.0.0.1:%d/v1", s.Port) }

func setupServers() []setupServer {
	return []setupServer{
		{ID: "ollama", Name: "Ollama", Port: 11434, Start: "ollama serve"},
		{ID: "llamacpp", Name: "llama.cpp", Port: 8080, Start: "llama-server -m model.gguf --jinja --port 8080"},
		{ID: "vllm", Name: "vLLM", Port: 8000, Start: "vllm serve MODEL --port 8000"},
	}
}

// setupServerRow is one GET /api/setup/servers row.
type setupServerRow struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Port         int      `json:"port"`
	Endpoint     string   `json:"endpoint"`
	StartCommand string   `json:"start_command"`
	Found        bool     `json:"found"`
	Models       []string `json:"models"`
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server, mux *http.ServeMux) {
		mux.HandleFunc("GET /api/setup/servers", s.getSetupServers)
		mux.HandleFunc("POST /api/setup/test", s.postSetupTest)
	})
}

// setupNeeded reports whether the page should offer the first-run setup: no
// config file exists. A main model set in the environment also counts as
// configured, because it would override whatever the screen saves. An unwired
// server never looks at the developer's real config path.
func (s *Server) setupNeeded() bool {
	wiring := configWiring.Load()
	if s.opts.Setup == nil || wiring == nil || wiring.Service == nil {
		return false
	}
	for _, name := range []string{"KONSOLAI_ENDPOINT", "KONSOLAI_MODEL"} {
		if strings.TrimSpace(os.Getenv(name)) != "" {
			return false
		}
	}
	return !wiring.Service.FileExists()
}

// requireSetup answers 409 once a configuration exists.
func (s *Server) requireSetup(w http.ResponseWriter) bool {
	if s.setupNeeded() {
		return true
	}
	writeError(w, http.StatusConflict, "conflict", "Konsolai is already configured")
	return false
}

func (s *Server) setupServerList() []setupServer {
	if s.opts.Setup != nil && s.opts.Setup.servers != nil {
		return s.opts.Setup.servers
	}
	return setupServers()
}

// getSetupServers asks the known loopback ports in parallel.
func (s *Server) getSetupServers(w http.ResponseWriter, r *http.Request) {
	if !s.requireSetup(w) {
		return
	}
	timeout := s.opts.Setup.detectTimeout
	if timeout <= 0 {
		timeout = setupDetectTimeout
	}
	servers := s.setupServerList()
	rows := make([]setupServerRow, len(servers))
	var wg sync.WaitGroup
	for i, srv := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			models, found := detectModels(ctx, srv.endpoint())
			rows[i] = setupServerRow{ID: srv.ID, Name: srv.Name, Port: srv.Port, Endpoint: srv.endpoint(),
				StartCommand: srv.Start, Found: found, Models: models}
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"servers": rows})
}

// setupClient never uses a proxy and never follows a redirect, so detection
// cannot leave this machine.
var setupClient = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// detectModels reads one models list. Anything but an OpenAI-shaped answer
// means no model server is there; an empty list is still a server.
func detectModels(ctx context.Context, endpoint string) ([]string, bool) {
	models := []string{}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/models", nil)
	if err != nil {
		return models, false
	}
	resp, err := setupClient.Do(req)
	if err != nil {
		return models, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return models, false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, setupBodyLimit))
	if err != nil {
		return models, false
	}
	var body struct {
		// Object tells an empty list (Ollama answers "data": null) from another
		// JSON document.
		Object string `json:"object"`
		Data   *[]struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &body) != nil || (body.Data == nil && body.Object != "list") {
		return models, false
	}
	if body.Data == nil {
		return models, true
	}
	seen := map[string]bool{}
	for _, d := range *body.Data {
		if len(models) == setupMaxModels {
			break
		}
		if validSetupModel(d.ID) && !seen[d.ID] {
			seen[d.ID] = true
			models = append(models, d.ID)
		}
	}
	return models, true
}

func validSetupModel(id string) bool {
	return id != "" && id == strings.TrimSpace(id) && len(id) <= setupMaxModelID &&
		strings.IndexFunc(id, unicode.IsControl) < 0
}

// postSetupTest sends one short message to a model of a detected server. The
// body names the server by id; it cannot carry an address.
func (s *Server) postSetupTest(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Server string `json:"server"`
		Model  string `json:"model"`
	}
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid body")
		return
	}
	if !s.requireSetup(w) {
		return
	}
	endpoint := ""
	for _, srv := range s.setupServerList() {
		if srv.ID == body.Server {
			endpoint = srv.endpoint()
		}
	}
	if endpoint == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "unknown server")
		return
	}
	if !validSetupModel(body.Model) {
		writeError(w, http.StatusBadRequest, "bad_request", "a model id is required")
		return
	}
	if s.opts.Setup.Test == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "the model test is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), setupTestTimeout)
	defer cancel()
	started := time.Now()
	err := s.opts.Setup.Test(ctx, config.Model{Endpoint: endpoint, Model: body.Model})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         err == nil,
		"latency_ms": time.Since(started).Milliseconds(),
		"message":    setupTestMessage(err),
	})
}

// setupTestMessage is a fixed sentence per failure; the raw error stays here.
func setupTestMessage(err error) string {
	var he *llm.HTTPError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &he):
		return fmt.Sprintf("The server refused the request (HTTP %d). Check that this is a chat model.", he.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "The model did not answer in time. It may still be loading; test again."
	}
	return "The model did not answer. Check the server output and test again."
}

// saveSetupModel creates the config file with one main model and makes it live.
func (s *Server) saveSetupModel(w http.ResponseWriter, svc *configsvc.Service, name string, m config.Model) {
	cfg, err := svc.CreateWithModel(name, m)
	switch {
	case errors.Is(err, configsvc.ErrConfigExists):
		writeError(w, http.StatusConflict, "conflict", "a config file already exists")
		return
	case errors.Is(err, configsvc.ErrInvalidSetup):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid model")
		return
	case err != nil:
		fmt.Fprintf(s.configLogWriter(), "konsolai web: setup: %v\n", err)
		writeError(w, http.StatusInternalServerError, "internal", "could not write the config file")
		return
	}
	s.logConfigChange("models." + name)
	if s.opts.Setup.Reload != nil {
		s.setModels(s.opts.Setup.Reload(cfg))
	}
	writeJSON(w, http.StatusOK, modelRowFor(cfg, name))
}
