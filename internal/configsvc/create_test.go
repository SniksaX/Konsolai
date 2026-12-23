package configsvc

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
)

func TestCreateWithModelWritesTheFirstConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.yaml")
	svc := New(Options{Path: path})
	if svc.FileExists() {
		t.Fatal("no file yet")
	}
	got, err := svc.CreateWithModel("ollama", config.Model{Endpoint: "http://127.0.0.1:11434/v1", Model: "qwen3:8b"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Roles.Main != "ollama" || got.MainModelID() != "qwen3:8b" || got.MainEndpoint() != "http://127.0.0.1:11434/v1" {
		t.Fatalf("main %q %q %q", got.Roles.Main, got.MainModelID(), got.MainEndpoint())
	}
	if len(got.Models) != 1 {
		t.Fatalf("models %v, want only the new one", got.ModelNames())
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v err=%v, want 0600", fi, err)
	}
	if svc.Snapshot().Roles.Main != "ollama" {
		t.Fatal("the snapshot was not refreshed")
	}
}

func TestCreateWithModelNeverOverwrites(t *testing.T) {
	m := config.Model{Endpoint: "http://127.0.0.1:8080/v1", Model: "m"}
	path := filepath.Join(t.TempDir(), "config.yaml")
	const mine = "# mine\n"
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Path: path}).CreateWithModel("x", m); !errors.Is(err, ErrConfigExists) {
		t.Fatalf("err=%v, want ErrConfigExists", err)
	}
	// A file that appears after the first check loses nothing either.
	if err := createExclusive(path, []byte("other")); !errors.Is(err, ErrConfigExists) {
		t.Fatalf("exclusive create err=%v, want ErrConfigExists", err)
	}
	if b, _ := os.ReadFile(path); string(b) != mine {
		t.Fatalf("the file changed: %q", b)
	}
	link := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.Symlink(filepath.Join(t.TempDir(), "missing.yaml"), link); err != nil {
		t.Fatal(err)
	}
	if _, err := New(Options{Path: link}).CreateWithModel("x", m); !errors.Is(err, ErrConfigExists) {
		t.Fatalf("dangling symlink err=%v, want ErrConfigExists", err)
	}
}

func TestCreateWithModelInvalidWritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := New(Options{Path: path}).CreateWithModel("x", config.Model{Endpoint: "not a url", Model: "m"}); !errors.Is(err, ErrInvalidSetup) {
		t.Fatalf("err=%v, want ErrInvalidSetup", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("a refused setup left a file: %v", err)
	}
}
