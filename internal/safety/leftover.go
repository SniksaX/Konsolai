package safety

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// ScratchFolder is a folder in the project that models make for the files of their own
// tries. Nobody needs it afterwards, unless the project had it before.
const ScratchFolder = "scratch"

// InScratch reports a path in that folder.
func InScratch(rel string) bool { return strings.HasPrefix(rel, ScratchFolder+"/") }

// TestLeftover reports a new file that a test command left behind and nobody
// needs in the project: a log, the number of a process, cookies, or an answer that
// was saved. cmd is the command without network that made it, or "".
func TestLeftover(rel, cmd string) bool {
	name := strings.ToLower(path.Base(rel))
	stem := strings.TrimSuffix(name, path.Ext(name))
	switch {
	case strings.HasSuffix(name, ".log"), strings.HasSuffix(name, ".pid"), name == "nohup.out":
		return true
	case strings.HasSuffix(name, ".cookies"), strings.HasSuffix(name, ".cookiejar"):
		return true
	case slices.Contains([]string{"", ".txt", ".jar", ".dat"}, path.Ext(name)) &&
		slices.Contains([]string{"cookie", "cookies", "cookiejar", "cookie-jar", "cookie_jar", "cookies-jar", "cookies_jar"}, strings.TrimLeft(stem, ".")):
		return true
	}
	return cmd != "" && savedBy(cmd, path.Base(rel))
}

// fetchers ask a server and can write what it said into a file.
var fetchers = map[string]bool{"curl": true, "wget": true, "http": true, "https": true, "xh": true}

// savedBy reports whether cmd writes the answer of a server into a file with this
// name, or all that a program prints, also its errors.
func savedBy(cmd, name string) bool {
	p := &shellReader{s: strings.TrimSpace(cmd), plain: true, targets: true}
	p.read(0)
	is := func(word string) bool { return filepath.Base(word) == name }
	for _, c := range p.cmds {
		if slices.ContainsFunc(c.logs, is) {
			return true
		}
		if len(c.words) == 0 || !fetchers[filepath.Base(c.words[0].text)] {
			continue
		}
		if slices.ContainsFunc(c.outs, is) {
			return true
		}
		for i, w := range c.words[1:] {
			flag := c.words[i].text
			if is(w.text) && (flag == "--output" || flag == "--cookie-jar" || flag == "--dump-header" || flag == "--output-document" ||
				strings.HasPrefix(flag, "-") && !strings.HasPrefix(flag, "--") && strings.ContainsAny(flag[len(flag)-1:], "ocDO")) {
				return true
			}
		}
	}
	return false
}
