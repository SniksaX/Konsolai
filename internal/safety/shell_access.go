package safety

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// This file sorts commands by what they need besides the project: the sandbox
// has no network, no other files and its own process list.

// hostCheckPrograms describe the machine itself. In the sandbox they would
// describe the sandbox.
var hostCheckPrograms = map[string]bool{
	"ps": true, "pgrep": true, "lsof": true, "ss": true, "ip": true, "hostname": true, "systemctl": true, "journalctl": true, "df": true,
	"pacman": true, "dpkg": true, "dpkg-query": true, "rpm": true, "apt": true, "flatpak": true, "snap": true,
}

// hostCheckFilters read what a check prints. None of them may name a file.
var hostCheckFilters = map[string]flagSpec{
	"grep": {short: "ivcnowxEFqsah", shortVal: "eABCm", long: "ignore-case invert-match count extended-regexp fixed-strings only-matching", maxArgs: 1},
	"head": {short: "q0123456789", shortVal: "nc", maxArgs: 0},
	"tail": {short: "q0123456789", shortVal: "nc", maxArgs: 0},
	"wc":   {short: "lwcm", maxArgs: 0},
	"sort": {short: "bdfghiMnRrVu", shortVal: "kt", maxArgs: 0},
	"uniq": {short: "cdiu", maxArgs: 0},
	"cut":  {short: "s", shortVal: "dfcb", maxArgs: 0},
	"tr":   {short: "dsc", maxArgs: 2},
}

// awk can read files and start programs, so only a plain print is a filter.
var reAwkPrint = regexp.MustCompile(`^(/[\w .:-]+/ ?|NR ?[=<>!]{1,2} ?\d+ ?)?\{ ?print[\w ,$":.-]*\}$`)

// HostCheck reports whether cmd only asks about the machine (ps, ss, systemctl
// status and similar). programs are the ones it starts.
func HostCheck(cmd string) (programs []string, ok bool) {
	if !IsReadOnlyCommand(cmd) || isIfCommand(cmd) {
		return nil, false
	}
	checks := 0
	for _, seg := range SplitSegments(cmd) {
		words, _ := quotedWords(seg)
		name := words[0].text
		if dir := filepath.Dir(name); dir == "/usr/bin" || dir == "/bin" {
			name = filepath.Base(name)
		}
		var args []string
		for _, w := range words {
			if w.expands() {
				return nil, false
			}
		}
		for _, w := range words[1:] {
			args = append(args, w.text)
		}
		programs = append(programs, name)
		if hostCheckPrograms[name] {
			if name == "ps" && showsEnvironment(args) {
				return nil, false
			}
			checks++
			continue
		}
		if name == "awk" {
			ok = len(args) == 1 && reAwkPrint.MatchString(args[0])
		} else if spec, known := hostCheckFilters[name]; known {
			_, ok = spec.parse(args)
		} else {
			ok = false
		}
		if !ok {
			return nil, false
		}
	}
	return programs, checks > 0
}

// processPrograms list or stop processes, or list ports.
var processPrograms = map[string]bool{"ps": true, "pgrep": true, "pkill": true, "kill": true, "killall": true, "ss": true, "lsof": true, "fuser": true}

// AsksForProcesses returns the first program of cmd that lists or stops processes,
// or "". A command that starts a program in the background can mean that one.
func AsksForProcesses(cmd string) string {
	cmd = withoutDocText(cmd)
	if reBackground.MatchString(cmd) {
		return ""
	}
	for _, seg := range SplitSegments(cmd) {
		if name := SegmentBinary(seg); processPrograms[name] {
			return name
		}
	}
	return ""
}

// expands reports a word that the shell changes or takes as a redirect.
func (w quotedWord) expands() bool {
	for i, q := range w.quote {
		if q == quoteNone && strings.IndexByte("<>$*?[{~", w.text[i]) >= 0 || q == quoteDouble && w.text[i] == '$' {
			return true
		}
	}
	return false
}

// showsEnvironment finds "ps auxe" and "ps -o environ", which print the
// variables of other processes.
func showsEnvironment(args []string) bool {
	for _, a := range args {
		if strings.Contains(a, "environ") || !strings.HasPrefix(a, "-") && strings.Contains(a, "e") && !strings.ContainsAny(a, "=,") {
			return true
		}
	}
	return false
}

