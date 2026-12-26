package web

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// toolView is the one display form of a tool call (0.7.1 A5/A6). The live
// tool_started frame and the stored action rows both use it, so a row reads
// the same while the turn runs and after a reload. Target is what the row
// prints (a workspace-relative path, the exact shell command, a pattern or a
// URL); Path is the workspace-relative file the row links to, empty when the
// call names no file inside the session workspace.
type toolView struct {
	Target string
	Path   string
}

// fileArgKeys are the argument names that hold a file path, in the order they
// are tried for built-in and MCP tools.
var fileArgKeys = []string{"path", "file", "file_path", "filename", "filepath", "source", "destination", "target"}

// toolCallView builds the display form of one call from its raw JSON
// arguments. Absolute paths inside the workspace become relative; a path
// outside it is shown with the home directory as "~" and gets no link.
func toolCallView(tool string, rawArgs []byte, workspace string) toolView {
	args := map[string]any{}
	if len(rawArgs) > 0 {
		_ = json.Unmarshal(rawArgs, &args)
	}
	str := func(key string) string {
		if v, ok := args[key].(string); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}
	num := func(key string) int {
		if v, ok := args[key].(float64); ok && v > 0 {
			return int(v)
		}
		return 0
	}
	name := strings.TrimSpace(tool)
	switch name {
	case "run_shell", "start_app":
		cmd := str("cmd")
		if cmd == "" {
			cmd = str("command")
		}
		return toolView{Target: displayCommand(cmd, workspace)}
	case "read_file":
		target, link := workspacePath(str("path"), workspace)
		if start, end := num("start_line"), num("end_line"); start > 0 || end > 0 {
			switch {
			case start > 0 && end > 0:
				target += ":" + strconv.Itoa(start) + "-" + strconv.Itoa(end)
			case start > 0:
				target += ":" + strconv.Itoa(start)
			default:
				target += ":1-" + strconv.Itoa(end)
			}
		}
		return toolView{Target: target, Path: link}
	case "write_file", "edit_file", "outline", "export_doc":
		target, link := workspacePath(str("path"), workspace)
		return toolView{Target: target, Path: link}
	case "list_dir":
		target, _ := workspacePath(str("path"), workspace)
		if target == "" {
			target = "."
		}
		return toolView{Target: target}
	case "search":
		pattern := str("pattern")
		if pattern == "" {
			pattern = str("query")
		}
		if dir, _ := workspacePath(str("path"), workspace); dir != "" && dir != "." {
			return toolView{Target: pattern + " in " + dir}
		}
		return toolView{Target: pattern}
	case "find_files":
		glob := str("glob")
		if glob == "" {
			glob = str("pattern")
		}
		if dir, _ := workspacePath(str("path"), workspace); dir != "" && dir != "." {
			return toolView{Target: glob + " in " + dir}
		}
		return toolView{Target: glob}
	case "web_fetch":
		return toolView{Target: str("url")}
	case "recall", "web_search":
		return toolView{Target: str("query")}
	case "remember":
		return toolView{Target: truncateRunes(str("fact"), 120)}
	case "propose_plan", "finish":
		return toolView{Target: truncateRunes(firstLine(str("summary")), 120)}
	case "show_plan":
		return toolView{Target: truncateRunes(firstLine(str("title")), 120)}
	case "ask_clarification":
		// v0.8.3: the clarifying question's row and answered line show the
		// question, never the tool name.
		return toolView{Target: truncateRunes(firstLine(str("question")), 300)}
	}
	// MCP and unknown tools: the first file-like argument, else the first
	// short string argument.
	for _, key := range fileArgKeys {
		if value := str(key); value != "" {
			target, link := workspacePath(value, workspace)
			return toolView{Target: target, Path: link}
		}
	}
	for _, key := range []string{"query", "pattern", "url", "name", "command", "cmd"} {
		if value := str(key); value != "" {
			return toolView{Target: truncateRunes(value, 120)}
		}
	}
	return toolView{}
}

// workspacePath returns the display form of a path argument and, when it
// resolves inside the workspace, the clean workspace-relative link path.
func workspacePath(raw, workspace string) (display, link string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	root := filepath.Clean(workspace)
	abs := raw
	if !filepath.IsAbs(abs) {
		if workspace == "" {
			clean := filepath.ToSlash(filepath.Clean(raw))
			return clean, clean
		}
		abs = filepath.Join(root, raw)
	}
	abs = filepath.Clean(abs)
	if workspace != "" {
		if rel, err := filepath.Rel(root, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			rel = filepath.ToSlash(rel)
			if rel == "." {
				return ".", ""
			}
			return rel, rel
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		if abs == home {
			return "~", ""
		}
		if strings.HasPrefix(abs, home+string(filepath.Separator)) {
			return "~" + filepath.ToSlash(strings.TrimPrefix(abs, home)), ""
		}
	}
	return filepath.ToSlash(abs), ""
}

func firstLine(text string) string {
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		return strings.TrimSpace(text[:i])
	}
	return strings.TrimSpace(text)
}

// refusalOutcome classifies a refused call from its stored decision and the
// recorded reason (0.7.1 A15/A16): "waiting" for the plan gate (the call runs
// once a plan is approved), "blocked" for a safety rule, an outside-project
// write or a cwd rule, "denied" when the user said no, "" for a try that the
// model corrects by itself: wrong arguments, or a command that already passed.
func refusalOutcome(decision, reason string) string {
	lower := strings.ToLower(reason)
	switch {
	case decision == "gate_blocked" || strings.Contains(lower, "locked until a plan is approved"):
		return "waiting"
	case decision == "rejected", decision == "run_written_rejected",
		strings.HasPrefix(lower, "approval refused"):
		return "denied"
	case decision == "blocked",
		strings.Contains(lower, "denied by rule"),
		strings.Contains(lower, "write outside the project"),
		strings.Contains(lower, "is refused"),
		strings.Contains(lower, "privileged"),
		strings.Contains(lower, "cwd outside the project"):
		return "blocked"
	}
	return ""
}
