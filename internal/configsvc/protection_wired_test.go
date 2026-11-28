package configsvc_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func wiredFixture(t *testing.T) (root, cfg string, g *safety.Guard) {
	t.Helper()
	root = t.TempDir()
	cfg = filepath.Join(root, "config.yaml")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(cfg, "defaults:\n  ui:\n    theme: jade\n")
	write(cfg+".bak-1", "defaults: {}\n")
	write(filepath.Join(root, "other", "config.yaml"), "defaults: {}\n")
	write(filepath.Join(root, "src", "main.go"), "package main\n")
	write(filepath.Join(root, ".config", "konsolai", "secrets"), "{}\n")
	if err := os.Symlink(cfg, filepath.Join(root, "link-config")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return root, cfg, g
}

func prepareResult(t *testing.T, reg *tools.Registry, name, args string) (tools.Action, error) {
	t.Helper()
	tool, ok := reg.Get(name)
	if !ok {
		t.Fatalf("tool %s missing", name)
	}
	return tool.Prepare(args)
}

// TestWiredProtectionRoutesMatchLegacy proves every protection route reads the
// same decisions once the registry carries the service as it does in production.
func TestWiredProtectionRoutesMatchLegacy(t *testing.T) {
	root, cfg, g := wiredFixture(t)
	t.Setenv("KONSOLAI_CONFIG", cfg)
	svc := configsvc.New(configsvc.Options{Flag: cfg})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	legacy := tools.NewRegistry(g, io.Discard, nil, nil, nil)
	wired := tools.NewRegistry(g, io.Discard, nil, nil, nil, tools.Options{Config: svc})
	ctx := context.Background()

	cases := []struct{ name, path string }{
		{"active config", cfg},
		{"config by name", "config.yaml"},
		{"config backup", cfg + ".bak-1"},
		{"secrets", filepath.Join(root, ".config", "konsolai", "secrets")},
		{"tilde secrets", "~/.config/konsolai/secrets"},
		{"sibling config", filepath.Join(root, "other", "config.yaml")},
		{"symlink to config", filepath.Join(root, "link-config")},
		{"dotdot", filepath.Join(root, "src", "..", "config.yaml")},
		{"unrelated", filepath.Join(root, "src", "main.go")},
	}
	writeArgs := map[string]string{
		"write_file": fmt.Sprintf(`{"path":%q,"content":"x"}`, "%s"),
		"edit_file":  fmt.Sprintf(`{"path":%q,"old_str":"jade","new_str":"rose"}`, "%s"),
		"export_doc": fmt.Sprintf(`{"path":%q,"format":"html"}`, "%s"),
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			// Write/edit/export refusals are byte-identical.
			for _, route := range []string{"write_file", "edit_file", "export_doc"} {
				args := fmt.Sprintf(writeArgs[route], c.path)
				_, legacyErr := prepareResult(t, legacy, route, args)
				_, wiredErr := prepareResult(t, wired, route, args)
				legacyText, wiredText := errorText(legacyErr), errorText(wiredErr)
				if legacyText != wiredText {
					t.Fatalf("%s legacy %q wired %q", route, legacyText, wiredText)
				}
			}
			// The read route serves identical masked bytes and refusals.
			readArgs := fmt.Sprintf(`{"path":%q}`, c.path)
			legacyAct, legacyErr := prepareResult(t, legacy, "read_file", readArgs)
			wiredAct, wiredErr := prepareResult(t, wired, "read_file", readArgs)
			if errorText(legacyErr) != errorText(wiredErr) {
				t.Fatalf("read_file legacy %v wired %v", legacyErr, wiredErr)
			}
			if legacyAct != nil && wiredAct != nil {
				legacyRes, _ := legacyAct.Run(ctx)
				wiredRes, _ := wiredAct.Run(ctx)
				if legacyRes.Output != wiredRes.Output || legacyRes.IsError != wiredRes.IsError || legacyRes.Meta != wiredRes.Meta {
					t.Fatalf("read_file differs: %+v vs %+v", legacyRes, wiredRes)
				}
			}
			// Search over the protected content masks identically.
			searchArgs := fmt.Sprintf(`{"pattern":"jade","path":%q}`, root)
			legacyAct, legacyErr = prepareResult(t, legacy, "search", searchArgs)
			wiredAct, wiredErr = prepareResult(t, wired, "search", searchArgs)
			if errorText(legacyErr) != errorText(wiredErr) {
				t.Fatalf("search legacy %v wired %v", legacyErr, wiredErr)
			}
			if legacyAct != nil && wiredAct != nil {
				legacyRes, _ := legacyAct.Run(ctx)
				wiredRes, _ := wiredAct.Run(ctx)
				if legacyRes.Output != wiredRes.Output || legacyRes.IsError != wiredRes.IsError {
					t.Fatalf("search differs: %q vs %q", legacyRes.Output, wiredRes.Output)
				}
			}
			// The shell textual check is the historical (never narrowed) one.
			shellArgs := fmt.Sprintf(`{"cmd":%q}`, fmt.Sprintf("printf x > %q", c.path))
			_, legacyErr = prepareResult(t, legacy, "run_shell", shellArgs)
			_, wiredErr = prepareResult(t, wired, "run_shell", shellArgs)
			if errorText(legacyErr) != errorText(wiredErr) {
				t.Fatalf("run_shell legacy %q wired %q", errorText(legacyErr), errorText(wiredErr))
			}
		})
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// TestServiceFromFlagPathProtectsRoutes proves the entry's --config service
// (not Options.Path, no environment) protects file tools and shell commands.
func TestServiceFromFlagPathProtectsRoutes(t *testing.T) {
	_, cfg, g := wiredFixture(t)
	t.Setenv("KONSOLAI_CONFIG", "")
	svc := configsvc.New(configsvc.Options{Flag: cfg})
	if svc.Path() != cfg {
		t.Fatalf("service path %q want %q", svc.Path(), cfg)
	}
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil, tools.Options{Config: svc})
	for _, route := range []string{"write_file", "edit_file", "export_doc"} {
		args := fmt.Sprintf(map[string]string{
			"write_file": `{"path":%q,"content":"x"}`,
			"edit_file":  `{"path":%q,"old_str":"jade","new_str":"rose"}`,
			"export_doc": `{"path":%q,"format":"html"}`,
		}[route], cfg)
		if _, err := prepareResult(t, reg, route, args); err == nil || !strings.Contains(err.Error(), config.ProtectedRefusal) {
			t.Fatalf("%s did not refuse the flag config: %v", route, err)
		}
	}
	act, err := prepareResult(t, reg, "read_file", fmt.Sprintf(`{"path":%q}`, cfg))
	if err != nil {
		t.Fatal(err)
	}
	res, _ := act.Run(context.Background())
	if !strings.Contains(res.Output, "mask") && !strings.Contains(res.Meta, "masked") {
		t.Fatalf("read_file did not mask the flag config: %+v", res)
	}
	if _, err := prepareResult(t, reg, "run_shell", fmt.Sprintf(`{"cmd":%q}`, "printf x > "+cfg)); err == nil || !strings.Contains(err.Error(), config.ProtectedRefusal) {
		t.Fatalf("run_shell did not refuse the flag config: %v", err)
	}
}

