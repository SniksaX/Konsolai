package web

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/llm"
)

type setupReply struct {
	Servers []setupServerRow `json:"servers"`
}

type setupTestReply struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// newSetupServer is a settings server whose config path has no file yet.
func newSetupServer(t *testing.T, opts SetupOptions) *settingsServer {
	t.Helper()
	t.Setenv("KONSOLAI_ENDPOINT", "")
	t.Setenv("KONSOLAI_MODEL", "")
	ss := newSettingsServer(t, "")
	if err := os.Remove(ss.path); err != nil {
		t.Fatal(err)
	}
	if opts.servers == nil {
		opts.servers = []setupServer{}
	}
	ss.srv.opts.Setup = &opts
	return ss
}

// fakeModels is one loopback model server answering GET /v1/models.
func fakeModels(t *testing.T, id string, h http.HandlerFunc) setupServer {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Method != http.MethodGet {
			t.Errorf("%s got %s %s", id, r.Method, r.URL.Path)
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return setupServer{ID: id, Name: id, Port: srv.Listener.Addr().(*net.TCPAddr).Port, Start: "start " + id}
}

func answer(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

func closedPort(t *testing.T, id string) setupServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return setupServer{ID: id, Name: id, Port: port, Start: "start " + id}
}

func detect(t *testing.T, ss *settingsServer) []setupServerRow {
	t.Helper()
	resp, raw := ss.do(t, http.MethodGet, "/api/setup/servers", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("servers: %d %s", resp.StatusCode, raw)
	}
	return decode[setupReply](t, raw).Servers
}

func setupInBootstrap(t *testing.T, ss *settingsServer) bool {
	t.Helper()
	_, raw := ss.do(t, http.MethodGet, "/api/bootstrap", "")
	return decode[struct {
		SetupNeeded bool `json:"setup_needed"`
	}](t, raw).SetupNeeded
}

func TestSetupKnownServersAreLoopback(t *testing.T) {
	want := map[string]string{
		"ollama": "http://127.0.0.1:11434/v1", "llamacpp": "http://127.0.0.1:8080/v1", "vllm": "http://127.0.0.1:8000/v1",
	}
	got := setupServers()
	if len(got) != len(want) {
		t.Fatalf("%d servers, want %d", len(got), len(want))
	}
	for _, s := range got {
		if want[s.ID] != s.endpoint() || s.Start == "" {
			t.Errorf("%s: endpoint %q start %q", s.ID, s.endpoint(), s.Start)
		}
	}
}

func TestSetupDetection(t *testing.T) {
	list := `{"object":"list","data":[{"id":"b"},{"id":"a"},{"id":"b"},{"id":""},{"id":"x\ny"}]}`
	redirected := false
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirected = true
		_, _ = w.Write([]byte(list))
	}))
	defer other.Close()
	cases := []struct {
		name   string
		h      http.HandlerFunc // nil: nothing listens
		found  bool
		models string
	}{
		{"none", nil, false, ""},
		{"one", answer(list), true, "b,a"},
		{"invalid JSON", answer("<html>hello</html>"), false, ""},
		{"other JSON", answer(`{"status":"ok"}`), false, ""},
		{"empty list", answer(`{"object":"list","data":[]}`), true, ""},
		{"null list", answer(`{"object":"list","data":null}`), true, ""},
		{"error status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }, false, ""},
		{"redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := closedPort(t, "s")
			if tc.h != nil {
				srv = fakeModels(t, "s", tc.h)
			}
			rows := detect(t, newSetupServer(t, SetupOptions{servers: []setupServer{srv}}))
			if len(rows) != 1 || rows[0].Found != tc.found || strings.Join(rows[0].Models, ",") != tc.models {
				t.Fatalf("rows %+v, want found=%v models=%q", rows, tc.found, tc.models)
			}
			if rows[0].StartCommand != "start s" || rows[0].Models == nil {
				t.Fatalf("row %+v", rows[0])
			}
		})
	}
	if redirected {
		t.Fatal("detection followed a redirect")
	}
}

