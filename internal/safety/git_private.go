package safety

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// This file makes the copy of git's own files that a model may see. A setting
// can hold a token: in the address of a remote, in a header or for a
// credential helper. The history of a branch can hold one too, because git
// writes the whole command line of a pull there.

// GitFile says what of a file in a git folder a model may see.
type GitFile int

const (
	// GitPlain files are shown as they are: objects, refs, the index.
	GitPlain GitFile = iota
	// GitConfig files are cut down to what git needs to read the project.
	GitConfig
	// GitHistory files keep only the host of an address.
	GitHistory
	// GitText files lose the user, the password and the query of an address.
	GitText
)

// MaxGitText is the largest text that is cleaned. A larger one is not shown.
const MaxGitText = 64 << 20

// GitFileKind sorts a file by its path relative to the git folder it lies in.
func GitFileKind(rel string) GitFile {
	rel = strings.ToLower(filepath.ToSlash(rel))
	top, rest, deeper := strings.Cut(rel, "/")
	switch top {
	case "objects":
		if strings.HasPrefix(rest, "info/") {
			return GitText // http-alternates holds addresses
		}
		return GitPlain
	case "refs", "reftable":
		return GitPlain
	case "lfs", "annex":
		if strings.HasPrefix(rest, "objects/") {
			return GitPlain // the large files themselves
		}
	case "logs", "remotes", "branches":
		if deeper {
			return GitHistory
		}
	}
	switch base := path.Base(rel); {
	case strings.HasPrefix(base, "config"): // also config.worktree and copies of it
		return GitConfig
	case strings.HasSuffix(base, "_head"), strings.HasSuffix(base, "_msg"), strings.HasSuffix(base, "_editmsg"):
		return GitHistory
	case !deeper && (base == "head" || base == "index" || base == "packed-refs"):
		return GitPlain
	}
	return GitText
}

// IsGitFolder reports a folder that git takes for a repository, whatever its
// name: the one of a project, of a submodule, of a linked worktree, or a bare
// one. has reports whether the folder holds a name.
func IsGitFolder(name string, has func(string) bool) bool {
	return strings.EqualFold(name, ".git") || has("HEAD") && (has("objects") && has("refs") || has("commondir"))
}

// GitPart splits a path into the git folder it lies in and the rest. ok is
// false for a file that lies in none. isFolder is IsGitFolder for a path.
func GitPart(abs string, isFolder func(dir string) bool) (dir, rel string, ok bool) {
	for dir = filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		if isFolder(dir) {
			rel, err := filepath.Rel(dir, abs)
			return dir, rel, err == nil
		}
		if dir == filepath.Dir(dir) {
			return "", "", false
		}
	}
}

func isGitFolderOnDisk(dir string) bool {
	return IsGitFolder(filepath.Base(dir), func(name string) bool {
		_, err := os.Lstat(filepath.Join(dir, name))
		return err == nil
	}) && isRealDir(dir)
}

func isRealDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// GitFileAt is GitFileKind for a file on this computer, also outside of the
// project. A link counts as what it leads to.
func GitFileAt(abs string) GitFile { return new(GitFinder).FileAt(ResolvePhysical(abs)) }

// ModelView is what a model may see of a file with this content. changed says
// that something was taken out.
func ModelView(abs string, data []byte) (view []byte, changed bool) {
	return CleanGitFile(GitFileAt(abs), data)
}

// GitFinder remembers which folders git takes for a repository, for a search
// through many files. It is not safe for use by several goroutines.
type GitFinder struct{ folders map[string]bool }

// FileAt is GitFileAt for a path without links on the way.
func (g *GitFinder) FileAt(abs string) GitFile {
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		abs = ResolvePhysical(abs)
	}
	_, rel, ok := GitPart(abs, func(dir string) bool {
		is, known := g.folders[dir]
		if !known {
			if g.folders == nil {
				g.folders = map[string]bool{}
			}
			is = isGitFolderOnDisk(dir)
			g.folders[dir] = is
		}
		return is
	})
	if !ok {
		return GitPlain
	}
	return GitFileKind(rel)
}

// Mask returns the function that cleans the text of a file, or nil.
func (g *GitFinder) Mask(abs string) func(string) string {
	kind := g.FileAt(abs)
	if kind == GitPlain {
		return nil
	}
	return func(text string) string {
		view, _ := CleanGitFile(kind, []byte(text))
		return string(view)
	}
}

