package web

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestLiveClientR22Config is the real-client contract test for the v0.8
// settings surface (S5): the REAL web/src/api.ts reads the bootstrap themes,
// appearance and approval mode, and the same authenticated page fetches the
// config, secrets, models, probe, profiles and about routes against the real
// server. A runtime-assembled secret value is written write-only and must never
// come back in a response or in the server log. The node script reports MARK
// lines and the exit code; both are asserted here. It skips when node or the
// web dependencies are absent.
func TestLiveClientR22Config(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not on PATH; the live client test needs the real web client")
	}
	webDir, err := filepath.Abs(filepath.Join("..", "..", "web"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(webDir, "tests", "live", "client_r22_config.mjs")
	if _, err := os.Stat(script); err != nil {
		t.Fatalf("settings contract script %s: %v", script, err)
	}
	if _, err := os.Stat(filepath.Join(webDir, "node_modules", "vite", "package.json")); err != nil {
		t.Skip("web/node_modules is not installed; run npm ci in web/ before the live client test")
	}

	ss := newSettingsServer(t, "# keep\ndefault_profile: alpha\nprofiles:\n  alpha:\n    ui:\n      theme: jade\n  beta:\n    ui:\n      theme: mono\n")
	// Never a literal credential in this file: the value is assembled at runtime
	// and passed to the template script, which writes it through the real route.
	secret := strings.Join([]string{"sk", "r22", "settings", "only", "value"}, "-")

	ctx, cancel := context.WithTimeout(context.Background(), scaledTestTimeoutInternal(180*time.Second))
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, ss.base, ss.srv.Token(), secret)
	cmd.Dir = webDir
	output, err := cmd.CombinedOutput()
	t.Logf("settings contract client output:\n%s", output)
	text := string(output)
	if err != nil {
		t.Fatalf("the real client settings script failed: %v", err)
	}
	for _, marker := range []string{
		"MARK bootstrap themes=6 appearance=",
		"MARK config keys=",
		"MARK secret write-only set=true value-echoed=false",
		"MARK models typed=add/update/delete probe=online/7",
		"MARK profiles current=beta restart=true",
		"MARK settings ok config=yes secrets=yes models=yes profiles=yes about=yes",
		"CONFIG-R22-OK",
	} {
		if !strings.Contains(text, marker) {
			t.Fatalf("settings client output misses %q\n%s", marker, text)
		}
	}
	logText := ss.log.String()
	if strings.Contains(logText, secret) {
		t.Fatalf("the server log leaked the secret value: %q", logText)
	}
	if !strings.Contains(logText, "config change: ui.appearance") {
		t.Fatalf("the config write was not logged by key name: %q", logText)
	}
	// The empty config file was written through the route; the profile name must
	// not leak the secret and the probe seam was used (fixed 7 ms answer).
	if strings.Contains(text, "postgres://") || strings.Contains(text, "password") {
		t.Fatalf("the settings output leaked connection material\n%s", text)
	}
}
