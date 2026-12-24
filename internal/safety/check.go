package safety

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// noCheck are programs that move, print or fetch files. Their success says
// nothing about the project's code.
var noCheck = map[string]bool{
	"mkdir": true, "rmdir": true, "touch": true, "cp": true, "mv": true, "rm": true, "ln": true, "chmod": true, "chown": true, "install": true,
	"truncate": true, "dd": true, "patch": true, "rsync": true, "sed": true, "awk": true, "tee": true, "echo": true, "printf": true,
	"cat": true, "head": true, "tail": true, "sort": true, "uniq": true, "tr": true, "cut": true, "wc": true, "grep": true, "rg": true, "jq": true, "xargs": true,
	"ls": true, "find": true, "tar": true, "unzip": true, "zip": true, "gzip": true, "gunzip": true, "git": true, "curl": true, "wget": true,
	"sleep": true, "true": true, "false": true, ":": true, "export": true, "set": true, "source": true, ".": true, "cd": true, "pwd": true, "kill": true, "wait": true,
	"unset": true, "shopt": true, "alias": true, "trap": true, "enable": true, "hash": true, "umask": true, "ulimit": true, "read": true,
	"for": true, "case": true, "select": true, "function": true, "fi": true, "done": true, "esac": true, "}": true,
	"test": true, "[": true, "[[": true, "date": true, "seq": true, "env": true, "printenv": true, "which": true, "type": true,
	"docker": true, "docker-compose": true, "podman": true, "kubectl": true, "gh": true, "ssh": true, "scp": true, "sftp": true, "systemctl": true,
}

// setup matches commands that only prepare an empty environment or project.
var setup = regexp.MustCompile(`^\s*(?:\w+=\S*\s+)*(?:\S*/)?(?:python[0-9.]*\s+-m\s+(?:venv|virtualenv)|virtualenv|uv\s+(?:venv|init)|(?:npm|pnpm|yarn|bun|cargo|poetry)\s+init|go\s+mod\s+init)(?:\s|$)`)

// WritesGit reports a git command that can change the repository.
func WritesGit(cmd string) bool {
	for _, seg := range SplitSegments(cmd) {
		if SegmentBinary(seg) == "git" && !IsReadOnlyCommand(seg) {
			return true
		}
	}
	return false
}

// Check says what the exit code of a command can prove.
type Check struct {
	// Runs says that the command runs something that can fail on the project's
	// code: tests, a build, a linter, a script. Looks, edits, git and downloads
	// are none, and neither is the start of an empty environment.
	Runs bool
	// Shown says that such a failure must reach the exit code. That holds for
	// one plain command and for a chain with && only.
	Shown bool
	// Lists says that every such command only lists or builds tests.
	Lists bool
	// ToFile says that output goes to a file, where nobody sees it.
	ToFile bool
}

// IsCheck reports a command whose exit code says whether the project's code
// passed something.
func IsCheck(cmd string) bool {
	c := ReadCheck(cmd)
	return c.Runs && c.Shown
}

// ReadCheck reads a command the way bash does. What it cannot read does not
// count as shown.
func ReadCheck(cmd string) Check {
	if IsReadOnlyCommand(cmd) {
		return Check{}
	}
	return readCheck(cmd, 0)
}

func readCheck(cmd string, depth int) Check {
	if depth > 4 {
		return Check{Runs: true}
	}
	p := &shellReader{s: strings.TrimSpace(cmd), plain: true}
	p.read(0)
	c := Check{Shown: p.plain, Lists: true}
	for i, one := range p.cmds {
		got, hides := one.check(depth, i == len(p.cmds)-1, len(p.cmds) == 1)
		c.Shown = c.Shown && !hides && (!got.Runs || got.Shown)
		c.ToFile = c.ToFile || one.toFile || got.ToFile
		if got.Runs {
			c.Runs = true
			c.Lists = c.Lists && got.Lists
		}
	}
	c.Lists = c.Lists && c.Runs
	return c
}

// shellCommand is one command of a line, without its redirects.
type shellCommand struct {
	words []quotedWord
	// toFile: output goes to a file. here: the input is part of the line.
	toFile, here bool
}

