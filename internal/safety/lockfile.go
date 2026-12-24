package safety

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
)

// PackageLock is what a new package-lock.json says about its packages.
type PackageLock struct {
	// Listed counts all packages, and Added those that are new or have another
	// version or source than before. First says that there was no lock file.
	Listed, Added int
	First         bool
	// Hosts counts the added packages by the server they come from.
	Hosts map[string]int
	// Scripts counts the added packages with an install script.
	Scripts int
	// Odd are the added packages that do not come from a known registry.
	Odd []LockedPackage
}

// LockedPackage is one entry of a lock file. Its texts come from the file.
type LockedPackage struct {
	Path, Version, From, Why string
	Script                   bool
}

// npmRegistry is the server that npm uses without any setting.
const npmRegistry = "registry.npmjs.org"

type lockEntry struct {
	version, resolved, integrity string
	link, bundled, script        bool
}

// IsPackageLock reports a lock file that ReadPackageLock can read.
func IsPackageLock(name string) bool {
	return name == "package-lock.json" || name == "npm-shrinkwrap.json"
}

var errNoLock = errors.New("it has no list of packages")

// readLock reads the keys by their exact names: a struct would also take
// "Resolved", which npm does not read. old holds the addresses of the list that
// npm 6 reads.
func readLock(text []byte) (packages map[string]lockEntry, old map[string]string, err error) {
	var doc, list map[string]json.RawMessage
	if err := json.Unmarshal(text, &doc); err != nil {
		return nil, nil, err
	}
	if len(doc["packages"]) == 0 {
		return nil, nil, errNoLock
	}
	if err := json.Unmarshal(doc["packages"], &list); err != nil {
		return nil, nil, err
	}
	packages, old = map[string]lockEntry{}, map[string]string{}
	for name, raw := range list {
		var e lockEntry
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return nil, nil, err
		}
		for key, to := range map[string]any{"version": &e.version, "resolved": &e.resolved, "integrity": &e.integrity,
			"link": &e.link, "inBundle": &e.bundled, "hasInstallScript": &e.script} {
			if raw := fields[key]; len(raw) > 0 {
				if err := json.Unmarshal(raw, to); err != nil {
					return nil, nil, fmt.Errorf("%s of a package: %w", key, err)
				}
			}
		}
		packages[name] = e
	}
	var walk func(raw json.RawMessage, above string, depth int) error
	walk = func(raw json.RawMessage, above string, depth int) error {
		var list map[string]map[string]json.RawMessage
		if len(raw) == 0 {
			return nil
		}
		if depth > 100 {
			return errNoLock
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return err
		}
		for name, fields := range list {
			var from string
			if r := fields["resolved"]; len(r) > 0 {
				if err := json.Unmarshal(r, &from); err != nil {
					return err
				}
				old[above+"node_modules/"+name] = from
			}
			if err := walk(fields["dependencies"], above+"node_modules/"+name+"/", depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return packages, old, walk(doc["dependencies"], "", 0)
}

// ReadPackageLock compares two versions of a package-lock.json. before is empty
// when there was none. registries are the servers that the project had set.
func ReadPackageLock(before, after []byte, registries []string) (PackageLock, error) {
	out := PackageLock{Hosts: map[string]int{}, First: len(before) == 0}
	now, nowOld, err := readLock(after)
	if err != nil {
		return out, err
	}
	was, wasOld, err := readLock(before)
	if err != nil {
		was, wasOld = nil, nil // then every package counts as added
	}
	for _, name := range slices.Sorted(maps.Keys(now)) {
		e := now[name]
		installed := strings.HasPrefix(name, "node_modules/") || strings.Contains(name, "/node_modules/")
		if !installed && e.resolved == "" && !e.link {
			continue // the project, or a workspace. The link to it is an entry too.
		}
		if !e.link {
			out.Listed++
		}
		if last, ok := was[name]; ok && last == e {
			continue
		}
		if !e.link {
			out.Added++
		}
		if e.script {
			out.Scripts++
		}
		host, why := lockSource(e, registries)
		if why != "" {
			out.Odd = append(out.Odd, LockedPackage{Path: name, Version: e.version, From: e.resolved, Why: why, Script: e.script})
		}
		if host != "" {
			out.Hosts[host]++
		}
	}
	for _, name := range slices.Sorted(maps.Keys(nowOld)) {
		from := nowOld[name]
		if last, ok := wasOld[name]; ok && last == from || now[name].resolved == from {
			continue
		}
		if _, why := lockSource(lockEntry{resolved: from}, registries); why != "" {
			out.Odd = append(out.Odd, LockedPackage{Path: name, From: from, Why: why + ", for npm 6"})
		}
	}
	return out, nil
}

// lockSource returns the server of a package, and why it is no known registry.
func lockSource(e lockEntry, registries []string) (host, why string) {
	switch from := strings.ToLower(e.resolved); {
	case e.link:
		return "", "a folder of this machine"
	case e.resolved == "" && e.bundled:
		return "", "" // it comes in the package above it
	case e.resolved == "":
		return "", "the file does not say where it comes from"
	case strings.HasPrefix(from, "git") || strings.HasPrefix(from, "ssh:"):
		return "", "git"
	case !strings.Contains(from, "://"):
		return "", "a file of this machine"
	}
	u, err := url.Parse(e.resolved)
	if err != nil || u.Host == "" {
		return "", "its address cannot be read"
	}
	host = strings.ToLower(u.Host)
	switch {
	case u.Scheme == "http":
		return host, "plain http, which others on the way can change"
	case u.Scheme != "https":
		return host, "neither https nor a registry"
	case u.User != nil:
		return host, "its address has a user name"
	case strings.HasSuffix(u.Path, ".git"):
		return host, "git"
	case host != npmRegistry && !slices.Contains(registries, host):
		return host, "a server that is no registry of this project"
	}
	return host, ""
}

// String is one line for the user. The names of servers come from the file.
func (l PackageLock) String() string {
	one := func(n int, what string) string {
		if n == 1 {
			return "1 " + what
		}
		return fmt.Sprintf("%d %ss", n, what)
	}
	if l.Added == 0 {
		return one(l.Listed, "package") + " listed, none added"
	}
	parts := []string{one(l.Listed, "package") + " listed"}
	if !l.First {
		parts = []string{one(l.Added, "package") + fmt.Sprintf(" added or changed of %d listed", l.Listed)}
	}
	hosts := slices.SortedFunc(maps.Keys(l.Hosts), func(a, b string) int {
		if l.Hosts[a] != l.Hosts[b] {
			return l.Hosts[b] - l.Hosts[a]
		}
		return strings.Compare(a, b)
	})
	if len(hosts) == 1 && len(l.Odd) == 0 {
		parts = append(parts, "all from "+hosts[0])
	} else {
		const most = 5
		for i, h := range hosts {
			if i == most {
				parts = append(parts, fmt.Sprintf("the rest from %d more servers", len(hosts)-most))
				break
			}
			parts = append(parts, fmt.Sprintf("%d from %s", l.Hosts[h], h))
		}
	}
	if n := len(l.Odd); n > 0 {
		parts = append(parts, fmt.Sprintf("%d not from a known registry", n))
	}
	if l.Scripts > 0 {
		parts = append(parts, fmt.Sprintf("%d with an install script", l.Scripts))
	}
	return strings.Join(parts, ", ")
}

// Registries reads the servers that an .npmrc sets, also those for one scope.
// Nothing else of the file is used: it can hold tokens.
func Registries(npmrc []byte) (hosts []string) {
	lines := bufio.NewScanner(bytes.NewReader(npmrc))
	for lines.Scan() {
		key, value, ok := strings.Cut(lines.Text(), "=")
		key, value = strings.TrimSpace(key), strings.Trim(strings.TrimSpace(value), `"'`)
		if !ok || key != "registry" && !(strings.HasPrefix(key, "@") && strings.HasSuffix(key, ":registry")) || strings.Contains(value, "${") {
			continue
		}
		if u, err := url.Parse(value); err == nil && u.Host != "" {
			hosts = append(hosts, strings.ToLower(u.Host))
		}
	}
	return hosts
}
