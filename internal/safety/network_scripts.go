package safety

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// installHooks are the package.json scripts that an install runs by itself.
var installHooks = []string{
	"preinstall", "install", "postinstall", "prepublish", "preprepare", "prepare", "postprepare", "predependencies", "dependencies", "postdependencies", "pnpm:devPreinstall",
}

// runsWithNetwork says why a file can run code when a package manager reads it.
var runsWithNetwork = map[string]string{
	".npmrc":              "it can name other package servers and programs for the package manager to run",
	".yarnrc":             "it can name other package servers and programs for the package manager to run",
	".yarnrc.yml":         "it can name other package servers and programs for the package manager to run",
	"bunfig.toml":         "it can name other package servers and programs for the package manager to run",
	"pnpm-workspace.yaml": "it can name other package servers and programs for the package manager to run",
	"config.toml":         "it can name other package servers and programs for the package manager to run",
	"pip.conf":            "it can name other package servers",
	"uv.toml":             "it can name other package servers",
	".pnpmfile.cjs":       "the package manager runs it",
	"binding.gyp":         "an install builds it and runs its commands",
	"setup.py":            "an install runs it",
	"setup.cfg":           "an install builds the package with it, which runs code",
	"pyproject.toml":      "an install builds the package with it, which runs code",
	"build.rs":            "a build runs it",
	"gemfile":             "it is a program, and an install runs it",
	"podfile":             "it is a program, and an install runs it",
	"nuget.config":        "it can name other package servers",
	"poetry.toml":         "it can name other package servers",
	"pixi.toml":           "it can name other package servers and commands to run",
	"environment.yml":     "it can name other package servers, and the packages it names can run code when they are installed",
	"pipfile":             "the packages it names can run code when they are installed",
}

// buildFiles hold commands for a build tool and have no ending of code. More of
// them are in exactSensitiveNames.
var buildFiles = map[string]bool{
	"cmakelists.txt": true, "meson.build": true, "build.xml": true, "pom.xml": true, "rakefile": true, "taskfile.yaml": true, "taskfile.dist.yml": true, "taskfile.dist.yaml": true,
	"noxfile": true, "makefile.am": true, "makefile.in": true, "configure.ac": true, "configure.in": true, "sconstruct": true, "sconscript": true, "wscript": true,
	"build": true, "workspace": true, "jenkinsfile": true, "vagrantfile": true, "fastfile": true, "guardfile": true, "containerfile": true, "earthfile": true,
}

var codeEndings = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".js": true, ".mjs": true, ".cjs": true, ".jsx": true, ".ts": true, ".mts": true, ".cts": true, ".tsx": true,
	".py": true, ".rb": true, ".gemspec": true, ".pl": true, ".php": true, ".lua": true, ".go": true, ".rs": true, ".java": true, ".kt": true, ".kts": true, ".gradle": true,
	".c": true, ".cc": true, ".cpp": true, ".h": true, ".hpp": true, ".cs": true, ".swift": true, ".ex": true, ".exs": true, ".ps1": true, ".mk": true, ".cmake": true, ".gyp": true,
	".rake": true, ".just": true, ".ninja": true, ".bazel": true, ".bzl": true, ".sbt": true, ".csproj": true, ".targets": true,
	".fsproj": true, ".vbproj": true, ".props": true, ".nix": true, ".jl": true, ".r": true, ".hs": true, ".cabal": true, ".scala": true, ".sc": true, ".groovy": true, ".coffee": true,
	".cr": true, ".nim": true, ".nimble": true, ".zig": true, ".zon": true, ".m4": true, ".dockerfile": true, ".vue": true, ".svelte": true, ".clj": true, ".erl": true, ".ml": true,
}

// NetworkScripts says how a file can run code while cmd, a command with
// network, sees it, or "". dir is the folder of the command and rel the file,
// both relative to the project root; dir "" says that it is not known. text is
// the real content, so the answer can quote it: it is for the user only.
func NetworkScripts(cmd, dir, rel string, text []byte, executable bool) string {
	if why := fileScripts(cmd, rel, text, executable); why != "" {
		return why
	}
	if dir != "" {
		dir = path.Clean(filepath.ToSlash(dir))
	}
	if canRunNamed(cmd, dir, path.Clean(filepath.ToSlash(rel)), 0) {
		return "the command names it and can run it"
	}
	if spellsNamed(cmd, path.Clean(filepath.ToSlash(rel)), 0) {
		return "the command puts a file name together, which can be this one, and runs it"
	}
	return ""
}

