package agent

import (
	"context"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// build is a build that passed in this turn: the folder it ran in, and what
// waited in the sandbox after it.
type build struct {
	folder string
	after  sandbox.Changes
}

// buildLine matches a command that builds the whole app.
var buildLine = regexp.MustCompile(`(?:^|[\s;&|(])(?:(?:npm|pnpm|yarn|bun)(?:\s+run)?|(?:npx\s+|\S*/)?(?:next|vite|astro|nuxt|nuxi|remix|react-router))\s+build(?:\s|$)`)

// noteBuild remembers the last build. One that failed, or that did not see all
// changes, leaves output that nobody can trust.
func (s *runState) noteBuild(run commandRun, left sandbox.Changes, known bool) {
	if !buildLine.MatchString(run.cmd) {
		return
	}
	s.built = nil
	if known && run.exit == 0 && run.check && !run.dropped && run.run.Place != tools.OnHost && run.run.Unseen == 0 {
		s.built = &build{folder: run.run.Folder, after: left}
	}
}

// builtNow reports whether the output of the last build in dir is there, whole,
// and made of the files as they are now.
func (cfg Config) builtNow(ctx context.Context, state *runState, pr proposal, dir string) bool {
	if state.built == nil || filepath.Clean(state.built.folder) != filepath.Clean(dir) {
		return false
	}
	rel := cfg.inRoot(dir)
	var output []string
	for _, x := range pr.extras {
		if path.Dir(x.Folder) == rel && x.Left == 0 && path.Base(x.Folder) != "coverage" && len(safety.BuildFolders(x.Folder+"/x")) > 0 {
			output = append(output, x.Folder+"/")
		}
	}
	now, err := cfg.Box.Changes(ctx)
	if err != nil || len(output) == 0 {
		return false
	}
	other, added := now.Since(state.built.after)
	// A dev server that ran after the build puts its own files over it. An app
	// that ran adds files and changes its cache.
	if slices.ContainsFunc(other, func(p string) bool {
		return !strings.Contains(p, "/cache/") && slices.ContainsFunc(output, func(folder string) bool { return strings.HasPrefix(p, folder) })
	}) {
		return false
	}
	return !slices.ContainsFunc(append(other, added...), func(p string) bool {
		switch {
		case safety.DependencyFolder(p) != "", safety.IsTestFile(p):
			return false
		case path.Ext(p) == ".md" && (path.Dir(p) == "." || path.Dir(p) == rel):
			return false // such as README.md, and no content of a page
		}
		return !slices.ContainsFunc(pr.extras, func(x sandbox.Extra) bool {
			return x.Folder != "" && (p == x.Folder || strings.HasPrefix(p, x.Folder+"/")) || slices.Contains(x.Names, p)
		})
	})
}

// inRoot is a folder relative to the project, "." for the root.
func (cfg Config) inRoot(dir string) string {
	rel, err := filepath.Rel(cfg.Guard.Root(), dir)
	if err != nil {
		return "."
	}
	return filepath.ToSlash(rel)
}
