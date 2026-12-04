package turn

import (
	"path/filepath"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/tools"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// WEB-33 root visibility: when a configured MCP server is rooted outside the
// turn's session workspace (a filesystem server given another folder), the turn
// start says so once in the trace and once as a muted Work line, so the user can
// see why an MCP write would be refused before the model even tries.
const mcpRootOutsideText = "MCP server %s is rooted outside this project"

// MCPRootsOutsideWorkspace lists the configured MCP servers whose declared
// filesystem roots (absolute directories in the command line) are all outside
// the workspace. A server without declared roots is not listed: its root is
// unknown, so there is nothing to warn about.
func MCPRootsOutsideWorkspace(profile config.Config, workspace string) []string {
	workspace = canonicalWorkspace(workspace)
	if workspace == "" {
		return nil
	}
	var out []string
	for _, name := range profile.MCPServerNames() {
		server, ok := profile.MCPServer(name)
		if !ok || !server.Enabled {
			continue
		}
		roots := tools.MCPServerRoots(server)
		if len(roots) == 0 {
			continue
		}
		inside := false
		for _, root := range roots {
			if pathInsideDir(workspace, root) {
				inside = true
				break
			}
		}
		if !inside {
			out = append(out, name)
		}
	}
	return out
}

// warnMCPRootsOutside emits the one trace line and one muted Work notice per
// outside-rooted server, once at turn start.
func (r *Runner) warnMCPRootsOutside(workspace string) {
	if r == nil {
		return
	}
	for _, name := range MCPRootsOutsideWorkspace(r.Profile, workspace) {
		text := strings.Replace(mcpRootOutsideText, "%s", name, 1)
		if r.Sink != nil {
			r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: text})
		}
		trace.Info("mcp", "root outside project", "server", name, "workspace", workspace)
	}
}

// canonicalWorkspace resolves the session workspace once, symlinks included.
func canonicalWorkspace(workspace string) string {
	workspace = strings.TrimSpace(workspace)
	if workspace == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(workspace); err == nil {
		return resolved
	}
	return filepath.Clean(workspace)
}

// pathInsideDir reports whether dir is base itself or below it.
func pathInsideDir(base, dir string) bool {
	dir = canonicalWorkspace(dir)
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(base, dir)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}
