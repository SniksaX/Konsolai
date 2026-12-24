package safety

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
)

// Install is one plain command of a package manager.
type Install struct {
	// Folders are the names of the folders it fills, and Locks those of its lock
	// files.
	Folders, Locks []string
	// Again is the command that installs what the lock file lists, or "" for a
	// package manager without one. A flag of the first command that it cannot do
	// without is in it.
	Again string
}

// installer says what is plain for a package manager. Everything else, also a
// flag that is not listed, makes the command more than one plain install.
type installer struct {
	verbs, locks string
	// again is the command that installs what the lock file lists.
	again string
	// flags stand alone, or with =true or =false. values take a value.
	flags, values string
	// urls says that its lock file shows a package that comes from an address, so
	// that the command may name one.
	urls bool
}

const (
	nodeFlags = "-D -S -E -O -B -P --save --save-dev --save-prod --save-exact --save-optional --save-peer --save-bundle --no-save --dev --exact --optional --peer --prod --production --no-optional " +
		"--audit --no-audit --fund --no-fund --progress --no-progress --silent -s --quiet -q --verbose --color --no-color --no-update-notifier " +
		"--legacy-peer-deps --strict-peer-deps --force -f --prefer-offline --prefer-online --prefer-dedupe --package-lock --no-package-lock --ignore-scripts --foreground-scripts " +
		"--frozen-lockfile --no-frozen-lockfile --pure-lockfile --immutable --non-interactive --ignore-engines --engine-strict --yes -y"
	nodeValues   = "--registry --loglevel --reporter --omit --include --only"
	pythonFlags  = "-U --upgrade --no-cache-dir --no-deps --pre -q --quiet -v --verbose -y --yes --no-input --no-color --disable-pip-version-check --require-hashes --only-binary --prefer-binary"
	pythonValues = "-r --requirement -c --constraint -i --index-url --extra-index-url"
	projectFlags = "--dev --no-dev --frozen --locked --all-extras --all-groups --no-interaction -n --no-ansi --no-root --quiet -q --verbose -v --upgrade -U"
	// againFlags keep the scripts of packages from running, or let npm accept
	// versions that it refuses without them.
	againFlags  = "--ignore-scripts --no-scripts --legacy-peer-deps --force -f"
	projectArgs = "--group -G --extra -E --with --without --only --index-url --extra-index-url"
)

var installers = map[string]installer{
	"npm": {verbs: "install i add ci clean-install uninstall un remove rm update up upgrade dedupe prune", locks: "package-lock.json npm-shrinkwrap.json", again: "npm install",
		flags: nodeFlags, values: nodeValues + " -w --workspace", urls: true},
	"pnpm":     {verbs: "install i add uninstall un remove rm update up upgrade dedupe prune", locks: "pnpm-lock.yaml", again: "pnpm install", flags: nodeFlags, values: nodeValues},
	"yarn":     {verbs: "install add remove upgrade up", locks: "yarn.lock", again: "yarn install", flags: nodeFlags, values: nodeValues},
	"bun":      {verbs: "install i add a remove rm update", locks: "bun.lock bun.lockb", again: "bun install", flags: nodeFlags + " -d", values: nodeValues},
	"pip":      {verbs: "install uninstall", flags: pythonFlags, values: pythonValues},
	"pip3":     {verbs: "install uninstall", flags: pythonFlags, values: pythonValues},
	"uv":       {verbs: "sync add remove", locks: "uv.lock", again: "uv sync", flags: projectFlags, values: projectArgs},
	"poetry":   {verbs: "install add remove update", locks: "poetry.lock", again: "poetry install", flags: projectFlags, values: projectArgs},
	"composer": {verbs: "install require remove update", locks: "composer.lock", again: "composer install", flags: "--no-interaction -n --no-dev --dev --prefer-dist --no-progress --no-scripts --optimize-autoloader -o --no-ansi --quiet -q"},
}

var (
	reTrueFalse = regexp.MustCompile(`^(?:true|false)$`)
	// reLocal finds a package that is a file or a folder of this machine. What is
	// in it can be the turn's own work.
	reLocal = regexp.MustCompile(`^[./~]|(?:^|@)(?:file|link|portal|workspace|patch|exec):|^[^:]*\.(?:tgz|tar|tar\.gz|zip|whl)$|\\`)
	// reAddress finds a package that names its place itself.
	reAddress = regexp.MustCompile(`://|(?:^|@)(?:git|github|gitlab|bitbucket|gist|ssh|http|https)[+:]|^git@`)
)

