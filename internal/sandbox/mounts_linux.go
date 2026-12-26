package sandbox

import (
	"os"
	"path/filepath"
	"strings"
)

type mount struct{ src, dst string }

// etcFiles is what programs need from /etc. The rest stays invisible.
var etcFiles = []string{
	"alternatives", "ca-certificates", "ca-certificates.conf", "crypto-policies", "debian_version", "fonts",
	"host.conf", "java*", "ld.so.cache", "ld.so.conf", "ld.so.conf.d", "localtime", "lsb-release",
	"mime.types", "nsswitch.conf", "os-release", "pki", "protocols", "python3*", "resolv.conf", "services", "ssl", "timezone",
}

// etcPrivate folders hold private keys and are covered again.
var etcPrivate = []string{"/etc/ssl/private", "/etc/pki/tls/private", "/etc/pki/entitlement"}

// allowedEnv are the variables taken from the user's environment; names that
// start with LC_ are taken too. Credentials and configuration never are.
var allowedEnv = []string{"LANG", "LANGUAGE", "TERM", "COLORTERM", "NO_COLOR", "TZ",
	"GOOS", "GOARCH", "GOAMD64", "GOARM64", "CGO_ENABLED", "GOEXPERIMENT"}

// networkEnv are taken only when the command may use the network, and only
// when they carry no password.
var networkEnv = []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "GOPRIVATE"}

const (
	boxHome  = "/box/home"
	boxCache = "/box/cache"
	boxGoMod = "/box/gomod"
	// boxIgnore shows the user's global ignore file to git.
	boxIgnore = "/box/gitignore"
	// boxHost always has an address, and it is not the name of the computer.
	boxHost = "localhost"
)

// homeTool maps a PATH folder below the home folder to the program folders it
// needs. Patterns are relative to the home folder.
type homeTool struct {
	path   string
	mounts []string
	env    [2]string
}

// homeTools are version managers and language tools people install in their
// home folder. A PATH folder outside this table stays invisible, because it
// can hold anything (~/.local/bin often holds private scripts).
var homeTools = []homeTool{
	{path: ".nvm/versions/node/*/bin", mounts: []string{"/.."}},
	{path: ".local/share/fnm/node-versions/*/installation/bin", mounts: []string{"/.."}},
	{path: ".local/share/mise/installs/*/*/bin", mounts: []string{"/.."}},
	{path: ".local/go/bin", mounts: []string{"/.."}},
	{path: "sdk/go*/bin", mounts: []string{"/.."}},
	{path: "go/bin", mounts: []string{""}},
	{path: ".bun/bin", mounts: []string{""}},
	{path: ".deno/bin", mounts: []string{""}},
	{path: ".volta/bin", mounts: []string{"", "/../tools"}, env: [2]string{"VOLTA_HOME", "/.."}},
	{path: ".cargo/bin", mounts: []string{"", "/../../.rustup/toolchains", "/../../.rustup/settings.toml"}, env: [2]string{"RUSTUP_HOME", "/../../.rustup"}},
	{path: ".pyenv/bin", mounts: []string{"", "/../libexec", "/../versions", "/../version"}, env: [2]string{"PYENV_ROOT", "/.."}},
	{path: ".pyenv/shims", mounts: []string{"", "/../libexec", "/../versions", "/../version"}, env: [2]string{"PYENV_ROOT", "/.."}},
	{path: ".pyenv/versions/*/bin", mounts: []string{"/.."}},
	{path: ".rbenv/versions/*/bin", mounts: []string{"/.."}},
	{path: ".dotnet", mounts: []string{""}},
}

// userTools returns the mounts, the PATH folders and the variables for the
// tools on the user's PATH.
func userTools(home, pathVar string) (ro []mount, path, env []string) {
	seen := map[string]bool{}
	add := func(p string) {
		// The physical folder must stay below the home folder: a link in
		// ~/.nvm must not show something else.
		p = filepath.Clean(p)
		real, err := filepath.EvalSymlinks(p)
		if err == nil && real == p && !seen[p] {
			seen[p] = true
			ro = append(ro, mount{p, p})
		}
	}
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		home = "\x00"
	}
	for _, dir := range filepath.SplitList(pathVar) {
		if !filepath.IsAbs(dir) {
			continue
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			continue
		}
		if !contains(home, real) {
			for _, sys := range []string{"/usr", "/opt", "/nix"} {
				if contains(sys, real) {
					path = append(path, filepath.Clean(dir))
					break
				}
			}
			continue
		}
		rel := strings.TrimPrefix(real, home+"/")
		for _, t := range homeTools {
			if ok, _ := filepath.Match(t.path, rel); !ok {
				continue
			}
			for _, m := range t.mounts {
				add(real + m)
			}
			path = append(path, real)
			if t.env[0] != "" {
				env = append(env, t.env[0]+"="+filepath.Clean(real+t.env[1]))
			}
			break
		}
	}
	return ro, append(path, "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"), env
}

