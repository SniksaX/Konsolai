package config

import (
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// StoredKey is a key that Konsolai knows. Name never holds the value.
type StoredKey struct{ Name, Value string }

// StoredKeys are the keys of the secrets file, those that the models take from
// the environment, and every variable whose name says that it holds a secret, as
// long as its value is not only a path or a time.
// ok is false when the secrets file is there and cannot be read.
func (c Config) StoredKeys() (keys []StoredKey, ok bool) {
	ok = true
	if path, err := SecretPath(); err == nil {
		body, err := os.ReadFile(path)
		ok = err == nil || os.IsNotExist(err)
		for _, line := range strings.Split(string(body), "\n") {
			name, value, cut := strings.Cut(strings.TrimSpace(line), "=")
			if value = strings.TrimSpace(value); cut && value != "" && !strings.HasPrefix(name, "#") {
				keys = append(keys, StoredKey{"the stored key of " + strings.TrimSpace(name), value})
			}
		}
	}
	named := map[string]bool{}
	for _, m := range c.Models {
		named[m.APIKeyVariable()] = true
	}
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if value = strings.TrimSpace(value); value != "" && (named[name] || redact.SecretKeyName(name) && !redact.NotSecret(name, value)) {
			keys = append(keys, StoredKey{"the variable " + name, value})
		}
	}
	return keys, ok
}