func fileScripts(cmd, rel string, text []byte, executable bool) string {
	name := strings.ToLower(path.Base(filepath.ToSlash(rel)))
	switch name {
	case "package.json":
		return packageScripts(cmd, text)
	case "composer.json":
		var doc struct{ Scripts map[string]any }
		if json.Unmarshal(text, &doc) != nil || len(doc.Scripts) > 0 {
			return "an install runs its scripts"
		}
		return ""
	}
	if why := runsWithNetwork[name]; why != "" {
		return why
	}
	if strings.HasPrefix(name, "requirements") || strings.HasPrefix(name, "constraints") {
		return "the packages it names can run code when they are installed"
	}
	if buildFiles[name] {
		return "it is a build file, and a build runs its commands"
	}
	if codeEndings[path.Ext(name)] || executable || bytes.HasPrefix(text, []byte("#!")) {
		return "it is code that the command can run"
	}
	if class, _ := ClassifyWriteAt(string(filepath.Separator), string(filepath.Separator)+rel, nil); class != WriteSafe {
		return "it is a file that runs commands"
	}
	return ""
}

// packageScripts lists the scripts of a package.json that an install runs, those
// that cmd names or runs, and the packages whose install scripts it lets run.
func packageScripts(cmd string, text []byte) string {
	// A struct field would also take "Scripts", which no package manager reads.
	var doc map[string]json.RawMessage
	var scripts map[string]any
	err := json.Unmarshal(bytes.TrimPrefix(text, []byte("\xef\xbb\xbf")), &doc)
	if err == nil && len(doc["scripts"]) > 0 {
		err = json.Unmarshal(doc["scripts"], &scripts)
	}
	if err != nil {
		return "it cannot be read as JSON, so its install scripts are not known"
	}
	list := func(names []string) string {
		var out []string
		for i, name := range names {
			if i == maxShownScripts {
				out = append(out, fmt.Sprintf("and %d more", len(names)-i))
				break
			}
			out = append(out, cutText(name, maxShownName)+": "+cutText(scripts[name].(string), maxShownScript))
		}
		return strings.Join(out, "; ")
	}
	words := commandWords(cmd)
	run, any := managerScripts(cmd, 0)
	real := func(name string) bool {
		text, ok := scripts[name].(string)
		return ok && strings.TrimSpace(text) != ""
	}
	var hooks, named, other []string
	for _, name := range installHooks {
		if real(name) {
			hooks = append(hooks, name)
		}
	}
	for name := range scripts {
		if !real(name) || slices.Contains(installHooks, name) {
			continue
		}
		switch {
		case words[name] || words[strings.TrimPrefix(name, "pre")] || words[strings.TrimPrefix(name, "post")]:
			named = append(named, name)
		case any || slices.Contains(run, name):
			other = append(other, name)
		}
	}
	slices.Sort(named)
	slices.Sort(other)
	var out []string
	if len(hooks) > 0 {
		out = append(out, "install scripts, which an install runs: "+list(hooks))
	}
	if len(named) > 0 {
		out = append(out, "scripts that the command names: "+list(named))
	}
	if len(other) > 0 && any {
		out = append(out, "the command can run any script, also: "+list(other))
	} else if len(other) > 0 {
		out = append(out, "scripts that the command runs: "+list(other))
	}
	if names := allowedPackages(doc); len(names) > 0 {
		out = append(out, "it lets the install scripts of these packages run: "+strings.Join(names, ", "))
	}
	return strings.Join(out, ". ")
}

const (
	maxShownScript  = 300
	maxShownName    = 80
	maxShownScripts = 30
	maxShownAllowed = 10
)

func cutText(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + " ... (cut)"
	}
	return s
}

