package safety

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Draft is a file that waits in the sandbox, relative to the project root.
type Draft struct {
	Path string
	// Fetched says an earlier command with network wrote this new file, and
	// nothing else touched it. A second download may replace it.
	Fetched bool
	// Cache says that it is in a ToolCache and no command with network made it. A
	// package manager works without it.
	Cache bool
}

// manifests are the files that a package manager reads and writes.
var manifests = map[string]string{
	"npm": "package.json package-lock.json npm-shrinkwrap.json .npmrc", "pnpm": "package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc .pnpmfile.cjs",
	"yarn": "package.json yarn.lock .yarnrc .yarnrc.yml .npmrc", "bun": "package.json bun.lock bun.lockb bunfig.toml .npmrc",
	"pip": "pip.conf", "pip3": "pip.conf", "uv": "pyproject.toml uv.lock uv.toml .python-version", "poetry": "pyproject.toml poetry.lock poetry.toml",
	"go": "go.mod go.sum go.work go.work.sum", "cargo": "Cargo.toml Cargo.lock config.toml rust-toolchain rust-toolchain.toml",
	"bundle": "Gemfile Gemfile.lock", "composer": "composer.json composer.lock",
}

// lockFiles are those of manifests that a package manager writes when they do
// not exist yet.
var lockFiles = map[string]string{
	"npm": "package-lock.json", "pnpm": "pnpm-lock.yaml", "yarn": "yarn.lock", "bun": "bun.lock bun.lockb", "uv": "uv.lock", "poetry": "poetry.lock",
	"go": "go.sum", "cargo": "Cargo.lock", "bundle": "Gemfile.lock", "composer": "composer.lock",
}

// WritesLock reports whether name, without a folder, is the lock file of a
// package manager that cmd runs to change what is installed.
func WritesLock(cmd, name string) bool {
	return slices.ContainsFunc(SplitSegments(cmd), func(seg string) bool {
		words := strings.Fields(seg)
		for len(words) > 0 && reAssign.MatchString(words[0]) {
			words = words[1:]
		}
		return len(words) > 0 && hasName(lockFiles[filepath.Base(words[0])], name) && downloads(words) && !slices.ContainsFunc(words, func(w string) bool {
			return hasName("ci view outdated audit create dlx", w) // these write none
		})
	})
}

// packageFolders are the folders that a package manager fills. One that runs
// without what waits in there leaves a mix of two installs.
var packageFolders = map[string]string{
	"npm": "node_modules", "pnpm": "node_modules", "yarn": "node_modules", "bun": "node_modules",
	"pip": "site-packages .venv venv", "pip3": "site-packages .venv venv", "uv": "site-packages .venv venv", "poetry": "site-packages .venv venv",
	"go": "vendor", "cargo": "vendor", "bundle": "vendor", "composer": "vendor",
}

