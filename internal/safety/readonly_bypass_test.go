package safety

import "testing"

// These commands look like readers by name but write, run a program or change
// the system, so each must need approval.
func TestReadOnlyRejectsWritersAndRunners(t *testing.T) {
	for _, cmd := range []string{
		// env runs its arguments.
		"env rm -rf /", "env bash -c 'touch x'", "env -i sh", "env A=1 ls", "/usr/bin/env ls",
		// A version flag does not stop the program from running.
		"python3 evil.py --version", "node evil.js -v", "npm run deploy -v", "npm install x --version",
		"pnpm add left-pad -v", "cargo run --version", "rustc x.rs --version",
		// Flags that write a file, in every spelling the tool accepts.
		"sed -Ei s/a/b/ f", "sed -ni s/a/b/ f", "sed --in-place s/a/b/ f", "sed --in-pl=.b s/a/b/ f",
		"sed '1e touch x' f", "sed 's/a/touch x/e' f", "sed 's/a/b/w out' f", "sed -f script f", "sed -n '/a/w out' f",
		"sort -o out in", "sort -uo out in", "sort --output=out in", "sort --outp out in", "sort --compress-program=./x in",
		`sort "-o" out in`, `sort \-o out in`, "sort {-o,out} in", "sort $'-o' out in", "sort ${X:--o} out in", "sort *",
		"uniq in out", "uniq -f 1 in out", "tree -o out", "tree -aLo 1 out", "tree -R -H . -L 1",
		"git diff --output=out", "git log --outp=out", "git show --ext-diff", "git diff --out$X=out", "git diff --outp{ut,x}=out", "sort $X in", "git stash list --output=out",
		"git -c core.pager=x log", "git --exec-path=x status", "git ls-remote --upload-pack=./x origin",
		"git ls-remote https://example.com/x", "git remote -v add x y", "git remote -v update", "git branch -v newname",
		"find . -okdir rm {} +", "find . -fls out", "find . -fprint0 out",
		"go list -toolexec=./x ./...", "go list -mod=mod ./...", "go env -w GOFLAGS=-x", "go env -u GOFLAGS", "go doc -http",
		"rg --pre ./x foo", "rg --hostname-bin ./x foo", "awk -f prog f", "awk -i inplace '{print}' f",
		`awk 'BEGIN{f="system"; @f("x")}'`, `awk 'BEGIN{sys''tem("x")}'`,
		"file -C -m magic", "date -s 2020-01-01", "date --set=2020-01-01", "date 010100002020", "date -I 010100002020",
		"hostname foo", "hostname -F f", "ip link set lo down", "ip netns exec x ls", "ip -batch f", "ip addr add 1.2.3.4 dev lo",
		"ss -K", "ss --kill", "ss -D out", "journalctl --vacuum-size=1", "journalctl --rotate", "journalctl --cursor-file=x",
		"dpkg -l --pre-invoke=./x", "dpkg --pre-invoke=./x -l", "rpm -qa --pipe ./x", "rpm --eval x -q",
		"yay -S foo -Qx", "pacman -S foo -Ss", "apt -o A::B=x list", "apt list -o A::B=x", "pip list --log out",
		// A path runs that file, not the tool of the same name.
		"./cat f", "/tmp/ls", "bin/git status",
		// Shell constructs that hide a second command.
		"cat <(touch x)", "if true; then ls; fi; rm x", "if true; then ls; fi && rm x",
		"sort '; ls ' -o out", "sort ' | ls ' -o out",
	} {
		if IsReadOnlyCommand(cmd) {
			t.Errorf("IsReadOnlyCommand(%q) = true, want false", cmd)
		}
	}
}

// Everyday inspection must keep running without a prompt.
func TestReadOnlyKeepsCommonReaders(t *testing.T) {
	for _, cmd := range []string{
		"env", "env | sort", "/bin/ls -la", "/usr/bin/git status",
		"sed -n '10,20p' f", "sed -n '/foo/,/bar/p' f", "sed -n '$=' f", "sed -e 1d -e 's#a#b#' f", "sed -n 5,+3p f",
		"sort -k2,2 -t: -rn f", "sort -u f", "sort --reverse --key=2 f", "sort -t , -k 3 f", "uniq -c", "uniq -f 1 in",
		"tree -L 2 -I node_modules", "tree -a --dirsfirst",
		"git --no-pager log --oneline -5", "git diff --stat HEAD~1 -- a b", "git log --output-indicator-new=x -1",
		"git ls-remote origin refs/heads/x", "git branch --list 'feat*'", "git remote -v",
		"find . -type f -name '*.go' -mtime -7 -not -path './x/*'", "find . -size +10k -printf '%p\\n'", "find . -perm -u+x",
		"go list -m -json all", "go list -f '{{.Dir}}' ./...", "go doc -all fmt", "go env -json",
		"rg -n --hidden -g '*.go' foo", "rg -A3 -B 2 foo src", "awk -F: '{print $1}' /etc/passwd", "awk -v n=1 'NR==n' f",
		"file -b f", "date +%F", "date -Iseconds", "find $HOME -maxdepth 1", `find "$HOME/x" -name y`, "date -u", "date -d yesterday +%s", "hostname -I", "ip -br addr", "ip route get 1.1.1.1", "ip link show lo",
		"ss -tulpn", "journalctl -u foo -n 50 --no-pager", "journalctl --since today", "systemctl --user status foo", "systemctl status foo --no-pager",
		"rpm -qi bash", "rpm -q --whatprovides x", "pacman -Qi bash", "pip list --outdated", "npm ls --depth=0", "npm view pkg version --json",
		"docker ps -a", "docker logs --tail 5 c", "lsof -nP -iTCP -sTCP:LISTEN",
		"if [ -d x ]; then ls x; fi", "ls *.go", "cat a b | head -5",
	} {
		if !IsReadOnlyCommand(cmd) {
			t.Errorf("IsReadOnlyCommand(%q) = false, want true", cmd)
		}
	}
}