// shellReader splits a line into commands. plain turns false at anything that
// can keep a failure from the exit code: every operator but &&, a subshell, a
// group, a substitution, a keyword such as if or !.
type shellReader struct {
	s     string
	i     int
	plain bool
	cmds  []shellCommand
	// docs are the ends of here-documents whose text starts on the next line.
	docs []hereDoc
}

type hereDoc struct {
	end  string
	tabs bool
}

// opening are keywords in front of a command, and heads those in front of
// something that is none.
var (
	opening = map[string]bool{"!": true, "if": true, "then": true, "elif": true, "else": true, "while": true, "until": true, "do": true, "{": true, "coproc": true}
	heads   = map[string]bool{"for": true, "case": true, "select": true, "function": true, "fi": true, "done": true, "esac": true, "}": true}
)

// read goes on to the end of the line, or to the closing byte of a
// substitution, and leaves i behind it.
func (p *shellReader) read(closing byte) {
	var cur shellCommand
	var text strings.Builder
	var quote []quoteKind
	open := false
	// skip says what the next word is: the target of a redirect.
	const (
		argument = iota
		input
		output
		here
		hereTabs
	)
	skip := argument
	chained := false // the last operator was &&
	put := func(c byte, q quoteKind) {
		text.WriteByte(c)
		quote = append(quote, q)
		open = true
	}
	word := func() {
		if !open {
			return
		}
		w := quotedWord{text: text.String(), quote: quote}
		text.Reset()
		quote, open = nil, false
		kind := skip
		skip = argument
		switch kind {
		case output:
			if strings.Trim(w.text, "0123456789-") != "" && w.text != "/dev/stdout" && w.text != "/dev/stderr" {
				cur.toFile = true
			}
			return
		case input:
			return
		case here, hereTabs:
			p.docs = append(p.docs, hereDoc{w.text, kind == hereTabs})
			return
		}
		if len(cur.words) == 0 && !slices.Contains(w.quote, quoteLiteral) && !slices.Contains(w.quote, quoteDouble) {
			if opening[w.text] {
				p.plain = false
				return
			}
			if heads[w.text] {
				p.plain = false
			}
		}
		if w.text == "{" && len(cur.words) > 0 && cur.words[0].text == "function" {
			cur.words = nil // the body follows
			return
		}
		cur.words = append(cur.words, w)
		chained = false
	}
	end := func() {
		word()
		if len(cur.words) > 0 {
			p.cmds = append(p.cmds, cur)
		}
		cur = shellCommand{}
		skip = argument
	}
	// inner reads a substitution. It is no plain command, whatever is in it.
	inner := func(closing byte) {
		p.plain = false
		p.read(closing)
		put('$', quoteDouble)
	}
	s := p.s
	for p.i < len(s) {
		c := s[p.i]
		next := func(t string) bool { return strings.HasPrefix(s[p.i:], t) }
		switch {
		case closing != 0 && c == closing:
			end()
			p.i++
			return
		case next("\\\n"):
			p.i += 2
		case c == '\\':
			if p.i+1 < len(s) {
				put(s[p.i+1], quoteLiteral)
			} else {
				p.plain = false
			}
			p.i += 2
		case c == '\'':
			n := strings.IndexByte(s[p.i+1:], '\'')
			if n < 0 {
				p.plain = false
				p.i = len(s)
				break
			}
			open = true
			for _, b := range []byte(s[p.i+1 : p.i+1+n]) {
				put(b, quoteLiteral)
			}
			p.i += n + 2
		case c == '"':
			open = true
			p.i++
			for {
				if p.i >= len(s) {
					p.plain = false
					break
				}
				if s[p.i] == '"' {
					p.i++
					break
				}
				switch {
				case strings.HasPrefix(s[p.i:], "\\\n"):
					p.i += 2
				case s[p.i] == '\\' && p.i+1 < len(s) && strings.IndexByte("$`\"\\", s[p.i+1]) >= 0:
					put(s[p.i+1], quoteLiteral)
					p.i += 2
				case strings.HasPrefix(s[p.i:], "$(("):
					p.arithmetic()
					put('1', quoteDouble)
				case strings.HasPrefix(s[p.i:], "$("):
					p.i += 2
					inner(')')
				case s[p.i] == '`':
					p.i++
					inner('`')
				default:
					put(s[p.i], quoteDouble)
					p.i++
				}
			}
		case next("$'"), next(`$"`):
			p.plain = false // it can spell any word
			p.i++
		case next("$(("):
			p.arithmetic()
			put('1', quoteDouble)
		case next("$("):
			p.i += 2
			inner(')')
		case next("<("), next(">("):
			p.i += 2
			inner(')')
		case c == '`':
			p.i++
			inner('`')
		case c == '#' && !open:
			for p.i < len(s) && s[p.i] != '\n' {
				p.i++
			}
		case c == ' ' || c == '\t':
			word()
			p.i++
		case c == '\n':
			word()
			more := len(cur.words) > 0
			end()
			p.i++
			p.skipDocs()
			// A line break after && goes on with the chain.
			if (more || !chained) && len(p.cmds) > 0 && strings.TrimSpace(s[p.i:]) != "" {
				p.plain = false
			}
		case next("&&"):
			end()
			p.i += 2
			chained = true
		case next("&>"):
			word()
			skip = output
			p.i += 2
			if p.i < len(s) && s[p.i] == '>' {
				p.i++
			}
		case next("<<<"):
			word()
			cur.here, skip = true, input
			p.i += 3
		case next("<<-"):
			word()
			cur.here, skip = true, hereTabs
			p.i += 3
		case next("<<"):
			word()
			cur.here, skip = true, here
			p.i += 2
		case c == '>' || c == '<':
			if t := text.String(); strings.Trim(t, "0123456789") == "" {
				text.Reset() // the number of a stream
				quote, open = nil, false
			}
			word()
			skip = input
			p.i++
			if c == '>' || p.i < len(s) && s[p.i] == '>' {
				skip = output
			}
			for p.i < len(s) && strings.IndexByte(">&|", s[p.i]) >= 0 {
				p.i++
			}
		case strings.IndexByte(";|&()\r\x00", c) >= 0:
			p.plain = false
			end()
			p.i++
		default:
			put(c, quoteNone)
			p.i++
		}
	}
	end()
	if closing != 0 {
		p.plain = false
	}
}

