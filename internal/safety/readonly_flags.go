package safety

import (
	"regexp"
	"strings"
)

// flagSpec lists the options a command may carry and stay read-only. Any other
// option makes the command mutating, so an unknown or abbreviated flag asks.
type flagSpec struct {
	short    string // letters without a value; they combine in one word
	shortVal string // letters with a value, attached or in the next word
	shortOpt string // letters whose optional value is only ever attached
	long     string // space-separated names without a value, or with =value
	longVal  string // names whose value may be the next word
	// everyLetter checks each letter of a cluster even after a value letter
	// (tree reads its values from the following words only).
	everyLetter bool
	// maxArgs is the largest number of operands; -1 does not limit them.
	maxArgs int
}

// flagUse is a command line that passed its flagSpec.
type flagUse struct {
	args   []string
	values map[string][]string
}

// parse checks args against the spec. Every word that starts with a dash is
// judged as an option, also after "--", so a value cannot hide one.
func (s flagSpec) parse(args []string) (flagUse, bool) {
	use := flagUse{values: map[string][]string{}}
	pending := ""
	for _, a := range args {
		if len(a) < 2 || a[0] != '-' {
			if pending != "" {
				use.values[pending] = append(use.values[pending], a)
				pending = ""
				continue
			}
			use.args = append(use.args, a)
			continue
		}
		if pending != "" {
			return use, false
		}
		if a == "--" {
			continue
		}
		if strings.HasPrefix(a, "--") {
			name, val, hasVal := strings.Cut(a[2:], "=")
			switch {
			case hasName(s.longVal, name) && hasVal:
				use.values[name] = append(use.values[name], val)
			case hasName(s.longVal, name):
				pending = name
			case !hasName(s.long, name):
				return use, false
			}
			continue
		}
		cluster := a[1:]
	letters:
		for i := 0; i < len(cluster); i++ {
			c := cluster[i]
			switch {
			case strings.IndexByte(s.short, c) >= 0:
			case strings.IndexByte(s.shortOpt, c) >= 0:
				break letters
			case strings.IndexByte(s.shortVal, c) >= 0:
				if s.everyLetter {
					continue
				}
				if rest := cluster[i+1:]; rest != "" {
					use.values[string(c)] = append(use.values[string(c)], rest)
				} else {
					pending = string(c)
				}
				break letters
			default:
				return use, false
			}
		}
	}
	return use, s.maxArgs < 0 || len(use.args) <= s.maxArgs
}

func hasName(list, name string) bool {
	for _, n := range strings.Fields(list) {
		if n == name {
			return true
		}
	}
	return false
}

// anyFlagReaders have no option that writes a file, runs a program or changes
// the system.
var anyFlagReaders = map[string]bool{
	"true": true, "false": true, "test": true,
	"ls": true, "pwd": true, "cat": true, "head": true, "tail": true, "wc": true,
	"stat": true, "du": true, "df": true, "free": true, "uname": true, "whoami": true,
	"id": true, "uptime": true, "which": true, "whereis": true, "type": true,
	"printenv": true, "echo": true, "ps": true, "pgrep": true, "dig": true, "nslookup": true,
	"grep": true, "cut": true, "tr": true, "jq": true, "diff": true, "cmp": true,
	"md5sum": true, "sha256sum": true, "realpath": true, "readlink": true,
	"basename": true, "dirname": true, "desktop-file-validate": true, "dpkg-query": true,
}

