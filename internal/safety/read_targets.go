package safety

import (
	"os"
	"path/filepath"
	"strings"
)

// UnresolvedReads reports whether a read-only command names a path that is not
// known before the shell runs, or searches a directory that holds sensitive
// ones. Such a command needs approval.
func (g *Guard) UnresolvedReads(cmd, dir string) bool {
	if g == nil {
		return false
	}
	if dir == "" {
		dir = g.Base()
	}
	for _, seg := range SplitSegments(cmd) {
		if _, unresolved := g.readTargets(seg, dir); unresolved {
			return true
		}
	}
	return false
}

// readTargets lists the absolute paths a read-only segment names, after quote
// removal and the expansions the shell would make. unresolved is true when one
// path word cannot be worked out here. Bare words are operands of many kinds
// (patterns, branches), so one counts only when it names a sensitive file that
// exists.
func (g *Guard) readTargets(seg, dir string) (targets []string, unresolved bool) {
	words, ok := quotedWords(seg)
	if !ok || len(words) == 0 {
		return nil, false
	}
	recursive := recursiveSearch(words)
	if recursive && coversSensitive(dir) {
		unresolved = true
	}
	for _, w := range words {
		w = optionValue(w)
		if w.text == "" {
			continue
		}
		isPath := strings.Contains(w.text, "/") || w.starts('~') || strings.HasPrefix(w.text, "..") || strings.Contains(w.text, "$")
		if !isPath {
			p := filepath.Join(dir, w.text)
			if _, err := os.Lstat(p); err == nil && SensitiveRead(p) {
				targets = append(targets, p)
			}
			continue
		}
		if strings.Contains(w.text, "://") {
			continue
		}
		paths, known := g.expandPath(w, dir)
		if !known {
			unresolved = true
			continue
		}
		for _, p := range paths {
			if recursive && coversSensitive(p) {
				unresolved = true
			}
		}
		targets = append(targets, paths...)
	}
	return targets, unresolved
}

// optionValue returns the part of an option that can be a path: the value of
// --name=value, or what follows the letter in -xVALUE.
func optionValue(w quotedWord) quotedWord {
	if !strings.HasPrefix(w.text, "-") {
		return w
	}
	cut := 2
	if strings.HasPrefix(w.text, "--") {
		cut = strings.IndexByte(w.text, '=') + 1
		if cut == 0 {
			return quotedWord{}
		}
	}
	if cut >= len(w.text) {
		return quotedWord{}
	}
	return quotedWord{text: w.text[cut:], quote: w.quote[cut:]}
}

// recursiveSearch reports a grep -r or an rg call, which print file contents
// from a whole tree.
func recursiveSearch(words []quotedWord) bool {
	switch filepath.Base(words[0].text) {
	case "rg":
		return true
	case "grep":
		for _, w := range words[1:] {
			switch {
			case strings.HasPrefix(w.text, "--"):
				if strings.HasPrefix(w.text, "--r") || strings.HasPrefix(w.text, "--dereference-r") || strings.HasPrefix(w.text, "--dir") {
					return true
				}
			case strings.HasPrefix(w.text, "-") && strings.ContainsAny(w.text, "rRd"):
				return true
			}
		}
	}
	return false
}

// coversSensitive reports whether an existing sensitive directory lies below
// dir.
func coversSensitive(dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	for _, h := range []string{home, ResolvePhysical(home)} {
		if h == "" || !(containsPath(dir, h) || containsPath(h, dir)) {
			continue
		}
		for _, sub := range sensitiveHomeSubs {
			p := filepath.Join(h, sub)
			if !containsPath(dir, p) {
				continue
			}
			if _, err := os.Lstat(p); err == nil {
				return true
			}
		}
	}
	return false
}

