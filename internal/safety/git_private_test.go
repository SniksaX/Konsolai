package safety

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const madeUpToken = "tok3nMadeUp0123456789"

func TestCleanConfigKeepsWhatGitNeeds(t *testing.T) {
	dirty := "# my token is " + madeUpToken + `
[core]
	repositoryformatversion = 1
	bare = false ; ` + madeUpToken + `
	filemode
	ignoreCase = "true"
	symlinks = ` + madeUpToken + `
	sshCommand = ssh -i ` + madeUpToken + `
	worktree = ../..
[extensions]
	objectFormat = sha256
	worktreeConfig = true
	partialClone = https://user:` + madeUpToken + `@example.com
[remote "origin"]
	url = https://user:` + madeUpToken + `@example.com/x.git
[http "https://example.com/"]
	extraheader = AUTHORIZATION: basic ` + madeUpToken + `
[credential]
	helper = "!f() { echo password=` + madeUpToken + `; }; f"
[core "` + madeUpToken + `"]
	bare = true
[url "https://` + madeUpToken + `@example.com/"] insteadOf = https://example.com/
`
	got, changed := CleanGitFile(GitConfig, []byte(dirty))
	want := ConfigNote + "\n[core]\n\trepositoryformatversion = 1\n\tbare = false\n\tfilemode\n\tignorecase = true\n[extensions]\n\tobjectformat = sha256\n\tworktreeconfig = true\n"
	if string(got) != want || !changed {
		t.Fatalf("changed %v, got:\n%s\nwant:\n%s", changed, got, want)
	}
	if again, changed := CleanGitFile(GitConfig, []byte("[core]\n\tbare = true\n\tfilemode = false\n")); changed {
		t.Errorf("a file with nothing to hide changed: %s", again)
	}
}

func TestCleanConfigStopsAtBrokenText(t *testing.T) {
	for _, text := range []string{
		"password=" + madeUpToken, "[core\nbare = " + madeUpToken, "[core]\n\tbare = \"" + madeUpToken, "[core]\n\t" + madeUpToken + "! x",
		"[" + madeUpToken + "]\n", "[core]\n\t" + madeUpToken + " = 1\n", "[core]\n\tbare = true\\\n" + madeUpToken + "\n", "\x00" + madeUpToken,
		"[extensions]\n\tx = \"a\\q" + madeUpToken + "\"\n",
	} {
		got, changed := CleanGitFile(GitConfig, []byte(text))
		if !changed || strings.Contains(string(got), madeUpToken) {
			t.Errorf("%q became %q (changed %v)", text, got, changed)
		}
	}
}

// The parser must read a file as git does.
func TestParseGitConfigLikeGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for _, text := range []string{
		"[a]\nb=c\n[a \"x.y\"]\n\tb = c d  \n", "[a] b = 1\n", "[a.Sub]\n\tKey = v\n", "[a]\n\tb = \"x # y\" z ; c\n",
		"[a]\n\tb = one\\\n two\n\tc = 3\n", "[a \"q\\\"r\\\\s\"]\n\tb = \\t\\\"x\\\\\n", "[a]\n\tb\n\tc =\n", "[a]\r\n\tb = x\r\n", "[a]\n\tb = x", "\ufeff[a]\n\tb = x\n",
		"[a]\n\tb = \"  x  \"  y\n", "[a]\n\tb = p#q\n",
	} {
		file := filepath.Join(t.TempDir(), "config")
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("git", "config", "--file", file, "--list", "-z").Output()
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		var b strings.Builder
		settings, _ := parseGitConfig(text)
		for _, s := range settings {
			b.WriteString(s.section)
			if s.hasSub {
				b.WriteString("." + s.sub)
			}
			b.WriteString("." + s.key)
			if s.assigned {
				b.WriteString("\n" + s.value)
			}
			b.WriteByte(0)
		}
		if b.String() != string(out) {
			t.Errorf("%q: got %q, git says %q", text, b.String(), out)
		}
	}
}

func TestCleanAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"fatal: unable to access 'https://user:" + madeUpToken + "@example.com/x.git/': no": "fatal: unable to access 'https://example.com/x.git/': no",
		"https://" + madeUpToken + "@example.com":                                           "https://example.com",
		"https://a@b:" + madeUpToken + "@example.com/x":                                     "https://example.com/x",
		"https://example.com/x?token=" + madeUpToken + "&a=b tail":                          "https://example.com/x tail",
		"see https://example.com/docs/@scope/x and me@example.com":                          "see https://example.com/docs/@scope/x and me@example.com",
		"curl \"https://u:" + madeUpToken + "@example.com/a\" -o \"b\"":                     "curl \"https://example.com/a\" -o \"b\"",
	} {
		if got := CleanAddresses(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestRemoteGit(t *testing.T) {
	for line, want := range map[string]bool{
		"git fetch": true, "git fetch --all --prune": true, "git pull --rebase origin main": true, "git push -u origin main:other": true, "git push origin :old": true,
		"git fetch origin '+refs/heads/*:refs/remotes/origin/*'": true, "git ls-remote --heads origin": true, "git submodule update --init --recursive": true,
		"git add a && git commit -m x && git push": true,
		"git status":                                                 false,
		"git push https://example.org/x main":                        false,
		"git push --repo=https://example.org/x":                      false,
		"git fetch git@example.org:x/y.git":                          false,
		"git fetch --upload-pack=./x origin":                         false,
		"git fetch --upl ./x origin":                                 false,
		"git push --receive-pack ./x origin":                         false,
		"git push --exec=./x origin":                                 false,
		"git fetch ext::./x":                                         false,
		"git submodule foreach 'cat config'":                         false,
		"git fetch origin; cat .git/config":                          false,
		"git -c alias.x='!cat .git/config' x && git -c a.b=c status": false,
	} {
		commands, ok := PlainGit(line)
		if got := ok && RemoteGit(commands); got != want {
			t.Errorf("%s: got %v", line, got)
		}
	}
}

func putFile(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestModelViewFindsGitFolders(t *testing.T) {
	root := t.TempDir()
	addr := "https://user:" + madeUpToken + "@example.com/x.git"
	config := "[remote \"origin\"]\n\turl = " + addr + "\n"
	folder := func(rel string) {
		putFile(t, filepath.Join(root, rel, "HEAD"), "ref: refs/heads/main\n")
		putFile(t, filepath.Join(root, rel, "objects/x"), "")
		putFile(t, filepath.Join(root, rel, "refs/heads/config"), "0000\n")
	}
	folder("p/.git")
	folder("p/.git/modules/lib/config") // a submodule can have any name
	folder("p/.bare")
	putFile(t, filepath.Join(root, "p/.git/worktrees/w/HEAD"), "ref: refs/heads/w\n")
	putFile(t, filepath.Join(root, "p/.git/worktrees/w/commondir"), "../..\n")
	line := "0 1 A <a@example.com> 1 +0000\tpull " + addr + "?k=" + madeUpToken + " main: Fast-forward\n"
	for rel, text := range map[string]string{
		"p/.git/config": config, "p/.git/config.worktree": config, "p/.git/config.bak": config, "p/.git/config~": config,
		"p/.git/modules/lib/config/config": config, "p/.git/modules/broken/config": config, "p/.bare/config": config, "p/.git/worktrees/w/config.worktree": config,
		"p/.git/logs/HEAD": line, "p/.git/logs/refs/heads/config": line, "p/.git/worktrees/w/logs/HEAD": line, "p/.git/FETCH_HEAD": line,
		"p/.git/MERGE_MSG": line, "p/.git/remotes/old": "URL: " + addr + "\n", "p/.git/branches/old": addr + "\n",
		"p/.git/objects/info/http-alternates": addr + "\n", "p/.git/credentials": addr + "\n",
	} {
		putFile(t, filepath.Join(root, rel), text)
		got, changed := ModelView(filepath.Join(root, rel), []byte(text))
		if !changed || strings.Contains(string(got), madeUpToken) {
			t.Errorf("%s: changed %v, %s", rel, changed, got)
		}
	}
	if got, _ := ModelView(filepath.Join(root, "p/.git/logs/HEAD"), []byte(line)); !strings.Contains(string(got), "pull https://example.com main: Fast-forward") {
		t.Errorf("the history lost more than the address: %s", got)
	}
	if err := os.Symlink(filepath.Join(root, "p/.git/config"), filepath.Join(root, "p/link")); err != nil {
		t.Fatal(err)
	}
	if _, changed := ModelView(filepath.Join(root, "p/link"), []byte(config)); !changed {
		t.Error("a link shows the settings")
	}
	for _, rel := range []string{"p/config", "p/src/config.go", "p/.git/refs/heads/config", "p/.git/HEAD"} {
		if _, changed := ModelView(filepath.Join(root, rel), []byte(config)); changed {
			t.Errorf("%s is no private file of git", rel)
		}
	}
}
