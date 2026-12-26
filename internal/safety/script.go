package safety

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Script is what a command really runs, without what stands around it.
type Script struct {
	// Key is the same for two commands that run the same program on the same
	// script files. Without such a file it is the command itself.
	Key string
	// Files are the script files, absolute.
	Files []string
}

var (
	// around are commands that only prepare, or show, what another one does.
	around = map[string]bool{
		"echo": true, "printf": true, "cd": true, "rm": true, "mkdir": true, "touch": true, "ls": true, "pwd": true, "sleep": true,
		"cat": true, "head": true, "tail": true, "grep": true, "rg": true, "tee": true, "wc": true, "sort": true, "uniq": true, "cut": true,
		"sed": true, "tr": true, "cp": true, "mv": true, "chmod": true, "true": true, "false": true, ":": true, "test": true, "[": true, "[[": true,
		"set": true, "export": true, "unset": true, "ulimit": true, "exit": true, "wait": true, "kill": true, "date": true, "which": true,
	}
	// writers are those that can change a file they name.
	writers = map[string]bool{"sed": true, "perl": true, "tee": true, "cp": true, "mv": true, "patch": true, "install": true, "ln": true}
	// starters start the program that they name.
	starters = map[string]bool{"npx": true, "bunx": true, "pnpx": true, "uvx": true}

	reScriptFile = regexp.MustCompile(`\.(?:[cm]?[jt]sx?|vue|svelte|py|rb|php|pl|lua|r|jl|sh|bash|zsh|fish|go|rs|java|kts?|scala|groovy|cs|fsx?|swift|dart|exs?|erl|hs|clj|sql|c|cc|cpp|awk)$`)
)

// ReadScript finds what a command in the folder dir runs.
func ReadScript(cmd, dir string) Script {
	p := &shellReader{s: strings.TrimSpace(cmd)}
	p.read(0)
	var parts, all []string
	var out Script
	here := false
	for _, c := range p.cmds {
		here = here || c.here
		words := unwrapped(c.words)
		if len(words) == 0 {
			continue
		}
		text := make([]string, len(words))
		for i, w := range words {
			text[i] = w.text
		}
		all = append(all, strings.Join(text, " "))
		name := programName(text[0])
		if around[name] {
			continue
		}
		if starters[name] && len(text) > 1 {
			if i := slices.IndexFunc(text[1:], func(w string) bool { return !strings.HasPrefix(w, "-") }); i >= 0 {
				text = text[i+1:]
				name = programName(text[0])
			}
		}
		var files []string
		for i, w := range text {
			if strings.HasPrefix(w, "-") || strings.ContainsAny(w, " \n") || i == 0 && !strings.Contains(name, "/") || i > 0 && !reScriptFile.MatchString(w) {
				continue
			}
			if !filepath.IsAbs(w) {
				w = filepath.Join(dir, w)
			}
			files = append(files, filepath.Clean(w))
		}
		if len(files) == 0 {
			parts = append(parts, all[len(all)-1])
			continue
		}
		slices.Sort(files)
		out.Files = append(out.Files, files...)
		parts = append(parts, filepath.Base(name)+" "+strings.Join(files, " "))
	}
	if len(parts) == 0 {
		parts = all
	}
	if len(out.Files) == 0 {
		parts = append(parts, dir)
	}
	out.Key = strings.Join(parts, "\n")
	if _, text, ok := strings.Cut(p.s, "\n"); here && ok {
		// The program is a part of the command, or the command writes it first.
		sum := sha256.Sum256([]byte(text))
		out.Key += "\n" + hex.EncodeToString(sum[:8])
	}
	return out
}

// unwrapped leaves out assignments and programs that only start another one.
func unwrapped(words []quotedWord) []quotedWord {
	for len(words) > 0 {
		switch name := programName(words[0].text); {
		case reAssign.MatchString(words[0].text):
			words = words[1:]
		case name == "time", name == "nohup", name == "command", name == "exec", name == "env", name == "setsid":
			words = dropFlags(words[1:], "")
		case name == "nice", name == "ionice", name == "stdbuf":
			words = dropFlags(words[1:], "nicoe")
		case name == "timeout":
			if words = dropFlags(words[1:], "ks"); len(words) > 0 {
				words = words[1:] // the time
			}
		default:
			return words
		}
	}
	return nil
}

// MayWrite reports whether a command can have changed the file name, which it
// then names.
func MayWrite(cmd, name string) bool {
	if name = filepath.Base(name); !strings.Contains(cmd, name) {
		return false
	}
	p := &shellReader{s: strings.TrimSpace(cmd)}
	p.read(0)
	return slices.ContainsFunc(p.cmds, func(c shellCommand) bool {
		words := unwrapped(c.words)
		return c.toFile || c.here || len(words) > 0 && writers[programName(words[0].text)]
	})
}