// expandPath applies tilde, variable and glob expansion to one path word. It
// returns the literal path, or a glob's fixed parent and its matches. known is
// false when the result depends on the shell.
func (g *Guard) expandPath(w quotedWord, dir string) (paths []string, known bool) {
	slash := strings.Contains(w.text, "/")
	var lit, pat strings.Builder
	glob, brace := -1, false
	put := func(s string) {
		lit.WriteString(s)
		for _, c := range []byte(s) {
			if strings.IndexByte(`*?[\`, c) >= 0 {
				pat.WriteByte('\\')
			}
			pat.WriteByte(c)
		}
	}
	i := 0
	if w.starts('~') {
		end := strings.IndexByte(w.text, '/')
		if end < 0 {
			end = len(w.text)
		}
		home, err := os.UserHomeDir()
		if end != 1 || err != nil {
			return nil, false
		}
		put(home)
		i = 1
	}
	for ; i < len(w.text); i++ {
		c, q := w.text[i], w.quote[i]
		switch {
		case c == '$' && q != quoteLiteral:
			name, n := paramName(w.text[i+1:])
			if n == 0 {
				put("$")
				continue
			}
			val, ok := g.paramValue(name, dir)
			if !ok && slash {
				return nil, false
			}
			put(val)
			i += n
		case q == quoteNone && c == '{' && strings.ContainsAny(w.text[i:], ",.") && strings.Contains(w.text[i:], "}"):
			brace = true
			put("{")
		case q == quoteNone && (c == '*' || c == '?' || c == '['):
			if strings.HasPrefix(w.text[i:], "[") && strings.Contains(w.text[i:], "[:") {
				return nil, false
			}
			if glob < 0 {
				glob = lit.Len()
			}
			lit.WriteByte(c)
			pat.WriteByte(c)
			if c == '[' && i+1 < len(w.text) && w.text[i+1] == '!' {
				lit.WriteByte('!')
				pat.WriteByte('^')
				i++
			}
		default:
			put(string([]byte{c}))
		}
	}
	text, pattern := lit.String(), pat.String()
	if text == "" {
		return nil, true
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(dir, p)
	}
	if brace {
		// A plain relative list stays below dir; anything else could name a
		// secret in pieces.
		if filepath.IsAbs(text) || strings.HasPrefix(text, "{") || strings.Contains(text, "..") || coversSensitive(dir) {
			return nil, false
		}
		return nil, true
	}
	if glob < 0 {
		return []string{filepath.Clean(abs(text))}, true
	}
	parent := text[:glob]
	if j := strings.LastIndexByte(parent, '/'); j >= 0 {
		parent = parent[:j+1]
	} else {
		parent = "."
	}
	paths = append(paths, filepath.Clean(abs(parent)))
	full := pattern
	if !filepath.IsAbs(text) {
		full = filepath.Join(globEscape(dir), pattern)
	}
	matches, err := filepath.Glob(full)
	if err != nil {
		return nil, false
	}
	for _, m := range matches {
		if !hiddenByGlob(full, m) {
			paths = append(paths, m)
		}
	}
	return paths, true
}

func globEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

// hiddenByGlob reports a match bash would skip: a dot name needs a dot in the
// pattern.
func hiddenByGlob(pattern, match string) bool {
	ps, ms := strings.Split(filepath.Clean(pattern), "/"), strings.Split(match, "/")
	if len(ps) != len(ms) {
		return false
	}
	for i := range ms {
		if strings.HasPrefix(ms[i], ".") && ps[i] != "" && strings.IndexByte("*?[", ps[i][0]) >= 0 {
			return true
		}
	}
	return false
}

// paramName reads NAME or {NAME} after a dollar sign; n is the length used.
func paramName(s string) (name string, n int) {
	braced := strings.HasPrefix(s, "{")
	if braced {
		s = s[1:]
	}
	for n < len(s) && (s[n] == '_' || s[n] >= 'a' && s[n] <= 'z' || s[n] >= 'A' && s[n] <= 'Z' || s[n] >= '0' && s[n] <= '9') {
		n++
	}
	if n == 0 && s != "" && strings.IndexByte("@*#?-$!", s[0]) >= 0 {
		n = 1
	}
	name = s[:n]
	if braced {
		n += 2
	}
	return name, n
}

// paramValue is the value a variable has inside run_shell.
func (g *Guard) paramValue(name, dir string) (string, bool) {
	switch name {
	case "HOME":
		home, err := os.UserHomeDir()
		return home, err == nil
	case "PWD":
		return dir, true
	case "OLDPWD":
		return g.Base(), true
	}
	return os.LookupEnv(name)
}
