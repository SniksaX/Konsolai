package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// The remote hosts that the user allowed for every chat of the web page, for
// each profile. They are in a file of their own beside the secrets: a key of
// config.yaml would stop an older Konsolai, which does not know it.

const alwaysFile = "remote-hosts"

var alwaysMu sync.Mutex

// AlwaysPath is the file with the hosts that need no question.
func AlwaysPath() (string, error) {
	secrets, err := SecretPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(secrets), alwaysFile), nil
}

func readAlways() (path string, hosts map[string][]string, err error) {
	if path, err = AlwaysPath(); err != nil {
		return "", nil, err
	}
	body, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return path, nil, fmt.Errorf("config: %w", err)
	}
	if json.Unmarshal(body, &hosts) != nil || hosts == nil {
		// A damaged file allows nothing. The next answer writes a new one.
		hosts = map[string][]string{}
	}
	return path, hosts, nil
}

// AlwaysHosts lists the hosts of a profile that need no question, sorted.
func AlwaysHosts(profile string) []string {
	_, hosts, err := readAlways()
	if err != nil {
		return nil
	}
	return hosts[profile]
}

// AllowAlways stores that every chat of a profile may use the models of a host.
func AllowAlways(profile, host string) error {
	return changeAlways(profile, host, true)
}

// TakeBackAlways takes that back. Every chat asks again before its next request
// to the host, also one that had a yes of its own.
func TakeBackAlways(profile, host string) error {
	if err := changeAlways(profile, host, false); err != nil {
		return err
	}
	remoteDecision().ForgetYes(host)
	return nil
}

func changeAlways(profile, host string, add bool) error {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return errors.New("config: no host")
	}
	alwaysMu.Lock()
	defer alwaysMu.Unlock()
	path, hosts, err := readAlways()
	if err != nil {
		return err
	}
	at, found := slices.BinarySearch(hosts[profile], host)
	switch {
	case found == add:
		return nil
	case add:
		hosts[profile] = slices.Insert(hosts[profile], at, host)
	default:
		if hosts[profile] = slices.Delete(hosts[profile], at, at+1); len(hosts[profile]) == 0 {
			delete(hosts, profile)
		}
	}
	body, err := json.MarshalIndent(hosts, "", "  ")
	if err != nil {
		return err
	}
	return WriteAtomic(path, append(body, '\n'))
}

// HostAllowed reports that the user allowed this host in the chat, or always.
func (c Config) HostAllowed(chat, host string) bool {
	asked, agreed, _ := remoteDecision().ChatSnapshot(chat, host)
	return c.Privacy.AllowRemote && (agreed || !asked && c.alwaysAllowed(host))
}

// alwaysAllowed reports a stored yes for a host. It is an answer on the web
// page, so a terminal and a run that cannot ask do not use it.
func (c Config) alwaysAllowed(host string) bool {
	d := remoteDecision()
	return d.PerChat() && d.Interactive() && slices.Contains(AlwaysHosts(c.Name), strings.ToLower(host))
}