// flagReaders are read-only with the listed options only.
var flagReaders = map[string]flagSpec{
	"env":      {maxArgs: 0},
	"hostname": {short: "fisIdAay", long: "fqdn long ip-address all-ip-addresses short domain all-fqdns", maxArgs: 0},
	"file": {short: "bikLhNnprsz0", shortVal: "F", maxArgs: -1,
		long: "brief mime mime-type mime-encoding dereference no-dereference keep-going no-pad raw special-files print0"},
	"sort": {short: "bdfghiMnRrVcCmsuz", shortVal: "ktS", maxArgs: -1,
		long: "ignore-leading-blanks dictionary-order ignore-case general-numeric-sort human-numeric-sort " +
			"month-sort numeric-sort random-sort reverse version-sort check merge stable unique zero-terminated debug",
		longVal: "key field-separator buffer-size parallel sort"},
	"uniq": {short: "cdDiuz", shortVal: "fsw", maxArgs: 1,
		long:    "count repeated all-repeated ignore-case unique zero-terminated group",
		longVal: "skip-fields skip-chars check-chars"},
	"tree": {short: "adfishugpDFqNQrtcUvCnxlJXAST0123456789", shortVal: "LPI", everyLetter: true, maxArgs: -1,
		long: "du prune dirsfirst filesfirst noreport gitignore si inodes device ignore-case matchdirs metafirst " +
			"filelimit charset sort timefmt"},
	"rg": {short: "iSswxvclLnNoFUPHIau0qph.", shortVal: "egtTABCmMjrdE", maxArgs: -1,
		long: "ignore-case smart-case case-sensitive word-regexp line-regexp invert-match count count-matches " +
			"files files-with-matches files-without-match line-number no-line-number only-matching fixed-strings " +
			"multiline multiline-dotall pcre2 with-filename no-filename text unrestricted null quiet pretty help version " +
			"follow hidden no-ignore no-ignore-vcs no-heading heading column no-column json stats trim vimgrep no-messages " +
			"type-list no-config byte-offset passthru one-file-system crlf",
		longVal: "regexp glob iglob type type-not after-context before-context context max-count max-columns " +
			"max-depth max-filesize threads replace encoding sort sortr color colors engine"},
	"lsof": {short: "abClnNOPRtUVwX", shortVal: "ipucdgsT", maxArgs: -1},
	"ss": {short: "hVnraloempiTsEbZzN460tuSdwxBHOQ", shortVal: "fAF", maxArgs: -1,
		long: "numeric resolve all listening options extended memory processes info summary ipv4 ipv6 tcp udp " +
			"raw unix dccp no-header oneline threads",
		longVal: "family query"},
	"date": {short: "uR", shortVal: "dr", shortOpt: "I", maxArgs: 1, long: "utc universal rfc-email iso-8601 rfc-3339", longVal: "date reference"},
	"journalctl": {short: "bkfexrqa0123456789", shortVal: "unpoStUg", maxArgs: -1,
		long: "no-pager user system boot dmesg follow pager-end catalog reverse quiet all utc disk-usage list-boots " +
			"no-tail no-hostname full no-full merge",
		longVal: "unit user-unit lines priority output since until grep identifier output-fields"},
}

// flagReaderSubs are read-only for the listed subcommand, which must be the
// first operand; the options are checked for the whole command line.
var flagReaderSubs = map[string]map[string]flagSpec{
	"systemctl": {
		"status": {short: "laq", shortVal: "no", long: "no-pager full all user system quiet", longVal: "lines output", maxArgs: -1},
	},
	"npm": {
		"ls":   {short: "gal", long: "all json global long parseable depth omit include prod", maxArgs: -1},
		"view": {long: "json", maxArgs: -1},
	},
	"pnpm": {
		"ls": {short: "gr", long: "json global long parseable depth prod dev recursive", maxArgs: -1},
	},
	"pip": {
		"list": {short: "ouel", long: "outdated uptodate editable local user not-required format", maxArgs: -1},
		"show": {short: "fv", long: "files verbose", maxArgs: -1},
	},
	"apt": {
		"list":   {short: "a", long: "installed upgradable all-versions", maxArgs: -1},
		"show":   {short: "a", long: "all-versions", maxArgs: -1},
		"policy": {maxArgs: -1},
	},
}

// versionOnly programs run code for any other command line.
var versionOnly = map[string]string{
	"node": "-v --version", "npm": "-v --version", "pnpm": "-v --version",
	"python3": "--version", "cargo": "--version", "rustc": "--version",
}

func subcommandOK(cmd string, args []string) bool {
	for sub, spec := range flagReaderSubs[cmd] {
		use, ok := spec.parse(args)
		if ok && len(use.args) > 0 && use.args[0] == sub {
			return true
		}
	}
	return false
}

// dateOK refuses the operand form that sets the clock.
func dateOK(args []string) bool {
	use, ok := flagReaders["date"].parse(args)
	return ok && (len(use.args) == 0 || strings.HasPrefix(use.args[0], "+"))
}

// findTests take the next word as their value; findPlain take none.
const (
	findPlain = "H L P empty executable readable writable nouser nogroup mount xdev prune quit print print0 ls " +
		"depth d daystart follow not a o and or true false noleaf warn nowarn E X s x"
	findTests = "name iname path ipath wholename iwholename regex iregex regextype type xtype maxdepth mindepth " +
		"size mtime mmin atime amin ctime cmin used user group uid gid perm links inum samefile fstype printf lname ilname"
)

func findOK(args []string) bool {
	for i := 0; i < len(args); i++ {
		w := args[i]
		if !strings.HasPrefix(w, "-") {
			continue
		}
		name := w[1:]
		switch {
		case hasName(findPlain, name), strings.HasPrefix(name, "O"):
		case hasName(findTests, name), strings.HasPrefix(name, "newer"), name == "anewer", name == "cnewer":
			i++
		default:
			return false
		}
	}
	return true
}

