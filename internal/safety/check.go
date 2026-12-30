package safety

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	"xxd": true, "od": true, "hexdump": true, "nl": true, "tac": true, "rev": true, "fold": true, "column": true, "paste": true, "comm": true, "split": true, "csplit": true, "less": true, "more": true,
	"base64": true, "base32": true, "expr": true, "tput": true, "clear": true, "reset": true, "locale": true, "mktemp": true, "nproc": true, "sync": true, "code": true,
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
	// one plain command and for a chain with && only. Each command may end with
	// "| tail" and a line count, because the line runs with pipefail.
	Shown bool
	// Tail is the smallest such line count, or 0: only the end of the output was
	// seen.
	Tail int
	// Lists says that every such command only lists or builds tests.
	Lists bool
	// ToFile says that output goes to a file, where nobody sees it.
	ToFile bool
	// Known says that one of these commands is a test, a build, a type check or a
	// linter. Inline says that all of them get their code in the line itself, such
	// as node -e: nobody can run that again as a check of the project.
	Known, Inline bool
}

// IsCheck reports a command whose exit code says whether the project's code
// passed something.
func IsCheck(cmd string) bool {
	c := ReadCheck(cmd)
	return c.Runs && c.Shown
}

// ReadCheck reads a command the way bash does with pipefail on: run_shell and
// the last check start it like that. What it cannot read does not count as
// shown.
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
	// A shell that the command starts itself has no pipefail.
	p := &shellReader{s: strings.TrimSpace(cmd), plain: true, pipefail: depth == 0}
	p.read(0)
	c := Check{Shown: p.plain, Lists: true, Tail: p.tail, Inline: true}
	for i, one := range p.cmds {
		one.piped = p.tail > 0
		got, hides := one.check(depth, i == len(p.cmds)-1, len(p.cmds) == 1)
		c.Shown = c.Shown && !hides && (!got.Runs || got.Shown)
		c.ToFile = c.ToFile || one.toFile || got.ToFile
		if got.Runs {
			c.Runs = true
			c.Lists = c.Lists && got.Lists
			c.Known = c.Known || got.Known
			c.Inline = c.Inline && got.Inline
		}
	}
	c.Lists, c.Inline = c.Lists && c.Runs, c.Inline && c.Runs
	return c
}

// shellCommand is one command of a line, without its redirects.
type shellCommand struct {
	words []quotedWord
	// toFile: output goes to a file. here: the input is part of the line. piped:
	// a command of the line ends with "| tail", so pipefail must stay on.
	toFile, here, piped bool
	// pipes: its output goes to the next command.
	pipes bool
	// outs are the files that output goes to, and logs those that also get the
	// errors. Both are read only with shellReader.targets.
	outs, logs []string
	errs       bool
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
	// texts are the here-documents that were read.
	texts []docText
	// grouped: there is a subshell, a group or a keyword such as if.
	grouped bool
	// pipefail says that bash runs the line with it. tail is the smallest line
	// count of a "| tail".
	pipefail bool
	tail     int
	// targets says that somebody asks for shellCommand.outs and logs.
	targets bool
}

// reTail is the one pipe that hides nothing with pipefail on: tail reads all of
// its input and prints the end of it.
var reTail = regexp.MustCompile(`^\|[ \t]*tail[ \t]+(?:-n[ \t]+|-)([1-9][0-9]{0,8})[ \t]*(?:$|\n|&&)`)

// cutTail finds a reTail at the start of s. size is its length without what
// follows it.
func cutTail(s string) (lines, size int) {
	m := reTail.FindStringSubmatchIndex(s)
	if m == nil {
		return 0, 0
	}
	lines, _ = strconv.Atoi(s[m[2]:m[3]])
	return lines, m[3]
}