// TestClassifierInputsDriveTheTools proves the wired routes read the extra
// patterns from the service snapshot, not from Options.ExtraSensitive.
func TestClassifierInputsDriveTheTools(t *testing.T) {
	root := t.TempDir()
	cfg := filepath.Join(root, "config.yaml")
	body := "defaults:\n  safety:\n    extra_sensitive_paths:\n      - infra/**\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("KONSOLAI_CONFIG", cfg)
	svc := configsvc.New(configsvc.Options{Flag: cfg})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	// The fallback list names a different glob; the service snapshot must win.
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil, tools.Options{
		Config:         svc,
		ExtraSensitive: []string{"fallback/**"},
	})
	reason, err := sensitiveReason(t, reg, "write_file", `{"path":"infra/run.sh","content":"x"}`)
	if err != nil || !strings.Contains(reason, "extra_sensitive_paths") {
		t.Fatalf("service extra not used: reason=%q err=%v", reason, err)
	}
	if reason, err := sensitiveReason(t, reg, "write_file", `{"path":"fallback/run.sh","content":"x"}`); err != nil || reason != "" {
		t.Fatalf("fallback extra leaked in: reason=%q err=%v", reason, err)
	}
	// Built-in classifier patterns still apply through the wired registry.
	if reason, err := sensitiveReason(t, reg, "write_file", `{"path":"scripts/deploy.sh","content":"x"}`); err != nil || reason == "" {
		t.Fatalf("built-in pattern lost: reason=%q err=%v", reason, err)
	}
	// The shell route reads the same classifier inputs.
	reason, err = sensitiveReason(t, reg, "run_shell", `{"cmd":"echo x > infra/run.sh"}`)
	if err != nil || !strings.Contains(reason, "extra_sensitive_paths") {
		t.Fatalf("shell service extra not used: reason=%q err=%v", reason, err)
	}
}

func sensitiveReason(t *testing.T, reg *tools.Registry, name, args string) (string, error) {
	t.Helper()
	tool, ok := reg.Get(name)
	if !ok {
		t.Fatalf("tool %s missing", name)
	}
	act, err := tool.Prepare(args)
	if err != nil {
		return "", err
	}
	s, ok := act.(interface{ SensitiveReason() string })
	if !ok {
		return "", nil
	}
	return s.SensitiveReason(), nil
}