// TestSetupDetectionSeveralAndSlow: servers are asked in parallel, keep their
// order, and one that never answers only costs its own timeout.
func TestSetupDetectionSeveralAndSlow(t *testing.T) {
	release := make(chan struct{})
	slow := func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}
	servers := []setupServer{
		fakeModels(t, "slow1", slow),
		fakeModels(t, "one", answer(`{"data":[{"id":"m1"}]}`)),
		fakeModels(t, "slow2", slow),
		fakeModels(t, "two", answer(`{"data":[{"id":"m2"},{"id":"m3"}]}`)),
	}
	t.Cleanup(func() { close(release) })
	const timeout = time.Second
	ss := newSetupServer(t, SetupOptions{servers: servers, detectTimeout: timeout})
	started := time.Now()
	rows := detect(t, ss)
	if took := time.Since(started); took >= 2*timeout {
		t.Fatalf("detection took %s, the servers were not asked in parallel", took)
	}
	for i, want := range []struct {
		id     string
		found  bool
		models int
	}{{"slow1", false, 0}, {"one", true, 1}, {"slow2", false, 0}, {"two", true, 2}} {
		if rows[i].ID != want.id || rows[i].Found != want.found || len(rows[i].Models) != want.models {
			t.Errorf("row %d %+v, want %+v", i, rows[i], want)
		}
	}
}

func TestSetupModelTest(t *testing.T) {
	srv := setupServer{ID: "s", Port: 1234}
	var got config.Model
	var fail error
	ss := newSetupServer(t, SetupOptions{servers: []setupServer{srv}, Test: func(_ context.Context, m config.Model) error {
		got = m
		return fail
	}})
	run := func(body string, status int) setupTestReply {
		t.Helper()
		resp, raw := ss.do(t, http.MethodPost, "/api/setup/test", body)
		if resp.StatusCode != status {
			t.Fatalf("%s: %d %s, want %d", body, resp.StatusCode, raw, status)
		}
		return decode[setupTestReply](t, raw)
	}
	if r := run(`{"server":"s","model":"m"}`, 200); !r.OK || r.Message != "" {
		t.Fatalf("reply %+v", r)
	}
	if got.Endpoint != "http://127.0.0.1:1234/v1" || got.Model != "m" {
		t.Fatalf("tested %+v", got)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&llm.HTTPError{Status: 404, Body: "private detail"}, "HTTP 404"},
		{context.DeadlineExceeded, "in time"},
		{errors.New("private detail"), "did not answer"},
	} {
		fail = tc.err
		if r := run(`{"server":"s","model":"m"}`, 200); r.OK || !strings.Contains(r.Message, tc.want) || strings.Contains(r.Message, "private") {
			t.Fatalf("%v: reply %+v", tc.err, r)
		}
	}
	// The address is never taken from the request.
	got = config.Model{}
	run(`{"server":"http://127.0.0.1:9/v1","model":"m"}`, 400)
	run(`{"server":"","endpoint":"http://127.0.0.1:9/v1","model":"m"}`, 400)
	run(`{"server":"s","model":" "}`, 400)
	run(`{`, 400)
	if got.Endpoint != "" {
		t.Fatalf("a refused request reached %q", got.Endpoint)
	}
}