func awkOK(args []string) bool {
	use, ok := flagSpec{shortVal: "Fv", longVal: "field-separator assign", maxArgs: -1}.parse(args)
	if !ok || len(use.args) == 0 {
		return false
	}
	// "@" loads a library or calls a function by its name in a string.
	return !reAwkSystem.MatchString(use.args[0]) && !strings.ContainsAny(use.args[0], "@|>")
}

var sedFlags = flagSpec{short: "nrEsuz", shortVal: "el", maxArgs: -1,
	long: "quiet silent regexp-extended separate unbuffered null-data posix debug", longVal: "expression line-length"}

func sedOK(args []string) bool {
	use, ok := sedFlags.parse(args)
	if !ok {
		return false
	}
	scripts := append(append([]string(nil), use.values["e"]...), use.values["expression"]...)
	if len(scripts) == 0 {
		if len(use.args) == 0 {
			return false
		}
		scripts = use.args[:1]
	}
	for _, s := range scripts {
		for _, line := range strings.Split(s, "\n") {
			if !sedLineOK(line) {
				return false
			}
		}
	}
	return true
}

const sedAddr = `(?:[0-9]+(?:~[0-9]+)?|\$|/(?:[^/\\]|\\.)*/[IM]*)`

var (
	reSedAddr  = regexp.MustCompile(`^\s*(?:` + sedAddr + `\s*(?:,\s*(?:` + sedAddr + `|[+~][0-9]+))?)?\s*!?\s*`)
	reSedPlain = regexp.MustCompile(`^(?:[pdPDgGhHxnN=lz]|[qQ]\s*[0-9]*)?\s*$`)
	reSedFlags = regexp.MustCompile(`^[gpiIm0-9]*\s*$`)
)

// sedLineOK accepts one sed command that only prints, deletes or substitutes.
// The e and w commands, the e and w flags of s, and anything it cannot read
// are refused.
func sedLineOK(line string) bool {
	rest := line[len(reSedAddr.FindString(line)):]
	if reSedPlain.MatchString(rest) {
		return true
	}
	if len(rest) < 2 || (rest[0] != 's' && rest[0] != 'y') || rest[1] == '\\' {
		return false
	}
	delim, seen, i := rest[1], 0, 2
	for ; i < len(rest) && seen < 2; i++ {
		if rest[i] == '\\' {
			i++
		} else if rest[i] == delim {
			seen++
		}
	}
	return seen == 2 && reSedFlags.MatchString(rest[i:])
}

func goOK(args []string) bool {
	if len(args) == 0 {
		return false
	}
	allowed := ""
	switch args[0] {
	case "version":
		allowed = "m v json"
	case "env":
		allowed = "json changed"
	case "list":
		allowed = "m json f deps test e u versions find retracted tags"
	case "doc":
		allowed = "all u src short c cmd"
	default:
		return false
	}
	for _, w := range args[1:] {
		if !strings.HasPrefix(w, "-") {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(w, "-"), "-")
		if args[0] == "list" && (name == "mod=readonly" || name == "mod=vendor") {
			continue
		}
		name, _, _ = strings.Cut(name, "=")
		if !hasName(allowed, name) {
			return false
		}
	}
	return true
}

// ipOK accepts "ip [options] OBJECT [show|list|get ...]".
func ipOK(args []string) bool {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if !hasName("4 6 br brief s stats statistics d details j json p pretty o oneline c color h human", strings.TrimLeft(args[0], "-")) {
			return false
		}
		args = args[1:]
	}
	if len(args) == 0 || !hasName("a addr address l link r ro route n neigh neighbor neighbour ru rule maddr", args[0]) {
		return false
	}
	return len(args) == 1 || hasName("show sh list ls lst get", args[1])
}

func commandOK(args []string) bool { return len(args) > 0 && args[0] == "-v" }

func dpkgOK(args []string) bool {
	return queryOK(args, regexp.MustCompile(`^(?:-[lLS]|--list|--listfiles|--search)$`), "")
}

func rpmOK(args []string) bool {
	return queryOK(args, regexp.MustCompile(`^(?:-q[ailpRcdfsv]*|--query)$`),
		"info list requires provides whatprovides whatrequires last changelog scripts all")
}

var rePacmanQuery = regexp.MustCompile(`^(?:-Q[a-z]*|-S[si])$`)

// queryOK needs the query option first and no other option than the listed
// long names, so a second operation cannot ride along.
func queryOK(args []string, first *regexp.Regexp, long string) bool {
	if len(args) == 0 || !first.MatchString(args[0]) {
		return false
	}
	for _, w := range args[1:] {
		if strings.HasPrefix(w, "-") && !(strings.HasPrefix(w, "--") && hasName(long, w[2:])) {
			return false
		}
	}
	return true
}
