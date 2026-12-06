package web

import (
	"regexp"
	"time"
	"unicode/utf8"
)

// v0.8 read-only scouts on the page: the per-agent Stop route and the frame
// helpers that keep a scout's tool rows apart from the main agent's.

// maxFrameArguments caps the tool-call arguments a tool_started frame carries.
const maxFrameArguments = 4 << 10

// agentIDPattern is the scout id the core assigns ("a1", "a2", ...).
var agentIDPattern = regexp.MustCompile(`^a[0-9]{1,4}$`)

// toolKey is the live key of one tool call: the call id, prefixed by the scout
// id for a scout's call, so two agents that reuse a call id never share a row.
func toolKey(agent, id string) string {
	if agent == "" {
		return id
	}
	return agent + ":" + id
}

// frameArguments caps raw tool-call arguments on a rune boundary.
func frameArguments(raw string) string {
	if len(raw) <= maxFrameArguments {
		return raw
	}
	cut := maxFrameArguments
	for cut > 0 && !utf8.RuneStart(raw[cut]) {
		cut--
	}
	return raw[:cut]
}

// frameTime is the server time stamped on a live frame.
func frameTime() string { return time.Now().UTC().Format(time.RFC3339Nano) }
