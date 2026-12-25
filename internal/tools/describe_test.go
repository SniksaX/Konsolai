package tools

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/mcp"
	"github.com/SniksaX/Konsolai/internal/safety"
)

// describeArgs are valid arguments for every built-in tool of the registry.
var describeArgs = map[string]string{
	"run_shell":    `{"cmd":"ls"}`,
	"read_file":    `{"path":"a.txt"}`,
	"write_file":   `{"path":"b.txt","content":"x"}`,
	"list_dir":     `{"path":"."}`,
	"edit_file":    `{"path":"a.txt","old_str":"hello","new_str":"bye"}`,
	"search":       `{"pattern":"hello"}`,
	"find_files":   `{"glob":"*.txt"}`,
	"outline":      `{"path":"a.txt"}`,
	"web_fetch":    `{"url":"https://example.test/"}`,
	"web_search":   `{"query":"tabs or spaces"}`,
	"export_doc":   `{"path":"out.html","format":"html"}`,
	"remember":     `{"fact":"the user likes tabs"}`,
	"recall":       `{"query":"tabs"}`,
	"propose_plan": `{"summary":"s","steps":["a"],"files":["b.txt"]}`,
	"finish":       `{"summary":"done"}`,
}

func describeRegistry(t *testing.T) *Registry {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{"a.txt": "hello\n", "out.md": "# Out\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	list := func(context.Context) ([]string, error) { return []string{"a.txt"}, nil }
	return NewRegistry(g, io.Discard, list, nil, nil, Options{Search: &Search{}})
}

// withField adds one field to a JSON object of arguments.
func withField(args, field string) string {
	return strings.TrimSuffix(args, "}") + "," + field + "}"
}

// TestDescriptionOnEveryBuiltinTool: every built-in tool's schema offers the
// optional description, its Prepare accepts it, and an unknown field is still
// rejected.
func TestDescriptionOnEveryBuiltinTool(t *testing.T) {
	reg := describeRegistry(t)
	seen := 0
	for _, spec := range reg.Specs() {
		name := spec.Function.Name
		var schema struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(spec.Function.Parameters, &schema); err != nil {
			t.Fatalf("%s schema does not parse: %v", name, err)
		}
		if schema.Properties["description"].Type != "string" {
			t.Fatalf("%s schema has no description property: %s", name, spec.Function.Parameters)
		}
		if !strings.Contains(string(spec.Function.Parameters), "Inspect repo layout") {
			t.Fatalf("%s schema does not ask for a short description", name)
		}
		args, ok := describeArgs[name]
		if !ok {
			continue
		}
		seen++
		tool, _ := reg.Get(name)
		if _, err := tool.Prepare(withField(args, `"description":"Inspect repo layout"`)); err != nil {
			t.Fatalf("%s rejected a description: %v", name, err)
		}
		// propose_plan wraps the decode error in its own hint.
		_, err := tool.Prepare(withField(args, `"bogus":1`))
		if err == nil || !(strings.Contains(err.Error(), "unknown field") || strings.Contains(err.Error(), "arguments must be")) {
			t.Fatalf("%s accepted an unknown field: %v", name, err)
		}
	}
	if seen != len(describeArgs) {
		t.Fatalf("checked %d tools, want %d", seen, len(describeArgs))
	}
}

// TestCleanDescriptionTrimsCapsAndMasks: one line, trimmed, at most 80
// characters, and a key in it is masked.
func TestCleanDescriptionTrimsCapsAndMasks(t *testing.T) {
	if got := CleanDescription("  Inspect\n  repo   layout \t"); got != "Inspect repo layout" {
		t.Fatalf("got %q", got)
	}
	long := CleanDescription(strings.Repeat("é", 120))
	if n := len([]rune(long)); n != DescriptionMax {
		t.Fatalf("capped to %d runes, want %d", n, DescriptionMax)
	}
	key := "sk-" + strings.Repeat("Q7", 20)
	masked := DescriptionOf(`{"cmd":"ls","description":"use ` + key + `"}`)
	if strings.Contains(masked, key) || !strings.HasPrefix(masked, "use ") {
		t.Fatalf("description not masked: %q", masked)
	}
	if DescriptionOf(`{"cmd":"ls"}`) != "" || DescriptionOf(`not json`) != "" {
		t.Fatal("a call without a description must give none")
	}
}

// TestMCPToolsGetNoDescription: an MCP tool's schema stays the server's own.
func TestMCPToolsGetNoDescription(t *testing.T) {
	tool := &mcpTool{server: "srv", exposed: "srv__q", tool: mcp.Tool{Name: "q",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"sql":{"type":"string"}}}`)}}
	if strings.Contains(string(tool.Spec().Function.Parameters), "description") {
		t.Fatalf("an MCP tool gained a description: %s", tool.Spec().Function.Parameters)
	}
	if got := string(WithDescription(`{"type":"object","properties":{}}`)); !strings.Contains(got, `"properties":{"description":`) || strings.Contains(got, ",}") {
		t.Fatalf("empty properties: %s", got)
	}
}
