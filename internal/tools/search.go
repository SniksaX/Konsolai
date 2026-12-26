package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
	"github.com/SniksaX/Konsolai/internal/safety"
)

const (
	searchMaxFile = 1 << 20
	searchPeek    = 8 << 10
	searchCap     = 200
	searchTextCap = 200
)

type searchTool struct {
	guard  *safety.Guard
	files  FileLister
	config configPort
	view   fileView
}

func (t *searchTool) setView(v fileView) { t.view = v }

func (t *searchTool) setConfig(p configPort) { t.config = p }

func newSearch(g *safety.Guard, files FileLister) *searchTool {
	return &searchTool{guard: g, files: files}
}

func (t *searchTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{
		Type: "function",
		Function: llm.FunctionSpec{
			Name:        "search",
			Description: "Search file contents with a RE2 regexp. Skips files over 1 MiB and binary files. Optional path prefix and glob limit the set.",
			Parameters:  WithDescription(`{"type":"object","properties":{"pattern":{"type":"string","description":"RE2 regular expression."},"path":{"type":"string","description":"Optional directory prefix relative to the current directory. Defaults to the current directory."},"glob":{"type":"string","description":"Optional glob; without a slash matches the base name."},"case_insensitive":{"type":"boolean"}},"required":["pattern"]}`),
		},
	}
}

type searchArgs struct {
	Described
	Pattern         string `json:"pattern"`
	Path            string `json:"path"`
	Glob            string `json:"glob"`
	CaseInsensitive bool   `json:"case_insensitive"`
}

type searchAction struct {
	guard    *safety.Guard
	files    FileLister
	re       *regexp.Regexp
	prefix   string
	glob     string
	globRe   *regexp.Regexp
	pattern  string
	walkRoot string
	config   configPort
	view     fileView
}

func (t *searchTool) Prepare(rawArgs string) (Action, error) {
	var args searchArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode search: %w", err)
	}
	if args.Pattern == "" {
		return nil, errors.New("tools: search: pattern is required")
	}
	var prefix, walk string
	if args.Path != "" {
		abs, err := t.guard.ResolveReadDir(args.Path)
		if err != nil {
			return nil, err
		}
		if !t.guard.Contains(abs) {
			walk = abs
		}
	}
	if walk == "" {
		var err error
		prefix, err = relPrefix(t.guard, args.Path)
		if err != nil {
			return nil, err
		}
	}
	pat := args.Pattern
	if args.CaseInsensitive {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, fmt.Errorf("tools: search: %w", err)
	}
	var globRe *regexp.Regexp
	if args.Glob != "" {
		globRe, err = compileGlob(args.Glob)
		if err != nil {
			return nil, fmt.Errorf("tools: search glob: %w", err)
		}
	}
	return &searchAction{guard: t.guard, files: t.files, re: re, prefix: prefix, glob: args.Glob, globRe: globRe, pattern: args.Pattern, walkRoot: walk, config: t.config, view: t.view}, nil
}

func (a *searchAction) Summary() string  { return "search " + a.pattern }
func (a *searchAction) Preview() string  { return "" }
func (a *searchAction) Kind() ActionKind { return ReadOnly }

func (a *searchAction) Run(ctx context.Context) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	var hits []string
	total := 0
	masked := 0
	var git safety.GitFinder
	searchOne := func(resolved, display, rel string) {
		// The active config and its backups are masked; the secrets file is
		// skipped, so no raw config bytes can reach the model through search.
		var mask func(string) string
		if kind, ok := a.config.protect(resolved); ok {
			switch kind {
			case config.ProtectedSecrets:
				hits = append(hits, fmt.Sprintf("%s: [secrets file: skipped; the configuration is changed only through /set]", display))
				return
			default:
				mask = func(text string) string { return a.config.maskContent(resolved, text) }
			}
		}
		if safety.SensitiveRead(resolved) {
			return
		}
		if mask == nil {
			mask = git.Mask(resolved)
		}
		at, err := a.view.at(resolved)
		if err != nil {
			return
		}
		n, skip, err := searchFile(at, display, rel, a.re, searchCap-len(hits), mask)
		if err != nil || skip {
			return
		}
		total += n.count
		masked += n.masked
		hits = append(hits, n.lines...)
	}
	if a.walkRoot != "" {
		_ = filepath.WalkDir(a.walkRoot, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if len(hits) >= searchCap {
				return filepath.SkipAll
			}
			rel, _ := filepath.Rel(a.walkRoot, path)
			rel = filepath.ToSlash(rel)
			if a.globRe != nil && !matchGlob(a.globRe, a.glob, rel) {
				return nil
			}
			searchOne(path, rel, rel)
			return nil
		})
	} else {
		files, err := a.files(ctx)
		if err != nil {
			return Result{Output: err.Error(), IsError: true}, nil
		}
		for _, rel := range files {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			if !hasPathPrefix(rel, a.prefix) {
				continue
			}
			if a.globRe != nil && !matchGlob(a.globRe, a.glob, rel) {
				continue
			}
			resolved, err := a.guard.ResolveFromRoot(rel)
			if err != nil {
				continue
			}
			searchOne(resolved, a.guard.Display(rel), rel)
			if len(hits) >= searchCap {
				break
			}
		}
	}
	more := total - len(hits)
	out := strings.Join(hits, "\n")
	if more > 0 {
		out += fmt.Sprintf("\n... %d more matches", more)
	}
	if out == "" {
		out = "(no matches)"
	}
	meta := fmt.Sprintf("%d matches", total)
	if masked > 0 {
		meta = fmt.Sprintf("%d matches, masked %d values", total, masked)
	}
	return Result{Output: out, Meta: meta}, nil
}

type searchHits struct {
	lines  []string
	count  int
	masked int
}

func searchFile(abs, display, rel string, re *regexp.Regexp, room int, mask func(string) string) (searchHits, bool, error) {
	fi, err := os.Stat(abs)
	if err != nil {
		return searchHits{}, true, err
	}
	if fi.IsDir() || fi.Size() > searchMaxFile {
		return searchHits{}, true, nil
	}
	f, err := os.Open(abs)
	if err != nil {
		return searchHits{}, true, err
	}
	defer f.Close()
	peek := make([]byte, searchPeek)
	n, _ := io.ReadFull(f, peek)
	if bytes.IndexByte(peek[:n], 0) >= 0 {
		return searchHits{}, true, nil
	}
	rest, err := io.ReadAll(f)
	if err != nil {
		return searchHits{}, true, err
	}
	data := append(peek[:n], rest...)
	text := string(data)
	if mask != nil {
		text = mask(text)
	}
	var hits searchHits
	for i, line := range strings.Split(text, "\n") {
		if !re.MatchString(line) {
			continue
		}
		hits.count++
		if len(hits.lines) >= room {
			continue
		}
		text := line
		if redact.SensitivePath(rel) || redact.SensitivePath(abs) {
			masked, n := redact.MaskValues(text)
			text = masked
			hits.masked += n
		}
		if len(text) > searchTextCap {
			text = text[:searchTextCap]
		}
		hits.lines = append(hits.lines, fmt.Sprintf("%s:%d: %s", display, i+1, text))
	}
	return hits, false, nil
}
