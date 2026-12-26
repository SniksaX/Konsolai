// Package statedir names the folder for what Konsolai keeps on this machine.
package statedir

import (
	"os"
	"path/filepath"
)

// Dir is the state folder. It may not exist yet.
func Dir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "konsolai")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "konsolai")
	}
	return filepath.Join(home, ".local", "state", "konsolai")
}
