package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/SniksaX/Konsolai/internal/llm"
)

const (
	// argElideMin is the shortest text of an old call that is worth shortening,
	// and argCmdKeep how much of a long command stays.
	argElideMin = 400
	argCmdKeep  = 160
	// argElided starts what stands for a text that was left out of an old call.
	argElided = "[left out by Konsolai to save room: "
)

// longArgs are the arguments of a tool that can be long. The other ones stay.
var longArgs = map[string][]string{
	"write_file": {"content"},
	"edit_file":  {"old_str", "new_str"},
	"run_shell":  {"cmd", "command"},
}

// elideArguments shortens the long texts of an old call. The call stays valid
// for its tool: it keeps the path, and a command keeps its start. What was left
// out is in the project or ran already, and the text says how much it was.
func elideArguments(tool, raw string) (string, bool) {
	keys := longArgs[tool]
	if len(keys) == 0 || len(raw) < argElideMin {
		return raw, false
	}
	var args map[string]any
	if json.Unmarshal([]byte(raw), &args) != nil || args == nil {
		// Arguments that no tool could read are replaced as a whole.
		return resumeArguments(raw), !strings.HasPrefix(raw, `{"elided":true`)
	}
	changed := false
	for _, key := range keys {
		text, ok := args[key].(string)
		if !ok || len(text) < argElideMin || strings.Contains(text, argElided) {
			continue
		}
		size := fmt.Sprintf("%d bytes, %d lines", len(text), strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1)
		switch {
		case tool == "run_shell":
			args[key] = fmt.Sprintf("%s\n%sa command of %s]", headOf(text, argCmdKeep), argElided, size)
		case key == "content":
			args[key] = argElided + size + " were written here; read the file to see them]"
		default:
			args[key] = argElided + size + "]"
		}
		changed = true
	}
	if !changed {
		return raw, false
	}
	b, err := json.Marshal(args)
	if err != nil {
		return raw, false
	}
	return string(b), true
}

// headOf is the start of s, cut on a character boundary.
func headOf(s string, keep int) string {
	if len(s) <= keep {
		return s
	}
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	return s[:keep]
}

// elideCalls shortens the arguments of one old message. The calls are copied:
// the recorder and the sinks may hold the ones that ran.
func elideCalls(m *llm.Message) bool {
	var calls []llm.ToolCall
	for i, c := range m.ToolCalls {
		short, ok := elideArguments(c.Function.Name, c.Function.Arguments)
		if !ok {
			continue
		}
		if calls == nil {
			calls = append(calls, m.ToolCalls...)
		}
		calls[i].Function.Arguments = short
	}
	if calls == nil {
		return false
	}
	m.ToolCalls = calls
	return true
}

// errElidedArgs answers a call that copies the mark of a shortened one: it would
// write the mark into the file.
var errElidedArgs = errors.New("the arguments hold a mark of Konsolai in place of a text that it left out of an older call; read the file and send the whole text yourself")

func copiesElided(tool, raw string) bool {
	if len(longArgs[tool]) == 0 || !strings.Contains(raw, argElided) {
		return false
	}
	var args map[string]any
	if json.Unmarshal([]byte(raw), &args) != nil {
		return false
	}
	for _, key := range longArgs[tool] {
		text, _ := args[key].(string)
		if at := strings.Index(text, argElided); at >= 0 && (at == 0 || tool == "run_shell") {
			return true
		}
	}
	return false
}
