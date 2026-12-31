// Package configsvc is the neutral configuration service: load, validate,
// snapshot, apply changes and decide config protection without importing ui,
// terminal or network packages. The YAML parser, key table and atomic writer
// stay in internal/config; this package only sequences them.
package configsvc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// Effect says when an applied change takes effect.
type Effect int

const (
	ApplyNow Effect = iota
	ApplyNextTurn
	ApplyRestart
)

func (e Effect) String() string {
	switch e {
	case ApplyNextTurn:
		return "next turn"
	case ApplyRestart:
		return "restart"
	default:
		return "now"
	}
}

// Change is one config key change through the existing /set writer.
type Change struct {
	Key    string
	Value  string
	Remove bool
}

// Options identifies the file and profile the service reads.
type Options struct {
	Flag    string // --config
	Path    string // explicit path, overrides Flag
	Profile string // --profile
}

// Service owns one config file and its latest immutable profile snapshot. Two
// services share no state.
type Service struct {
	mu       sync.Mutex
	path     string
	profile  string
	snapshot config.Config
	notice   string
	loaded   bool
}

// New returns a service for the resolved config path and profile.
func New(opts Options) *Service {
	path := strings.TrimSpace(opts.Path)
	if path == "" {
		path = config.ResolveConfigPath(opts.Flag)
	}
	return &Service{path: path, profile: opts.Profile}
}

// Path is the configured path as given/derived (not symlink-resolved).
func (s *Service) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// ResolvedPath follows symlinks, like the config writer.
func (s *Service) ResolvedPath() (string, error) {
	if s == nil {
		return "", errors.New("configsvc: nil service")
	}
	return config.RealPath(s.path)
}

// Load parses the file, resolves the profile and stores an immutable snapshot.
func (s *Service) Load() (config.Config, error) {
	if s == nil {
		return config.Config{}, errors.New("configsvc: nil service")
	}
	file, err := config.Load(s.path)
	if err != nil {
		return config.Config{}, err
	}
	prof, err := file.Resolve(s.profile)
	if err != nil {
		return config.Config{}, err
	}
	s.mu.Lock()
	s.snapshot = cloneConfig(prof)
	s.notice = file.Notice
	s.loaded = true
	s.mu.Unlock()
	return cloneConfig(prof), nil
}

// Notice returns the load notice the last Load or Apply produced (a migration
// or configuration warning). It is empty when the file was clean.
func (s *Service) Notice() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notice
}

// Validate loads the file and checks the resolved profile.
func (s *Service) Validate() error {
	prof, err := s.Load()
	if err != nil {
		return err
	}
	return config.Validate(prof)
}

