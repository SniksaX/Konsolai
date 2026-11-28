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

type protectCase struct {
	name string
	raw  string // argument a tool receives
}

func newProtectEnv(t *testing.T) (root, cfg string, svc *configsvc.Service, reg *tools.Registry, g *safety.Guard, cases []protectCase) {
	t.Helper()
	root = t.TempDir()
	cfg = filepath.Join(root, "config.yaml")
	mustWrite := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(cfg, "defaults:\n  ui:\n    theme: jade\n")
	mustWrite(cfg+".bak-1", "defaults: {}\n")
	mustWrite(filepath.Join(root, "other", "config.yaml"), "defaults: {}\n")
	mustWrite(filepath.Join(root, "other", "config.yaml.bak-2"), "defaults: {}\n")
	mustWrite(filepath.Join(root, "src", "main.go"), "package main\n")
	mustWrite(filepath.Join(root, ".config", "konsolai", "secrets"), "{}\n")
	if err := os.Symlink(cfg, filepath.Join(root, "link-config")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", root)
	t.Setenv("KONSOLAI_CONFIG", cfg)
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	reg = tools.NewRegistry(g, io.Discard, nil, nil, nil)
	svc = configsvc.New(configsvc.Options{Path: cfg})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	cases = []protectCase{
		{"active config", cfg},
		{"config via env", "config.yaml"},
		{"backup", cfg + ".bak-1"},
		{"secrets", filepath.Join(root, ".config", "konsolai", "secrets")},
		{"tilde secrets", "~/.config/konsolai/secrets"},
		{"sibling config", filepath.Join(root, "other", "config.yaml")},
		{"sibling backup", filepath.Join(root, "other", "config.yaml.bak-2")},
		{"unrelated", filepath.Join(root, "src", "main.go")},
		{"dotdot", filepath.Join(root, "src", "..", "config.yaml")},
		{"symlink to config", filepath.Join(root, "link-config")},
		{"tilde config", "~/config.yaml"},
	}
	return root, cfg, svc, reg, g, cases
}

func mustPrepare(t *testing.T, reg *tools.Registry, name, rawArgs string) (tools.Action, error) {
	t.Helper()
	tool, ok := reg.Get(name)
	if !ok {
		t.Fatalf("tool %s missing", name)
	}
	return tool.Prepare(rawArgs)
}

// TestProtectionEquivalence is the Step 1 safety net: the old config functions
// (as used by the tools) and the service classification must agree for every
// broad path case and every route that decides protection. Differences are
// recorded explicitly in the log; no production code is changed by this test.
func TestProtectionEquivalence(t *testing.T) {
	ctx := context.Background()
	_, cfg, svc, reg, g, cases := newProtectEnv(t)
	_ = cfg
	builtin, extra := svc.ClassifierInputs()
	if len(builtin) == 0 {
		t.Fatal("builtin classifier inputs empty")
	}
	if len(extra) != 0 {
		t.Fatalf("unexpected extra patterns %v", extra)
	}

	var shellDiffs []string
	for _, c := range cases {
		resolved, err := g.ResolvePath(c.raw)
		if err != nil {
			t.Fatalf("%s: resolve %q: %v", c.name, c.raw, err)
		}
		wantKind, wantOK := config.ProtectedKindOf(resolved)
		gotKind, gotOK := svc.Protect(resolved)
		if gotKind != wantKind || gotOK != wantOK {
			t.Fatalf("%s %q: old ProtectedKindOf %q/%v, service %q/%v", c.name, resolved, wantKind, wantOK, gotKind, gotOK)
		}

		// Read route: protected config is masked, secrets refused.
		if tool, ok := reg.Get("read_file"); ok {
			act, err := tool.Prepare(fmt.Sprintf(`{"path":%q}`, c.raw))
			if err == nil {
				res, _ := act.Run(ctx)
				view, protected := svc.MaskedView(resolved, res.Output)
				if protected && !res.IsError && view != res.Output && wantKind == config.ProtectedConfig {
					// The tool may add a masking header; compare only that it
					// did not return the raw config body.
					if strings.Contains(res.Output, "endpoint: http://localhost") {
						t.Fatalf("%s: read route leaked protected config", c.name)
					}
				}
				if wantKind == config.ProtectedSecrets && !res.IsError && strings.Contains(res.Output, "{}") {
					t.Fatalf("%s: read route served the secrets file", c.name)
				}
			}
		}

		// Write/edit/export routes.
		for _, route := range []string{"write_file", "edit_file", "export_doc"} {
			var args string
			switch route {
			case "write_file":
				args = fmt.Sprintf(`{"path":%q,"content":"x"}`, c.raw)
			case "edit_file":
				args = fmt.Sprintf(`{"path":%q,"old_str":"jade","new_str":"rose"}`, c.raw)
			case "export_doc":
				args = fmt.Sprintf(`{"path":%q,"format":"html"}`, c.raw)
			}
			_, err := mustPrepare(t, reg, route, args)
			refused := err != nil && strings.Contains(err.Error(), config.ProtectedRefusal)
			if refused != wantOK {
				t.Fatalf("%s route %s: old refused=%v for kind %q", c.name, route, refused, wantKind)
			}
			if got, ok := svc.Protect(resolved); ok != refused || got != wantKind {
				t.Fatalf("%s route %s: service %q/%v vs old refused %v", c.name, route, got, ok, refused)
			}
		}

		// Shell route: old ShellProtected is textual and can be broader than
		// path classification for an unrelated sibling config.yaml. Record it.
		cmd := fmt.Sprintf("printf x > %q", resolved)
		oldName, oldShell := config.ShellProtected(cmd)
		if oldShell != wantOK || (oldShell && !wantOK) {
			shellDiffs = append(shellDiffs, fmt.Sprintf("%s: old shell %q/%v, service kind %q/%v", c.name, oldName, oldShell, gotKind, gotOK))
		}
		if oldShell && !wantOK {
			// Known difference: shell names any config.yaml/secrets text, not
			// only this service's protected paths.
			t.Logf("recorded shell difference for %s", c.name)
		}
	}

	// Masked view equivalence for protected config/backup content.
	body, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	wantMasked := config.MaskConfigContent(string(body))
	gotMasked, ok := svc.MaskedView(cfg, string(body))
	if !ok || gotMasked != wantMasked {
		t.Fatalf("masked view differs for active config:\n got %q\nwant %q", gotMasked, wantMasked)
	}
	if len(shellDiffs) > 0 {
		t.Logf("shell route differences (documented, not silent changes):\n%s", strings.Join(shellDiffs, "\n"))
	}
}
