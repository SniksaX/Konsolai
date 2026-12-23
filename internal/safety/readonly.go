package safety

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

var (
	reCommandSub = regexp.MustCompile(`\$\(`)
	reHeredoc    = regexp.MustCompile(`<<`)
	reAwkSystem  = regexp.MustCompile(`(?i)system\s*\(`)
	reParamOp    = regexp.MustCompile(`\$\{(?:[^A-Za-z_]|\w+[^\w}])`)
	reAssign     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// IsReadOnlyCommand reports whether cmd is a conservative read-only shell command.
func IsReadOnlyCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if strings.Contains(cmd, "`") || reCommandSub.MatchString(cmd) || reHeredoc.MatchString(cmd) {
		return false
	}
	// Process substitution runs a command; ANSI-C quotes and ${...} operators
	// can build a word the flag check does not see.
	if strings.Contains(cmd, "<(") || strings.Contains(cmd, "$'") || reParamOp.MatchString(cmd) {
		return false
	}
	if hasBadRedirect(cmd) || hasBareAmpersand(cmd) || hasSubshellAssignment(cmd) {
		return false
	}
	if isIfCommand(cmd) {
		return ifReadOnly(cmd)
	}
	segs := SplitSegments(cmd)
	if len(segs) == 0 {
		return false
	}
	for _, seg := range segs {
		if !isReadOnlySegment(seg) {
			return false
		}
	}
	return true
}

// SplitSegments splits a shell command on newlines, ;, &&, || and |.
func SplitSegments(cmd string) []string {
	var segs []string
	var b strings.Builder
	flush := func() {
		s := strings.TrimSpace(b.String())
		b.Reset()
		if s != "" {
			segs = append(segs, s)
		}
	}
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		if c == '\n' || c == '\r' || c == ';' {
			flush()
			continue
		}
		if c == '&' && i+1 < len(cmd) && cmd[i+1] == '&' {
			flush()
			i++
			continue
		}
		if c == '|' && i+1 < len(cmd) && cmd[i+1] == '|' {
			flush()
			i++
			continue
		}
		if c == '|' {
			flush()
			continue
		}
		b.WriteByte(c)
	}
	flush()
	return segs
}

// SegmentBinary returns the basename of the first non-assignment word in seg.
func SegmentBinary(seg string) string {
	for _, w := range strings.Fields(seg) {
		if reAssign.MatchString(w) {
			continue
		}
		return filepath.Base(w)
	}
	return ""
}

// systemBinDirs are the only directories a command may be named from; any other
// path runs that file, whatever its name is.
var systemBinDirs = map[string]bool{
	"/bin": true, "/usr/bin": true, "/usr/local/bin": true, "/sbin": true, "/usr/sbin": true,
}

func isReadOnlySegment(seg string) bool {
	words, ok := quotedWords(seg)
	if !ok || len(words) == 0 {
		return false
	}
	raw := strings.Fields(seg)[0]
	cmd := words[0].text
	if raw != cmd || reAssign.MatchString(cmd) {
		return false
	}
	if strings.Contains(cmd, "/") {
		if !systemBinDirs[filepath.Dir(cmd)] {
			return false
		}
		cmd = filepath.Base(cmd)
	}
	if cmd == "[" || cmd == "[[" {
		return words[len(words)-1].text == map[string]string{"[": "]", "[[": "]]"}[cmd]
	}
	if anyFlagReaders[cmd] {
		return true
	}
	args := make([]string, 0, len(words)-1)
	for _, w := range words[1:] {
		// The shell can turn these words into an option the check never sees.
		if w.mayBecomeFlag() {
			return false
		}
		args = append(args, w.text)
	}
	if len(args) == 1 && hasName(versionOnly[cmd], args[0]) {
		return true
	}
	if _, ok := flagReaderSubs[cmd]; ok {
		return subcommandOK(cmd, args)
	}
	switch cmd {
	case "find":
		return findOK(args)
	case "awk":
		return awkOK(args)
	case "sed":
		return sedOK(args)
	case "date":
		return dateOK(args)
	case "command":
		return commandOK(args)
	case "ping":
		return hasDashC(args)
	case "ip":
		return ipOK(args)
	case "docker":
		return dockerOK(args)
	case "git":
		return gitOK(args)
	case "go":
		return goOK(args)
	case "pacman", "yay", "paru":
		return queryOK(args, rePacmanQuery, "")
	case "dpkg":
		return dpkgOK(args)
	case "rpm":
		return rpmOK(args)
	case "flatpak":
		return len(args) > 0 && (args[0] == "list" || args[0] == "info")
	case "snap":
		return len(args) > 0 && args[0] == "list"
	case "xdg-mime":
		return len(args) > 0 && args[0] == "query"
	}
	if spec, ok := flagReaders[cmd]; ok {
		_, ok := spec.parse(args)
		return ok
	}
	return false
}