// CleanGitFile returns what a model may see of a file in a git folder.
func CleanGitFile(kind GitFile, data []byte) (view []byte, changed bool) {
	switch {
	case kind == GitPlain:
		return data, false
	case kind == GitConfig:
		return cleanConfig(data)
	case bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0:
		return data, false // not a text
	case len(data) > MaxGitText:
		return nil, true
	}
	text := string(data)
	clean := CleanAddresses(text)
	if kind == GitHistory {
		clean = reWholeAddress.ReplaceAllStringFunc(text, hostOnly)
	}
	return []byte(clean), clean != text
}

var (
	reWholeAddress = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S*`)
	// The user and the password go up to the last @ before the first slash.
	reSecretAddress = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)([^\s/@]*(?:@[^\s/@]*)*@)?([^\s'"<>` + "`" + `?#]*)([?#][^\s'"<>` + "`" + `]*)?`)
)

// hostOnly cuts an address to its scheme and host.
func hostOnly(addr string) string {
	scheme, rest, _ := strings.Cut(addr, "://")
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		rest = rest[i+1:] // a password can hold a slash
	}
	if i := strings.IndexAny(rest, `/?#'"`); i >= 0 {
		rest = rest[:i]
	}
	return scheme + "://" + rest
}

// CleanAddresses takes the user, the password and the query out of every
// address in a text.
func CleanAddresses(text string) string {
	if !strings.Contains(text, "://") {
		return text
	}
	return reSecretAddress.ReplaceAllString(text, "$1$3")
}

// ConfigNote is the first line of a cleaned configuration.
const ConfigNote = "# Konsolai shows only the settings that git needs to read the project. Remotes and all others are left out."

var (
	configKeep = map[string]bool{"repositoryformatversion": true, "bare": true, "filemode": true, "ignorecase": true, "symlinks": true}
	reSwitch   = regexp.MustCompile(`^(?i:true|false|yes|no|on|off|[0-9]{0,4})$`)
	// An extension is a word, such as sha256 or reftable.
	reExtension = regexp.MustCompile(`^[A-Za-z0-9._-]{0,32}$`)
)

// cleanConfig writes a new configuration with the few settings that git needs
// to read a repository. What the parser does not understand is left out.
func cleanConfig(data []byte) ([]byte, bool) {
	settings, whole := parseGitConfig(string(data))
	var b strings.Builder
	b.WriteString(ConfigNote + "\n")
	section := ""
	for _, s := range settings {
		good := !s.hasSub && (s.section == "core" && configKeep[s.key] && reSwitch.MatchString(s.value) ||
			s.section == "extensions" && reExtension.MatchString(s.value))
		if !good {
			whole = false
			continue
		}
		if s.section != section {
			section = s.section
			b.WriteString("[" + section + "]\n")
		}
		b.WriteString("\t" + s.key)
		if s.assigned {
			b.WriteString(" = " + s.value)
		}
		b.WriteByte('\n')
	}
	if whole {
		return data, false
	}
	return []byte(b.String()), true
}

type gitSetting struct {
	section, sub, key, value string
	hasSub, assigned         bool
}

// parseGitConfig reads a configuration the way git does. whole is false when
// the text holds more than settings of the two sections that cleanConfig keeps:
// another section, a comment, or something that is no configuration, where it
// stops.
func parseGitConfig(text string) (settings []gitSetting, whole bool) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	whole = true
	var at gitSetting
	i := 0
	skipLine := func() {
		whole = false
		for i < len(text) && text[i] != '\n' {
			i++
		}
	}
	word := func(more string) string {
		from := i
		for i < len(text) && (isConfigWord(text[i]) || strings.IndexByte(more, text[i]) >= 0) {
			i++
		}
		return strings.ToLower(text[from:i])
	}
	for i < len(text) {
		switch c := text[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f':
			i++
		case c == '#' || c == ';':
			skipLine()
		case c == '[':
			i++
			at = gitSetting{section: word(".")}
			if name, sub, ok := strings.Cut(at.section, "."); ok {
				at.section, at.sub, at.hasSub = name, sub, true
			}
			for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < len(text) && text[i] == '"' {
				at.hasSub = true
				var sub strings.Builder
				for i++; i < len(text) && text[i] != '"' && text[i] != '\n'; i++ {
					if text[i] == '\\' && i+1 < len(text) {
						i++
					}
					sub.WriteByte(text[i])
				}
				at.sub = sub.String()
				if i >= len(text) || text[i] != '"' {
					return settings, false
				}
				i++
			}
			if i >= len(text) || text[i] != ']' || at.section == "" {
				return settings, false
			}
			whole = whole && !at.hasSub && (at.section == "core" || at.section == "extensions")
			i++
		case isConfigWord(c) && at.section != "":
			s := at
			s.key = word("")
			for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
				i++
			}
			if i < len(text) && text[i] == '=' {
				i++
				s.assigned = true
				value, next, comment, ok := gitConfigValue(text, i)
				if !ok {
					return settings, false
				}
				s.value, i, whole = value, next, whole && !comment
			} else if i < len(text) && (text[i] == '#' || text[i] == ';') {
				skipLine()
			} else if i < len(text) && text[i] != '\n' && text[i] != '\r' {
				return settings, false
			}
			settings = append(settings, s)
		default:
			return settings, false
		}
	}
	return settings, whole
}

