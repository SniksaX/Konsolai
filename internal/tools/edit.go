package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/diff"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/safety"
)

type editFileTool struct {
	guard    *safety.Guard
	docsTask bool
	extra    []string
	config   configPort
	view     fileView
}

func (t *editFileTool) setView(v fileView) { t.view = v }

func (t *editFileTool) setConfig(p configPort) {
	t.config = p
	t.extra = p.classifierExtra(t.extra)
}

func (t *editFileTool) withExtraSensitive(extra []string) *editFileTool {
	t.extra = extra
	return t
}

func newEditFile(g *safety.Guard, docsTask bool) *editFileTool {
	return &editFileTool{guard: g, docsTask: docsTask}
}

func (t *editFileTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Type: "function",
		Function: llm.FunctionSpec{
			Name:        "edit_file",
			Description: "Replace old_str with new_str in an existing file. old_str must be unique unless replace_all is true. Include enough surrounding context.",
			Parameters:  WithDescription(`{"type":"object","properties":{"path":{"type":"string"},"old_str":{"type":"string"},"new_str":{"type":"string"},"replace_all":{"type":"boolean"}},"required":["path","old_str","new_str"]}`),
		},
	}
}

type editFileArgs struct {
	Described
	Path       string `json:"path"`
	OldStr     string `json:"old_str"`
	NewStr     string `json:"new_str"`
	ReplaceAll bool   `json:"replace_all"`
}

type editFileAction struct {
	path      string
	display   string
	oldStr    string
	newStr    string
	all       bool
	oldText   string
	newText   string
	sensitive string
	view      fileView
}

func (t *editFileTool) Prepare(rawArgs string) (Action, error) {
	var args editFileArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode edit_file: %w", err)
	}
	if strings.TrimSpace(args.Path) == "" {
		return nil, errors.New("tools: edit_file: path is required")
	}
	if t.docsTask && !DocsPathAllowed(args.Path) {
		return nil, errors.New(DocsSourceReject)
	}
	if suggestion, ok := safety.SuggestPath(args.Path, ""); ok {
		return nil, fmt.Errorf("tools: edit_file: %s does not exist; did you mean %s?", args.Path, suggestion)
	}
	if args.OldStr == "" {
		return nil, errors.New("tools: edit_file: old_str must be non-empty")
	}
	if args.OldStr == args.NewStr {
		return nil, errors.New("tools: edit_file: old_str and new_str must differ")
	}
	resolved, err := t.guard.ResolvePath(args.Path)
	if err != nil {
		return nil, err
	}
	if t.config.writeProtected(resolved) {
		return nil, fmt.Errorf("tools: edit_file: %s: %s", args.Path, config.ProtectedRefusal)
	}
	if privateGit(resolved) {
		// Whether old_str is found would already say what is in the file.
		return nil, fmt.Errorf("tools: edit_file: %s: %w", args.Path, errGitFile)
	}
	at, err := t.view.at(resolved)
	var b []byte
	if err == nil {
		b, err = os.ReadFile(at)
	}
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("tools: edit_file: %s does not exist", args.Path)
		}
		return nil, fmt.Errorf("tools: edit_file: %w", err)
	}
	oldText := string(b)
	n := strings.Count(oldText, args.OldStr)
	if n == 0 {
		return nil, errors.New("old_str not found")
	}
	if n > 1 && !args.ReplaceAll {
		return nil, fmt.Errorf("old_str matches %d times; add surrounding context or set replace_all", n)
	}
	newText := strings.Replace(oldText, args.OldStr, args.NewStr, -1)
	if !args.ReplaceAll {
		newText = strings.Replace(oldText, args.OldStr, args.NewStr, 1)
	}
	reason, err := sensitiveWrite(t.guard, t.extra, resolved, args.Path, oldText, newText)
	if err != nil {
		return nil, fmt.Errorf("tools: edit_file: %s: %w", args.Path, err)
	}
	return &editFileAction{
		path: resolved, display: args.Path, oldStr: args.OldStr, newStr: args.NewStr,
		all: args.ReplaceAll, oldText: oldText, newText: newText, sensitive: reason, view: t.view,
	}, nil
}

func (a *editFileAction) FilePath() string { return a.display }
func (a *editFileAction) Summary() string  { return "edit " + a.display }
func (a *editFileAction) Preview() string  { return diff.Unified(a.display, a.oldText, a.newText, 3) }
func (a *editFileAction) Kind() ActionKind { return Mutating }

// SensitiveReason is non-empty when this edit can run code later. A draft is
// asked about before it is copied.
func (a *editFileAction) SensitiveReason() string {
	if a.Waits() {
		return ""
	}
	return a.sensitive
}

// Waits reports an edit that stays in the sandbox until the user agrees.
func (a *editFileAction) Waits() bool { _, ok := a.view.draft(a.path); return ok }

func (a *editFileAction) Run(ctx context.Context) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := a.view.write(ctx, a.path, a.newText, a.oldText, true); err != nil {
		return Result{Output: err.Error(), IsError: true}, nil
	}
	add, rem := diff.Stat(a.oldText, a.newText)
	return a.view.change(Result{
		Output: fmt.Sprintf("edited %s (+%d -%d)", a.display, add, rem),
		Meta:   fmt.Sprintf("+%d -%d", add, rem),
	}, a.path, &FileChange{
		Path:          a.display,
		ExistedBefore: true,
		Before:        []byte(a.oldText),
		AfterHash:     fileSHA256([]byte(a.newText)),
		Diff:          diff.Unified(a.display, a.oldText, a.newText, 3),
	}), nil
}
