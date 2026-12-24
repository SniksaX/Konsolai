package safety

import (
	"path"
	"path/filepath"
	"strings"
)

// Draft is a file that waits in the sandbox, relative to the project root.
type Draft struct {
	Path string
	// Fetched says an earlier command with network wrote this new file, and
	// nothing else touched it. A second download may replace it.
	Fetched bool
}

// manifests are the files that a package manager reads and writes.
var manifests = map[string]string{
	"npm": "package.json package-lock.json npm-shrinkwrap.json .npmrc", "pnpm": "package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc .pnpmfile.cjs",
	"yarn": "package.json yarn.lock .yarnrc .yarnrc.yml .npmrc", "bun": "package.json bun.lock bun.lockb bunfig.toml .npmrc",
	"pip": "pip.conf", "pip3": "pip.conf", "uv": "pyproject.toml uv.lock uv.toml .python-version", "poetry": "pyproject.toml poetry.lock poetry.toml",
	"go": "go.mod go.sum go.work go.work.sum", "cargo": "Cargo.toml Cargo.lock config.toml rust-toolchain rust-toolchain.toml",
	"bundle": "Gemfile Gemfile.lock", "composer": "composer.json composer.lock",
}

// namedOnly are programs that use only the files their words name.
var namedOnly = map[string]bool{
	"curl": true, "wget": true, "ping": true, "dig": true, "nslookup": true, "host": true, "getent": true, "nc": true,
	"mkdir": true, "tar": true, "unzip": true, "gzip": true, "gunzip": true, "xz": true, "chmod": true, "mv": true, "cp": true, "rm": true, "touch": true,
	"sleep": true, "true": true, "false": true, "test": true, "[": true, "echo": true, "printf": true, "tee": true, "sed": true, "awk": true, "jq": true,
	"cat": true, "head": true, "tail": true, "wc": true, "sort": true, "uniq": true, "cut": true, "tr": true, "sha256sum": true, "sha512sum": true,
	"md5sum": true, "date": true, "openssl": true, "base64": true, "xxd": true, "file": true, "stat": true,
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
				if len(args) == 0 {
					continue
				}
				verb = args[0].text
			}
			if hasName(networkVerbs[name]+" download", verb) || verb == "" || name == "go" && verb == "mod" {
				source := name == "go" && verb == "mod" && !namesWord(args, "download")
				for _, d := range drafts {
					if hasName(list, path.Base(d.Path)) || source && path.Ext(d.Path) == ".go" {
						return d.Path
					}
				}
				continue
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