// PlainInstall reads a command that does one thing: a package manager installs,
// updates or removes packages in the folder it runs in. Nothing else is in the
// line, no variable or second command, and no flag that sends the packages
// elsewhere or runs another program. The only pipe is a reTail at the end.
func PlainInstall(cmd string) (Install, bool) {
	cmd = strings.TrimSpace(cmd)
	if strings.ContainsAny(cmd, "\n\r") {
		return Install{}, false
	}
	if i := strings.LastIndexByte(cmd, '|'); i >= 0 {
		if _, size := cutTail(cmd[i:]); size > 0 && i+size == len(cmd) {
			cmd = strings.TrimSpace(cmd[:i])
		}
	}
	words, ok := quotedWords(cmd)
	if !ok || len(words) == 0 {
		return Install{}, false
	}
	if last := words[len(words)-1]; last.text == "2>&1" && !slices.ContainsFunc(last.quote, func(q quoteKind) bool { return q != quoteNone }) {
		words = words[:len(words)-1] // it only joins the two outputs
	}
	for _, w := range words {
		if !w.literal() {
			return Install{}, false
		}
	}
	if len(words) > 3 && (words[0].text == "python" || words[0].text == "python3") && words[1].text == "-m" && words[2].text == "pip" {
		words = words[2:]
	}
	if len(words) == 0 {
		return Install{}, false
	}
	name := words[0].text
	how, known := installers[name]
	if !known {
		return Install{}, false
	}
	out := Install{Folders: strings.Fields(packageFolders[name]), Locks: strings.Fields(how.locks), Again: how.again}
	verb, args := "", words[1:]
	if len(args) > 0 && !strings.HasPrefix(args[0].text, "-") {
		verb, args = args[0].text, args[1:]
	}
	if !hasName(how.verbs, verb) && (name != "yarn" || verb != "") {
		return Install{}, false
	}
	for i := 0; i < len(args); i++ {
		word := args[i].text
		if strings.HasPrefix(word, "-") {
			flag, value, given := strings.Cut(word, "=")
			switch {
			case hasName(how.flags, flag) && (!given || reTrueFalse.MatchString(value)):
				if out.Again != "" && hasName(againFlags, flag) && value != "false" {
					out.Again += " " + flag
				}
			case hasName(how.values, flag):
				if !given {
					if i++; i == len(args) || strings.HasPrefix(args[i].text, "-") {
						return Install{}, false
					}
				}
			default:
				return Install{}, false
			}
			continue
		}
		if reLocal.MatchString(word) {
			return Install{}, false
		}
		short := name != "composer" && !strings.HasPrefix(word, "@") && strings.Contains(word, "/") // owner/repository
		if (short || reAddress.MatchString(word)) && !how.urls {
			return Install{}, false
		}
	}
	return out, true
}

// literal reports a word that the shell takes as it is written.
func (w quotedWord) literal() bool {
	for i, q := range w.quote {
		c := w.text[i]
		if q == quoteNone && (strings.IndexByte("$`;&|<>(){}*?[]!", c) >= 0 || i == 0 && (c == '~' || c == '#')) || q == quoteDouble && (c == '$' || c == '`') {
			return false
		}
	}
	return w.text != ""
}

// RunsOnInstall reports a package.json that lets an install run commands of the
// project, or of its workspaces. One that cannot be read counts too.
func RunsOnInstall(text []byte) bool {
	var doc map[string]json.RawMessage
	var scripts map[string]any
	if json.Unmarshal(text, &doc) != nil || len(doc["scripts"]) > 0 && json.Unmarshal(doc["scripts"], &scripts) != nil || len(doc["workspaces"]) > 0 {
		return true
	}
	return slices.ContainsFunc(installHooks, func(name string) bool {
		text, ok := scripts[name].(string)
		return ok && strings.TrimSpace(text) != ""
	})
}

// SteersInstall reports a file that a package manager reads as settings or code
// before it installs anything.
func SteersInstall(rel string) bool {
	return runsWithNetwork[strings.ToLower(path.Base(rel))] != ""
}

// PackageAt names the installed package that holds rel, a path in a
// DependencyFolder. What belongs to no package, such as a program in
// node_modules/.bin, is a unit of its own, and real is false.
func PackageAt(rel string) (unit string, real bool) {
	top := DependencyFolder(rel)
	if top == "" {
		return rel, false
	}
	parts := strings.Split(rel, "/")
	upTo := func(n int) string { return strings.Join(parts[:min(n, len(parts))], "/") }
	last := func(name string) int {
		for i := len(parts) - 1; i >= 0; i-- {
			if parts[i] == name {
				return i
			}
		}
		return -1
	}
	at := last(path.Base(top))
	switch path.Base(top) {
	case "node_modules":
		if at+1 >= len(parts) {
			return rel, false
		}
		if strings.HasPrefix(parts[at+1], ".") {
			return rel, false
		}
		if strings.HasPrefix(parts[at+1], "@") {
			return upTo(at + 3), len(parts) > at+2
		}
		return upTo(at + 2), true
	case "vendor":
		if len(parts) > at+3 && parts[at+1] != "bin" {
			return upTo(at + 3), true
		}
		return rel, false
	}
	if at = last("site-packages"); at >= 0 && at+1 < len(parts) {
		return upTo(at + 2), strings.HasSuffix(parts[at+1], ".dist-info")
	}
	return rel, false
}

// InstalledProgram reports a program that an install puts into rel's folder of
// packages, such as node_modules/.bin/tool.
func InstalledProgram(rel string) bool {
	top := DependencyFolder(rel)
	if top == "" {
		return false
	}
	dir := top + "/bin"
	if path.Base(top) == "node_modules" {
		dir = top + "/.bin"
	}
	return path.Dir(rel) == dir
}
