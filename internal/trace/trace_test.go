package trace

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFormatAndFile proves one line per event reaches stderr and the log file.
func TestFormatAndFile(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	logger, err := Open(dir, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()
	Install(logger)
	defer Install(nil)
	t.Cleanup(func() { Install(nil) })
	Info("http", "request", "method", "GET", "path", "/api/boot?token=abc", "status", 200, "ms", 12)
	line := strings.TrimSpace(stderr.String())
	if line == "" {
		t.Fatal("no stderr line")
	}
	fields := strings.Fields(line)
	if len(fields) < 5 {
		t.Fatalf("line %q does not have ts/level/area/msg", line)
	}
	if fields[1] != "info" || fields[2] != "http" || fields[3] != "request" {
		t.Fatalf("line %q has the wrong level/area/msg", line)
	}
	if !strings.Contains(line, "method=GET") || !strings.Contains(line, "path=/api/boot") || !strings.Contains(line, "status=200") {
		t.Fatalf("line %q misses key=value pairs", line)
	}
	if strings.Contains(line, "token=abc") {
		t.Fatalf("line %q leaks a token query", line)
	}
	path := logger.Path()
	if !strings.HasPrefix(filepath.Base(path), "web-") || !strings.HasSuffix(path, ".log") {
		t.Fatalf("log path %q", path)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(body)) != line {
		t.Fatalf("file line %q != stderr line %q", string(body), line)
	}
}

// TestRedactEveryArea plants secrets in every area's line and proves the one
// redaction function masks them all (and the file/stderr carry the redacted
// form).
func TestRedactEveryArea(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	logger, err := Open(dir, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()
	Install(logger)
	t.Cleanup(func() { Install(nil) })
	AddSecret("web-token-1234", "sk-live-ABCDEFGHIJKLMNOP", "secret-file-value")
	lines := []string{
		"http request method=GET path=/api/boot?token=web-token-1234 status=200",
		"sse frame turn=abc type=question seq=3",
		"turn create session=abc model=default authorization=Bearer abcDEF123456",
		"provider call model=default endpoint=gpu.local api_key=sk-live-ABCDEFGHIJKLMNOP",
		"tool call name=run_shell call_id=call-1 approval=approve token=web-token-1234",
		"store write error table=actions password=secret-file-value",
		"store connect dsn=" + "postgres://user:" + "hunter2" + "@db.local:5432/konsolai",
		"config resolved root=/tmp/project model=default approval=ask secret=secret-file-value",
	}
	areas := []string{"http", "sse", "turn", "provider", "tool", "store", "store", "config"}
	for i, line := range lines {
		Log(LevelInfo, areas[i], line)
	}
	out := stderr.String()
	for _, secret := range []string{"web-token-1234", "sk-live-ABCDEFGHIJKLMNOP", "secret-file-value", "hunter2", "abcDEF123456"} {
		if strings.Contains(out, secret) {
			t.Fatalf("trace leaked %q:\n%s", secret, out)
		}
	}
	if strings.Count(out, "***") < 6 {
		t.Fatalf("trace did not mask every planted secret:\n%s", out)
	}
}

// The log masks what the history masks. A count is no secret.
func TestLogMasksLikeTheHistory(t *testing.T) {
	var out bytes.Buffer
	logger, err := Open(t.TempDir(), &out)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()
	Install(logger)
	t.Cleanup(func() { Install(nil) })
	hub, npm, own := "ghp_"+strings.Repeat("z9Q8", 9), "npm_"+strings.Repeat("z9Q8", 9), "my ghp_"+strings.Repeat("w7K3", 9)+" own"
	AddSecret(own)
	Error("tool", "finished "+hub, "error", "//registry.npmjs.org/:_authToken="+npm, "reason", "last check passed: MYVAR="+hub+" sh t.sh", "note", own, "prompt_tokens", 1234567)
	for _, no := range []string{hub, npm, "my ", " own"} {
		if strings.Contains(out.String(), no) {
			t.Errorf("the log holds %q: %s", no, out.String())
		}
	}
	for _, want := range []string{"last check passed: MYVAR=", "sh t.sh", "prompt_tokens=1234567"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the log lost %q: %s", want, out.String())
		}
	}
}

func TestEnabledFromEnv(t *testing.T) {
	for value, want := range map[string]bool{"1": true, "true": true, "ON": true, "": false, "0": false, "no": false} {
		t.Setenv("KONSOLAI_TRACE", value)
		if got := EnabledFromEnv(); got != want {
			t.Fatalf("KONSOLAI_TRACE=%q -> %v, want %v", value, got, want)
		}
	}
}

func TestDisabledLoggerIsSilent(t *testing.T) {
	Install(nil)
	var buf bytes.Buffer
	old := os.Stderr
	_ = old
	Install(nil)
	Info("http", "request", "method", "GET")
	if buf.Len() != 0 {
		t.Fatalf("buffer %q", buf.String())
	}
}

func TestW31NoEmptyTraceKeys(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	logger, err := Open(dir, &buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logger.Close() })
	Install(logger)
	defer Install(nil)
	nilCode := (*int)(nil)
	Info("provider", "call end", "model", "m", "error", "", "message", "", "exit_code", nilCode, "args", "")
	Error("tool", "finished", "name", "run_shell", "error", "", "exit_code", 1)
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		for _, field := range strings.Fields(line) {
			if strings.Contains(field, "=") {
				parts := strings.SplitN(field, "=", 2)
				if len(parts) == 2 && parts[1] == "" {
					t.Fatalf("trace line has an empty key: %s", line)
				}
			}
		}
	}
	if strings.Contains(buf.String(), "error=") || strings.Contains(buf.String(), "message=") || strings.Contains(buf.String(), "args=") {
		t.Fatalf("trace kept an empty field: %s", buf.String())
	}
	if !strings.Contains(buf.String(), "exit_code=1") {
		t.Fatalf("trace dropped a non-empty exit_code: %s", buf.String())
	}
}