// PlainGit splits a line that holds only git commands into their words. ok is
// false when the shell would do anything besides starting git: expand a word,
// redirect, or run something else.
func PlainGit(cmd string) (commands [][]string, ok bool) {
	var word strings.Builder
	var words []string
	inWord := false
	endWord := func() {
		if inWord {
			words = append(words, word.String())
		}
		word.Reset()
		inWord = false
	}
	endCommand := func() bool {
		endWord()
		if len(words) == 0 {
			return true
		}
		if words[0] != "git" || len(words) < 2 {
			return false
		}
		commands = append(commands, words[1:])
		words = nil
		return true
	}
	for i := 0; i < len(cmd); i++ {
		switch c := cmd[i]; {
		case c == ' ' || c == '\t':
			endWord()
		case c == '\n' || c == ';':
			if !endCommand() {
				return nil, false
			}
		case c == '&':
			if i+1 >= len(cmd) || cmd[i+1] != '&' || !endCommand() {
				return nil, false
			}
			i++
		case c == '\'':
			end := strings.IndexByte(cmd[i+1:], '\'')
			if end < 0 {
				return nil, false
			}
			word.WriteString(cmd[i+1 : i+1+end])
			inWord = true
			i += end + 1
		case c == '"':
			inWord = true
			for i++; ; i++ {
				if i >= len(cmd) || cmd[i] == '$' || cmd[i] == '`' {
					return nil, false
				}
				if cmd[i] == '"' {
					break
				}
				if cmd[i] == '\\' && i+1 < len(cmd) && strings.IndexByte("$`\"\\\n", cmd[i+1]) >= 0 {
					if i++; cmd[i] == '\n' {
						continue
					}
				}
				word.WriteByte(cmd[i])
			}
		case c == '\\':
			if i++; i >= len(cmd) {
				return nil, false
			}
			if cmd[i] != '\n' {
				word.WriteByte(cmd[i])
				inWord = true
			}
		case c == '#' && inWord, c == '~' && inWord, c == '!' && inWord, c == '=' && len(words) > 0:
			word.WriteByte(c)
		case strings.IndexByte("$`<>|()*?[]{}~#!=\r", c) >= 0:
			return nil, false
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	if !endCommand() {
		return nil, false
	}
	return commands, len(commands) > 0
}

// networkPrograms do nothing useful without a network.
var networkPrograms = map[string]bool{"curl": true, "wget": true, "ping": true, "dig": true, "nslookup": true}

// networkVerbs are the subcommands that download.
var networkVerbs = map[string]string{
	"npm": "install i ci add update view outdated audit create", "pnpm": "install i add update dlx create", "yarn": "install add upgrade create",
	"bun": "install i add update create", "pip": "install download", "pip3": "install download", "uv": "sync add pip lock",
	"poetry": "install add update", "go": "get install", "cargo": "add fetch install update", "bundle": "install update", "composer": "install require update",
}

// folderFlags are the flags in front of a subcommand that take the next word.
var folderFlags = map[string]string{
	"npm": "-w --workspace --prefix", "pnpm": "-C --dir -F --filter", "yarn": "--cwd", "bun": "--cwd", "go": "-C",
	"uv": "--directory --project", "poetry": "-C --directory -P --project",
}

// NeedsNetwork reports whether a program of cmd downloads. It only saves a
// failed try: the sandbox decides nothing on it.
func NeedsNetwork(cmd string) bool {
	cmd = withoutDocText(cmd)
	own := CallsOwnServer(cmd)
	for _, seg := range SplitSegments(cmd) {
		// The sandbox has a localhost of its own.
		if networkPrograms[SegmentBinary(seg)] && !(own && callsLocalhost(seg)) || downloads(strings.Fields(seg)) {
			return true
		}
	}
	return false
}

var (
	// reBackground finds the & that leaves a program running, not && or 2>&1.
	reBackground = regexp.MustCompile(`[^&<>]&(?:[\s)]|$)`)
	reLocalhost  = regexp.MustCompile(`^(?:https?://)?(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])(?:[:/?]|$)`)
)

// CallsOwnServer reports a command that starts a program in the background and
// calls localhost: it checks a server that it started itself.
func CallsOwnServer(cmd string) bool {
	cmd = withoutDocText(cmd)
	return reBackground.MatchString(cmd) && slices.ContainsFunc(SplitSegments(cmd), callsLocalhost)
}

// callsLocalhost reports curl or wget with an address on localhost and no other
// one, also after a word such as do or !.
func callsLocalhost(seg string) bool {
	words := strings.Fields(seg)
	at := slices.IndexFunc(words, func(w string) bool { return w == "curl" || w == "wget" })
	if at < 0 {
		return false
	}
	local := false
	for _, w := range words[at:] {
		w = strings.Trim(w, `"'`)
		if reLocalhost.MatchString(w) {
			local = true
		} else if strings.Contains(w, "://") {
			return false
		}
	}
	return local
}

// downloads reports a package manager with a subcommand that downloads. words
// are those of one command.
func downloads(words []string) bool {
	for len(words) > 0 && reAssign.MatchString(words[0]) {
		words = words[1:]
	}
	if len(words) == 0 {
		return false
	}
	name, args := filepath.Base(words[0]), words[1:]
	if name == "python" || name == "python3" {
		for i, w := range args {
			if w == "-m" && i+1 < len(args) && args[i+1] == "pip" {
				name, args = "pip", args[i+2:]
				break
			}
		}
	}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if hasName(folderFlags[name], args[0]) && len(args) > 1 {
			args = args[1:]
		}
		args = args[1:]
	}
	if len(args) == 0 {
		return name == "yarn"
	}
	return hasName(networkVerbs[name], strings.ToLower(args[0]))
}

// hostPrograms work through a service or a key of the user.
var hostPrograms = map[string]bool{
	"docker": true, "docker-compose": true, "podman": true, "kubectl": true, "gh": true, "ssh": true, "scp": true, "sftp": true, "systemctl": true,
}

// NeedsHost returns the program of cmd that needs the user's services or keys,
// or "".
func NeedsHost(cmd string) string {
	for _, seg := range SplitSegments(withoutDocText(cmd)) {
		if name := SegmentBinary(seg); hostPrograms[name] {
			return name
		}
	}
	return ""
}

// boxFolders are the places outside the project that the sandbox shows, or
// replaces by its own.
var boxFolders = []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/opt", "/nix", "/etc", "/proc", "/sys", "/dev", "/tmp"}

// OutsidePath returns the first path in cmd that lies outside the project and
// that the sandbox does not show, or "". A word that only looks like a path,
// such as a pattern, does not count, and neither does the text of a
// here-document that is plain data.
func (g *Guard) OutsidePath(cmd, dir string) string {
	if g == nil {
		return ""
	}
	for _, seg := range SplitSegments(withoutDocText(cmd)) {
		words, ok := quotedWords(seg)
		if !ok {
			continue
		}
		for _, w := range words {
			w = trimWord(optionValue(w))
			if w.text == "" || strings.Contains(w.text, "://") || !strings.Contains(w.text, "/") && !w.starts('~') && w.text != ".." {
				continue
			}
			paths, _ := g.expandPath(w, dir)
			for _, p := range paths {
				if !containsPath(g.Root(), p) && !inBoxFolder(p) && onDisk(p) {
					return p
				}
			}
		}
	}
	return ""
}

// trimWord drops a redirect or an assignment in front of a path.
func trimWord(w quotedWord) quotedWord {
	i := 0
	for i < len(w.text) && w.quote[i] == quoteNone && strings.IndexByte("0123456789&<>", w.text[i]) >= 0 {
		i++
	}
	if i > 0 && strings.IndexByte("<>", w.text[i-1]) < 0 {
		i = 0
	}
	if rest := peelAssign(w.text[i:]); len(rest) < len(w.text)-i {
		i = len(w.text) - len(rest)
	}
	return quotedWord{text: w.text[i:], quote: w.quote[i:]}
}

func inBoxFolder(p string) bool {
	for _, dir := range boxFolders {
		if containsPath(dir, p) {
			return true
		}
	}
	return p == "/"
}

func onDisk(p string) bool {
	if _, err := os.Lstat(p); err == nil {
		return true
	}
	parent := filepath.Dir(p)
	_, err := os.Lstat(parent)
	return err == nil && parent != "/"
}
