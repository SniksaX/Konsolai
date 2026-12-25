package safety

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// IsEnvFile reports a name under which projects keep their keys: .env and
// .env.*, but not the examples that are written to be read.
func IsEnvFile(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case ".env.example", ".env.sample", ".env.template":
		return false
	}
	return name == ".env" || strings.HasPrefix(name, ".env.")
}

// EnvFiles lists the files and links below root with such a name, relative to
// root and in a fixed order. A folder with such a name, often a virtual
// environment, is searched like any other. The folder .git is not: what git
// stored is no file of the project.
func EnvFiles(root string) (out []string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return nil // what this user cannot open, a command cannot either
		case d.IsDir():
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		case !IsEnvFile(d.Name()):
			return nil
		}
		// A link can lead to a folder, or nowhere.
		if fi, err := os.Stat(p); err != nil || fi.IsDir() || fi.Mode()&fs.ModeCharDevice != 0 {
			return nil
		}
		if rel, err := filepath.Rel(root, p); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out
}
