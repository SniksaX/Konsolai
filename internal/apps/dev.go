package apps

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// devScripts are the usual names, the best one first.
var devScripts = []string{"dev", "start:dev", "develop"}

// lockFiles say which program runs the scripts of a project.
var lockFiles = []struct{ file, run string }{
	{"bun.lock", "bun run "}, {"bun.lockb", "bun run "}, {"pnpm-lock.yaml", "pnpm run "}, {"yarn.lock", "yarn run "},
}

var (
	rePortFlag   = regexp.MustCompile(`(?:^|\s)(?:--port|-p)[ =](\d{2,5})\b`)
	reConfigFlag = regexp.MustCompile(`--config[ =]([\w./-]+)`)
	reServerPort = regexp.MustCompile(`(?s)\bserver\s*:\s*\{.*?\bport\s*:\s*(\d{2,5})\b`)
)

// Dev returns what starts the dev version of an app: the pages of that one know
// the files and lines that they come from. ok is false when the project has no
// script for it, or when the app is it already. It only reads files, and the
// caller asks the user.
func (m *Manager) Dev(id string) (Spec, bool) {
	if p := m.find(id); p != nil {
		return devOf(p.spec)
	}
	return Spec{}, false
}

func devOf(app Spec) (Spec, bool) {
	for _, folder := range []string{app.Folder, "."} {
		dir := filepath.Join(app.Project, folder)
		if rel, err := filepath.Rel(app.Project, dir); err != nil || rel != "." && !filepath.IsLocal(rel) {
			continue
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
			Deps    map[string]any    `json:"dependencies"`
			DevDeps map[string]any    `json:"devDependencies"`
		}
		if json.Unmarshal(small(filepath.Join(dir, "package.json")), &pkg) != nil {
			continue
		}
		for _, name := range devScripts {
			script := pkg.Scripts[name]
			if strings.TrimSpace(script) == "" {
				continue
			}
			if regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `(?:\s|$)`).MatchString(app.Command) {
				return Spec{}, false
			}
			has := func(dep string) bool { return pkg.Deps[dep] != nil || pkg.DevDeps[dep] != nil }
			return Spec{Project: app.Project, Folder: filepath.Clean(folder), Command: runner(dir, app.Project) + name, Port: devPort(dir, script, pkg.Scripts, has)}, true
		}
	}
	return Spec{}, false
}

func runner(dirs ...string) string {
	for _, dir := range dirs {
		for _, l := range lockFiles {
			if _, err := os.Stat(filepath.Join(dir, l.file)); err == nil {
				return l.run
			}
		}
	}
	return "npm run "
}

// devPort is the port of the page. A dev script often starts an API too, and
// the output names both.
func devPort(dir, script string, scripts map[string]string, has func(string) bool) int {
	if m := rePortFlag.FindStringSubmatch(script); m != nil {
		return number(m[1])
	}
	switch {
	case has("next"):
		return 3000
	case !has("vite"):
		return 0
	}
	var configs []string
	for _, s := range scripts {
		if m := reConfigFlag.FindStringSubmatch(s); m != nil && filepath.IsLocal(m[1]) {
			configs = append(configs, filepath.Join(dir, m[1]))
		}
	}
	for _, sub := range []string{"", "web", "client", "frontend", "app"} {
		for _, end := range []string{"ts", "js", "mts", "mjs"} {
			configs = append(configs, filepath.Join(dir, sub, "vite.config."+end))
		}
	}
	for _, file := range configs {
		if text := small(file); text != nil {
			if m := reServerPort.FindSubmatch(text); m != nil {
				return number(string(m[1]))
			}
			return 5173
		}
	}
	return 5173
}

func number(text string) int {
	n, _ := strconv.Atoi(text)
	if n >= 1<<16 {
		return 0
	}
	return n
}

// small reads a file of the project that people write by hand.
func small(name string) []byte {
	info, err := os.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil
	}
	b, _ := os.ReadFile(name)
	return b
}