// arithmetic leaves $((...)), which runs no command. One that holds a
// substitution is not read.
func (p *shellReader) arithmetic() {
	n := strings.Index(p.s[p.i:], "))")
	if n < 0 {
		p.plain = false
		p.i = len(p.s)
		return
	}
	if text := p.s[p.i+3 : p.i+n]; strings.ContainsAny(text, "`") || strings.Contains(text, "$(") {
		p.plain = false
	}
	p.i += n + 2
}

// skipDocs leaves the texts of here-documents.
func (p *shellReader) skipDocs() {
	for _, d := range p.docs {
		for p.i < len(p.s) {
			line, _, _ := strings.Cut(p.s[p.i:], "\n")
			p.i = min(len(p.s), p.i+len(line)+1)
			if d.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				break
			}
		}
	}
	p.docs = nil
}

// hiding are programs that start another one and do not pass on its failure.
var hiding = map[string]bool{
	"xargs": true, "parallel": true, "setsid": true, "eval": true, "script": true, "watch": true, "tmux": true, "screen": true,
	"entr": true, "strace": true, "daemonize": true, "start-stop-daemon": true, "systemd-run": true, "expect": true, "unbuffer": true,
}

// changing are builtins that change how the rest of the line runs or ends.
var changing = map[string]bool{
	"trap": true, "alias": true, "unalias": true, "enable": true, "hash": true, "return": true, "break": true, "continue": true, "kill": true, "function": true,
}

// ignoring are flags that turn failures into a success, for any program.
var ignoring = regexp.MustCompile(`^(?:--exit-zero|--issues-exit-code=0|--issues-exit-code|--fail-never|-fn|--ignore-errors|-Dmaven\.test\.(?:failure|error)\.ignore(?:=true)?|--if-present)$`)

var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "ash": true}

