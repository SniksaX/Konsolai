package agent

import (
	"strings"

	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// maxToolErrorRunes caps the failure reason a tool_finished event carries.
const maxToolErrorRunes = 200

// toolErrorReason is the short failure reason of a failed tool call: the
// shell's own error line, or else the first line of the tool's error output,
// with the project root shown as "." and secrets masked, at most 200 runes.
// A successful call has none.
func toolErrorReason(r tools.Result, root string) string {
	if !r.IsError {
		return ""
	}
	if r.ErrorLine != "" {
		return redact.String(r.ErrorLine)
	}
	line := strings.TrimSpace(displayMeta(r))
	if root = strings.TrimRight(root, "/"); root != "" {
		line = strings.ReplaceAll(line, root+"/", "")
		line = strings.ReplaceAll(line, root, ".")
	}
	line = redact.String(line)
	if runes := []rune(line); len(runes) > maxToolErrorRunes {
		line = string(runes[:maxToolErrorRunes])
	}
	return line
}