// allowedPackages names the dependencies whose install scripts a package.json
// switches on. Each package manager has its own field for that.
func allowedPackages(doc map[string]json.RawMessage) []string {
	var names []string
	// add takes a list of names, or an object with a value for each name.
	add := func(raw json.RawMessage, on func(json.RawMessage) bool) {
		var list []string
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &list) != nil && json.Unmarshal(raw, &object) == nil {
			for name, value := range object {
				if on(value) {
					list = append(list, name)
				}
			}
		}
		names = append(names, list...)
	}
	yes := func(raw json.RawMessage) bool { return string(raw) != "false" && string(raw) != "null" }
	var pnpm map[string]json.RawMessage
	_ = json.Unmarshal(doc["pnpm"], &pnpm) // pnpm ignores another type
	add(doc["allowScripts"], yes)
	add(doc["trustedDependencies"], yes)
	add(pnpm["onlyBuiltDependencies"], yes)
	add(pnpm["allowBuilds"], yes)
	add(doc["dependenciesMeta"], func(raw json.RawMessage) bool {
		var meta map[string]json.RawMessage
		return json.Unmarshal(raw, &meta) == nil && len(meta["built"]) > 0 && yes(meta["built"])
	})
	slices.Sort(names)
	names = slices.Compact(names)
	var out []string
	for i, name := range names {
		if i == maxShownAllowed {
			return append(out, fmt.Sprintf("and %d more", len(names)-i))
		}
		out = append(out, cutText(name, maxShownName))
	}
	return out
}

func commandWords(cmd string) map[string]bool {
	out := map[string]bool{}
	for _, c := range readCommands(cmd) {
		for _, w := range c.words {
			out[w.text] = true
			// "sh -c 'npm run x'" names x too.
			for _, f := range strings.FieldsFunc(w.text, func(r rune) bool { return strings.ContainsRune(" \t\n;&|()'\"`$", r) }) {
				out[strings.TrimPrefix(f, "--run=")] = true // node --run=x
			}
		}
	}
	return out
}

func readCommands(cmd string) []shellCommand {
	p := &shellReader{s: cmd}
	p.read(0)
	return p.cmds
}

var packageManagers = map[string]bool{
	"npm": true, "npm-cli.js": true, "pnpm": true, "pnpm.cjs": true, "yarn": true, "yarnpkg": true, "yarn.js": true, "bun": true,
}

// verbScripts are the scripts that the verbs of the package managers run, each
// with its pre and post. The scripts of an install are in installHooks.
var verbScripts = []struct{ verbs, scripts string }{
	{"test t tst install-test it install-ci-test cit clean-install-test sit", "test"},
	{"start", "start"},
	{"stop", "stop"},
	{"restart", "restart stop start"},
	{"version verison", "version"},
	{"pack", "pack"},
	{"publish stage", "publish publishOnly pack"},
	// Known, so that none of them is taken for the start of another verb.
	{"install i in ins inst insta instal isnt isnta isntal isntall add ci ic clean-install install-clean isntall-clean", ""},
}

const (
	runVerbs = "run run-script rum urn"
	// groupVerbs stand in front of another verb.
	groupVerbs = "workspace workspaces foreach recursive multi m pm"
)

// scriptsOfVerb is ok for a verb of the list. npm also takes the start of one.
func scriptsOfVerb(manager, verb string) (names []string, ok bool) {
	verb = reUpper.ReplaceAllStringFunc(verb, func(c string) string { return "-" + strings.ToLower(c) }) // npm knows installTest
	add := func(scripts string) {
		ok = true
		for _, name := range strings.Fields(scripts) {
			names = append(names, "pre"+name, name, "post"+name)
		}
	}
	for _, v := range verbScripts {
		if hasName(v.verbs, verb) {
			add(v.scripts)
			if verb == "publish" && strings.HasPrefix(manager, "yarn") {
				add("version") // it asks for a new one
			}
			return names, ok
		}
	}
	if strings.HasPrefix(manager, "npm") && len(verb) > 1 {
		for _, v := range verbScripts {
			if slices.ContainsFunc(strings.Fields(v.verbs), func(long string) bool { return strings.HasPrefix(long, verb) }) {
				add(v.scripts)
			}
		}
	}
	return names, ok
}

var reUpper = regexp.MustCompile(`[A-Z]`)

