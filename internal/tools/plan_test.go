package tools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

func TestProposePlanPreviewOrder(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing propose_plan")
	}
	act, err := tool.Prepare(`{"summary":"init","steps":["npm init","install express"],"files":["package.json"],"commands":["npm init -y","npm install express"]}`)
	if err != nil {
		t.Fatal(err)
	}
	prev := act.Preview()
	if !strings.Contains(prev, "1. npm init") || !strings.Contains(prev, "files: package.json") || !strings.Contains(prev, "commands: npm init -y, npm install express") {
		t.Fatalf("%q", prev)
	}
	i1 := strings.Index(prev, "1.")
	i2 := strings.Index(prev, "files:")
	i3 := strings.Index(prev, "commands:")
	if !(i1 < i2 && i2 < i3) {
		t.Fatalf("order %q", prev)
	}
}

func TestProposePlanRequiresExportDocForDocsPDF(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(g, nil, nil, nil, nil, Options{DocsTask: true, Request: "create docs/OVERVIEW.PDF with diagrams"})
	tool, ok := reg.Get("propose_plan")
	if !ok {
		t.Fatal("missing propose_plan")
	}
	_, err = tool.Prepare(`{"summary":"write overview","steps":["write docs/OVERVIEW.md","render pdf"],"files":["docs/OVERVIEW.md"]}`)
	if err == nil || !strings.Contains(err.Error(), PlanExportReject) {
		t.Fatalf("want PlanExportReject, got %v", err)
	}
	act, err := tool.Prepare(`{"summary":"write md then export_doc","steps":["write docs/OVERVIEW.md","export_doc pdf"],"files":["docs/OVERVIEW.md","docs/OVERVIEW.pdf"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if act.Kind() != Plan {
		t.Fatal("want Plan")
	}
	plain, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing plain propose_plan")
	}
	if _, err := plain.Prepare(`{"summary":"write overview","steps":["write docs/OVERVIEW.md"],"files":["docs/OVERVIEW.md"]}`); err != nil {
		t.Fatalf("non-docs should accept: %v", err)
	}
}

func TestProposePlanRejectsPlaceholderCommands(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	bads := []string{
		`{"summary":"s","steps":["x"],"files":["a"],"commands":["mkdir (all dirs)"]}`,
		`{"summary":"s","steps":["x"],"files":["a"],"commands":["do ..."]}`,
		`{"summary":"s","steps":["x"],"files":["a"],"commands":["run listed commands"]}`,
		`{"summary":"s","steps":["x"],"files":["a"],"commands":["touch each file"]}`,
		`{"summary":"s","steps":["x"],"files":["a"],"commands":["npm i && etc"]}`,
	}
	for _, raw := range bads {
		_, err := tool.Prepare(raw)
		if err == nil || !strings.Contains(err.Error(), PlanCommandReject) {
			t.Fatalf("want reject for %s: %v", raw, err)
		}
	}
	if _, err := tool.Prepare(`{"summary":"s","steps":["x"],"files":["a"],"commands":["mkdir -p a/b"]}`); err != nil {
		t.Fatal(err)
	}
}

func TestProposePlanRejectsSudo(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	_, err = tool.Prepare(`{"summary":"s","steps":["install"],"files":["a"],"commands":["sudo pacman -S foo"]}`)
	if err == nil || !strings.Contains(err.Error(), safety.PrivilegedPlanMsg) {
		t.Fatalf("sudo: %v", err)
	}
}

func TestProposePlanReadOnlyOmitsFiles(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	raw := `{"summary":"health","steps":["go build ./...","go vet ./...","go test ./..."],"commands":["go build ./...","go vet ./...","go test ./..."]}`
	act, err := tool.Prepare(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := act.(interface {
		PlanFiles() []string
		PlanCommands() []string
	})
	if !ok {
		t.Fatal("plan accessors")
	}
	if len(p.PlanFiles()) != 0 {
		t.Fatalf("files %v", p.PlanFiles())
	}
	cmds := p.PlanCommands()
	if len(cmds) != 3 || cmds[0] != "go build ./..." || cmds[1] != "go vet ./..." || cmds[2] != "go test ./..." {
		t.Fatalf("commands %v", cmds)
	}
}

func TestProposePlanEditStillRequiresFiles(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	_, err = tool.Prepare(`{"summary":"add a.txt","steps":["write a.txt"]}`)
	if err == nil || !strings.Contains(err.Error(), "files is required") {
		t.Fatalf("want files required, got %v", err)
	}
	if !strings.Contains(err.Error(), "files may be omitted: no") {
		t.Fatalf("shape %v", err)
	}
}

// TestProposePlanWithCommandsNeedsNoFiles: the words of a plan do not decide
// whether it is valid. A model that had to name a file listed an unrelated one.
func TestProposePlanWithCommandsNeedsNoFiles(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, _ := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	for _, c := range []struct{ summary, command string }{
		{"Check the response headers", "curl -sI https://example.com"},
		{"Update the packages listed in package.json", "npm update"},
		{"Add a header and write out.txt", `curl -s -H "Accept: application/json" https://example.com -o out.txt`},
		{"s", "python3 tools/report.py --from 2026-01-01 --to 2026-02-01 --format csv --out report.csv"},
	} {
		raw, _ := json.Marshal(map[string]any{"summary": c.summary, "steps": []string{"write the result"}, "commands": []string{c.command}})
		act, err := tool.Prepare(string(raw))
		if err != nil {
			t.Errorf("%s: %v", c.command, err)
			continue
		}
		p := act.(*proposePlanAction)
		if len(p.files) != 0 || len(p.commands) != 1 || p.commands[0] != c.command {
			t.Errorf("files %q, commands %q", p.files, p.commands)
		}
		// The user must see what they approve.
		if !strings.Contains(act.Preview(), "commands: ") {
			t.Errorf("%s: the plan does not show it:\n%s", c.command, act.Preview())
		}
	}
	// Steps alone can be prose, which is not a command.
	for _, steps := range []string{`["Refactor parser","Run tests"]`, `["Remove old files","Delete build output"]`, `["Refactor the login handler"]`} {
		if _, err := tool.Prepare(`{"summary":"Improve login","steps":` + steps + `}`); err == nil {
			t.Errorf("accepted without commands and files: %s", steps)
		}
	}
	// An error about something else must not ask for files either.
	_, err = tool.Prepare(`{"summary":"update main.go","steps":["x"],"commands":["sudo make install"]}`)
	if err == nil || strings.Contains(err.Error(), "files may be omitted: no") {
		t.Errorf("%v", err)
	}
}