func dockerOK(args []string) bool {
	return len(args) > 0 && hasName("ps images logs inspect", args[0])
}

// gitWriteFlags are accepted by the diff family; git also takes any unique
// prefix of a long option, so a shortened spelling counts.
var gitWriteFlags = []string{"output", "ext-diff", "textconv", "upload-pack", "exec"}

func gitWriteFlag(w string) bool {
	name, _, _ := strings.Cut(strings.TrimPrefix(w, "--"), "=")
	if !strings.HasPrefix(w, "--") || name == "" {
		return false
	}
	for _, f := range gitWriteFlags {
		if strings.HasPrefix(f, name) {
			return true
		}
	}
	return false
}

func gitOK(args []string) bool {
	for len(args) > 0 && hasName("--no-pager -P --no-optional-locks", args[0]) {
		args = args[1:]
	}
	if len(args) == 0 {
		return false
	}
	sub, rest := args[0], args[1:]
	for _, w := range rest {
		if gitWriteFlag(w) {
			return false
		}
	}
	switch sub {
	case "status", "log", "diff", "show", "ls-files", "blame",
		"ls-tree", "show-ref", "for-each-ref", "rev-list", "rev-parse",
		"describe", "shortlog", "merge-base", "name-rev":
		return true
	case "ls-remote":
		return gitLsRemoteOK(rest)
	case "cat-file":
		return hasWord(rest, "-p") || hasWord(rest, "-t") || hasWord(rest, "-s")
	case "branch":
		return gitBranchListOK(rest)
	case "tag":
		return gitTagListOK(rest)
	case "stash", "worktree":
		return len(rest) > 0 && rest[0] == "list"
	case "config":
		return gitConfigReadOK(rest)
	case "remote":
		return len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose")
	default:
		return false
	}
}

// gitLsRemoteOK accepts a configured remote name only: a URL sends a request
// of the model's choice, and a path runs upload-pack there.
func gitLsRemoteOK(args []string) bool {
	use, ok := flagSpec{short: "hqt", long: "heads tags branches refs quiet symref exit-code get-url", maxArgs: -1}.parse(args)
	return ok && (len(use.args) == 0 || !strings.ContainsAny(use.args[0], ":/"))
}

func gitBranchListOK(args []string) bool {
	needVal := false
	sawList := false
	for _, w := range args {
		if needVal {
			needVal = false
			continue
		}
		switch w {
		case "-l", "--list":
			sawList = true
			continue
		case "-a", "-r", "-v", "-vv", "--show-current":
			continue
		case "--contains", "--merged", "--no-merged":
			needVal = true
			continue
		}
		if strings.HasPrefix(w, "--contains=") || strings.HasPrefix(w, "--merged=") {
			continue
		}
		if gitBranchCombo(w) {
			sawList = sawList || strings.Contains(w, "l")
			continue
		}
		if strings.HasPrefix(w, "-") {
			return false
		}
		if sawList {
			continue
		}
		return false
	}
	return !needVal
}

func gitBranchCombo(w string) bool {
	if !strings.HasPrefix(w, "-") || strings.HasPrefix(w, "--") || len(w) < 2 {
		return false
	}
	for _, r := range w[1:] {
		switch r {
		case 'a', 'r', 'v', 'l':
		default:
			return false
		}
	}
	return true
}