// Snapshot returns the last loaded snapshot. The caller cannot mutate it.
func (s *Service) Snapshot() config.Config {
	if s == nil {
		return config.Config{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		return config.Config{}
	}
	return cloneConfig(s.snapshot)
}

// DiffText lists the effective values that differ from the built-in defaults,
// reading the file fresh through this service's path and resolved profile.
func (s *Service) DiffText() (string, error) {
	if s == nil {
		return "", errors.New("configsvc: nil service")
	}
	s.mu.Lock()
	path := s.path
	name := s.snapshot.Name
	if name == "" {
		name = s.profile
	}
	s.mu.Unlock()
	return config.DiffText(path, name)
}

// Apply writes one key through the existing atomic comment-preserving writer,
// validates the new file and then refreshes the snapshot. On failure the file
// and snapshot are restored and an error is returned.
func (s *Service) Apply(change Change) (Effect, config.Config, error) {
	if s == nil {
		return ApplyNow, config.Config{}, errors.New("configsvc: nil service")
	}
	k, ok := config.KeyByPath(change.Key)
	if !ok {
		return ApplyNow, config.Config{}, fmt.Errorf("configsvc: unknown key %q", change.Key)
	}
	effect := effectOf(k.Apply)
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.snapshot
	oldBytes, oldExists, err := readFile(s.path)
	if err != nil {
		return effect, before, err
	}
	if err := config.SetFileKey(s.path, k.Path, change.Value, change.Remove); err != nil {
		return effect, before, err
	}
	restore := func() {
		if oldExists {
			if len(oldBytes) > 0 {
				_ = config.WriteAtomic(s.path, oldBytes)
			}
		} else {
			_ = os.Remove(s.path)
		}
		s.snapshot = before
	}
	file, err := config.Load(s.path)
	if err != nil {
		restore()
		return effect, before, err
	}
	prof, err := file.Resolve(s.profile)
	if err != nil {
		restore()
		return effect, before, err
	}
	if err := config.Validate(prof); err != nil {
		restore()
		return effect, before, err
	}
	s.snapshot = cloneConfig(prof)
	s.notice = file.Notice
	s.loaded = true
	return effect, cloneConfig(prof), nil
}

// ReplaceFile writes a whole config body through the existing atomic writer
// (the /set reset path). It refreshes the snapshot from the written file.
func (s *Service) ReplaceFile(body string) error {
	if s == nil {
		return errors.New("configsvc: nil service")
	}
	if err := config.WriteAtomic(s.path, []byte(body)); err != nil {
		return err
	}
	_, err := s.Load()
	return err
}

// WriteInit writes the built-in config through the existing writer.
func (s *Service) WriteInit(force bool) error {
	if s == nil {
		return errors.New("configsvc: nil service")
	}
	if err := config.WriteInit(s.path, force); err != nil {
		return err
	}
	_, err := s.Load()
	return err
}

// WriteCurrent writes the effective config through the existing writer.
func (s *Service) WriteCurrent(force bool) error {
	if s == nil {
		return errors.New("configsvc: nil service")
	}
	if err := config.WriteCurrent(s.path, force); err != nil {
		return err
	}
	_, err := s.Load()
	return err
}

// ApplyModel writes one named model through the existing atomic model writer,
// validates the result and refreshes the snapshot. A failure restores the file
// and snapshot.
func (s *Service) ApplyModel(name string, m config.Model, remove bool) (config.Config, error) {
	if s == nil {
		return config.Config{}, errors.New("configsvc: nil service")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.snapshot
	oldBytes, oldExists, err := readFile(s.path)
	if err != nil {
		return before, err
	}
	if err := config.UpsertProfileModel(s.path, s.profile, name, m, remove); err != nil {
		return before, err
	}
	restore := func() {
		if oldExists {
			if len(oldBytes) > 0 {
				_ = config.WriteAtomic(s.path, oldBytes)
			}
		} else {
			_ = os.Remove(s.path)
		}
		s.snapshot = before
	}
	file, err := config.Load(s.path)
	if err != nil {
		restore()
		return before, err
	}
	prof, err := file.Resolve(s.profile)
	if err != nil {
		restore()
		return before, err
	}
	if err := config.Validate(prof); err != nil {
		restore()
		return before, err
	}
	s.snapshot = cloneConfig(prof)
	s.notice = file.Notice
	s.loaded = true
	return cloneConfig(prof), nil
}

// ApplyMCPServer writes one server through the existing atomic MCP editor and
// refreshes the snapshot, restoring both on failure.
func (s *Service) ApplyMCPServer(name string, server config.MCPServer, remove bool) (config.Config, error) {
	if s == nil {
		return config.Config{}, errors.New("configsvc: nil service")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.snapshot
	oldBytes, oldExists, err := readFile(s.path)
	if err != nil {
		return before, err
	}
	if err := config.UpsertMCPServer(s.path, s.profile, name, server, remove); err != nil {
		return before, err
	}
	restore := func() {
		if oldExists {
			if len(oldBytes) > 0 {
				_ = config.WriteAtomic(s.path, oldBytes)
			}
		} else {
			_ = os.Remove(s.path)
		}
		s.snapshot = before
	}
	file, err := config.Load(s.path)
	if err != nil {
		restore()
		return before, err
	}
	prof, err := file.Resolve(s.profile)
	if err != nil {
		restore()
		return before, err
	}
	if err := config.Validate(prof); err != nil {
		restore()
		return before, err
	}
	if got, there := prof.MCP.Servers[name]; there == remove || there && got.Known != server.Known {
		restore()
		return before, fmt.Errorf("configsvc: the settings of %s are not what was asked after they were saved", name)
	}
	s.snapshot = cloneConfig(prof)
	s.notice = file.Notice
	s.loaded = true
	return cloneConfig(prof), nil
}

// Protect classifies a path as the active config, a backup or the secrets
// file, using this service's file rather than the process-global active path.
func (s *Service) Protect(path string) (string, bool) {
	if s == nil || strings.TrimSpace(path) == "" {
		return "", false
	}
	p := realOrSelf(path)
	active := realOrSelf(s.path)
	switch {
	case p == active:
		return config.ProtectedConfig, true
	case strings.HasPrefix(p, active+".bak-"):
		return config.ProtectedBackup, true
	}
	if filepath.Dir(p) == filepath.Dir(active) {
		base := filepath.Base(p)
		switch {
		case base == "config.yaml":
			return config.ProtectedConfig, true
		case strings.HasPrefix(base, "config.yaml.bak-"):
			return config.ProtectedBackup, true
		}
	}
	if secrets, err := config.SecretPath(); err == nil && p == realOrSelf(secrets) {
		return config.ProtectedSecrets, true
	}
	if config.IsAlwaysPath(p) {
		return config.ProtectedSecrets, true
	}
	return "", false
}

// ShellProtected delegates the shell route to the historical textual check.
// The shell route must never become narrower than the v0.5.x protection: a
// command that mentions the active config, a backup or the secrets file stays
// refused even when it names a sibling config.yaml in another directory.
func (s *Service) ShellProtected(command string) (string, bool) {
	return config.ShellProtected(command)
}

// MaskedView returns the model-facing view of protected content. Secret files
// are refused; the config and backups use the existing masker. The second
// result reports whether the content was protected.
func (s *Service) MaskedView(path, content string) (string, bool) {
	kind, ok := s.Protect(path)
	if !ok {
		return content, false
	}
	if kind == config.ProtectedSecrets {
		return "error: " + config.ProtectedReadHint, true
	}
	return config.MaskConfigContent(content), true
}

// ClassifierInputs returns the built-in code-running names/globs plus the
// profile's safety.extra_sensitive_paths, read through the latest snapshot.
func (s *Service) ClassifierInputs() (builtin, extra []string) {
	builtin = safety.CodeRunningPatterns()
	s.mu.Lock()
	if s.loaded {
		extra = append([]string(nil), s.snapshot.Safety.ExtraSensitivePaths...)
	}
	s.mu.Unlock()
	return builtin, extra
}

func effectOf(a config.Apply) Effect {
	switch a {
	case config.ApplyNext:
		return ApplyNextTurn
	case config.ApplyRestart:
		return ApplyRestart
	default:
		return ApplyNow
	}
}

func readFile(path string) ([]byte, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("configsvc: read %s: %w", path, err)
	}
	return b, true, nil
}

func realOrSelf(p string) string {
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(real)
	}
	dir, base := filepath.Split(p)
	if realDir, err := filepath.EvalSymlinks(filepath.Clean(dir)); err == nil {
		return filepath.Join(realDir, base)
	}
	return p
}

// cloneConfig deep-copies a profile so a snapshot handed to a caller cannot
// mutate the service's copy. The YAML round trip covers maps and slices.
func cloneConfig(c config.Config) config.Config {
	b, err := yaml.Marshal(c)
	if err != nil {
		return c
	}
	var out config.Config
	if err := yaml.Unmarshal(b, &out); err != nil {
		return c
	}
	// Name is runtime-only (yaml:"-"), so the round trip drops it; keep the
	// resolved profile name on every detached snapshot.
	out.Name = c.Name
	return out
}

// SortedInputs is a stable copy of ClassifierInputs, useful for frontends and
// tests that compare the classifier setup.
func (s *Service) SortedInputs() []string {
	builtin, extra := s.ClassifierInputs()
	out := append(append([]string(nil), builtin...), extra...)
	sort.Strings(out)
	return out
}