func TestSetupSaveWritesOnceAndGoesLive(t *testing.T) {
	var reloaded config.Config
	ss := newSetupServer(t, SetupOptions{Reload: func(cfg config.Config) []Model {
		reloaded = cfg
		return []Model{{Name: "main", Model: cfg.MainModelID(), Status: "checking"}}
	}})
	if !setupInBootstrap(t, ss) {
		t.Fatal("the setup is not offered without a config file")
	}
	detect(t, ss)
	if _, err := os.Lstat(ss.path); !os.IsNotExist(err) {
		t.Fatalf("detection wrote the config: %v", err)
	}
	for _, bad := range []string{
		`{"setup":true,"name":"bad name","endpoint":"http://127.0.0.1:1/v1","model":"m"}`,
		`{"setup":true,"name":"x","endpoint":"nope","model":"m"}`,
		`{"setup":true,"name":"x","model":"m"}`,
	} {
		if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", bad); resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: %d %s, want 400", bad, resp.StatusCode, raw)
		}
	}
	if _, err := os.Lstat(ss.path); !os.IsNotExist(err) {
		t.Fatalf("a refused save wrote the config: %v", err)
	}
	// "default" is the built-in placeholder, not a model the user has.
	body := `{"setup":true,"name":"default","endpoint":"http://127.0.0.1:11434/v1","model":"qwen3:8b"}`
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save: %d %s", resp.StatusCode, raw)
	}
	row := decode[modelRow](t, raw)
	if row.Model != "qwen3:8b" || len(row.Roles) != 1 || row.Roles[0] != "main" {
		t.Fatalf("row %+v", row)
	}
	if reloaded.MainModelID() != "qwen3:8b" {
		t.Fatalf("reloaded %q", reloaded.MainModelID())
	}
	_, raw = ss.do(t, http.MethodGet, "/api/bootstrap", "")
	boot := decode[struct {
		Models []Model `json:"models"`
	}](t, raw)
	if len(boot.Models) != 1 || boot.Models[0].Model != "qwen3:8b" || setupInBootstrap(t, ss) {
		t.Fatalf("bootstrap after save: %s", raw)
	}
	before, err := os.ReadFile(ss.path)
	if err != nil {
		t.Fatal(err)
	}
	if resp, raw := ss.do(t, http.MethodPost, "/api/config/models", strings.ReplaceAll(body, "default", "again")); resp.StatusCode != http.StatusConflict {
		t.Fatalf("second save: %d %s, want 409", resp.StatusCode, raw)
	}
	if after, _ := os.ReadFile(ss.path); string(after) != string(before) {
		t.Fatal("the second save changed the config")
	}
}

func TestSetupIsNotOfferedOnceConfigured(t *testing.T) {
	refused := func(t *testing.T, ss *settingsServer) {
		t.Helper()
		if setupInBootstrap(t, ss) {
			t.Fatal("the setup is offered")
		}
		for _, r := range [][3]string{
			{http.MethodGet, "/api/setup/servers", ""},
			{http.MethodPost, "/api/setup/test", `{"server":"s","model":"m"}`},
			{http.MethodPost, "/api/config/models", `{"setup":true,"name":"x","endpoint":"http://127.0.0.1:1/v1","model":"m"}`},
		} {
			if resp, raw := ss.do(t, r[0], r[1], r[2]); resp.StatusCode != http.StatusConflict {
				t.Fatalf("%s %s: %d %s, want 409", r[0], r[1], resp.StatusCode, raw)
			}
		}
	}
	t.Run("existing config, even an empty one", func(t *testing.T) {
		ss := newSetupServer(t, SetupOptions{})
		if err := os.WriteFile(ss.path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		refused(t, ss)
		if b, _ := os.ReadFile(ss.path); len(b) != 0 {
			t.Fatalf("the existing file changed: %q", b)
		}
	})
	t.Run("main model set in the environment", func(t *testing.T) {
		ss := newSetupServer(t, SetupOptions{})
		t.Setenv("KONSOLAI_ENDPOINT", "http://127.0.0.1:1/v1")
		refused(t, ss)
	})
	t.Run("no setup wiring", func(t *testing.T) {
		ss := newSetupServer(t, SetupOptions{})
		ss.srv.opts.Setup = nil
		refused(t, ss)
	})
}

// TestSetupSkipKeepsTheAddPath: without the setup flag, adding a model behaves
// as before: it is added next to the default and takes no role.
func TestSetupSkipKeepsTheAddPath(t *testing.T) {
	ss := newSetupServer(t, SetupOptions{Reload: func(config.Config) []Model {
		t.Error("a normal add reloaded the process")
		return nil
	}})
	resp, raw := ss.do(t, http.MethodPost, "/api/config/models", `{"name":"extra","endpoint":"http://127.0.0.1:1/v1","model":"m"}`)
	if resp.StatusCode != http.StatusOK || len(decode[modelRow](t, raw).Roles) != 0 {
		t.Fatalf("add: %d %s", resp.StatusCode, raw)
	}
	cfg, err := configsvc.New(configsvc.Options{Path: filepath.Clean(ss.path)}).Load()
	if err != nil || cfg.Roles.Main != "default" {
		t.Fatalf("main role %q err=%v, want default", cfg.Roles.Main, err)
	}
}
