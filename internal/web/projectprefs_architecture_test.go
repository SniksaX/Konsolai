package web_test

import (
	"io"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// F4 is a human-only page feature: no model-facing tool reads or writes the
// sidebar project preferences (or renames a project). The tool registry is the
// model's whole capability surface, so the guard walks it.
func TestProjectPrefsAreNotModelTools(t *testing.T) {
	root := t.TempDir()
	guard, err := safety.NewAt(root, root)
	if err != nil {
		t.Fatal(err)
	}
	reg := tools.NewRegistry(guard, io.Discard, nil, nil, nil)
	for _, spec := range reg.Specs() {
		name := strings.ToLower(spec.Function.Name)
		for _, banned := range []string{"project", "pref", "sidebar", "layout", "reorder", "hide", "rename_project"} {
			if strings.Contains(name, banned) {
				t.Fatalf("the model can reach the human-only project layout action %q (matched %q)", spec.Function.Name, banned)
			}
		}
	}
}