// managerScripts returns the scripts that the package managers in cmd run by
// their verbs. any says that the command cannot be read exactly, so that it can
// run every script.
func managerScripts(cmd string, depth int) (names []string, any bool) {
	raw, closed := quotedWords(cmd)
	if !closed || depth > 4 || slices.ContainsFunc(raw, quotedWord.dollarQuoted) {
		return nil, true
	}
	for _, c := range readCommands(cmd) {
		words := startedWords(c.words)
		if len(words) == 0 {
			continue
		}
		name := path.Base(words[0].text)
		if strings.Contains(name, "$") && words[0].expands() {
			return nil, true
		}
		if shells[name] || name == "eval" {
			script, given, ok := shellScript(words[1:])
			if c.here || !ok || name == "eval" && slices.ContainsFunc(words, quotedWord.expands) || given && strings.HasPrefix(script, "$") {
				return nil, true
			}
		}
		for i, w := range words {
			if strings.ContainsAny(w.text, " \t\n;|&") && mentionsManager(w.text) {
				more, all := managerScripts(w.text, depth+1)
				if all {
					return nil, true
				}
				names = append(names, more...)
			}
			manager := managerName(w.text)
			if manager == "" {
				continue
			}
			more, all, open := scriptsOfArgs(manager, words[i+1:])
			if all || open && (name == "xargs" || name == "parallel") {
				return nil, true
			}
			names = append(names, more...)
		}
	}
	return names, false
}

// dollarQuoted finds $'...', which can spell any word.
func (w quotedWord) dollarQuoted() bool {
	for i := 1; i < len(w.text); i++ {
		if w.text[i-1] == '$' && w.quote[i-1] == quoteNone && w.quote[i] != quoteNone {
			return true
		}
	}
	return false
}

// managerName reads npm, /usr/bin/npm and npm@10.
func managerName(word string) string {
	name, _, _ := strings.Cut(path.Base(word), "@")
	if packageManagers[name] {
		return name
	}
	return ""
}

func mentionsManager(text string) bool {
	return strings.Contains(text, "npm") || strings.Contains(text, "yarn") || strings.Contains(text, "bun")
}

// scriptsOfArgs reads the words after a package manager. open says that the verb
// or the name of the script is missing.
func scriptsOfArgs(manager string, args []quotedWord) (names []string, any, open bool) {
	flag := false // the word can be the value of the flag in front of it
	group, unknown, found := false, false, false
	for i, w := range args {
		if strings.HasPrefix(w.text, "-") {
			flag = !strings.Contains(w.text, "=")
			continue
		}
		value := flag
		flag = false
		if w.expands() {
			if !value {
				return nil, true, false
			}
			unknown = true
			continue
		}
		if hasName(runVerbs, w.text) {
			any, open = runsAnyScript(args[i+1:])
			return names, any, open
		}
		if hasName(groupVerbs, w.text) {
			group = true
			continue
		}
		scripts, ok := scriptsOfVerb(manager, w.text)
		names = append(names, scripts...)
		found = found || ok
		if !value && !group {
			return names, false, false
		}
	}
	return names, unknown && !found, !found
}

// runsAnyScript reads the words after "run". A plain name is found by
// commandWords; an expansion or a pattern can stand for every script.
func runsAnyScript(args []quotedWord) (any, open bool) {
	flag, named := false, false
	for _, w := range args {
		if w.text == "--" && named {
			break // the rest is for the script
		}
		// pnpm takes "/regular expression/", and bun a glob in quotes.
		if w.expands() || strings.Contains(w.text, "*") || !flag && strings.HasPrefix(w.text, "/") {
			return true, false
		}
		option := strings.HasPrefix(w.text, "-")
		named = named || !option && !flag
		flag = option && w.text != "--" && !strings.Contains(w.text, "=")
	}
	return false, !named
}

// startedWords leaves out assignments and programs that only start another one.
func startedWords(words []quotedWord) []quotedWord {
	for len(words) > 0 {
		if reAssign.MatchString(words[0].text) {
			words = words[1:]
			continue
		}
		switch path.Base(words[0].text) {
		case "env", "sudo", "doas", "time", "nohup", "command", "exec", "nice", "stdbuf":
			words = dropFlags(words[1:], "uCgn")
		case "timeout":
			words = dropFlags(words[1:], "ks")
			words = words[min(1, len(words)):] // the time
		default:
			return words
		}
	}
	return nil
}

