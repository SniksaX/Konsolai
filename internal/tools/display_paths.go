package tools

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// displayPath keeps the historical bytes for a path inside the project or a
// named/plan root and shows the resolved absolute path only when it escapes
// every allowed root. It resolves against the guard base (the effective cwd).
func displayPath(guard *safety.Guard, p string) string {
	if guard == nil || strings.TrimSpace(p) == "" {
		return p
	}
	raw := strings.TrimSpace(p)
	abs := raw
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(abs, "~") {
		if home == "" {
			return p
		}
		abs = filepath.Join(home, strings.TrimPrefix(abs, "~"))
	}
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(guard.Base(), filepath.FromSlash(abs))
	}
	resolved := safety.ResolvePhysical(abs)
	if resolved == "" || guard.InsideAllowed(resolved) {
		return p
	}
	return resolved
}

var (
	displayRM        = regexp.MustCompile(`(?:^|[;&|]\s*)rm\b([^;&|]*)`)
	displayLast      = regexp.MustCompile(`(?:^|[;&|]\s*)(?:mv|truncate)\b([^;&|]*)`)
	displaySedEdit   = regexp.MustCompile(`(?:^|[;&|]\s*)sed\s+-i[^\s]*\s+(?:[^;&|]*?\s+)?("[^"]*"|'[^']*'|[^\s;&|]+)`)
	displayTokenStop = regexp.MustCompile(`[;&|]+`)
)

// destructiveTargets lists the relative or absolute targets of rm, mv,
// truncate and sed -i in one command, in source order.
func destructiveTargets(cmd string) []string {
	var out []string
	add := func(tok string) {
		tok = strings.Trim(strings.TrimSpace(tok), `"'`)
		if tok == "" || strings.HasPrefix(tok, "-") {
			return
		}
		out = append(out, tok)
	}
	for _, m := range displayRM.FindAllStringSubmatch(cmd, -1) {
		for _, field := range displayTokenStop.Split(m[1], -1) {
			for _, f := range strings.Fields(field) {
				add(f)
			}
		}
	}
	for _, m := range displayLast.FindAllStringSubmatch(cmd, -1) {
		fields := strings.Fields(m[1])
		for i := len(fields) - 1; i >= 0; i-- {
			if !strings.HasPrefix(fields[i], "-") {
				add(fields[i])
				break
			}
		}
	}
	for _, m := range displaySedEdit.FindAllStringSubmatch(cmd, -1) {
		add(m[1])
	}
	return out
}

// displayCommandPaths rewrites only out-of-root destructive targets to their
// resolved absolute form; every in-root command keeps its historical bytes.
func displayCommandPaths(guard *safety.Guard, cmd string) string {
	if guard == nil || cmd == "" {
		return cmd
	}
	out := cmd
	for _, target := range destructiveTargets(cmd) {
		display := displayPath(guard, target)
		if display == target {
			continue
		}
		out = strings.ReplaceAll(out, target, display)
	}
	return out
}
