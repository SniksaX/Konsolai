package configsvc

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadSnapshotAndValidate(t *testing.T) {
	path := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n  safety:\n    extra_sensitive_paths:\n      - infra/**\n")
	svc := New(Options{Path: path})
	snap, err := svc.Load()
	if err != nil {
		t.Fatal(err)
	}
	if snap.UI.Theme != "jade" {
		t.Fatalf("theme %q", snap.UI.Theme)
	}
	if got := snap.Safety.ExtraSensitivePaths; len(got) != 1 || got[0] != "infra/**" {
		t.Fatalf("extra %v", got)
	}
	if err := svc.Validate(); err != nil {
		t.Fatal(err)
	}
	if svc.Path() != path {
		t.Fatalf("path %q", svc.Path())
	}
	resolved, err := svc.ResolvedPath()
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if resolved == "" {
		t.Fatal("no resolved path")
	}
	// The returned snapshot is detached from the service copy.
	snap.Models["mutated"] = config.Model{Endpoint: "http://changed.invalid/v1"}
	again := svc.Snapshot()
	if _, ok := again.Models["mutated"]; ok {
		t.Fatal("snapshot mutation reached the service")
	}
}

func TestApplyUpdatesFileAndSnapshot(t *testing.T) {
	path := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n")
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	before := svc.Snapshot()
	effect, snap, err := svc.Apply(Change{Key: "ui.theme", Value: "rose"})
	if err != nil {
		t.Fatal(err)
	}
	if effect != ApplyNow {
		t.Fatalf("effect %v", effect)
	}
	if snap.UI.Theme != "rose" || svc.Snapshot().UI.Theme != "rose" {
		t.Fatalf("snapshot theme %q / %q", snap.UI.Theme, svc.Snapshot().UI.Theme)
	}
	body, _ := os.ReadFile(path)
	if !strings.Contains(string(body), "theme: rose") {
		t.Fatalf("file %q", body)
	}
	if before.UI.Theme != "jade" {
		t.Fatal("old snapshot changed")
	}
}

func TestFailedApplyLeavesFileAndSnapshot(t *testing.T) {
	path := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n")
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	oldBody, _ := os.ReadFile(path)
	if _, _, err := svc.Apply(Change{Key: "llm.max_tokens.answer", Value: "not-a-number"}); err == nil {
		t.Fatal("invalid value was accepted")
	}
	newBody, _ := os.ReadFile(path)
	if string(newBody) != string(oldBody) {
		t.Fatalf("file changed after failed apply:\n%s", newBody)
	}
	if svc.Snapshot().UI.Theme != "jade" {
		t.Fatalf("snapshot changed: %q", svc.Snapshot().UI.Theme)
	}
}

func TestProtectMaskedEquivalence(t *testing.T) {
	path := writeConfig(t, "defaults:\n  database:\n    url: postgres://user:supersecret@db.example:5432/konsolai\n")
	t.Setenv("KONSOLAI_CONFIG", path)
	home := t.TempDir()
	t.Setenv("HOME", home)
	backup := path + ".bak-1"
	if err := os.WriteFile(backup, []byte("defaults: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	secrets := filepath.Join(home, ".config", "konsolai", "secrets")
	if err := os.MkdirAll(filepath.Dir(secrets), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secrets, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		path, backup, secrets,
		filepath.Join(filepath.Dir(path), "config.yaml"),
		filepath.Join(filepath.Dir(path), "config.yaml.bak-2"),
		filepath.Join(t.TempDir(), "unrelated.txt"),
	} {
		wantKind, wantOK := config.ProtectedKindOf(p)
		gotKind, gotOK := svc.Protect(p)
		if gotKind != wantKind || gotOK != wantOK {
			t.Fatalf("%s: service %q/%v, old %q/%v", p, gotKind, gotOK, wantKind, wantOK)
		}
	}
	content := "defaults:\n  database:\n    url: postgres://user:supersecret@db.example:5432/konsolai\n"
	oldMasked := config.MaskConfigContent(content)
	masked, ok := svc.MaskedView(path, content)
	if !ok || masked != oldMasked {
		t.Fatalf("masked view differs\n got %q\nwant %q", masked, oldMasked)
	}
	view, ok := svc.MaskedView(secrets, "raw")
	if !ok || !strings.Contains(view, config.ProtectedReadHint) || strings.Contains(view, "raw") {
		t.Fatalf("secrets view %q %v", view, ok)
	}
}

func TestClassifierInputs(t *testing.T) {
	path := writeConfig(t, "defaults:\n  safety:\n    extra_sensitive_paths:\n      - infra/**\n")
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	builtin, extra := svc.ClassifierInputs()
	if len(extra) != 1 || extra[0] != "infra/**" {
		t.Fatalf("extra %v", extra)
	}
	found := false
	for _, p := range builtin {
		if p == "makefile" || p == "Makefile" {
			found = true
		}
	}
	if !found {
		t.Fatalf("built-in patterns missing: %v", builtin)
	}
	all := svc.SortedInputs()
	for i := 1; i < len(all); i++ {
		if all[i-1] > all[i] {
			t.Fatalf("inputs not sorted: %v", all)
		}
	}
}

func TestTwoServicesDoNotInterfere(t *testing.T) {
	pathA := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n")
	pathB := writeConfig(t, "defaults:\n  ui:\n    theme: amber\n")
	a, b := New(Options{Path: pathA}), New(Options{Path: pathB})
	if _, err := a.Load(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Load(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Apply(Change{Key: "ui.theme", Value: "rose"}); err != nil {
		t.Fatal(err)
	}
	if a.Snapshot().UI.Theme != "rose" || b.Snapshot().UI.Theme != "amber" {
		t.Fatalf("services interfered: %q %q", a.Snapshot().UI.Theme, b.Snapshot().UI.Theme)
	}
}

func TestConcurrentSnapshots(t *testing.T) {
	path := writeConfig(t, "defaults:\n  ui:\n    theme: jade\n")
	svc := New(Options{Path: path})
	if _, err := svc.Load(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			theme := "jade"
			if i%2 == 1 {
				theme = "rose"
			}
			_, _, _ = svc.Apply(Change{Key: "ui.theme", Value: theme})
		}(i)
		go func() {
			defer wg.Done()
			snap := svc.Snapshot()
			if snap.UI.Theme != "" && snap.UI.Theme != "jade" && snap.UI.Theme != "rose" {
				t.Errorf("unexpected snapshot %q", snap.UI.Theme)
			}
		}()
	}
	wg.Wait()
	snap := svc.Snapshot()
	if snap.UI.Theme != "jade" && snap.UI.Theme != "rose" {
		t.Fatalf("final snapshot %q", snap.UI.Theme)
	}
}