func gitTagListOK(args []string) bool {
	if len(args) == 0 {
		return true
	}
	sawList := false
	for _, w := range args {
		switch {
		case w == "-l" || w == "--list" || strings.HasPrefix(w, "--list="):
			sawList = true
		case strings.HasPrefix(w, "-"):
			return false
		default:
			if !sawList {
				return false
			}
		}
	}
	return true
}

func gitConfigReadOK(args []string) bool {
	for _, w := range args {
		if w == "--list" || w == "-l" || w == "--get" || strings.HasPrefix(w, "--get=") {
			return true
		}
	}
	return false
}

func hasWord(args []string, want string) bool {
	for _, w := range args {
		if w == want {
			return true
		}
	}
	return false
}

func hasDashC(args []string) bool {
	for _, w := range args {
		if w == "-c" {
			return true
		}
		if strings.HasPrefix(w, "-c") && len(w) > 2 && unicode.IsDigit(rune(w[2])) {
			return true
		}
	}
	return false
}

func hasBadRedirect(s string) bool {
	t := strings.ReplaceAll(s, "2>/dev/null", "")
	t = strings.ReplaceAll(t, "2>&1", "")
	return strings.Contains(t, ">")
}

func hasBareAmpersand(s string) bool {
	t := strings.ReplaceAll(s, "&&", "")
	t = strings.ReplaceAll(t, "2>&1", "")
	t = strings.ReplaceAll(t, "&>", "")
	return strings.Contains(t, "&")
}

func hasSubshellAssignment(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '(' {
			continue
		}
		if i > 0 && s[i-1] == '$' {
			continue
		}
		end := matchParen(s, i)
		if end < 0 {
			return true
		}
		inner := s[i+1 : end]
		for _, seg := range SplitSegments(inner) {
			words := strings.Fields(seg)
			if len(words) > 0 && reAssign.MatchString(words[0]) {
				return true
			}
		}
		i = end
	}
	return false
}

func isIfCommand(cmd string) bool {
	cmd = strings.TrimSpace(cmd)
	return strings.HasPrefix(cmd, "if ") || strings.HasPrefix(cmd, "if\t")
}

func ifReadOnly(cmd string) bool {
	parts, ok := splitIf(cmd)
	if !ok {
		return false
	}
	for _, p := range parts {
		if !IsReadOnlyCommand(p) {
			return false
		}
	}
	return true
}

type shellWord struct {
	word       string
	start, end int
}

func tokenizeWords(s string) []shellWord {
	var out []shellWord
	var b strings.Builder
	start := -1
	var quote byte
	flush := func(end int) {
		if start < 0 {
			return
		}
		out = append(out, shellWord{word: b.String(), start: start, end: end})
		b.Reset()
		start = -1
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\'' || c == '"' {
			if start < 0 {
				start = i
			}
			quote = c
			b.WriteByte(c)
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == ';' {
			flush(i)
			continue
		}
		if start < 0 {
			start = i
		}
		b.WriteByte(c)
	}
	flush(len(s))
	return out
}

func splitIf(cmd string) ([]string, bool) {
	toks := tokenizeWords(cmd)
	var parts []string
	condStart, thenStart, elseStart := 0, 0, 0
	stage := 0
	for _, t := range toks {
		if stage == 4 {
			// Anything after fi is not part of the checked branches.
			return nil, false
		}
		switch t.word {
		case "if":
			if stage != 0 {
				return nil, false
			}
			stage = 1
			condStart = t.end
		case "then":
			if stage != 1 {
				return nil, false
			}
			parts = append(parts, strings.TrimSpace(cmd[condStart:t.start]))
			stage = 2
			thenStart = t.end
		case "else":
			if stage != 2 {
				return nil, false
			}
			parts = append(parts, strings.TrimSpace(cmd[thenStart:t.start]))
			stage = 3
			elseStart = t.end
		case "elif":
			return nil, false
		case "fi":
			switch stage {
			case 2:
				parts = append(parts, strings.TrimSpace(cmd[thenStart:t.start]))
			case 3:
				parts = append(parts, strings.TrimSpace(cmd[elseStart:t.start]))
			default:
				return nil, false
			}
			stage = 4
		}
	}
	if stage != 4 {
		return nil, false
	}
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			return nil, false
		}
	}
	return parts, true
}

func matchParen(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
