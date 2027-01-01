package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const secretsFile = "secrets"

// SearchKeyName is the name of the optional Exa key in the secrets file.
const SearchKeyName = "exa_search"

// secretsMu lets one change of the secrets file finish before the next one reads it.
var secretsMu sync.Mutex

// SecretPath is ~/.config/konsolai/secrets. It is never inside the repo and
// never part of config.yaml.
func SecretPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: home directory: %w", err)
	}
	return filepath.Join(home, ".config", "konsolai", secretsFile), nil
}

// ReadSecret returns the stored key for a model name, if any.
func ReadSecret(model string) (string, bool) {
	path, err := SecretPath()
	if err != nil {
		return "", false
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(name) == model {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

// WriteSecret stores or replaces one model's key in the secrets file.
// The directory is 0700 and the file 0600.
func WriteSecret(model, key string) error {
	model = strings.TrimSpace(model)
	key = strings.TrimSpace(key)
	if model == "" || key == "" {
		return errors.New("config: a model name and a key are required")
	}
	if strings.ContainsAny(model, "=\r\n") || strings.ContainsAny(key, "\r\n") {
		return errors.New("config: the model name and key must be single-line values")
	}
	return changeSecrets(func(keys map[string]string) bool {
		keys[model] = key
		return true
	})
}

// DeleteSecret removes the stored key of one name. It says false when there was none.
func DeleteSecret(name string) (bool, error) {
	found := false
	err := changeSecrets(func(keys map[string]string) bool {
		_, found = keys[name]
		delete(keys, name)
		return found
	})
	return found && err == nil, err
}

// UnusedSecrets are the names of the stored keys that no model of any profile
// has, in the config file at path and in the default one: all config files share
// one secrets file. It never returns a key.
func UnusedSecrets(path string) ([]string, error) {
	file, err := SecretPath()
	if err != nil {
		return nil, err
	}
	keys, err := readSecrets(file)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	used, err := modelsOfAllProfiles(path, "", "")
	if err != nil {
		return nil, err
	}
	var out []string
	for name, key := range keys {
		// A line that is only a key with "=" at its end has no name to show.
		if !used[name] && name != SearchKeyName && strings.Trim(key, "= ") != "" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ModelStays says that a model of this name is still there after /set or the
// page removed it from the config file at path. They remove it from the
// defaults and from this profile. Another profile or the default config file can have its own.
func ModelStays(path, profile, name string) (bool, error) {
	left, err := modelsOfAllProfiles(path, profile, name)
	return left[name], err
}

// modelsOfAllProfiles are the names of the models of every profile, without the
// one that the defaults and this profile of the file at path have under the name removed.
// It only reads.
func modelsOfAllProfiles(path, profile, removed string) (map[string]bool, error) {
	paths := []string{DefaultPath()}
	if path != "" && path != paths[0] {
		paths = append(paths, path)
	} else {
		path = paths[0]
	}
	names := map[string]bool{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("config: read %s: %w", p, err)
		}
		f, err := Parse(b, p)
		if err != nil {
			return nil, err
		}
		if p == path && removed != "" {
			deleteKey(mapValue(f.defaults, "models"), removed)
			deleteKey(mapValue(f.profileNodes[selectProfile(f, profile)], "models"), removed)
		}
		if err := f.addModelNames(names); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// addModelNames adds the models of every profile. A profile with a wrong value
// elsewhere still counts, so nothing is validated here.
func (f File) addModelNames(names map[string]bool) error {
	profiles := []string{builtinProfile}
	for name := range f.profileNodes {
		profiles = append(profiles, name)
	}
	for _, name := range profiles {
		c := Builtin()
		st := &walkState{c: &c, apply: true, mentioned: map[string]bool{}, source: "file"}
		if err := walkOverlay(f.defaults, rootTrie, "", "defaults", st); err != nil {
			return err
		}
		if err := walkOverlay(f.profileNodes[name], rootTrie, "", "profiles."+name, st); err != nil {
			return err
		}
		pruneBuiltinModel(&c, st.mentioned, st.sawModels)
		if err := applyModelEnv(&c, nil); err != nil {
			return err
		}
		for model := range c.Models {
			names[model] = true
		}
	}
	return nil
}

// readSecrets reads the stored keys by name. A missing file has none.
func readSecrets(path string) (map[string]string, error) {
	keys := map[string]string{}
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return keys, nil
	}
	if err != nil {
		return nil, fmt.Errorf("config: read secrets: %w", err)
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if ok {
			keys[strings.TrimSpace(name)] = strings.TrimSpace(value)
		}
	}
	return keys, nil
}

// changeSecrets reads the keys, lets change edit them and replaces the file in
// one step when change says true. The directory is 0700 and the file 0600. A file
// that cannot be read is left as it is.
func changeSecrets(change func(keys map[string]string) bool) error {
	secretsMu.Lock()
	defer secretsMu.Unlock()
	path, err := SecretPath()
	if err != nil {
		return err
	}
	keys, err := readSecrets(path)
	if err != nil {
		return err
	}
	if !change(keys) {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("config: create secrets directory: %w", err)
	}
	_ = os.Chmod(dir, 0o700)
	names := make([]string, 0, len(keys))
	for name := range keys {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString("# Konsolai API keys. Mode 0600. Never commit this file.\n")
	for _, name := range names {
		fmt.Fprintf(&b, "%s=%s\n", name, keys[name])
	}
	tmp, err := os.CreateTemp(dir, ".secrets-*")
	if err != nil {
		return fmt.Errorf("config: write secrets: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: secrets mode: %w", err)
	}
	if _, err := tmp.WriteString(b.String()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("config: secrets write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("config: secrets close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("config: secrets rename: %w", err)
	}
	return os.Chmod(path, 0o600)
}

// ModelAPIKey resolves a model's key at call time: the named environment
// variable first, then the secrets file. An empty key means no auth.
func (c Config) ModelAPIKey(model string) (string, error) {
	m, ok := c.Models[model]
	if !ok {
		return "", fmt.Errorf("config: model %q is not configured", model)
	}
	env := m.APIKeyVariable()
	if env != "" {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			return v, nil
		}
	}
	if v, ok := ReadSecret(model); ok {
		return v, nil
	}
	if env != "" {
		return "", fmt.Errorf("config: model %q: %s is not set and no key is stored; run /set key %s or export %s", model, env, model, env)
	}
	return "", nil
}

// APIKeyResolver is the call-time hook an llm.Client keeps.
func (c Config) APIKeyResolver(model string) func() (string, error) {
	return func() (string, error) { return c.ModelAPIKey(model) }
}
