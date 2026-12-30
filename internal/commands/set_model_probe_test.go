package commands

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

// setProbeKey assembles a secret-shaped literal at runtime.
func setProbeKey() string { return "sk" + "-set-" + "0a1b2c3d" }

func TestSetModelTableSendsKeyAndShowsServerID(t *testing.T) {
	key := setProbeKey()
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"deepseek-flash","max_model_len":128000}]}`))
	}))
	t.Cleanup(srv.Close)

	t.Setenv("HOME", t.TempDir())
	env, out, _ := testEnv(t)
	env.Profile = config.WithMain(srv.URL+"/v1", "")
	envVar := "KONSOLAI_SET_PROBE_KEY"
	t.Setenv(envVar, key)
	m := env.Profile.Models["default"]
	m.APIKeyEnv = envVar
	env.Profile.Models["default"] = m

	if code := runSet(context.Background(), env, []string{"model"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if auth != "Bearer "+key {
		t.Fatalf("/set model did not send the key: %q", auth)
	}
	text := out.String()
	if !strings.Contains(text, "deepseek-flash") {
		t.Fatalf("the served id is missing from\n%s", text)
	}
	if !strings.Contains(text, "up") {
		t.Fatalf("the reachable row is not up\n%s", text)
	}
}

func TestSetModelTableAuthFailureReadsAsAuthFailed(t *testing.T) {
	key := setProbeKey()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"bad key ` + key + `"}}`))
	}))
	t.Cleanup(srv.Close)

	t.Setenv("HOME", t.TempDir())
	env, out, _ := testEnv(t)
	env.Profile = config.WithMain(srv.URL+"/v1", "")
	envVar := "KONSOLAI_SET_PROBE_KEY"
	t.Setenv(envVar, key)
	m := env.Profile.Models["default"]
	m.APIKeyEnv = envVar
	env.Profile.Models["default"] = m

	if code := runSet(context.Background(), env, []string{"model"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	text := out.String()
	if !strings.Contains(text, "auth failed") {
		t.Fatalf("a 401 must read as auth failed\n%s", text)
	}
	if strings.Contains(text, "unreachable") || strings.Contains(text, " down") {
		t.Fatalf("a 401 read as down\n%s", text)
	}
	if strings.Contains(text, key) {
		t.Fatal("the model table leaked the key")
	}
}

func TestSetModelTableSendsNoKeyToAKeylessLocalModel(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"local-model"}]}`))
	}))
	t.Cleanup(srv.Close)

	t.Setenv("HOME", t.TempDir())
	env, _, _ := testEnv(t)
	env.Profile = config.WithMain(srv.URL+"/v1", "")
	if code := runSet(context.Background(), env, []string{"model"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if auth != "" {
		t.Fatalf("a local model without a key sent %q", auth)
	}
}

func TestSetModelDiscoverSendsKey(t *testing.T) {
	key := setProbeKey()
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":[{"id":"new-model","max_model_len":8192}]}`))
	}))
	t.Cleanup(srv.Close)

	t.Setenv("HOME", t.TempDir())
	env, out, _ := testEnv(t)
	env.Profile = config.WithMain(srv.URL+"/v1", "")
	envVar := "KONSOLAI_SET_PROBE_KEY"
	t.Setenv(envVar, key)
	m := env.Profile.Models["default"]
	m.APIKeyEnv = envVar
	env.Profile.Models["default"] = m

	if code := runSet(context.Background(), env, []string{"model", "discover"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if auth != "Bearer "+key {
		t.Fatalf("/set model discover did not send the key: %q", auth)
	}
	if text := out.String(); !strings.Contains(text, "/set model add new-model") {
		t.Fatalf("discover output\n%s", text)
	}
}

// The table and /doctor say how large the window is and who says so.
func TestModelWindowAndItsSource(t *testing.T) {
	for name, tc := range map[string]struct {
		served  string
		context int
		table   string
		doctor  string
	}{
		"settings": {`{"id":"m","max_model_len":64000}`, 16000, "ctx 16000 ", "16,000 tokens, from the settings"},
		"server":   {`{"id":"m","max_model_len":64000}`, 0, "ctx 64000 (server)", "64,000 tokens, from the server"},
		"nobody":   {`{"id":"m"}`, 0, "ctx 32768 (not known, a guess)", "not known, so 32,768 tokens are used"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"data":[` + tc.served + `]}`))
			}))
			t.Cleanup(srv.Close)
			restoreDoctorHooks(t)
			env, out, home := doctorEnv(t, srv.URL+"/v1")
			doctorHome = func() (string, error) { return home, nil }
			env.Profile = config.WithMain(srv.URL+"/v1", "m")
			m := env.Profile.Models["default"]
			m.Context = tc.context
			env.Profile.Models["default"] = m
			if code := runSet(context.Background(), env, []string{"model"}); code != 0 || !strings.Contains(out.String(), tc.table) {
				t.Fatalf("exit %d, no %q in\n%s", code, tc.table, out.String())
			}
			out.Reset()
			runDoctor(context.Background(), env, nil)
			if !strings.Contains(out.String(), "main context window") || !strings.Contains(out.String(), tc.doctor) {
				t.Fatalf("no %q in\n%s", tc.doctor, out.String())
			}
			if fix := strings.Contains(out.String(), "/set model context default <tokens>"); fix != (name == "nobody") {
				t.Fatalf("how to set it: %v\n%s", fix, out.String())
			}
		})
	}
	id, _, n, from := modelIdentity(&Env{}, config.Model{Endpoint: "https://api.deepseek.com/v1", Model: "deepseek-flash"})
	if id != "deepseek-flash" || n < 100000 || from != "provider" {
		t.Fatalf("%s %d %s", id, n, from)
	}
}