type hereDoc struct {
	end  string
	tabs bool
	// quoted: the shell takes the text as it is. cmd is the command that reads it.
	quoted bool
	cmd    int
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
	params := 0 // the unquoted ${...} that are still open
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
				if p.targets {
					cur.outs = append(cur.outs, w.text)
				}
			}
			return
		case input:
			return
		case here, hereTabs:
			p.docs = append(p.docs, hereDoc{w.text, kind == hereTabs, quotedEnd(w), len(p.cmds)})
			return
		}
		if len(cur.words) == 0 && !slices.Contains(w.quote, quoteLiteral) && !slices.Contains(w.quote, quoteDouble) {
			if opening[w.text] {
				p.plain, p.grouped = false, true
				return
			}
			if heads[w.text] {
				p.plain, p.grouped = false, true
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
		if cur.errs {
			cur.logs = cur.outs
		}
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
				case strings.HasPrefix(s[p.i:], "${"):
					p.plain = p.plain && plainParam(s[p.i:])
					put('$', quoteDouble)
					p.i++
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
		case next("${"):
			params++
			put('$', quoteNone)
			put('{', quoteNone)
			p.i += 2
		case params > 0 && c == '}':
			params--
			put(c, quoteNone)
			p.i++
		case params > 0 && strings.IndexByte(" \t\n<>&", c) >= 0:
			p.plain = false // bash goes on with the same word
			put(c, quoteNone)
			p.i++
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
			cur.errs = true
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
			if strings.HasPrefix(s[p.i:], ">&1") && p.i > 0 && s[p.i-1] == '2' {
				cur.errs = true // 2>&1
			}
			p.i++
			if c == '>' || p.i < len(s) && s[p.i] == '>' {
				skip = output
			}
			for p.i < len(s) && strings.IndexByte(">&|", s[p.i]) >= 0 {
				p.i++
			}
		case strings.IndexByte(";|&()\r\x00", c) >= 0:
			if c == '|' && p.pipefail && params == 0 {
				word()
				if lines, size := cutTail(s[p.i:]); lines > 0 {
					end()
					p.i += size
					if p.tail == 0 || lines < p.tail {
						p.tail = lines
					}
					break
				}
			}
			p.plain = false
			p.grouped = p.grouped || c == '(' || c == ')'
			word()
			cur.pipes = c == '|' && !strings.HasPrefix(s[p.i+1:], "|")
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

// plainParam reports a ${...} at the start of s, inside double quotes, that
// holds no quote. Bash can read such a quote as the start of a string of its
// own, so the outer one ends later than it looks. "${ x; }" runs a command.
func plainParam(s string) bool {
	if len(s) < 3 || strings.IndexByte(" \t\n|", s[2]) >= 0 {
		return false
	}
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '"', '\'', '\\':
			return false
		case '{':
			if s[i-1] == '$' {
				depth++
			}
		case '}':
			if depth--; depth == 0 {
				return true
			}
		}
	}
	return false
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
		t := docText{hereDoc: d, from: p.i}
		for p.i < len(p.s) {
			line, _, _ := strings.Cut(p.s[p.i:], "\n")
			p.i = min(len(p.s), p.i+len(line)+1)
			if d.tabs {
				line = strings.TrimLeft(line, "\t")
			}
			if line == d.end {
				t.closed = true
				break
			}
		}
		t.to = p.i
		p.texts = append(p.texts, t)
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

// keepsPipefail are the words of a set command that does not switch it off.
var keepsPipefail = regexp.MustCompile(`^(?:-[eux]*o?|pipefail|errexit|nounset|xtrace)$`)

// ignoring are flags that turn failures into a success, for any program.
var ignoring = regexp.MustCompile(`^(?:--exit-zero|--issues-exit-code=0|--issues-exit-code|--fail-never|-fn|--ignore-errors|-Dmaven\.test\.(?:failure|error)\.ignore(?:=true)?|--if-present(?:=true)?)$`)

// reMakeFlags is an assignment that make reads as flags.
var reMakeFlags = regexp.MustCompile(`^(?:GNU)?MAKEFLAGS\+?=(.*)$`)

// setsMakeFlags reports flags for make other than -j and -k: they can ignore
// failures or run nothing.
func setsMakeFlags(w quotedWord) bool {
	m := reMakeFlags.FindStringSubmatch(w.text)
	return m != nil && strings.Trim(m[1], " -jk0123456789") != ""
}

// ownFlags are commands that pass their flags to a program of the project.
var ownFlags = regexp.MustCompile(`^(?:uv run )?(?:\S*/)?(?:go run (?:-\S+ )*(?:\.\S*|\S+\.go)|cargo run (?:.* )?--|(?:(?:python[0-9.]*|node|bun|deno|ruby|php|perl|sh|bash) (?:run )?(?:-\S+ )*)?\S+\.(?:py|[cm]?[jt]sx?|rb|php|pl|sh)) `)

// tellVersion are programs that print their version for -v alone. For others,
// such as pytest and ctest, it means verbose.
var tellVersion = regexp.MustCompile(`^(?:node|npm|npx|pnpm|yarn|bun|bunx|deno|tsc|php|ruby|perl|python[0-9.]*|java|javac|gcc|g\+\+|cc|c\+\+|clang|clang\+\+|rustc|cargo|make|gmake|cmake|go|openssl|sqlite3)$`)

// npmKeeps are npm subcommands that change or show the package itself.
var npmKeeps = map[string]bool{
	"pkg": true, "version": true, "root": true, "prefix": true, "help": true, "prune": true, "dedupe": true, "ddp": true, "rebuild": true, "rb": true, "set": true, "get": true, "config": true, "link": true,
}

// asksOnly reports a command that prints a version or a help text, or that only
// tidies up.
func asksOnly(words []quotedWord) bool {
	name := filepath.Base(words[0].text)
	if len(words) == 2 {
		switch word := words[1].text; {
		case tellVersion.MatchString(name) && slices.Contains([]string{"-v", "-V", "-version"}, word),
			word == "version" && (name == "go" || name == "openssl"),
			(name == "npm" || name == "pnpm") && (word == "run" || word == "run-script"): // it lists the scripts
			return true
		}
	}
	if len(words) > 1 && (name == "npm" || name == "pnpm") && npmKeeps[words[1].text] || name == "go" && len(words) > 1 && words[1].text == "help" {
		return true
	}
	if name == "gofmt" || name == "goimports" || name == "gofumpt" {
		return slices.ContainsFunc(words, func(w quotedWord) bool { return w.text == "-w" })
	}
	return words[len(words)-1].text == "--version" || slices.ContainsFunc(words, func(w quotedWord) bool { return w.text == "--help" })
}

// programName is the name that a program is known by. A path outside the
// system folders is a script of the project, whatever its last part is.
func programName(word string) string {
	if strings.Contains(word, "/") && !systemBinDirs[filepath.Dir(word)] {
		return word
	}
	return filepath.Base(word)
}

// madeUp reports a command word that the shell puts together, so it can be any
// program. A variable in front of the last slash only names the folder.
func madeUp(w quotedWord) bool {
	if w.text == "[" || w.text == "[[" {
		return false
	}
	last := strings.LastIndexByte(w.text, '/')
	for i, q := range w.quote {
		c := w.text[i]
		if q == quoteNone && strings.IndexByte("{*?[", c) >= 0 && (c != '{' || i == 0 || w.text[i-1] != '$') || q != quoteLiteral && c == '$' && i > last {
			return true
		}
	}
	return reParamOp.MatchString(w.text)
}

var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true, "ash": true}

