package configsvc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SniksaX/Konsolai/internal/config"
)

// ErrConfigExists means the config file is already there, so the first-run
// setup must not write it.
var ErrConfigExists = errors.New("configsvc: a config file already exists")

// ErrInvalidSetup means the model does not make a valid config.
var ErrInvalidSetup = errors.New("configsvc: invalid setup model")

// FileExists reports whether anything is at the config path. A dangling symlink
// counts: the user put it there. An unreadable path counts too.
func (s *Service) FileExists() bool {
	if s == nil {
		return true
	}
	_, err := os.Lstat(s.path)
	return !os.IsNotExist(err)
}

// CreateWithModel writes the first config file: one model, assigned to the main
// role. The body is built and validated in a private temp file by the same
// writers /set uses, then created exclusively, so a file that appears in the
// meantime is never overwritten.
func (s *Service) CreateWithModel(name string, m config.Model) (config.Config, error) {
	if s == nil {
		return config.Config{}, errors.New("configsvc: nil service")
	}
	if s.FileExists() {
		return config.Config{}, ErrConfigExists
	}
	dir, err := os.MkdirTemp("", "konsolai-setup-")
	if err != nil {
		return config.Config{}, fmt.Errorf("configsvc: temp dir: %w", err)
	}
	defer os.RemoveAll(dir)
	draft := &Service{path: filepath.Join(dir, "config.yaml"), profile: s.profile}
	if _, err := draft.ApplyModel(name, m, false); err != nil {
		return config.Config{}, fmt.Errorf("%w: %w", ErrInvalidSetup, err)
	}
	if _, _, err := draft.Apply(Change{Key: "roles.main", Value: name}); err != nil {
		return config.Config{}, fmt.Errorf("%w: %w", ErrInvalidSetup, err)
	}
	body, err := os.ReadFile(draft.path)
	if err != nil {
		return config.Config{}, fmt.Errorf("configsvc: read draft: %w", err)
	}
	if err := createExclusive(s.path, body); err != nil {
		return config.Config{}, err
	}
	return s.Load()
}

func createExclusive(path string, body []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("configsvc: mkdir: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return ErrConfigExists
		}
		return fmt.Errorf("configsvc: create %s: %w", path, err)
	}
	_, err = f.Write(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("configsvc: write %s: %w", path, err)
	}
	return nil
}
