package architecture

import (
	"io"
	"regexp"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// humanOnlyToolPattern matches capability words of the v0.8 human-only surfaces
// (the R5 file browser, workspaces, regenerate, config/secrets writes, undo and
// history/session mutation). None of them may be reachable from a model tool.
var humanOnlyToolPattern = regexp.MustCompile(`(?i)\b(mkdir|mkdirall|rmdir|removedir|create[ _-]?dir(ectory)?|workspaces?|regenerate|undo|renamesession|deletesession|clearsession|clearhistory|deletehistory|configwrite|writesecret|secrets?[ _-]?write)\b`)

// modelToolSurface is the exact v0.8 model-facing tool set. The terminal and its
// tool behaviour are frozen, so a new entry is a review event: the model may
// read and write inside the guarded project, but the human-only page actions
// (workspace browsing, arbitrary HOME browsing, mkdir, regenerate, config,
// secrets, undo, history/session mutation) must never become tools.
func TestModelToolSurfaceHasNoHumanOnlyHumanWebActions(t *testing.T) {
	root := t.TempDir()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(guard, io.Discard, nil, nil, nil)
	allowed := map[string]bool{
		"run_shell": true, "write_file": true, "read_file": true, "list_dir": true,
		"search": true, "find_files": true, "edit_file": true, "propose_plan": true,
		"remember": true, "web_fetch": true, "recall": true, "export_doc": true,
		"outline": true, "finish": true,
	}
	specs := reg.Specs()
	if len(specs) != len(allowed) {
		names := make([]string, 0, len(specs))
		for _, spec := range specs {
			names = append(names, spec.Function.Name)
		}
		t.Fatalf("model tool count changed: %d %v, want %d frozen tools", len(specs), names, len(allowed))
	}
	for _, spec := range specs {
		name := spec.Function.Name
		if !allowed[name] {
			t.Errorf("new model-facing tool %q: human-only WEB-22 actions must stay human-only", name)
			continue
		}
		if humanOnlyToolPattern.MatchString(name + " " + spec.Function.Description) {
			t.Errorf("model tool %q advertises a human-only capability: %q", name, spec.Function.Description)
		}
	}
	for _, forbidden := range []string{
		"fs_list", "fs_mkdir", "mkdir", "workspaces", "workspace",
		"regenerate", "config", "config_write", "secrets", "secret_write",
		"undo", "history_delete", "session_delete", "session_rename", "clear_history",
	} {
		for _, spec := range specs {
			if spec.Function.Name == forbidden {
				t.Errorf("human-only action %q is a model tool", forbidden)
			}
		}
	}
}