// check says what one command proves. hides means that a failure on this line
// may not reach the exit code, also when the command itself is no check.
func (c shellCommand) check(depth int, last, only bool) (got Check, hides bool) {
	words := c.words
	hides = slices.ContainsFunc(words, setsMakeFlags)
	for {
		for len(words) > 0 && reAssign.MatchString(words[0].text) {
			words = words[1:]
		}
		if len(words) == 0 {
			return Check{}, hides
		}
		if madeUp(words[0]) {
			return Check{Runs: true}, true
		}
		name := programName(words[0].text)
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
				return Check{}, hides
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
		case "taskset":
			if words = dropFlags(words[1:], ""); len(words) > 0 {
				words = words[1:] // the processors
			}
		case "flock":
			if words = dropFlags(words[1:], "wE"); len(words) > 0 {
				words = words[1:] // the lock file
			}
			if len(words) > 0 && (words[0].text == "-c" || words[0].text == "--command") {
				words = asScript(words[1:])
			}
		default:
			if name == "bun" && len(words) > 1 && words[1].text == "exec" {
				words = asScript(words[2:])
				continue
			}
			got, more := c.program(words, depth, only)
			return got, hides || more
		}
		if len(words) > 0 && words[0].text == "!" {
			hides = true
			words = words[1:]
		}
	}
}

// asScript is a shell that runs the text in words.
func asScript(words []quotedWord) []quotedWord {
	return append([]quotedWord{{text: "sh"}, {text: "-c"}}, words...)
}