func TestProposePlanProseShowsShape(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	_, err = tool.Prepare("Read-only health check of the repo: build, vet, and test status.")
	if err == nil {
		t.Fatal("want reject")
	}
	e := err.Error()
	for _, s := range []string{
		"summary", "steps", "commands", "files",
		"go build ./...", "go vet ./...", "go test ./...",
		"files may be omitted: yes",
		"example:",
	} {
		if !strings.Contains(e, s) {
			t.Fatalf("missing %q in %s", s, e)
		}
	}
}

func TestProposePlanSchemaFilesOptional(t *testing.T) {
	g, err := safety.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tool, ok := NewRegistry(g, nil, nil, nil, nil).Get("propose_plan")
	if !ok {
		t.Fatal("missing")
	}
	var schema struct {
		Required   []string `json:"required"`
		Properties struct {
			Files struct {
				Description string `json:"description"`
			} `json:"files"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.Spec().Function.Parameters, &schema); err != nil {
		t.Fatal(err)
	}
	for _, r := range schema.Required {
		if r == "files" {
			t.Fatalf("files still required: %v", schema.Required)
		}
	}
	if !strings.Contains(schema.Properties.Files.Description, "Omit") {
		t.Fatalf("desc %q", schema.Properties.Files.Description)
	}
}

func TestPlanExampleNeverInventsPaths(t *testing.T) {
	inputs := []string{
		`{"summary":"create the config","steps":["write the settings"]}`,
		`{"summary":"edit_file the handler","steps":["use edit_file"]}`,
		`{"summary":"add a.txt","steps":["write a.txt"]}`,
		`{"summary":"update src/app/main.go","steps":["edit src/app/main.go"]}`,
		`{"summary":"","steps":[]}`,
		`{"steps":["write_file"]}`,
		`write_file something`,
		`create the readme`,
		`{"summary":"modify the module","steps":["update code"],"commands":["go test ./..."]}`,
		`{"summary":"x","steps":["y"],"extra":1}`,
		`not json at all`,
		``,
	}
	for _, in := range inputs {
		var args proposePlanArgs
		_ = json.Unmarshal([]byte(in), &args)
		for _, a := range []proposePlanArgs{args, {}} {
			ex, _ := planExampleFor(in, a)
			var got planExample
			if err := json.Unmarshal([]byte(ex), &got); err != nil {
				t.Fatalf("input %q: example is not JSON: %v", in, err)
			}
			for _, f := range got.Files {
				if !strings.Contains(in, f) {
					t.Errorf("input %q: example invents file %q", in, f)
				}
			}
			for _, p := range filePathRE.FindAllString(ex, -1) {
				if !strings.Contains(in, p) {
					t.Errorf("input %q: example names path %q absent from the input", in, p)
				}
			}
		}
	}
}

func FuzzPlanExampleNeverInventsPaths(f *testing.F) {
	f.Add(`{"summary":"create the config","steps":["write the settings"]}`)
	f.Add(`write_file something`)
	f.Add(`{"summary":"add a.txt","steps":["write a.txt"],"commands":["go vet ./..."]}`)
	f.Fuzz(func(t *testing.T, in string) {
		var args proposePlanArgs
		_ = json.Unmarshal([]byte(in), &args)
		ex, _ := planExampleFor(in, args)
		var got planExample
		if err := json.Unmarshal([]byte(ex), &got); err != nil {
			t.Fatalf("example is not JSON: %v", err)
		}
		text := planTextBlob(in, args)
		for _, file := range got.Files {
			if !strings.Contains(text, file) {
				t.Fatalf("example invents file %q", file)
			}
		}
	})
}