// goModCache finds the user's Go module cache, or "" when there is none.
func goModCache(home string) string {
	dir := os.Getenv("GOMODCACHE")
	if dir == "" {
		gopath, _, _ := strings.Cut(os.Getenv("GOPATH"), string(os.PathListSeparator))
		if gopath == "" {
			gopath = filepath.Join(home, "go")
		}
		dir = filepath.Join(gopath, "pkg", "mod")
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil || !filepath.IsAbs(dir) || contains(dir, home) {
		return ""
	}
	// Only a real module cache: the variable could name any folder.
	if fi, err := os.Lstat(filepath.Join(dir, "cache", "download")); err != nil || !fi.IsDir() {
		return ""
	}
	return dir
}

// systemArgs mounts the read-only system.
func systemArgs(home string, network bool) []string {
	a := []string{"--proc", "/proc", "--dev", "/dev", "--ro-bind", "/usr", "/usr"}
	for _, d := range []string{"/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32"} {
		if to, err := os.Readlink(d); err == nil {
			a = append(a, "--symlink", to, d)
		} else if _, err := os.Stat(d); err == nil {
			a = append(a, "--ro-bind", d, d)
		}
	}
	a = append(a, "--ro-bind-try", "/opt", "/opt", "--ro-bind-try", "/nix", "/nix")
	for _, pat := range etcFiles {
		if pat == "resolv.conf" && !network {
			continue
		}
		found, _ := filepath.Glob("/etc/" + pat)
		for _, p := range found {
			a = append(a, "--ro-bind-try", p, p)
		}
	}
	for _, p := range etcPrivate {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			a = append(a, "--tmpfs", p)
		}
	}
	// A home folder below a system folder would be visible through it.
	for _, h := range []string{home, physical(home)} {
		for _, sys := range []string{"/usr", "/opt", "/nix"} {
			if h != "" && contains(sys, h) {
				a = append(a, "--tmpfs", h)
			}
		}
	}
	return a
}

func physical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// boxHosts is the user's /etc/hosts without the name of the computer.
func boxHosts() string {
	text, err := os.ReadFile("/etc/hosts")
	if err != nil {
		return "127.0.0.1 localhost\n::1 localhost\n"
	}
	name, _ := os.Hostname()
	return withoutHost(string(text), name)
}

func withoutHost(hosts, name string) string {
	name = strings.ToLower(name)
	short, _, _ := strings.Cut(name, ".")
	if short == "" || short == boxHost {
		return hosts
	}
	var out []string
	for _, line := range strings.Split(hosts, "\n") {
		words := strings.Fields(strings.ToLower(line))
		if hasString(words, name) || hasString(words, short) {
			var keep []string
			for _, w := range words {
				if first, _, _ := strings.Cut(w, "."); first != short {
					keep = append(keep, w)
				}
			}
			if line = strings.Join(keep, " "); len(keep) < 2 {
				continue // only the address is left
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// boxEnv is the whole environment of a command. t is set for a layer that runs
// only git: any other command gets an author that names nobody, so that a commit
// in a test repository still works.
func boxEnv(environ, path, extra []string, t *Turn, network bool) []string {
	env := []string{
		"PATH=" + strings.Join(dedupe(path), ":"), "HOME=" + boxHome, "USER=user", "LOGNAME=user", "SHELL=/bin/bash", "TMPDIR=/tmp",
		"XDG_CACHE_HOME=" + boxCache, "GOCACHE=" + boxCache + "/go-build", "GOPATH=" + boxCache + "/go", "GOMODCACHE=" + boxGoMod, "GOENV=off",
		"npm_config_cache=" + boxCache + "/npm", "npm_config_update_notifier=false", "YARN_CACHE_FOLDER=" + boxCache + "/yarn",
		"PIP_CACHE_DIR=" + boxCache + "/pip", "UV_CACHE_DIR=" + boxCache + "/uv", "CARGO_HOME=" + boxCache + "/cargo", "GRADLE_USER_HOME=" + boxCache + "/gradle",
		"CI=1", "npm_config_yes=true", "GIT_TERMINAL_PROMPT=0", "DEBIAN_FRONTEND=noninteractive", "PAGER=cat", "GIT_PAGER=cat",
	}
	if t == nil {
		t = &Turn{GitName: "user", GitEmail: "user@localhost"}
	}
	if t.GitName != "" {
		env = append(env, "GIT_AUTHOR_NAME="+t.GitName, "GIT_COMMITTER_NAME="+t.GitName)
	}
	if t.GitEmail != "" {
		env = append(env, "GIT_AUTHOR_EMAIL="+t.GitEmail, "GIT_COMMITTER_EMAIL="+t.GitEmail)
	}
	for _, kv := range environ {
		name, val, _ := strings.Cut(kv, "=")
		if hasString(allowedEnv, name) || strings.HasPrefix(name, "LC_") ||
			network && hasString(networkEnv, name) && !strings.Contains(val, "@") {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

func hasString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func dedupe(in []string) []string {
	var out []string
	for _, s := range in {
		if !hasString(out, s) {
			out = append(out, s)
		}
	}
	return out
}
