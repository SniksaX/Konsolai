package configsvc

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/SniksaX/Konsolai/internal/config"
)

// ErrProfileFixedByEnvironment reports a profile switch refused because
// KONSOLAI_PROFILE selects the profile for this process.
var ErrProfileFixedByEnvironment = errors.New("configsvc: the profile is fixed by KONSOLAI_PROFILE")

// ErrUnknownProfile reports a profile name that the config file does not define.
var ErrUnknownProfile = errors.New("configsvc: unknown profile")

// Sources reports where each key's effective value came from, in the resolver
// order: the file's defaults overlay, the active profile overlay, then the
// environment. The environment wins and is reported as "environment"; the
// remaining keys read "default". CLI flags can only select the config path or
// profile in this frontend, so this service never emits a per-key "flag"
// source.
func (s *Service) Sources() (map[string]string, error) {
	out := map[string]string{}
	if s == nil {
		return out, errors.New("configsvc: nil service")
	}
	_, defaults, profileNode, err := s.readOverlays()
	if err != nil {
		return nil, err
	}
	for _, k := range config.Keys() {
		path := k.Path
		if path == "agents.mode" && !hasLeaf(profileNode, path) && !hasLeaf(defaults, path) {
			path = "agents.enabled" // the old key decides then
		}
		switch {
		case profileNode != nil && hasLeaf(profileNode, path):
			out[k.Path] = "profile"
		case defaults != nil && hasLeaf(defaults, path):
			out[k.Path] = "file"
		default:
			out[k.Path] = "default"
		}
	}
	for _, k := range config.Keys() {
		if k.Env == "" {
			continue
		}
		if v := strings.TrimSpace(os.Getenv(k.Env)); v != "" {
			out[k.Path] = "environment"
		}
	}
	return out, nil
}

// Profiles returns the active profile and every profile defined in the file.
// The built-in profile name "default" is always listed, first.
func (s *Service) Profiles() (current string, all []string, err error) {
	if s == nil {
		return "", nil, errors.New("configsvc: nil service")
	}
	root, _, _, err := s.readOverlays()
	if err != nil {
		return "", nil, err
	}
	names := map[string]bool{"default": true}
	if root != nil {
		if profiles := mapValue(root, "profiles"); profiles != nil && profiles.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(profiles.Content); i += 2 {
				names[profiles.Content[i].Value] = true
			}
		}
	}
	current = strings.TrimSpace(os.Getenv("KONSOLAI_PROFILE"))
	if current == "" {
		current = strings.TrimSpace(s.profile)
	}
	if current == "" && root != nil {
		if v := mapValue(root, "default_profile"); v != nil {
			current = strings.TrimSpace(v.Value)
		}
	}
	if current == "" {
		current = "default"
	}
	all = make([]string, 0, len(names))
	for n := range names {
		if n == "default" {
			continue
		}
		all = append(all, n)
	}
	sort.Strings(all)
	all = append([]string{"default"}, all...)
	return current, all, nil
}

// SetDefaultProfile writes the file's default_profile and refreshes the
// snapshot. It never switches the running process's profile; callers report
// that the change needs a restart. A profile fixed by KONSOLAI_PROFILE is
// refused instead of silently writing a setting that never takes effect.
func (s *Service) SetDefaultProfile(name string) error {
	if s == nil {
		return errors.New("configsvc: nil service")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return ErrUnknownProfile
	}
	if os.Getenv("KONSOLAI_PROFILE") != "" {
		return ErrProfileFixedByEnvironment
	}
	_, all, err := s.Profiles()
	if err != nil {
		return err
	}
	known := false
	for _, p := range all {
		if p == name {
			known = true
			break
		}
	}
	if !known {
		return ErrUnknownProfile
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := config.SetDefaultProfile(s.path, name); err != nil {
		return err
	}
	file, err := config.Load(s.path)
	if err != nil {
		return err
	}
	prof, err := file.Resolve(name)
	if err != nil {
		return err
	}
	s.snapshot = cloneConfig(prof)
	s.notice = file.Notice
	s.loaded = true
	return nil
}

// ApplyValue writes one typed value (bool, number, string or []string) through
// the same validation, atomic writer, comment preservation and snapshot
// refresh as Apply. It exists for JSON frontends whose list values cannot be
// expressed by the terminal's scalar token.
func (s *Service) ApplyValue(key string, value any) (Effect, config.Config, error) {
	if s == nil {
		return ApplyNow, config.Config{}, errors.New("configsvc: nil service")
	}
	k, ok := config.KeyByPath(key)
	if !ok {
		return ApplyNow, config.Config{}, fmt.Errorf("configsvc: unknown key %q", key)
	}
	effect := effectOf(k.Apply)
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.snapshot
	oldBytes, oldExists, err := readFile(s.path)
	if err != nil {
		return effect, before, err
	}
	if err := config.SetFileValue(s.path, k.Path, value); err != nil {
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

// readOverlays parses the config file into the root mapping plus the resolver's
// defaults overlay and active profile overlay. A missing file has no overlays.
func (s *Service) readOverlays() (root, defaults, profileNode *yaml.Node, err error) {
	b, exists, err := readFile(s.path)
	if err != nil {
		return nil, nil, nil, err
	}
	if !exists || len(strings.TrimSpace(string(b))) == 0 {
		return nil, nil, nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, nil, nil, fmt.Errorf("configsvc: decode %s: %w", s.path, err)
	}
	root = yamlMapping(doc)
	if root == nil {
		return nil, nil, nil, fmt.Errorf("configsvc: %s: expected a mapping", s.path)
	}
	defaults = mapValue(root, "defaults")
	active := strings.TrimSpace(s.profile)
	if active == "" {
		active = strings.TrimSpace(os.Getenv("KONSOLAI_PROFILE"))
	}
	if active == "" {
		if v := mapValue(root, "default_profile"); v != nil {
			active = strings.TrimSpace(v.Value)
		}
	}
	if profiles := mapValue(root, "profiles"); profiles != nil && profiles.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(profiles.Content); i += 2 {
			if profiles.Content[i].Value == active {
				profileNode = profiles.Content[i+1]
				break
			}
		}
	}
	return root, defaults, profileNode, nil
}

func yamlMapping(n yaml.Node) *yaml.Node {
	if n.Kind == yaml.DocumentNode {
		if len(n.Content) == 0 {
			return nil
		}
		return yamlMapping(*n.Content[0])
	}
	if n.Kind == yaml.MappingNode {
		return &n
	}
	return nil
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// hasLeaf reports whether the dotted key path exists in a mapping node.
func hasLeaf(m *yaml.Node, keyPath string) bool {
	cur := m
	for _, part := range strings.Split(keyPath, ".") {
		if cur == nil || cur.Kind != yaml.MappingNode {
			return false
		}
		cur = mapValue(cur, part)
	}
	return cur != nil
}
