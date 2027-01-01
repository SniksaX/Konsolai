package agent

import (
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func TestArgumentErrorNamesTheArgument(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil)
	for _, c := range []struct{ tool, args, want string }{
		{"run_shell", `{"cmd":"true","timeout":5}`, `run_shell has no argument "timeout"; use "timeout_sec"`},
		{"run_shell", `{"cmd":"true","CWDir":"."}`, `run_shell has no argument "CWDir"; use "cwd"`},
		{"run_shell", `{"cmd":"true","shell":"zsh"}`, `run_shell has no argument "shell"; it takes cmd, cwd, description, timeout_sec`},
		{"run_shell", `{"cmd":"true","timeout_sec":"5"}`, `run_shell: the argument "timeout_sec" must be an integer, not a string`},
		{"run_shell", `{"cmd":["a","b"]}`, `run_shell: the argument "cmd" must be a string, not an array`},
		{"run_shell", `{"cmd":"true"`, `the arguments of run_shell are not valid JSON: send one complete JSON object with cmd, cwd, description, timeout_sec`},
		{"run_shell", `["true"]`, `the arguments of run_shell must be a JSON object, not an array`},
		{"read_file", `{"path":"a","` + strings.Repeat("x", 90) + `":1}`, `read_file has no argument "` + strings.Repeat("x", 40) + `..."; it takes `},
	} {
		tool, ok := reg.Get(c.tool)
		if !ok {
			t.Fatal("no tool " + c.tool)
		}
		_, err := tool.Prepare(c.args)
		if err == nil {
			t.Fatalf("%s was taken", c.args)
		}
		if got := argumentError(tool.Spec(), c.args, err); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s\ngot  %s\nwant %s", c.args, got, c.want)
		}
	}
}

// A file that is longer than one answer comes cut off. Sending it again does not help.
func TestArgumentErrorOfACutCall(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(g, io.Discard, nil, nil, nil)
	long := strings.Repeat("line\\n", longArguments)
	for _, c := range []struct {
		tool, args string
		cut, parts bool
	}{
		{"write_file", `{"path":"a.js","content":"` + long, true, true},
		{"run_shell", `{"cmd":"` + long, true, false},
		{"write_file", `{"path":"a.js","content":"short`, false, false},
		{"write_file", `{"path":"a.js","content":"` + long + `" oops}`, false, false},
	} {
		tool, _ := reg.Get(c.tool)
		_, err := tool.Prepare(c.args)
		if err == nil {
			t.Fatal("a broken call was taken")
		}
		got := argumentError(tool.Spec(), c.args, err)
		if strings.Contains(got, "was cut off in the middle") != c.cut || strings.Contains(got, "Write it in parts") != c.parts || strings.Contains(got, "not valid JSON") == c.cut {
			t.Errorf("%s with %d characters: %s", c.tool, len(c.args), got)
		}
	}
}

// A field of an inner object is named with its place.
func TestArgumentErrorInAList(t *testing.T) {
	spec := llm.ToolSpec{Function: llm.FunctionSpec{Name: "many", Parameters: []byte(`{"type":"object","properties":{"title":{"type":"string"},"edits":{"type":"array","items":{"type":"object","properties":{"path":{"type":"string"},"old_str":{"type":"string"}}}},"names":{"type":"array","items":{"type":"string"}}}}`)}}
	for _, c := range []struct{ args, err, want string }{
		{`{"title":"x","edits":[{"path":"a"},{"old_string":"b"}]}`, `json: unknown field "old_string"`, `many: "edits" has no argument "old_string"; use "old_str"`},
		{`{"title":"x","edits":[{"file":"b"}]}`, `json: unknown field "file"`, `many: "edits" has no argument "file"; it takes old_str, path`},
	} {
		if got := argumentError(spec, c.args, errorText(c.err)); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}

type errorText string

func (e errorText) Error() string { return string(e) }