func isConfigWord(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}

// gitConfigValue reads the value that begins at i, up to the end of its line.
func gitConfigValue(text string, i int) (value string, next int, comment, ok bool) {
	var b strings.Builder
	quoted := false
	keep := 0 // spaces at the end do not count
	for ; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '\n':
			return b.String()[:keep], i, comment, !quoted
		case comment:
		case c == '\\':
			i++
			if i >= len(text) {
				return "", i, comment, false
			}
			switch e := text[i]; e {
			case '\n':
				continue
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			case '\\', '"':
				b.WriteByte(e)
			default:
				return "", i, comment, false
			}
			keep = b.Len()
		case c == '"':
			quoted = !quoted
			keep = b.Len()
		case !quoted && (c == '#' || c == ';'):
			comment = true
		case !quoted && (c == ' ' || c == '\t' || c == '\r'):
			if b.Len() > 0 {
				b.WriteByte(c)
			}
		default:
			b.WriteByte(c)
			keep = b.Len()
		}
	}
	return b.String()[:keep], i, comment, !quoted
}

// RemoteVerbs are the git commands that talk to a remote of the project.
var RemoteVerbs = []string{"fetch", "pull", "push", "ls-remote", "submodule"}

// RemoteGit reports git commands that may see the real settings of the project
// while they have the network: one of them talks to a remote that the project
// itself names. An address on the command line does not count, because git sends
// a header without an address of its own to every server.
func RemoteGit(commands [][]string) bool {
	remote := false
	for _, args := range commands {
		if len(args) == 0 {
			return false
		}
		if !slices.Contains(RemoteVerbs, args[0]) {
			continue // the sandbox knows which others it runs
		}
		remote = true
		if args[0] == "submodule" && (len(args) < 2 || !hasName("update init sync", args[1])) {
			return false // foreach runs a program
		}
		for _, a := range args[1:] {
			name, _, _ := strings.Cut(a, "=")
			if strings.ContainsAny(a, `:\`) && !reRefspec.MatchString(a) {
				return false // an address
			}
			if len(name) > 3 && (strings.HasPrefix("--upload-pack", name) || strings.HasPrefix("--receive-pack", name) || strings.HasPrefix("--exec", name)) {
				return false // it names a program
			}
		}
	}
	return remote
}

// reRefspec matches a word such as main:main or +refs/heads/*:refs/x/*, which is
// no address of a web server.
var reRefspec = regexp.MustCompile(`^\+?[A-Za-z0-9_][A-Za-z0-9_./*-]*:[A-Za-z0-9_][A-Za-z0-9_./*-]*$|^:[A-Za-z0-9_./-]+$`)

// AsksForRemotes reports a command that looks at the remotes or the settings
// of git, which the sandbox leaves out.
func AsksForRemotes(cmd string) bool {
	for _, seg := range SplitSegments(withoutDocText(cmd)) {
		if words, _ := quotedWords(seg); SegmentBinary(seg) == "git" && len(words) > 1 && hasName("remote config fetch pull push ls-remote submodule", packageVerb(words[1:])) {
			return true
		}
	}
	return false
}

// NamesGitSettings returns the first word of a command that names a file of
// git's settings, history or messages, as ModelView knows them, or "". It is
// for a command outside of the sandbox, where such a file is not cleaned. A
// shell can also build a name in ways that no reader of the line sees.
func NamesGitSettings(cmd, dir string) string {
	for _, seg := range SplitSegments(withoutDocText(cmd)) {
		words, _ := quotedWords(seg)
		for _, w := range words {
			p := strings.TrimLeft(w.text, "<")
			if _, after, ok := strings.Cut(p, "="); ok {
				p = after
			}
			if p == "" {
				continue
			}
			if rest, ok := strings.CutPrefix(p, "~/"); ok {
				home, _ := os.UserHomeDir()
				p = filepath.Join(home, rest)
			}
			if !filepath.IsAbs(p) {
				p = filepath.Join(dir, p)
			}
			names := []string{p}
			if strings.ContainsAny(p, "*?[") {
				names, _ = filepath.Glob(p)
			}
			for _, p := range names {
				if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && GitFileAt(p) != GitPlain {
					return w.text
				}
			}
		}
	}
	return ""
}
