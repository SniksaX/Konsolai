package safety

import "regexp"

// noCheck are programs that move, print or fetch files. Their success says
// nothing about the project's code.
var noCheck = map[string]bool{
	"mkdir": true, "rmdir": true, "touch": true, "cp": true, "mv": true, "rm": true, "ln": true, "chmod": true, "chown": true, "install": true,
	"truncate": true, "dd": true, "patch": true, "rsync": true, "sed": true, "awk": true, "tee": true, "echo": true, "printf": true,
	"cat": true, "head": true, "tail": true, "sort": true, "uniq": true, "tr": true, "cut": true, "wc": true, "grep": true, "rg": true, "jq": true, "xargs": true,
	"ls": true, "find": true, "tar": true, "unzip": true, "zip": true, "gzip": true, "gunzip": true, "git": true, "curl": true, "wget": true,
	"sleep": true, "true": true, "export": true, "set": true, "source": true, ".": true, "cd": true, "pwd": true, "kill": true, "wait": true,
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

// IsCheck reports a command whose exit code can say something about the
// project's code: tests, a build, a linter, a script. Looks, edits, git and
// downloads are none, and neither is the start of an empty environment.
func IsCheck(cmd string) bool {
	if IsReadOnlyCommand(cmd) {
		return false
	}
	for _, seg := range SplitSegments(cmd) {
		if name := SegmentBinary(seg); name != "" && !noCheck[name] && !IsReadOnlyCommand(seg) && !NeedsNetwork(seg) && !setup.MatchString(seg) {
			return true
		}
	}
	return false
}
