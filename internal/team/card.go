package team

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Card describes a team. The user writes and edits it. The lead may change it too,
// but only inside the limits that the user set, see Card.asks.
type Card struct {
	Name    string   `yaml:"name"`
	Goal    string   `yaml:"goal"`
	Lead    Member   `yaml:"lead"`
	Workers []Member `yaml:"workers"`
	Limits  Limits   `yaml:"limits"`
}

// Member is the lead or a worker.
type Member struct {
	Name   string `yaml:"name,omitempty"`
	Role   string `yaml:"role,omitempty"`
	Model  string `yaml:"model"`
	Effort string `yaml:"effort,omitempty"`
	// Tools are names. A worker without any has those of the files and the shell. One
	// with web_fetch or web_search has only these and does not see the project.
	Tools []string `yaml:"tools,omitempty"`
	// Money is the most that this member may use, in dollars. 0 has no limit of
	// its own.
	Money float64 `yaml:"money,omitempty"`
}

// Limits hold for one run.
type Limits struct {
	// Money is in dollars, for the lead and all workers together.
	Money float64 `yaml:"money"`
	// Workers is how many the team may have.
	Workers int `yaml:"workers"`
	// Tries is how often one task may fail before it is given up.
	Tries int `yaml:"tries"`
}

// LeadName is the name of the lead in the state and the texts.
const LeadName = "lead"

const leadName = LeadName

// Names are those of the lead and the workers.
func (c Card) Names() []string {
	var out []string
	for _, m := range c.members() {
		out = append(out, m.Name)
	}
	return out
}

// maxWorkers bounds the user's own limit.
const maxWorkers = 8

var workerTools = []string{"read_file", "list_dir", "find_files", "search", "outline", "write_file", "edit_file", "run_shell"}

// simpleName is a name that can stand in a branch, a file name and a table.
var simpleName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)

// ParseCard reads a card. An unknown key is an error, so a typing mistake in a
// limit is not a missing limit.
func ParseCard(text []byte) (Card, error) {
	var c Card
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("team card: %w", err)
	}
	if err := dec.Decode(new(Card)); !errors.Is(err, io.EOF) {
		return c, errors.New("team card: one file holds one card")
	}
	return c, c.check(nil)
}

// check says what is wrong with a card. settings are the kinds of tools that the
// user's settings name.
func (c Card) check(settings map[string]Reach) error {
	bad := func(format string, args ...any) error { return fmt.Errorf("team card: "+format, args...) }
	switch {
	case !simpleName.MatchString(c.Name):
		return bad("name must be small letters, digits and -, such as shop-team")
	case strings.TrimSpace(c.Goal) == "":
		return bad("goal is missing")
	case !(c.Limits.Money > 0 && c.Limits.Money <= 1000):
		return bad("limits.money must be above 0 and at most 1000 dollars")
	case c.Limits.Workers < 1 || c.Limits.Workers > maxWorkers:
		return bad("limits.workers must be 1 to %d", maxWorkers)
	case c.Limits.Tries < 1 || c.Limits.Tries > 10:
		return bad("limits.tries must be 1 to 10")
	case len(c.Workers) == 0:
		return bad("there is no worker")
	case len(c.Workers) > c.Limits.Workers:
		return bad("%d workers, and limits.workers is %d", len(c.Workers), c.Limits.Workers)
	}
	seen := map[string]bool{}
	for _, m := range c.members() {
		switch {
		case !simpleName.MatchString(m.Name):
			return bad("the name %q must be small letters, digits and -", m.Name)
		case seen[m.Name]:
			return bad("the name %q is taken", m.Name)
		case strings.TrimSpace(m.Model) == "":
			return bad("%s has no model", m.Name)
		case !(m.Money >= 0):
			return bad("the money of %s is below 0", m.Name)
		case bothSides(m.tools(), settings):
			return bad("%s can see the project and reads what strangers write, such as web pages. Give web_fetch and web_search to a worker that has nothing else", m.Name)
		case m.web(settings) && slices.ContainsFunc(m.tools(), func(t string) bool { r := reachOf(t, settings); return !r.Stranger || r.Kind != Reads }):
			return bad("%s reads what strangers write, so it can have only tools for that", m.Name)
		}
		seen[m.Name] = true
	}
	return nil
}

// tools are the names a member has. Those of the lead come on top of the tools of
// its turn, which see the project.
func (m Member) tools() []string {
	if m.Name == leadName {
		return append(slices.Clone(workerTools), m.Tools...)
	}
	if len(m.Tools) == 0 {
		return workerTools
	}
	return m.Tools
}

// web reports a worker that reads what strangers write. It never sees the project.
func (m Member) web(settings map[string]Reach) bool {
	return slices.ContainsFunc(m.tools(), func(t string) bool { r := reachOf(t, settings); return r.Stranger && r.Kind == Reads })
}

// members are the lead and the workers.
func (c Card) members() []Member {
	lead := c.Lead
	lead.Name = leadName
	return append([]Member{lead}, c.Workers...)
}

func (c Card) member(name string) (Member, bool) {
	if name == leadName {
		m := c.Lead
		m.Name = leadName
		return m, true
	}
	for _, m := range c.Workers {
		if m.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

// asks lists what of a change by the lead needs the user's yes: more money, more
// workers, more tries, a new provider, or more access for somebody. Nothing means
// that the change stays inside the limits. approved are the providers the user
// agreed to, and provider says whose model it is.
func (c Card) asks(next Card, provider func(model string) string, approved map[string]bool) []string {
	var out []string
	more := func(what string, was, is float64) {
		if is > was {
			out = append(out, fmt.Sprintf("%s: %g instead of %g", what, is, was))
		}
	}
	more("money for the run", c.Limits.Money, next.Limits.Money)
	more("workers", float64(c.Limits.Workers), float64(next.Limits.Workers))
	more("tries", float64(c.Limits.Tries), float64(next.Limits.Tries))
	hosts := map[string]bool{}
	for _, m := range next.members() {
		if p := provider(m.Model); p != "" && !approved[p] && !hosts[p] {
			hosts[p] = true
			out = append(out, fmt.Sprintf("a new provider: %s, for %s", p, m.Name))
		}
		old, known := c.member(m.Name)
		if known {
			if old.Money > 0 && (m.Money == 0 || m.Money > old.Money) {
				out = append(out, "more money for "+m.Name)
			}
			for _, t := range m.tools() {
				if !slices.Contains(old.tools(), t) {
					out = append(out, fmt.Sprintf("more access for %s: %s", m.Name, t))
				}
			}
			continue
		}
		// A new worker may have what one other worker has. Tools of two workers in
		// one hand are more than each of them had.
		if !slices.ContainsFunc(c.Workers, func(w Member) bool {
			return !slices.ContainsFunc(m.tools(), func(t string) bool { return !slices.Contains(w.tools(), t) })
		}) {
			out = append(out, fmt.Sprintf("more access for the new worker %s: %s", m.Name, strings.Join(m.tools(), ", ")))
		}
	}
	return out
}
