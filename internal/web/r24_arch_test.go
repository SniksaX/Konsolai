package web

// WEB-24 Track T: the human-only WEB-24 surface must never grow a model-facing
// tool. This guard is independent of the v0.8 tool-set test: it pins the exact
// model tool list and rejects any tool that names a sidebar, workspace,
// project-prefs, favicon or settings action, so a new feature route can never be
// wired into the agent registry by accident.

import (
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// r24DocumentedTools is the complete model-facing tool surface after WEB-24. A
// new tool needs an explicit decision here (and a contract update), never a
// side effect of adding a route.
var r24DocumentedTools = map[string]bool{
	"run_shell": true, "write_file": true, "read_file": true, "list_dir": true,
	"search": true, "find_files": true, "edit_file": true, "propose_plan": true,
	"remember": true, "web_fetch": true, "recall": true, "export_doc": true,
	"outline": true, "finish": true,
}

// r24HumanOnlyWords name the WEB-24 human-only surfaces. A model tool whose
// name contains one of them would make a human action reachable by the model.
var r24HumanOnlyWords = []string{
	"project_prefs", "projectprefs", "project-prefs",
	"workspace", "workspaces", "open_folder", "openfolder",
	"favicon", "settings", "prefs", "sidebar",
	"fs_list", "fs_mkdir", "fs_workspace",
}

// TestR24ModelToolSurface guards the 14-tool model surface and the WEB-24
// human-only routes: no tool may be added for them, and the documented set is
// exactly what the registry exposes.
func TestR24ModelToolSurface(t *testing.T) {
	root := t.TempDir()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(guard, io.Discard, nil, nil, nil)
	specs := reg.Specs()

	names := make([]string, 0, len(specs))
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		name := spec.Function.Name
		if name == "" {
			t.Fatalf("a model tool has an empty name: %+v", spec)
		}
		if seen[name] {
			t.Fatalf("duplicate model tool %q", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) != 14 {
		t.Fatalf("model tool count %d (%v), want the documented 14", len(names), names)
	}
	for _, name := range names {
		if !r24DocumentedTools[name] {
			t.Fatalf("unexpected model-facing tool %q; the documented set is %v", name, names)
		}
		lower := strings.ToLower(name)
		for _, word := range r24HumanOnlyWords {
			if strings.Contains(lower, word) {
				t.Fatalf("WEB-24 human-only action is reachable from model tool %q (word %q)", name, word)
			}
		}
	}
	for name := range r24DocumentedTools {
		if !seen[name] {
			t.Fatalf("documented model tool %q is missing from the registry (%v)", name, names)
		}
	}
}
