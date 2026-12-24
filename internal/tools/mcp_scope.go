package tools

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SniksaX/Konsolai/internal/config"
)

// The WEB-33 MCP write-scope rule: a mutating MCP tool call must not write
// outside the session workspace. This file keeps the bridge-side facts the agent
// needs: the server's declared roots (absolute directories from the configured
// command line, e.g. a filesystem server's allowed folders), the effective
// target path of a filesystem-like write, and a best-effort target for an
// unknown mutating tool so its approval card can warn.
//
// It is a hint layer: the agent decides to refuse a known filesystem write (and
// record a blocked action) and warns on the approval card for an unknown write.

// WriteScope is the optional capability of a mutating action that knows the
// paths it may write. filesystemLike is true when the target came from a
// filesystem-shaped tool (args path/file/dest or a write-shaped tool name); the
// agent refuses those outside the session workspace before calling. Unknown
// mutating tools report a best-effort target with filesystemLike false, so the
// existing approval flow stays and its card can warn.
type WriteScope interface {
	WriteTargets() (targets []string, filesystemLike bool)
}

// pathLikeArgKeys are the obvious filesystem tool argument names. Comparison is
// case-insensitive and treats '-' as '_'.
var pathLikeArgKeys = map[string]bool{
	"path": true, "file": true, "filepath": true, "file_path": true,
	"filename": true, "file_name": true, "dest": true, "destination": true,
	"target": true, "target_path": true, "targetpath": true,
	"directory": true, "dir": true, "folder": true, "output": true, "output_path": true,
}

// writeToolNameHints mark a tool as filesystem-like even when its argument names
// are unusual.
var writeToolNameHints = []string{
	"write", "edit", "create", "append", "mkdir", "create_directory", "move",
	"rename", "copy", "delete", "remove", "patch", "update", "save", "put",
}

// MCPServerRoots returns the server's declared filesystem roots: every
// absolute, non-flag directory token in the configured command and args, in
// declaration order. A server without such a token has no declared root.
func MCPServerRoots(server config.MCPServer) []string {
	var roots []string
	seen := map[string]bool{}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "-") || !filepath.IsAbs(raw) {
			return
		}
		clean := filepath.Clean(raw)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}
	add(server.Command)
	for _, arg := range server.Args {
		add(arg)
	}
	return roots
}

// writeScopePaths extracts every string argument under a path-like key, in
// stable order.
func writeScopePaths(args map[string]any) []string {
	var paths []string
	seen := map[string]bool{}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch typed := v.(type) {
		case string:
			if typed == "" || seen[typed] {
				return
			}
			base := prefix
			if i := strings.LastIndexAny(base, ".[]"); i >= 0 {
				base = base[i+1:]
			}
			if prefix != "" && pathLikeArgKeys[strings.ReplaceAll(strings.ToLower(base), "-", "_")] {
				seen[typed] = true
				paths = append(paths, typed)
			}
		case map[string]any:
			for k, child := range typed {
				walk(k, child)
			}
		case []any:
			for _, child := range typed {
				walk(prefix, child)
			}
		}
	}
	for key, v := range args {
		walk(key, v)
	}
	sort.Strings(paths)
	return paths
}

// bestEffortPath is the fallback target for an unknown mutating tool: the first
// string argument that looks like a path (has a separator or a dotted basename).
func bestEffortPath(args map[string]any) string {
	var candidates []string
	var walk func(v any)
	walk = func(v any) {
		switch typed := v.(type) {
		case string:
			s := strings.TrimSpace(typed)
			if s == "" || !looksLikePath(s) {
				return
			}
			candidates = append(candidates, s)
		case map[string]any:
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	for _, v := range args {
		walk(v)
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Strings(candidates)
	return candidates[0]
}

func looksLikePath(s string) bool {
	if filepath.IsAbs(s) || strings.HasPrefix(s, "~") {
		return true
	}
	if strings.Contains(s, "/") || strings.Contains(s, `\`) {
		return true
	}
	base := filepath.Base(s)
	return strings.Contains(base, ".") && !strings.HasPrefix(base, ".")
}

// resolveMCPTarget resolves one tool argument against the server's declared
// root: an absolute path is cleaned as is, a relative one joins the first root.
func resolveMCPTarget(raw string, roots []string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "~") {
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(raw, "~/") {
			raw = filepath.Join(home, strings.TrimPrefix(raw, "~/"))
		}
	}
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	if len(roots) == 0 {
		return ""
	}
	return filepath.Clean(filepath.Join(roots[0], raw))
}

// WriteTargets reports the resolved targets of one mutating MCP action. The
// server roots come from the live bridge profile, so a /set mcp change applies
// to the next call. Read-only tools report none.
func (a *mcpAction) WriteTargets() ([]string, bool) {
	if a == nil || a.readOnly {
		return nil, false
	}
	roots := a.serverRoots()
	name := strings.ToLower(a.tool)
	nameHint := false
	for _, hint := range writeToolNameHints {
		if strings.Contains(name, hint) {
			nameHint = true
			break
		}
	}
	var targets []string
	seen := map[string]bool{}
	for _, raw := range writeScopePaths(a.args) {
		resolved := resolveMCPTarget(raw, roots)
		if resolved == "" || seen[resolved] {
			continue
		}
		seen[resolved] = true
		targets = append(targets, resolved)
	}
	if len(targets) > 0 {
		return targets, true
	}
	if nameHint {
		if raw := bestEffortPath(a.args); raw != "" {
			if resolved := resolveMCPTarget(raw, roots); resolved != "" {
				return []string{resolved}, true
			}
		}
		return nil, true
	}
	if raw := bestEffortPath(a.args); raw != "" {
		if resolved := resolveMCPTarget(raw, roots); resolved != "" {
			return []string{resolved}, false
		}
	}
	return nil, false
}

// UnknownTarget is a path argument of a call that writes files, when no folder
// of the server says what it is relative to. Otherwise it is "". Only arguments
// that are named like a path count: "owner/name" can be a repository. A server
// on another machine has no file of the project.
func (a *mcpAction) UnknownTarget() string {
	if targets, writes := a.WriteTargets(); !writes || len(targets) > 0 || a.elsewhere() {
		return ""
	}
	for _, raw := range writeScopePaths(a.args) {
		if strings.TrimSpace(raw) != "" {
			return raw
		}
	}
	return ""
}

// elsewhere reports a server that is reached over the network and is not on
// this machine.
func (a *mcpAction) elsewhere() bool {
	if a.bridge == nil {
		return false
	}
	server, ok := a.bridge.profile.MCPServer(a.server)
	if !ok || !strings.EqualFold(strings.TrimSpace(server.Transport), "http") {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(server.URL))
	return err == nil && u.Hostname() != "" && !onThisMachine(u.Hostname())
}

func onThisMachine(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if name, err := os.Hostname(); err == nil && strings.EqualFold(host, name) {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".docker.internal") {
		return true
	}
	ips := []net.IP{net.ParseIP(host)}
	if ips[0] == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		found, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return false // the call does not reach it either
		}
		ips = nil
		for _, a := range found {
			ips = append(ips, a.IP)
		}
	}
	own, _ := net.InterfaceAddrs()
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsUnspecified() {
			return true
		}
		for _, a := range own {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(ip) {
				return true
			}
		}
	}
	return false
}

func (a *mcpAction) serverRoots() []string {
	if a == nil || a.bridge == nil {
		return nil
	}
	server, ok := a.bridge.profile.MCPServer(a.server)
	if !ok {
		return nil
	}
	return MCPServerRoots(server)
}