// program is check for a command that starts no other one, except a shell.
func (c shellCommand) program(words []quotedWord, depth int, only bool) (got Check, hides bool) {
	name, base := programName(words[0].text), filepath.Base(words[0].text)
	line := joinWords(words)
	switch {
	case changing[name]:
		return Check{}, true
	case name == "set" || name == "shopt":
		for _, w := range words[1:] {
			if w.text == "noexec" || strings.HasPrefix(w.text, "-") && strings.Contains(w.text, "n") && !strings.HasPrefix(w.text, "--") {
				hides = true
			}
			if c.piped && (name == "shopt" || !keepsPipefail.MatchString(w.text)) {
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
	case shells[base]:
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
	var plain []string
	for _, w := range words {
		plain = append(plain, w.text)
	}
	if noCheck[name] || networkPrograms[name] || downloads(plain) || IsReadOnlyCommand(line) || setup.MatchString(line) || asksOnly(words) && !ownFlags.MatchString(line) {
		return Check{}, false
	}
	got = Check{Runs: true, Shown: true, Lists: listsOnly(base, words[1:])}
	got.Known, got.Inline = kindOf(words, c.here)
	for i, w := range words[1:] {
		got.Shown = got.Shown && !ignoring.MatchString(w.text)
		// A runner such as uv run or npx can start a shell too.
		if shells[filepath.Base(w.text)] {
			if script, given, ok := shellScript(words[i+2:]); given {
				inner := readCheck(script, depth+1)
				got.Shown = got.Shown && ok && inner.Runs && inner.Shown
				got.Known, got.Inline = inner.Known, inner.Inline
			}
		}
		if flag, script, given := strings.Cut(w.text, "="); (base == "npx" || base == "npm") && (flag == "-c" || flag == "--call") {
			if !given && i+2 < len(words) {
				script = words[i+2].text
			}
			inner := readCheck(script, depth+1)
			got.Shown, got.Known, got.Inline = got.Shown && inner.Shown, inner.Known, inner.Inline
		}
	}
	if base == "gofmt" || base == "goimports" || base == "gofumpt" {
		got.Shown = false // they print the bad files and succeed
	}
	if (base == "make" || base == "gmake") && (hasShortFlag(words[1:], "iqtE") || hasLongFlag(words[1:], "--ignore-errors", "--question", "--touch", "--eval")) {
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
			// Each of them takes one more word, also in the middle of a group.
			for range strings.Count(w, "o") + strings.Count(w, "O") {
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
			flag, value, _ := strings.Cut(w.text, "=")
			return value != "false" && slices.Contains(flags, flag)
		})
	}
	// starts reports the runner tool, also behind npx and the like, with the
	// word next right after it, or with any when that is empty.
	starts := func(tool, next string) bool {
		for i := range len(args) + 1 {
			word := name
			if i > 0 {
				word = filepath.Base(args[i-1].text)
			}
			word, _, _ = strings.Cut(word, "@") // the version
			if word == tool && (next == "" || i < len(args) && args[i].text == next) {
				return true
			}
		}
		return false
	}
	sub := ""
	if len(args) > 0 {
		sub = args[0].text
	}
	switch name {
	case "go":
		// What follows -args is for the tests.
		if i := slices.IndexFunc(args, func(w quotedWord) bool { return w.text == "-args" || w.text == "--args" }); i >= 0 {
			args = args[:i]
		}
		return sub == "test" && has("-c", "-list", "--list", "-n", "-test.list")
	case "cargo":
		return (sub == "test" || sub == "nextest" || sub == "t") && has("--no-run", "--list") || starts("nextest", "list")
	case "make", "gmake":
		return hasLongFlag(args, "--dry-run", "--just-print", "--recon") || hasShortFlag(args, "n")
	case "ctest":
		return has("-N", "--show-only")
	}
	if starts("playwright", "") && has("--list") || starts("vitest", "list") {
		return true
	}
	return has("--collect-only", "--collectonly", "--co", "--listTests", "--list-tests", "-DskipTests", "-Dmaven.test.skip")
}

// hasLongFlag also finds a flag that is cut short, which GNU programs accept.
func hasLongFlag(args []quotedWord, flags ...string) bool {
	return slices.ContainsFunc(args, func(w quotedWord) bool {
		name, _, _ := strings.Cut(w.text, "=")
		return len(name) > 2 && slices.ContainsFunc(flags, func(flag string) bool { return strings.HasPrefix(flag, name) })
	})
}

func hasShortFlag(args []quotedWord, letters string) bool {
	return slices.ContainsFunc(args, func(w quotedWord) bool {
		return len(w.text) > 1 && w.text[0] == '-' && w.text[1] != '-' && strings.Trim(w.text[1:], "abdeijkmnpqrstwBELRSW0123456789") == "" && strings.ContainsAny(w.text[1:], letters)
	})
}

// longValued are the long flags with a value of the programs that start another
// one. Without "=" the next word is the value.
var longValued = []string{
	"--kill-after", "--signal", "--adjustment", "--class", "--classdata", "--input", "--output", "--error", "--unset", "--chdir", "--user", "--group", "--host", "--prompt", "--role", "--type",
	"--close-from", "--server-num", "--server-args", "--auth-file", "--error-file",
}

// takesNext reports a flag whose value is the next word. valued are the letters
// of the short ones.
func takesNext(w, valued string) bool {
	if strings.HasPrefix(w, "--") {
		// GNU programs accept a flag that is cut short.
		return len(w) > 3 && slices.ContainsFunc(longValued, func(f string) bool { return strings.HasPrefix(f, w) })
	}
	return valued != "" && strings.IndexAny(w, valued) == len(w)-1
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
		if takesNext(w, valued) && len(words) > 0 {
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
		case strings.HasPrefix(w, "-") && takesNext(w, "uC"):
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
