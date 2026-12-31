package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// ChatFolderTools is all that a chat of a project can do with the folder of the
// project: it looks and changes nothing.
var ChatFolderTools = []string{"list_dir", "find_files", "search", "read_file"}

// ChatFolder returns these tools for the folder that the guard holds. Secret files
// follow the rules of every session. Unlike in Code, no path outside the folder can
// be read, also not one that the user can open or that a link leads to.
func ChatFolder(g *safety.Guard, files FileLister, opts Options) []Tool {
	reg := NewRegistry(g, nil, files, nil, nil, opts).Named(ChatFolderTools...)
	return reg.Map(func(t Tool) Tool { return insideFolder{t, g} }).tools
}

type insideFolder struct {
	Tool
	guard *safety.Guard
}

func (f insideFolder) Prepare(raw string) (Action, error) {
	var args struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal([]byte(raw), &args) // the tool itself says what is wrong
	if p := strings.TrimSpace(args.Path); p != "" {
		abs, err := f.guard.ResolveReadDir(p)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Spec().Function.Name, err)
		}
		if !f.guard.Contains(abs) {
			return nil, fmt.Errorf("%s: a chat reads only in the folder of its project, and %s is outside", f.Spec().Function.Name, p)
		}
	}
	return f.Tool.Prepare(raw)
}