// DependencyFolder returns the topmost folder of installed packages that holds
// rel, or "". A package.json in there is not the project's.
func DependencyFolder(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts[:len(parts)-1] {
		switch p {
		case "node_modules", "site-packages", ".venv", "venv", "vendor":
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

// ToolCache returns the folder that a build or an interpreter fills with what it
// can make again, when rel is in one, or "". No package manager needs it. The
// caches of Python count everywhere, the others only in a folder of installed
// packages.
func ToolCache(rel string) string {
	dir := DependencyFolder(rel)
	if dir == "" {
		return PythonCache(rel)
	}
	parts := strings.Split(rel, "/")
	for i := strings.Count(dir, "/") + 1; i < len(parts)-1; i++ {
		switch parts[i] {
		case ".cache", ".vite", ".vite-temp", ".vitest-cache":
			return strings.Join(parts[:i+1], "/")
		}
		if pythonCache(parts[i]) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return PythonCache(rel)
}

// PythonCache returns the topmost folder in which Python or one of its tools
// keeps what it can make again, when rel is in one, or "".
func PythonCache(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts[:len(parts)-1] {
		if pythonCache(p) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}

// BuildFolders returns the folders above rel that have a name of build output,
// the topmost first. Only what is in them can say whether a program made them.
func BuildFolders(rel string) (out []string) {
	if DependencyFolder(rel) != "" {
		return nil
	}
	for i, c := range rel {
		if c != '/' {
			continue
		}
		switch path.Base(rel[:i]) {
		case "dist", "build", "out", "target", ".next", ".nuxt", ".svelte-kit", "coverage":
			out = append(out, rel[:i])
		}
	}
	return out
}

// OnlyBuilt reports a folder of build output with a name that nobody gives to a
// folder of his own.
func OnlyBuilt(dir string) bool {
	switch path.Base(dir) {
	case ".next", ".nuxt", ".svelte-kit":
		return true
	}
	return false
}

// CoverageReport reports a file that the tools for test coverage write into a
// folder named coverage. Source code can lie in such a folder too.
func CoverageReport(rel string) bool {
	switch name := path.Base(rel); name {
	case "lcov.info", "clover.xml", "index.html", ".last_run.json":
		return true
	default:
		ext := path.Ext(name)
		return strings.HasPrefix(name, "coverage") && (ext == ".json" || ext == ".xml")
	}
}

func pythonCache(name string) bool {
	switch name {
	case "__pycache__", ".pytest_cache", ".mypy_cache", ".ruff_cache":
		return true
	}
	return false
}

// readsNoManifest are the subcommands that work without the project's files.
var readsNoManifest = map[string]string{
	"npm": "view info show v search ping whoami config login logout help create init", "pnpm": "view info search config help create dlx", "yarn": "info config help create dlx",
	"bun": "x create help", "pip": "search config help cache index", "pip3": "search config help cache index", "uv": "cache help python self tool", "poetry": "config help search self cache new",
	"go": "env version help bug doc telemetry", "cargo": "search login logout help new", "bundle": "config help", "composer": "show search config help about diagnose",
}

// namedOnly are programs that use only the files their words name.
var namedOnly = map[string]bool{
	"curl": true, "wget": true, "ping": true, "dig": true, "nslookup": true, "host": true, "getent": true, "nc": true,
	"mkdir": true, "tar": true, "unzip": true, "gzip": true, "gunzip": true, "xz": true, "chmod": true, "mv": true, "cp": true, "rm": true, "touch": true,
	"sleep": true, "true": true, "false": true, "test": true, "[": true, "echo": true, "printf": true, "tee": true, "sed": true, "awk": true, "jq": true,
	"cat": true, "head": true, "tail": true, "wc": true, "sort": true, "uniq": true, "cut": true, "tr": true, "sha256sum": true, "sha512sum": true,
	"md5sum": true, "date": true, "openssl": true, "base64": true, "xxd": true, "file": true, "stat": true,
}

// NeededDrafts returns every draft that NeededDraft finds, one after the other,
// but not more than most.
func NeededDrafts(cmd, root, dir string, drafts []Draft, strict bool, most int) (out []string) {
	left := append([]Draft(nil), drafts...)
	for len(out) < most {
		found := NeededDraft(cmd, root, dir, left, strict)
		if found == "" {
			break
		}
		if i := slices.IndexFunc(left, func(d Draft) bool { return d.Path == found }); !strict && left[i].Cache {
			found = ToolCache(found) // naming the packages does not name it
		} else if dir := DependencyFolder(found); dir != "" {
			found = dir // thousands of files are one name
		}
		out = append(out, found)
		left = slices.DeleteFunc(left, func(d Draft) bool { return d.Path == found || strings.HasPrefix(d.Path, found+"/") })
	}
	return out
}

// NeededDraft returns the first draft that a command with network needs or
// overwrites, or "". Such a command sees the project without the drafts. root is
// the project and dir the command's folder, both absolute.
//
// Without strict only what the command names and the files of its package manager
// count. With strict a program that could read anything needs every draft.
func NeededDraft(cmd, root, dir string, drafts []Draft, strict bool) string {
	if len(drafts) == 0 {
		return ""
	}
	any := func() string {
		if strict {
			return drafts[0].Path
		}
		return ""
	}
	if strict && (strings.Contains(cmd, "`") || reCommandSub.MatchString(cmd) || reHeredoc.MatchString(cmd) || isIfCommand(cmd)) {
		return drafts[0].Path
	}
	for _, seg := range SplitSegments(cmd) {
		words, ok := quotedWords(seg)
		if !ok {
			if d := any(); d != "" {
				return d
			}
			continue
		}
		for len(words) > 0 && reAssign.MatchString(words[0].text) {
			words = words[1:]
		}
		if len(words) == 0 {
			continue
		}
		if d := namedDraft(words, root, dir, drafts, strict); d != "" {
			return d
		}
		name, args := filepath.Base(words[0].text), words[1:]
		if (name == "python" || name == "python3") && len(args) > 1 && args[0].text == "-m" && args[1].text == "pip" {
			name, args = "pip", args[2:]
		}
		if list := manifests[name]; list != "" {
			verb := packageVerb(args)
			if verb == "" && name != "yarn" {
				continue // it prints its help or its version
			}
			// After an option the word can be the option's value.
			if len(args) > 0 && args[0].text == verb && hasName(readsNoManifest[name], verb) {
				continue
			}
			source := name == "go" && verb == "mod" && !namesWord(args, "download")
			for _, d := range drafts {
				if d.Cache {
					continue
				}
				dir := DependencyFolder(d.Path)
				if dir != "" && hasName(packageFolders[name], path.Base(dir)) || hasName(packageFolders[name], path.Base(d.Path)) {
					return d.Path
				}
				if dir == "" && hasName(list, path.Base(d.Path)) || source && path.Ext(d.Path) == ".go" {
					return d.Path
				}
			}
			if hasName(networkVerbs[name]+" download", verb) || verb == "" || name == "go" && verb == "mod" {
				continue // it reads nothing else
			}
		}
		if !namedOnly[name] {
			if d := any(); d != "" {
				return d
			}
		}
	}
	return ""
}

// patternFirst are programs whose first word is no file, such as jq's ".".
var patternFirst = map[string]bool{"jq": true, "grep": true, "sed": true, "awk": true, "rg": true}

func packageVerb(args []quotedWord) string {
	for _, w := range args {
		if !strings.HasPrefix(w.text, "-") {
			return strings.ToLower(w.text)
		}
	}
	return ""
}

func namesWord(words []quotedWord, text string) bool {
	for _, w := range words {
		if w.text == text {
			return true
		}
	}
	return false
}

// namedDraft finds a draft that a word of the command names, as a file or as a
// folder above it.
func namedDraft(words []quotedWord, root, dir string, drafts []Draft, strict bool) string {
	output := false // the next word is a file that is only written
	pattern := patternFirst[filepath.Base(words[0].text)]
	for i, w := range words {
		if pattern && i > 0 && !strings.HasPrefix(w.text, "-") {
			pattern = false
			continue
		}
		written := output
		output = i > 0 && isOutputFlag(filepath.Base(words[0].text), w.text)
		if output && !strings.Contains(w.text, "=") {
			continue
		}
		written = written || output
		output = false
		if at := strings.LastIndexAny(w.text, "<>"); at >= 0 && at < len(w.quote) && w.quote[at] == quoteNone {
			written = w.text[at] == '>' && !strings.HasSuffix(w.text[:at+1], ">>")
			w = quotedWord{text: w.text[at+1:], quote: w.quote[at+1:]}
			if w.text == "" {
				output = written
				continue
			}
		} else {
			w = trimWord(optionValue(w))
		}
		text := strings.TrimPrefix(w.text, "@")
		if text == "" || strings.Contains(text, "://") || i == 0 && !strings.Contains(text, "/") {
			continue
		}
		if w.expands() {
			if w.starts('~') {
				continue
			}
			if d := globDraft(text, root, dir, drafts); d != "" {
				return d
			}
			if strict && strings.Contains(text, "$") && !written {
				return drafts[0].Path
			}
			continue
		}
		rel, ok := inProject(strings.TrimSuffix(text, "..."), root, dir)
		if !ok {
			continue
		}
		for _, d := range drafts {
			if (d.Path == rel || rel == "." || strings.HasPrefix(d.Path, rel+"/")) && !(written && d.Fetched) {
				return d.Path
			}
		}
	}
	return ""
}

func isOutputFlag(program, word string) bool {
	switch program {
	case "curl":
		return word == "-o" || strings.HasPrefix(word, "--output")
	case "wget":
		return word == "-O" || word == "-P" || strings.HasPrefix(word, "--output-document") || strings.HasPrefix(word, "--directory-prefix")
	}
	return false
}

// inProject returns text, a path in the folder dir, relative to root.
func inProject(text, root, dir string) (string, bool) {
	if !path.IsAbs(text) {
		text = path.Join(dir, text)
	}
	rel, err := filepath.Rel(root, text)
	return rel, err == nil && filepath.IsLocal(rel)
}

func globDraft(pattern, root, dir string, drafts []Draft) string {
	if !path.IsAbs(pattern) {
		pattern = path.Join(dir, pattern)
	}
	for _, d := range drafts {
		for p := d.Path; p != "."; p = path.Dir(p) {
			if ok, _ := path.Match(pattern, path.Join(root, p)); ok {
				return d.Path
			}
		}
	}
	return ""
}
