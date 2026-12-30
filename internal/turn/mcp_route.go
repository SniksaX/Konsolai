package turn

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/tools"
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

// mcpRouteFloor moves a request that is about an enabled MCP server to lookup,
// the turn that offers the read-only MCP tools. It first connects the servers
// and reads their catalogs (bounded, never prompting), so a fresh session routes
// like a warm one. Two rules:
//   - an answer is raised to lookup when the request names an enabled server as
//     a whole word, or shares enough words with the tools of an enabled server;
//   - an act decision is lowered to lookup when the request names a server as a
//     whole word and every tool that server offers is read-only, since such a
//     turn can only read.
//
// A forced intent never reaches this function.
func (r *Runner) mcpRouteFloor(ctx context.Context, dec intent.Decision, text string) intent.Decision {
	if r == nil || r.MCPRuntime == nil || (dec.Intent != intent.Answer && dec.Intent != intent.Act) {
		return dec
	}
	r.MCPRuntime.UseProfile(r.Profile)
	profile, _, _ := r.MCPRuntime.profileSnapshot()
	names := profile.MCPServerNames()
	if len(names) == 0 {
		return dec
	}
	enabled := map[string]bool{}
	for _, name := range names {
		if server, ok := profile.MCPServer(name); ok && server.Enabled {
			enabled[name] = true
		}
	}
	if len(enabled) == 0 {
		return dec
	}
	catalog := r.MCPRuntime.WarmCatalogNotify(ctx, r.chat(), r.Profile.Main().Remote(), text, r.connectingNotice)
	perServer := map[string][]tools.MCPExposed{}
	for _, e := range catalog {
		perServer[e.Server] = append(perServer[e.Server], e)
	}
	requestWords := significantWords(text)
	for _, name := range names {
		if !enabled[name] {
			continue
		}
		named := namesServer(text, name)
		entries := perServer[name]
		if dec.Intent == intent.Act {
			if named && len(entries) > 0 && allReadOnly(entries) {
				dec.Intent = intent.Lookup
				dec.Reason = mcpRouteReason
				return dec
			}
			continue
		}
		if named {
			return raiseForMCP(dec)
		}
		for _, e := range entries {
			spec := e.Tool.Spec().Function
			if sharedWords(requestWords, significantWords(e.MCPTool+" "+spec.Description)) >= mcpRouteMinShared {
				return raiseForMCP(dec)
			}
		}
	}
	return dec
}

// allReadOnly reports whether every entry is classified read-only.
func allReadOnly(entries []tools.MCPExposed) bool {
	for _, e := range entries {
		if !e.ReadOnly {
			return false
		}
	}
	return true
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

func sharedWords(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}

// connectingNotice is the one status line of a long MCP warm-up: it names the
// servers routing is waiting for, then says which ones are there and which ones
// did not answer.
func (r *Runner) connectingNotice(servers []string, done bool) {
	if r.Sink == nil {
		return
	}
	say := func(text string) { r.Sink.Emit(event.Notice{Level: event.LevelMuted, Text: text}) }
	if !done {
		say("connecting " + strings.Join(servers, ", ") + "...")
		return
	}
	var there []string
	for _, name := range servers {
		if left, failing := r.MCPRuntime.failing(name); failing {
			say(fmt.Sprintf("%s does not answer. Konsolai tries it again in %d min, or when your message names it", name, int(math.Ceil(left.Minutes()))))
		} else if _, listed := r.MCPRuntime.CachedToolCount(name); listed {
			there = append(there, name)
		} else {
			say("no answer from " + name + " yet")
		}
	}
	if len(there) > 0 {
		say("connected " + strings.Join(there, ", "))
	}
}
