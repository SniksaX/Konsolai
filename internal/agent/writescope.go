package agent

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// The WEB-33 write-scope rule for MCP tools: a mutating MCP call must not write
// outside the session workspace. The tools bridge reports the resolved targets
// (tools.WriteScope); this file decides containment against the guard's session
// workspace and renders the path the way the blocked reason expects (~ for the
// home directory).

// sessionWorkspace returns the directory a turn's writes must stay inside: the
// guard base (the session cwd), falling back to its root.
func sessionWorkspace(guard *safety.Guard) string {
	if guard == nil {
		return ""
	}
	if base := guard.Base(); base != "" {
		return base
	}
	return guard.Root()
}

// outsideProjectTarget returns the first target outside the session workspace,
// plus its display path. An empty workspace cannot be checked and reports none.
func outsideProjectTarget(targets []string, guard *safety.Guard) (target, display string) {
	workspace := sessionWorkspace(guard)
	if workspace == "" {
		return "", ""
	}
	base := canonicalPath(workspace)
	for _, target := range targets {
		if target == "" {
			continue
		}
		if !pathWithin(base, canonicalPath(target)) {
			return target, displayProjectPath(target)
		}
	}
	return "", ""
}

// insideProject reports a target in the project, which is more than the
// workspace when the user started in a subfolder.
func insideProject(targets []string, guard *safety.Guard) bool {
	if guard == nil {
		return false
	}
	root := canonicalPath(guard.Root())
	for _, target := range targets {
		if target != "" && pathWithin(root, canonicalPath(target)) {
			return true
		}
	}
	return false
}

// mcpRefusal says why a try-first turn does not run a call that writes files,
// or is "".
func mcpRefusal(action tools.Action, targets []string, guard *safety.Guard) string {
	if insideProject(targets, guard) {
		return mcpWaitsReason
	}
	if a, ok := action.(interface{ UnknownTarget() string }); ok && a.UnknownTarget() != "" {
		return mcpWhereReason
	}
	return ""
}

// displayProjectPath shortens a path under the home directory to ~/..., the
// form the blocked reason and approval warning use.
func displayProjectPath(p string) string {
	p = filepath.Clean(p)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(p)
}

// writeOutsideReason is the exact blocked reason for a refused MCP write.
func writeOutsideReason(display string) string {
	return "write outside the project (" + display + ")"
}

// approvalOutsideWarning is the line an unknown mutating MCP call adds to its
// approval card when the best-effort target is outside the workspace.
func approvalOutsideWarning(display string) string {
	return "⚠ outside the project: " + display
}

// previewWarnsOutsideProject reports whether one approval card already carries
// the outside-project warning, whatever added it: any such approval must use the
// never-auto question (WEB-33b).
func previewWarnsOutsideProject(preview string) bool {
	return strings.Contains(preview, "outside the project")
}

// pathWithin reports whether target is inside base (base itself counts).
func pathWithin(base, target string) bool {
	if base == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel))
}

// canonicalPath resolves symlinks when the path (or its parent for a not-yet
// existing write target) exists, so a symlinked escape is still outside.
func canonicalPath(p string) string {
	p = filepath.Clean(p)
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	if dir := filepath.Dir(p); dir != p {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, filepath.Base(p))
		}
	}
	return p
}
