package sandbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// gitBox marks a layer in which only git runs.
type gitBox struct {
	// ignore is the user's global ignore file, or "".
	ignore string
	// online says that git talks to a remote of the project. anywhere says that
	// a file of the project, .gitmodules, can name the server.
	online, anywhere bool
}

// env turns off every setting that lets git start a program. The user's own
// global settings are not visible in the box.
func (g *gitBox) env() []string {
	set := [][2]string{
		{"core.hooksPath", "/dev/null"}, {"core.fsmonitor", "false"}, {"gc.auto", "0"}, {"maintenance.auto", "false"},
		{"commit.gpgSign", "false"}, {"tag.gpgSign", "false"},
	}
	if g.ignore != "" {
		set = append(set, [2]string{"core.excludesFile", boxIgnore})
	}
	if g.online {
		// The model can have written a folder that git would take for a
		// repository with settings of its own.
		set = append(set, [2]string{"safe.bareRepository", "explicit"})
	}
	env := []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_EDITOR=true", fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(set))}
	for i, kv := range set {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	return env
}

// gitVerbs are the commands RunGit accepts. The others need the network, start
// programs, or leave state behind that git later runs.
var gitVerbs = []string{"add", "commit", "rm", "mv", "branch", "tag", "switch", "checkout", "restore", "reset", "merge", "cherry-pick", "revert", "stash"}

func needsHost(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrGitNeedsHost, fmt.Sprintf(format, args...))
}

// gitLine builds the command line. Every word is quoted, so the shell starts
// git and nothing else.
func gitLine(git string, commands [][]string, verbs ...string) (string, error) {
	var lines []string
	for _, args := range commands {
		if len(args) == 0 || !hasString(gitVerbs, args[0]) && !hasString(verbs, args[0]) {
			return "", needsHost("git %s does not run in the sandbox", strings.Join(args[:min(1, len(args))], ""))
		}
		words := []string{quote(git)}
		for _, a := range args {
			if strings.ContainsRune(a, 0) {
				return "", errors.New("sandbox: a git argument holds a zero byte")
			}
			words = append(words, quote(a))
		}
		for _, a := range args[1:] {
			if a == "--" {
				break
			}
			switch verb := args[0]; {
			case strings.HasPrefix(a, "--gpg-sign"), strings.HasPrefix(a, "-S") && verb != "tag",
				verb == "tag" && (a == "-s" || a == "--sign" || strings.HasPrefix(a, "-u") || strings.HasPrefix(a, "--local-user")):
				return "", needsHost("your signing key is not visible in the sandbox")
			case verb == "add" && hasString([]string{"-i", "--interactive", "-p", "--patch", "-e", "--edit"}, a):
				return "", errors.New("sandbox: an interactive git command needs a terminal")
			}
		}
		lines = append(lines, strings.Join(words, " "))
	}
	if len(lines) == 0 {
		return "", errors.New("sandbox: no git command")
	}
	return strings.Join(lines, " && "), nil
}

func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// openGit opens a fresh layer over the real project in which only git runs.
func (l *layer) openGit(ctx context.Context) (*layer, error) {
	t := l.turn
	t.Throwaway = true
	sub, err := l.e.open(ctx, t, l.method, filepath.Dir(l.dir), false)
	if err != nil {
		return nil, err
	}
	sub.git = &gitBox{}
	if fi, err := os.Stat(t.GitIgnore); err == nil && fi.Mode().IsRegular() {
		sub.git.ignore = t.GitIgnore
	}
	return sub, nil
}

// checkHooks refuses a repository with an active hook. Hooks run code of the
// project or of the user, so they do not belong in a box whose .git is kept.
func checkHooks(project string) error {
	dir := filepath.Join(project, ".git", "hooks")
	fi, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !fi.IsDir() {
		return needsHost(".git/hooks is not a plain folder")
	}
	list, err := os.ReadDir(dir)
	if err != nil {
		return needsHost(".git/hooks cannot be read")
	}
	for _, d := range list {
		if strings.HasSuffix(d.Name(), ".sample") || d.IsDir() {
			continue
		}
		if fi, err := d.Info(); err != nil || fi.Mode()&os.ModeSymlink != 0 || fi.Mode()&0o111 != 0 {
			return needsHost("the repository has the hook %q", d.Name())
		}
	}
	return nil
}