// dataOnly are more programs like those of namedOnly: they read or copy what
// their words name. runFlags are their flags that name something to run.
var (
	dataOnly = map[string]bool{
		"grep": true, "egrep": true, "fgrep": true, "rg": true, "ls": true, "diff": true, "cmp": true, "less": true, "more": true, "du": true, "tree": true, "ln": true, "zip": true,
		"rsync": true, "scp": true, "basename": true, "dirname": true, "realpath": true, "readlink": true, "cd": true, "pushd": true, "export": true, "for": true, "case": true, "[[": true,
	}
	runFlags = map[string]string{
		"awk": "-f --file -i --include -E --exec", "sed": "-f --file", "rsync": "-e --rsh", "scp": "-S", "sort": "--compress-program", "rg": "--pre",
		"tar": "-I --use-compress-program -F --info-script --new-volume-script --to-command --checkpoint-action --rsh-command",
	}
	gitData = "add commit status diff log show push fetch pull restore checkout switch mv rm stash tag branch"

	reInput       = regexp.MustCompile(`<\s*("[^"]*"|'[^']*'|[^\s<>|;&()"']+)`)
	reInterpreter = regexp.MustCompile(`^(?:source|\.|eval|xargs|parallel|g?make|(?:python|node|perl|ruby|php|lua|deno|bun)[0-9.]*)$`)
)

func onlyData(words []quotedWord) bool {
	if len(words) == 0 {
		return true
	}
	name := path.Base(words[0].text)
	return namedOnly[name] || dataOnly[name] || name == "git" && hasName(gitData, packageVerb(words[1:]))
}

// runsInput reports a program that can run what an earlier one copied or printed.
func runsInput(words []quotedWord) bool {
	if len(words) == 0 || onlyData(words) {
		return false
	}
	name := path.Base(words[0].text)
	if shells[name] {
		_, given, ok := shellScript(words[1:])
		return !given || !ok
	}
	if len(words) > 1 && (words[1].text == "-c" || words[1].text == "-m" || words[1].text == "-e") {
		return false // its code is in the command, and the input is data
	}
	return reInterpreter.MatchString(name) || strings.Contains(words[0].text, "/") || words[0].expands()
}

// canRunNamed reports a command that names the file rel and can run it: the
// program does more than read or copy its files, or a later one can run the copy.
// dir "" says that the folder is not known.
func canRunNamed(cmd, dir, rel string, depth int) bool {
	if depth > 4 {
		return strings.Contains(cmd, path.Base(rel))
	}
	cmds := readCommands(cmd)
	for _, c := range cmds {
		for i, w := range c.words {
			if i == 0 && (w.text == "cd" || w.text == "pushd") || strings.HasPrefix(w.text, "-C") || w.text == "--cwd" || strings.HasPrefix(w.text, "--directory") || strings.HasPrefix(w.text, "--chdir") {
				dir = ""
			}
		}
	}
	input := false
	for _, m := range reInput.FindAllStringSubmatch(cmd, -1) {
		input = input || wordNames(strings.Trim(m[1], `"'`), dir, rel)
	}
	named := input
	for _, c := range cmds {
		words := startedWords(c.words)
		data := onlyData(words)
		if input && !data {
			return true
		}
		flags := ""
		if data && len(words) > 0 {
			flags = runFlags[path.Base(words[0].text)]
		}
		for i, w := range c.words {
			// Without a slash the shell looks for a program elsewhere. The text of
			// an interpreter is no shell command, so there it can be the file.
			if (i > 0 || depth > 0 || strings.Contains(w.text, "/") || reAssign.MatchString(w.text)) && wordNames(w.text, dir, rel) {
				if !data || i > 0 && hasRunFlag(flags, c.words[i-1].text, w.text) {
					return true
				}
				named = true
			}
			if !strings.ContainsAny(w.text, " \t\n;|&()<") {
				continue
			}
			if (!data || flags != "") && canRunNamed(w.text, dir, rel, depth+1) {
				return true
			}
			named = named || slices.ContainsFunc(strings.Fields(w.text), func(f string) bool { return wordNames(f, dir, rel) })
		}
		if runsInput(words) && (named || c.here && slices.ContainsFunc(strings.Fields(cmd), func(f string) bool { return wordNames(f, dir, rel) })) {
			return true
		}
	}
	return false
}