// check says what one command proves. hides means that a failure on this line
// may not reach the exit code, also when the command itself is no check.
func (c shellCommand) check(depth int, last, only bool) (got Check, hides bool) {
	words := c.words
	for {
		for len(words) > 0 && reAssign.MatchString(words[0].text) {
			words = words[1:]
		}
		if len(words) == 0 {
			return Check{}, false
		}
		name := filepath.Base(words[0].text)
		if hiding[name] {
			got, _ := shellCommand{words: dropFlags(words[1:], "")}.check(depth+1, true, true)
			return got, true
		}
		var ok bool
		switch name {
		case "time", "nohup":
			words = dropFlags(words[1:], "")
		case "command", "builtin":
			if len(words) > 1 && strings.HasPrefix(words[1].text, "-") && strings.ContainsAny(words[1].text, "vV") {
				return Check{}, false
			}
			words = dropFlags(words[1:], "")
		case "exec":
			words = dropFlags(words[1:], "a")
			hides = hides || !last // nothing after it runs
		case "env":
			words, ok = envCommand(words[1:])
			hides = hides || !ok
		case "nice", "ionice", "stdbuf", "sudo", "doas":
			words = dropFlags(words[1:], "nicoeugCpT")
		case "xvfb-run":
			words = dropFlags(words[1:], "nsef")
		case "timeout":
			if words = dropFlags(words[1:], "ks"); len(words) > 0 {
				words = words[1:] // the time
			}
		default:
			got, more := c.program(words, depth, only)
			return got, hides || more
		}
		if len(words) > 0 && words[0].text == "!" {
			hides = true
			words = words[1:]
		}
	}
}

// program is check for a command that starts no other one, except a shell.
func (c shellCommand) program(words []quotedWord, depth int, only bool) (got Check, hides bool) {
	name := filepath.Base(words[0].text)
	line := joinWords(words)
	switch {
	case changing[name]:
		return Check{}, true
	case name == "set":
		for _, w := range words[1:] {
			if w.text == "noexec" || strings.HasPrefix(w.text, "-") && strings.Contains(w.text, "n") && !strings.HasPrefix(w.text, "--") {
				hides = true
			}
		}
		return Check{}, hides
	case name == "exit":
		if len(words) < 2 || strings.Trim(words[1].text, "0") == "" {
			return Check{}, true
		}
		return Check{Runs: only, Shown: only}, !only
	case name == "find":
		for i, w := range words {
			if (w.text == "-exec" || w.text == "-execdir" || w.text == "-ok") && i+1 < len(words) {
				got, _ := shellCommand{words: words[i+1:]}.check(depth+1, true, true)
				return got, true // find itself succeeds
			}
		}
		return Check{}, false
	case shells[name]:
		script, given, ok := shellScript(words[1:])
		switch {
		case !ok:
			return Check{Runs: true}, true
		case given:
			return readCheck(script, depth+1), false
		case c.here:
			return Check{Runs: true}, true // its commands are in the text
		}
	}
	if noCheck[name] || IsReadOnlyCommand(line) || NeedsNetwork(line) || setup.MatchString(line) {
		return Check{}, false
	}
	got = Check{Runs: true, Shown: true, Lists: listsOnly(name, words[1:])}
	for i, w := range words[1:] {
		got.Shown = got.Shown && !ignoring.MatchString(w.text)
		// A runner such as uv run or npx can start a shell too.
		if shells[filepath.Base(w.text)] {
			if script, given, ok := shellScript(words[i+2:]); given {
				inner := readCheck(script, depth+1)
				got.Shown = got.Shown && ok && inner.Runs && inner.Shown
			}
		}
		if (name == "npx" || name == "npm") && (w.text == "-c" || w.text == "--call") && i+2 < len(words) {
			got.Shown = got.Shown && readCheck(words[i+2].text, depth+1).Shown
		}
	}
	if (name == "make" || name == "gmake") && hasShortFlag(words[1:], "iqt") {
		got.Shown = false
	}
	return got, false
}