// Settings that start a program, read a file the box does not show, or need a
// key. A section that git does not know does nothing.
var (
	gitBadSections = []string{"alias", "browser", "credential", "difftool", "filter", "gpg", "guitool", "hook", "include", "includeif",
		"instaweb", "interactive", "man", "mergetool", "pager", "sendemail", "sequence", "ssh", "tar", "trailer", "uploadpack", "web"}
	gitBadKeys = []string{"gpgsign", "forcesignannotated", "showsignature", "command", "cmd", "driver", "program", "textconv", "external",
		"clean", "smudge", "process", "editor", "ask" + "pass", "sshcommand", "hookspath", "vcs", "promisor", "partialclonefilter", "tool", "update"}
	// Only these keys are fine in sections that mix both kinds.
	gitGoodKeys = map[string][]string{
		"core": {"repositoryformatversion", "filemode", "bare", "logallrefupdates", "ignorecase", "precomposeunicode", "symlinks", "autocrlf", "eol",
			"safecrlf", "quotepath", "abbrev", "compression", "loosecompression", "bigfilethreshold", "protecthfs", "protectntfs", "checkstat", "trustctime",
			"untrackedcache", "preloadindex", "whitespace", "commentchar", "commentstring", "sparsecheckout", "sparsecheckoutcone",
			"longpaths", "fscache", "fsync", "fsyncmethod", "fsyncobjectfiles", "sharedrepository", "multipackindex", "commitgraph"},
		"diff": {"algorithm", "renames", "renamelimit", "context", "interhunkcontext", "mnemonicprefix", "noprefix", "colormoved", "colormovedws",
			"submodule", "ignoresubmodules", "wserrorhighlight", "indentheuristic", "statgraphwidth", "suppressblankempty", "relative", "orderfile"},
		"merge": {"conflictstyle", "ff", "renames", "renamelimit", "directoryrenames", "renormalize", "stat", "log", "autostash", "branchdesc",
			"defaulttoupstream", "suppressdest", "verbosity"},
		"extensions": {"objectformat", "worktreeconfig"},
	}
)

// badSetting names the first setting git cannot obey in the box, or "".
func badSetting(names []string) string {
	for _, n := range names {
		if n == "" {
			continue
		}
		section, _, _ := strings.Cut(n, ".")
		section = strings.ToLower(section)
		key := strings.ToLower(n[strings.LastIndexByte(n, '.')+1:])
		good, mixed := gitGoodKeys[section]
		if hasString(gitBadSections, section) || hasString(gitBadKeys, key) || mixed && !hasString(good, key) {
			return n
		}
	}
	return ""
}

// filterCheck lists the filter attribute of every file git looks at.
const filterCheck = "git ls-files -z -c -o --exclude-standard | git check-attr --stdin -z filter"

// filtered returns the first file with a filter (Git LFS, for one), or "".
func filtered(out []byte) string {
	f := strings.Split(string(out), "\x00")
	for i := 0; i+2 < len(f); i += 3 {
		if v := f[i+2]; v != "unspecified" && v != "unset" {
			return f[i]
		}
	}
	return ""
}

// preflight finds what would make git behave differently in the box. It
// returns the state of the index.
func (l *layer) preflight(ctx context.Context) (index string, err error) {
	if err := checkHooks(l.turn.Project); err != nil {
		return "", err
	}
	var msg headWriter
	// GIT_CONFIG_COUNT=0 leaves out the settings that env adds.
	const line = "GIT_CONFIG_COUNT=0 git config --list --name-only -z --no-includes > /tmp/config && git ls-files --stage -v -z > /tmp/index && " + filterCheck + " > /tmp/filter"
	out, err := l.Run(ctx, Command{Line: line, ReadOnly: true, Out: &msg})
	if err != nil {
		return "", err
	}
	if out.ExitCode != 0 {
		return "", needsHost("git cannot read this repository in the sandbox: %s", safety.CleanAddresses(firstLine([]byte(msg.text()), nil)))
	}
	var got [3][]byte
	for i, name := range []string{"config", "index", "filter"} {
		if got[i], err = l.readTmp(name); err != nil {
			return "", err
		}
	}
	names := strings.Split(string(got[0]), "\x00")
	if l.git.online {
		// A credential helper is how git finds the password for the remote.
		names = slices.DeleteFunc(names, func(n string) bool {
			n = strings.ToLower(n)
			return strings.HasPrefix(n, "credential.") && !(l.git.anywhere && n == "credential.helper")
		})
		if l.git.anywhere && slices.ContainsFunc(names, func(n string) bool {
			return strings.EqualFold(n, "http.extraheader") || strings.EqualFold(n, "http.cookiefile")
		}) {
			return "", needsHost("the repository sends a header to every server")
		}
	}
	if n := badSetting(names); n != "" {
		// The name of a setting can hold an address with a password.
		return "", needsHost("the repository sets %s", safety.CleanAddresses(n))
	}
	if f := filtered(got[2]); f != "" {
		return "", needsHost("%q goes through a git filter", f)
	}
	sum := sha256.Sum256(got[1])
	return hex.EncodeToString(sum[:]), nil
}

// readTmp reads a file git wrote to /tmp of this box.
func (l *layer) readTmp(name string) ([]byte, error) {
	f, err := os.OpenFile(filepath.Join(l.dir, "tmp", name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return io.ReadAll(f)
}