// spellsNamed reports a program or an interpreter whose file name the shell puts
// together from variables or a list in braces, when that can give rel.
func spellsNamed(cmd, rel string, depth int) bool {
	if depth > 4 {
		return true
	}
	named := false // an earlier command can have copied or printed it
	for _, c := range readCommands(cmd) {
		words := startedWords(c.words)
		if len(words) == 0 {
			continue
		}
		if onlyData(words) {
			named = named || slices.ContainsFunc(words[1:], func(w quotedWord) bool { return w.canSpell(rel, false) })
			continue
		}
		if named && runsInput(words) {
			return true
		}
		name := path.Base(words[0].text)
		runner := shells[name] || reInterpreter.MatchString(name)
		if words[0].canSpell(rel, false) {
			return true
		}
		script := true // the next word without a dash is the file it runs
		for _, w := range words[1:] {
			if runner && w.canSpell(rel, script) {
				return true
			}
			script = script && strings.HasPrefix(w.text, "-")
			if strings.ContainsAny(w.text, " \t\n;|&") && spellsNamed(w.text, rel, depth+1) {
				return true
			}
		}
	}
	return false
}

// canSpell reports a word with a variable or a list in braces that can stand for
// rel. One without any letter of its own can be everything, which counts with
// any only.
func (w quotedWord) canSpell(rel string, any bool) bool {
	var re strings.Builder
	open, fixed := false, false
	for i := 0; i < len(w.text); i++ {
		c, q := w.text[i], w.quote[i]
		rest := w.text[i+1:]
		switch {
		case c == '$' && q != quoteLiteral:
			open = true
			if n := strings.IndexByte(rest, '}'); n >= 0 && rest[0] == '{' {
				i += n + 1
			} else {
				i += len(rest) - len(strings.TrimLeft(rest, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ_0123456789"))
			}
			re.WriteString(".*")
		case c == '{' && q == quoteNone && strings.Contains(rest, "}"):
			open = true
			i += strings.IndexByte(rest, '}') + 1
			re.WriteString(".*")
		case c == '*' && q == quoteNone, c == '?' && q == quoteNone, c == '[' && q == quoteNone:
			re.WriteString(".*")
		default:
			fixed = fixed || c != '/' && c != '.'
			re.WriteString(regexp.QuoteMeta(w.text[i : i+1]))
		}
	}
	if !open || !fixed && !any || strings.Contains(w.text, "://") {
		return false
	}
	text := re.String()
	for strings.HasPrefix(text, `\./`) || strings.HasPrefix(text, `\.\./`) {
		text = text[strings.IndexByte(text, '/')+1:]
	}
	ok, err := regexp.MatchString("^(?:.*/)?"+text+"$", "/"+rel)
	return ok && err == nil
}

func hasRunFlag(flags, before, word string) bool {
	if !strings.HasPrefix(word, "-") {
		return strings.HasPrefix(before, "-") && hasName(flags, before)
	}
	flag, _, _ := strings.Cut(word, "=")
	return hasName(flags, flag) || !strings.HasPrefix(word, "--") && hasName(flags, word[:min(2, len(word))])
}

// wordNames reports a word that names the file rel, also as the value of an
// option or an assignment, or with a pattern.
func wordNames(word, dir, rel string) bool {
	if strings.Contains(word, "://") {
		return false
	}
	parts := append([]string{word}, strings.FieldsFunc(word, func(r rune) bool { return strings.ContainsRune("=:,{}", r) })...)
	if strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") && len(word) > 2 {
		parts = append(parts, word[2:]) // -frules.txt
	}
	return slices.ContainsFunc(parts, func(p string) bool {
		p = strings.TrimPrefix(p, "@")
		in := dir
		if at := strings.LastIndexAny(p, "$~"); at >= 0 {
			_, rest, ok := strings.Cut(p[at:], "/")
			if !ok {
				return false
			}
			p, in = rest, "" // the folder in front is not known
		}
		if p == "" {
			return false
		}
		if path.IsAbs(p) {
			return strings.HasSuffix(path.Clean(p), "/"+rel)
		}
		if in != "" {
			p = path.Join(in, p)
			ok, _ := path.Match(p, rel)
			return ok || p == rel
		}
		p = path.Clean(p)
		for strings.HasPrefix(p, "../") {
			p = p[3:]
		}
		// Compare as many folders as the word has.
		have := strings.Split(rel, "/")
		n := strings.Count(p, "/") + 1
		if n > len(have) {
			return false
		}
		end := strings.Join(have[len(have)-n:], "/")
		ok, _ := path.Match(p, end)
		return ok || p == end
	})
}