// shellScript finds the text after -c. ok is false when it cannot be read or
// would not run.
func shellScript(args []quotedWord) (script string, given, ok bool) {
	command, noexec := false, false
	for len(args) > 0 && len(args[0].text) > 1 && (args[0].text[0] == '-' || args[0].text[0] == '+') {
		w := args[0].text
		args = args[1:]
		switch {
		case w == "--":
		case w == "--rcfile" || w == "--init-file":
			args = args[min(1, len(args)):]
			continue
		case strings.HasPrefix(w, "--"):
			continue
		default:
			command = command || strings.Contains(w, "c")
			noexec = noexec || strings.Contains(w, "n")
			if last := w[len(w)-1]; last == 'o' || last == 'O' {
				if len(args) > 0 && args[0].text == "noexec" {
					noexec = true
				}
				args = args[min(1, len(args)):]
			}
			continue
		}
		break
	}
	if !command {
		return "", false, true // a file, which the user sees when it changed
	}
	if noexec || len(args) == 0 {
		return "", true, false
	}
	for i, q := range args[0].quote {
		if q != quoteLiteral && strings.IndexByte("$`", args[0].text[i]) >= 0 {
			return "", true, false // the outer shell can put anything there
		}
	}
	return args[0].text, true, true
}

// listsOnly reports a test runner that is told to run no test.
func listsOnly(name string, args []quotedWord) bool {
	has := func(flags ...string) bool {
		return slices.ContainsFunc(args, func(w quotedWord) bool {
			flag, _, _ := strings.Cut(w.text, "=")
			return slices.Contains(flags, flag)
		})
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0].text
	}
	switch name {
	case "go":
		return sub == "test" && has("-c", "-list", "--list", "-n", "-test.list")
	case "cargo":
		return (sub == "test" || sub == "nextest" || sub == "t") && has("--no-run", "--list", "list")
	case "make", "gmake":
		return has("--dry-run", "--just-print", "--recon") || hasShortFlag(args, "n")
	case "ctest":
		return has("-N", "--show-only")
	}
	return has("--collect-only", "--collectonly", "--co", "--listTests", "--list-tests", "-DskipTests", "-Dmaven.test.skip")
}

func hasShortFlag(args []quotedWord, letters string) bool {
	return slices.ContainsFunc(args, func(w quotedWord) bool {
		return len(w.text) > 1 && w.text[0] == '-' && w.text[1] != '-' && strings.Trim(w.text[1:], "abdeijkmnpqrstwBLRSW0123456789") == "" && strings.ContainsAny(w.text[1:], letters)
	})
}

// dropFlags drops leading flags. The letters in valued take the next word when
// nothing follows them.
func dropFlags(words []quotedWord, valued string) []quotedWord {
	for len(words) > 0 && strings.HasPrefix(words[0].text, "-") && len(words[0].text) > 1 {
		w := words[0].text
		words = words[1:]
		if w == "--" {
			break
		}
		if len(w) == 2 && strings.IndexByte(valued, w[1]) >= 0 && len(words) > 0 {
			words = words[1:]
		}
	}
	return words
}

// envCommand is dropFlags for env. ok is false when -S hides the command.
func envCommand(words []quotedWord) (rest []quotedWord, ok bool) {
	for len(words) > 0 {
		w := words[0].text
		switch {
		case strings.HasPrefix(w, "-S"), strings.HasPrefix(w, "--split-string"), strings.HasPrefix(w, "-") && strings.HasSuffix(w, "S"):
			return words[1:], false
		case w == "-u" || w == "-C":
			words = words[min(2, len(words)):]
		case strings.HasPrefix(w, "-"), reAssign.MatchString(w):
			words = words[1:]
		default:
			return words, true
		}
	}
	return nil, true
}

// joinWords writes words so that a shell reads the same ones.
func joinWords(words []quotedWord) string {
	var out []string
	for _, w := range words {
		text := w.text
		if text == "" || strings.ContainsAny(text, " \t\n;&|<>()'\"\\#") || slices.Contains(w.quote, quoteLiteral) && strings.ContainsAny(text, "$`*?[{~!") {
			text = "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
		}
		out = append(out, text)
	}
	return strings.Join(out, " ")
}
