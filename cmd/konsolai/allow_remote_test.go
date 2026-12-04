package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
)

// G2(a) at the real binary: --allow-remote is the explicit process-scoped
// opt-in for a non-interactive run. Without it the entry refuses before any
// provider request; with it the request happens; privacy.allow_remote=false
// still wins. The fake provider is a loopback listener the profile classifies
// as remote (0.0.0.0), so no real remote host or key is involved.
type allowRemoteProvider struct {
	requests atomic.Int64
}

func (p *allowRemoteProvider) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"m","max_model_len":8192}]}`))
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, _ *http.Request) {
		p.requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		payload, _ := json.Marshal(map[string]any{
			"choices": []map[string]any{{"delta": map[string]any{"content": "remote-ok"}}},
		})
		_, _ = io.WriteString(w, "data: "+string(payload)+"\n\n")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})
	return mux
}

// allowRemoteChildEnv builds an isolated child environment (temp HOME/XDG) and
// writes the config that points the default model at the fake remote endpoint.
func allowRemoteChildEnv(t *testing.T, endpoint string, allowRemote bool) []string {
	t.Helper()
	xdg := t.TempDir()
	home := filepath.Join(xdg, "home")
	for _, dir := range []string{home, filepath.Join(xdg, "cache"), filepath.Join(xdg, "data"), filepath.Join(xdg, "state"), filepath.Join(xdg, "runtime")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cfgDir := filepath.Join(xdg, "konsolai")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	allowed := "false"
	if allowRemote {
		allowed = "true"
	}
	cfg := "default_profile: default\n" +
		"defaults:\n" +
		"  llm:\n" +
		"    endpoint: " + endpoint + "\n" +
		"    model: m\n" +
		"  database:\n" +
		"    url: \"\"\n" +
		"  rag:\n" +
		"    enabled: false\n" +
		"  ui:\n" +
		"    banner: false\n" +
		"  privacy:\n" +
		"    allow_remote: " + allowed + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"XDG_CONFIG_HOME=" + xdg,
		"XDG_CACHE_HOME=" + filepath.Join(xdg, "cache"),
		"XDG_DATA_HOME=" + filepath.Join(xdg, "data"),
		"XDG_STATE_HOME=" + filepath.Join(xdg, "state"),
		"XDG_RUNTIME_DIR=" + filepath.Join(xdg, "runtime"),
		"INPUTRC=/dev/null",
		"NO_COLOR=1",
	}
}

// allowRemoteRun executes the built binary with a non-TTY stdin.
func allowRemoteRun(t *testing.T, endpoint string, allowRemoteConfig bool, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cmdArgs := append([]string{"--plain"}, args...)
	cmd := exec.Command(e2eKonsolai(t), cmdArgs...)
	cmd.Dir = t.TempDir()
	cmd.Env = allowRemoteChildEnv(t, endpoint, allowRemoteConfig)
	cmd.Stdin = strings.NewReader("")
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	done := make(chan error, 1)
	go func() { done <- cmd.Run() }()
	select {
	case err := <-done:
		if err == nil {
			return 0, outBuf.String(), errBuf.String()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), outBuf.String(), errBuf.String()
		}
		t.Fatalf("run konsolai: %v", err)
	case <-time.After(scaledTestWait(30 * time.Second)):
		_ = cmd.Process.Kill()
		t.Fatal("konsolai did not finish within the deadline")
	}
	return 0, "", ""
}

func TestAllowRemoteFlagParsing(t *testing.T) {
	inv, err := parseArgs([]string{"--allow-remote", "hello"})
	if err != nil || !inv.AllowRemote || inv.Request != "hello" {
		t.Fatalf("parse %+v err %v", inv, err)
	}
	inv, err = parseArgs([]string{"hello"})
	if err != nil || inv.AllowRemote {
		t.Fatalf("default parse %+v err %v", inv, err)
	}
	if !strings.Contains(usageText, "--allow-remote") {
		t.Fatalf("usage text does not name --allow-remote: %q", usageText)
	}
}

func TestAllowRemoteNonInteractive(t *testing.T) {
	provider := &allowRemoteProvider{}
	srv := httptest.NewServer(provider.handler())
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	remoteEndpoint := "http://0.0.0.0:" + u.Port() + "/v1"
	if !config.URLIsRemote(remoteEndpoint) {
		t.Fatalf("test endpoint %q is not classified remote", remoteEndpoint)
	}

	t.Run("without the flag refuses before any request", func(t *testing.T) {
		code, stdout, stderr := allowRemoteRun(t, remoteEndpoint, true, "--intent", "answer", "hello")
		if code == 0 {
			t.Fatalf("a non-interactive run without --allow-remote finished: stdout %q stderr %q", stdout, stderr)
		}
		for _, want := range []string{"--allow-remote", "this run cannot read an answer (stdin is not a terminal)"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("refusal %q misses %q", stderr, want)
			}
		}
		if got := provider.requests.Load(); got != 0 {
			t.Fatalf("the refused run made %d provider requests", got)
		}
	})

	t.Run("with the flag proceeds", func(t *testing.T) {
		code, stdout, stderr := allowRemoteRun(t, remoteEndpoint, true, "--allow-remote", "--intent", "answer", "hello")
		if code != 0 {
			t.Fatalf("consented run exit %d: stdout %q stderr %q", code, stdout, stderr)
		}
		if provider.requests.Load() == 0 {
			t.Fatal("the consented run made no provider request")
		}
		if !strings.Contains(stdout, "remote-ok") {
			t.Fatalf("answer missing from stdout: %q", stdout)
		}
	})

	t.Run("allow_remote false still wins", func(t *testing.T) {
		before := provider.requests.Load()
		code, _, stderr := allowRemoteRun(t, remoteEndpoint, false, "--allow-remote", "--intent", "answer", "hello")
		if code == 0 {
			t.Fatal("privacy.allow_remote=false with --allow-remote finished the run")
		}
		if !strings.Contains(stderr, "privacy.allow_remote") {
			t.Fatalf("refusal %q misses privacy.allow_remote", stderr)
		}
		if got := provider.requests.Load(); got != before {
			t.Fatalf("privacy refusal made %d provider requests", got-before)
		}
	})
}
