package turn

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/mcp"
)

// An answer turn has no tools, so a data question the router calls an answer
// could never reach an MCP server. The floor below raises such a question to
// lookup (which offers the read-only MCP tools) when it names an enabled
// server or matches the descriptions of that server's tools. It never lowers a
// decision and never overrides an intent the user set.

// mcpRouteReason marks a decision the floor raised.
const mcpRouteReason = "mcp floor"

// mcpRouteMinShared is how many distinct significant words a request must
// share with one tool's name and description to count as matching it.
const mcpRouteMinShared = 2

// mcpRouteStop are common words that carry no meaning about a tool.
var mcpRouteStop = map[string]bool{
	"have": true, "many": true, "much": true, "what": true, "which": true,
	"where": true, "when": true, "from": true, "with": true, "that": true,
	"this": true, "there": true, "their": true, "them": true, "they": true,
	"about": true, "into": true, "each": true, "every": true, "your": true,
	"does": true, "show": true, "tell": true, "give": true,
}

// mcpRouteFloor raises an answer decision to lookup when the request is about
// an enabled MCP server. It reads the cached tool lists only, never connecting.
func (r *Runner) mcpRouteFloor(dec intent.Decision, text string) intent.Decision {
	if r == nil || r.MCPRuntime == nil || dec.Intent != intent.Answer {
		return dec
	}
	profile, _, _ := r.MCPRuntime.profileSnapshot()
	names := profile.MCPServerNames()
	if len(names) == 0 {
		return dec
	}
	mgr := r.MCPRuntime.LiveManager()
	requestWords := significantWords(text)
	for _, name := range names {
		server, ok := profile.MCPServer(name)
		if !ok || !server.Enabled {
			continue
		}
		if namesServer(text, name) {
			return raiseForMCP(dec)
		}
		if mgr == nil {
			continue
		}
		list, ok := mgr.CachedTools(name)
		if !ok {
			continue
		}
		for _, tool := range list {
			if sharedWords(requestWords, toolWords(tool)) >= mcpRouteMinShared {
				return raiseForMCP(dec)
			}
		}
	}
	return dec
}

func raiseForMCP(dec intent.Decision) intent.Decision {
	dec.Intent = intent.Lookup
	dec.Reason = mcpRouteReason
	return dec
}

// namesServer reports whether the request mentions the server name as a word.
func namesServer(text, name string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	re, err := regexp.Compile(`(?i)(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_-])`)
	return err == nil && re.MatchString(text)
}

// significantWords is the distinct lowercase words of s that are long enough
// and not common filler.
func significantWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(w) >= 4 && !mcpRouteStop[w] {
			out[w] = true
		}
	}
	return out
}

func toolWords(t mcp.Tool) map[string]bool {
	return significantWords(t.Name + " " + t.Description)
}

func sharedWords(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}
