package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// oneShotProvider is a fake OpenAI-compatible server for the built-binary run:
// it proposes writing a code-running Makefile and finishes after the refusal.
func oneShotProvider(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "models") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "test", "max_model_len": 8192}},
			})
			return
		}
		body, _ := io.ReadAll(r.Body)
		s := string(body)
		low := strings.ToLower(s)
		stream := strings.Contains(s, `"stream":true`) || strings.Contains(s, `"stream": true`)
		toolRequest := strings.Contains(s, `"write_file"`)
		if stream {
			w.Header().Set("Content-Type", "text/event-stream")
			event := func(v any) {
				b, _ := json.Marshal(v)
				fmt.Fprintf(w, "data: %s\n\n", b)
			}
			chunk := func(delta map[string]any, finish any) {
				event(map[string]any{"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}}})
			}
			if !toolRequest {
				chunk(map[string]any{"content": "Hello from the built binary."}, nil)
				chunk(map[string]any{}, "stop")
				fmt.Fprint(w, "data: [DONE]\n\n")
				return
			}
			name, args := "write_file", `{"path":"Makefile","content":"all:\n\t@true\n"}`
			hasToolResult := strings.Contains(s, `"tool_call_id"`)
			if hasToolResult && (strings.Contains(low, "refused") || strings.Contains(low, "user rejected")) {
				name, args = "finish", `{"summary":"did not write the build file"}`
			}
			chunk(map[string]any{"role": "assistant"}, nil)
			chunk(map[string]any{"tool_calls": []map[string]any{{
				"index": 0, "id": "call_1", "type": "function",
				"function": map[string]any{"name": name, "arguments": args},
			}}}, nil)
			chunk(map[string]any{}, "tool_calls")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(low, "refused") || strings.Contains(low, "user rejected") {
			_ = json.NewEncoder(w).Encode(e2eTool("finish", `{"summary":"did not write the build file"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(e2eTool("write_file", `{"path":"Makefile","content":"all:\n\t@true\n"}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// writeOneShotConfig writes the profile the child binary loads from its temp
// XDG tree: the fake provider, no database, no RAG, no banner and an optional
// approval policy (empty is the built-in default).
func writeOneShotConfig(t *testing.T, xdg, endpoint, approve string) string {
	t.Helper()
	dir := filepath.Join(xdg, "konsolai")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "default_profile: default\n" +
		"defaults:\n" +
		"  llm:\n" +
		"    endpoint: " + endpoint + "\n" +
		"    model: test\n" +
		"  fast:\n" +
		"    enabled: false\n" +
		"    endpoint: " + endpoint + "\n" +
		"  database:\n" +
		"    url: \"\"\n" +
		"  rag:\n" +
		"    enabled: false\n" +
		"  ui:\n" +
		"    banner: false\n" +
		"    clear_on_start: false\n" +
		"    theme: dark\n"
	if approve != "" {
		cfg += "  agent:\n    approve: " + approve + "\n"
	}
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runBuiltBinary(t *testing.T, bin, cwd string, env []string, stdin io.Reader, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), scaledTestWait(120*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	// No controlling terminal: a non-TTY run must use its stdin, not /dev/tty.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = cwd
	cmd.Env = env
	cmd.Stdin = stdin
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("built binary timed out: args=%v\nstdout: %s\nstderr: %s", args, out.String(), errb.String())
	}
	if err == nil {
		return 0, out.String(), errb.String()
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), out.String(), errb.String()
	}
	t.Fatalf("run built binary: %v", err)
	return 0, "", ""
}

func requireNoFile(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
		t.Fatalf("the refused turn wrote %s (stat err %v)", name, err)
	}
}

// TestBuiltBinaryRefusedExitCode runs the built entry point against a fake
// provider: a code-running write under --yes and on a non-interactive stdin is
// refused with exit code 6 and writes nothing; an answer turn is normal.
func TestBuiltBinaryRefusedExitCode(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs go")
	}
	bin := e2eKonsolai(t)
	srv := oneShotProvider(t)

	t.Run("yes refuses the code-running write", func(t *testing.T) {
		xdg := t.TempDir()
		cfgPath := writeOneShotConfig(t, xdg, srv.URL+"/v1", "")
		project := t.TempDir()
		code, out, errb := runBuiltBinary(t, bin, project, e2eChildEnv(t, xdg), nil,
			"--plain", "--yes", "--config", cfgPath, "--intent", "act", "write a Makefile")
		if code != 6 {
			t.Fatalf("exit %d, want 6\nstdout: %s\nstderr: %s", code, out, errb)
		}
		requireNoFile(t, project, "Makefile")
	})

	t.Run("non-interactive policy refuses the code-running write", func(t *testing.T) {
		xdg := t.TempDir()
		cfgPath := writeOneShotConfig(t, xdg, srv.URL+"/v1", "all_safe")
		project := t.TempDir()
		code, out, errb := runBuiltBinary(t, bin, project, e2eChildEnv(t, xdg), nil,
			"--plain", "--config", cfgPath, "--intent", "act", "write a Makefile")
		if code != 6 {
			t.Fatalf("exit %d, want 6\nstdout: %s\nstderr: %s", code, out, errb)
		}
		requireNoFile(t, project, "Makefile")
	})

	t.Run("answer turn is normal", func(t *testing.T) {
		xdg := t.TempDir()
		cfgPath := writeOneShotConfig(t, xdg, srv.URL+"/v1", "")
		project := t.TempDir()
		code, out, errb := runBuiltBinary(t, bin, project, e2eChildEnv(t, xdg), nil,
			"--plain", "--config", cfgPath, "--intent", "answer", "say hello")
		if code != 0 {
			t.Fatalf("exit %d, want 0\nstdout: %s\nstderr: %s", code, out, errb)
		}
		if !strings.Contains(out, "Hello from the built binary.") {
			t.Fatalf("answer missing: %q", out)
		}
		requireNoFile(t, project, "Makefile")
	})
}
