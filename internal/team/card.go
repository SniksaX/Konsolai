package team

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/SniksaX/Konsolai/internal/tools"
)

// Card describes a team. The user writes and edits it, as a YAML file or in the page.
// The lead may change it too, but only inside the limits that the user set, see
// Card.asks.
type Card struct {
	// Name is the short internal name. Title is what people read, or "".
	Name  string `yaml:"name" json:"name"`
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	Goal  string `yaml:"goal" json:"goal"`
	// Words are what the user wrote when the team was made, or "". Only the lead gets them.
	Words   string   `yaml:"words,omitempty" json:"words,omitempty"`
	Lead    Member   `yaml:"lead" json:"lead"`
	Workers []Member `yaml:"workers" json:"workers"`
	Limits  Limits   `yaml:"limits" json:"limits"`
	// Fixed says that the lead may not change the card at all.
	Fixed bool `yaml:"fixed,omitempty" json:"fixed,omitempty"`
	// Starts says that a general lead may start teams, after the user agreed to its plan.
	Starts bool `yaml:"starts,omitempty" json:"starts,omitempty"`
}

// Member is the lead or a worker.
type Member struct {
	Name   string `yaml:"name,omitempty" json:"name,omitempty"`
	Title  string `yaml:"title,omitempty" json:"title,omitempty"`
	Role   string `yaml:"role,omitempty" json:"role,omitempty"`
	Model  string `yaml:"model" json:"model"`
	Effort string `yaml:"effort,omitempty" json:"effort,omitempty"`
	// May is what a worker may do, in one word. Tools names single tools instead.
	May May `yaml:"may,omitempty" json:"may,omitempty"`
	// Tools are names. A worker without any and without May has those of the files and
	// the shell. One with web_fetch or web_search has only these and does not see the
	// project.
	Tools []string `yaml:"tools,omitempty" json:"tools,omitempty"`
	// MCP names servers of the settings. The lead has none of its own: it gets those of
	// its workers that show nothing of strangers.
	MCP []string `yaml:"mcp,omitempty" json:"mcp,omitempty"`
	// Money is the most that this member may use, in dollars. 0 has no limit of
	// its own.
	Money float64 `yaml:"money,omitempty" json:"money,omitempty"`
}

// May is what a worker may do.
type May string

const (
	// MayRead sees the project and writes notes about it.
	MayRead May = "reads"
	// MayChange sees the project and changes files in its own copy. It decides how the pages
	// that it makes look, and opens them in a browser in the sandbox while it works.
	MayChange May = "changes"
	// MayWeb reads the web and never sees the project.
	MayWeb May = "web"
)

// UnmarshalText reads the word. "designs" is an older word for a worker that builds.
func (m *May) UnmarshalText(text []byte) error {
	if *m = May(text); *m == "designs" {
		*m = MayChange
	}
	return nil
}

var mayTools = map[May][]string{
	MayRead:   {"read_file", "list_dir", "find_files", "search", "outline"},
	MayChange: workerTools,
	MayWeb:    {"web_fetch", tools.WebSearchName},
}

// Known is what the user's settings say about tools and servers.
type Known struct {
	Reach map[string]Reach
	// Servers are the MCP servers that are switched on. The value says whether people
	// that the user does not know can write what the server shows. nil leaves the
	// servers of a card unchecked.
	Servers map[string]bool
	// NoFolder says that the team has no folder, so nobody can change files.
	NoFolder bool
}

// Limits hold for one run.
type Limits struct {
	// Money is in dollars, for the lead and all workers together.
	Money float64 `yaml:"money" json:"money"`
	// Workers is how many the team may have.
	Workers int `yaml:"workers" json:"workers"`
	// Tries is how often one task may fail before it is given up.
	Tries int `yaml:"tries" json:"tries"`
	// AllTeams is the most that the teams of one plan of a general lead may use together.
	AllTeams float64 `yaml:"all_teams,omitempty" json:"all_teams,omitempty"`
}

// DefaultLimits are those of a new card in the page.
var DefaultLimits = Limits{Money: 5, Workers: 4, Tries: 3}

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

const (
	// MaxWorkers bounds the user's own limit.
	MaxWorkers = 8
	// maxTitle is the longest name that people read.
	maxTitle = 40
)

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
	return c, c.Check(Known{})
}

// Named makes the short internal names from the names that people read. They are
// unique in the team, and none is that of the lead.
func (c Card) Named() Card {
	c.Title = strings.TrimSpace(c.Title)
	c.Name = slug(c.Title, "team")
	c.Lead.Name, c.Lead.Title = "", ""
	c.Workers = slices.Clone(c.Workers)
	taken := map[string]bool{leadName: true}
	for i := range c.Workers {
		w := &c.Workers[i]
		w.Title = strings.TrimSpace(w.Title)
		base := slug(w.Title, "worker")
		w.Name = base
		for n := 2; taken[w.Name]; n++ {
			w.Name = fmt.Sprintf("%s-%d", base, n)
		}
		taken[w.Name] = true
	}
	return c
}

// slug is a simpleName made from free text. It leaves room for a number behind it.
func slug(text, otherwise string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return otherwise
	}
	if out[0] <= '9' {
		out = otherwise + "-" + out
	}
	return strings.TrimRight(out[:min(len(out), 27)], "-")
}

// Shown is the name that people read.
func (c Card) Shown() string { return cmp.Or(c.Title, c.Name) }

// Shown is the name that people read.
func (m Member) Shown() string {
	if m.Name == leadName {
		return "The lead"
	}
	return cmp.Or(m.Title, m.Name)
}

// goodTitle is free text in one line.
func goodTitle(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= maxTitle && !strings.ContainsFunc(s, unicode.IsControl)
}

// MaxWords is the longest description of a job, in characters.
const MaxWords = 8000

// GoodName reports a name that people can read: one line that is not empty.
func GoodName(s string) bool { return strings.TrimSpace(s) != "" && goodTitle(s) }

// GoodText reports free text that can be stored. It can have more than one line.
func GoodText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// Check says what is wrong with a card. It is the same for a file and for a card of
// the page.
func (c Card) Check(k Known) error {
	bad := func(format string, args ...any) error { return fmt.Errorf("team card: "+format, args...) }
	switch {
	case !goodTitle(c.Title):
		return bad("the name of the team must be one line of at most %d characters", maxTitle)
	case !simpleName.MatchString(c.Name):
		return bad("name must be small letters, digits and -, such as shop-team")
	case strings.TrimSpace(c.Goal) == "":
		return bad("goal is missing: say what the team is for")
	case !GoodText(c.Goal):
		return bad("goal has a character that cannot be stored. Write it again without it")
	case !GoodText(c.Words) || utf8.RuneCountInString(c.Words) > MaxWords:
		return bad("what you wrote about the team must be at most %d characters that can be stored", MaxWords)
	case !(c.Limits.Money > 0 && c.Limits.Money <= 1000):
		return bad("limits.money, the money for one run, must be above 0 and at most 1000 dollars")
	case c.Limits.Workers < 1 || c.Limits.Workers > MaxWorkers:
		return bad("limits.workers must be 1 to %d", MaxWorkers)
	case c.Limits.Tries < 1 || c.Limits.Tries > 10:
		return bad("limits.tries must be 1 to 10")
	case c.Starts || c.Limits.AllTeams != 0:
		return bad("only a general lead starts teams")
	case len(c.Workers) == 0:
		return bad("there is no worker")
	case len(c.Workers) > c.Limits.Workers:
		return bad("%d workers, and limits.workers is %d", len(c.Workers), c.Limits.Workers)
	case c.Lead.May != "" || len(c.Lead.MCP) > 0:
		return bad("the lead has the tools of its turn and the servers of its workers; it takes no may and no mcp")
	}
	seen := map[string]bool{}
	for _, m := range c.members() {
		switch {
		case !goodTitle(m.Title):
			return bad("the name of a worker must be one line of at most %d characters", maxTitle)
		case !simpleName.MatchString(m.Name):
			return bad("the name %q must be small letters, digits and -", m.Name)
		case seen[m.Name]:
			return bad("the name %q is taken", m.Name)
		case !GoodText(m.Role):
			return bad("the job of %s has a character that cannot be stored. Write it again without it", m.Shown())
		case !GoodText(strings.Join(m.Tools, "")):
			return bad("a tool of %s has a character that cannot be stored", m.Shown())
		case strings.TrimSpace(m.Model) == "":
			return bad("%s has no model", m.Shown())
		case !(m.Money >= 0):
			return bad("the money of %s is below 0", m.Shown())
		case m.May != "" && mayTools[m.May] == nil:
			return bad("may of %s must be reads, changes or web", m.Shown())
		case m.May != "" && len(m.Tools) > 0:
			return bad("%s has may and tools; take one of them", m.Shown())
		case bothSides(m.tools(), k.Reach):
			return bad("%s can see the project and reads what strangers write, such as web pages. Give web_fetch and web_search to a worker that has nothing else", m.Shown())
		case m.web(k.Reach) && slices.ContainsFunc(m.tools(), func(t string) bool { r := reachOf(t, k.Reach); return !r.Stranger || r.Kind != Reads }):
			return bad("%s reads what strangers write, so it can have only tools for that", m.Shown())
		case k.NoFolder && m.Name != leadName && slices.ContainsFunc(m.tools(), func(t string) bool { return reachOf(t, k.Reach).Kind == Changes }):
			return bad("%s changes files, and this team has no folder. Without a folder a worker can only read and write notes", m.Shown())
		}
		if err := m.checkServers(k); err != nil {
			return bad("%w", err)
		}
		seen[m.Name] = true
	}
	return nil
}

// ProjectModels are the models of the members that see the project, each once.
func (c Card) ProjectModels() []string {
	var out []string
	for _, m := range c.members() {
		if !m.web(nil) && !slices.Contains(out, m.Model) {
			out = append(out, m.Model)
		}
	}
	return out
}

// checkServers holds the MCP servers of a member to the same rule as its tools: nobody
// has private data and text of strangers in one hand. A server that only the user and
// their team write to shows private data.
func (m Member) checkServers(k Known) error {
	for i, name := range m.MCP {
		if slices.Contains(m.MCP[:i], name) {
			return fmt.Errorf("%s has the server %s twice", m.Shown(), name)
		}
		if k.Servers == nil {
			continue
		}
		strangers, ok := k.Servers[name]
		switch {
		case !ok:
			return fmt.Errorf("%s has the server %s, which is not in the settings or is switched off", m.Shown(), name)
		case strangers && !m.web(k.Reach):
			return fmt.Errorf("%s sees the project, and people you don't know can write what %s shows. Only a worker that reads the web can have it, or change the answer in the settings of %s", m.Shown(), name, name)
		case !strangers && m.web(k.Reach):
			return fmt.Errorf("%s reads what strangers write, and %s shows data of yours. Give %s to a worker that sees the project", m.Shown(), name, name)
		}
	}
	return nil
}

// tools are the names a member has. Those of the lead come on top of the tools of
// its turn, which see the project.
func (m Member) tools() []string {
	if m.Name == leadName {
		return append(slices.Clone(workerTools), m.Tools...)
	}
	if m.May != "" {
		return mayTools[m.May]
	}
	if len(m.Tools) == 0 {
		return workerTools
	}
	return m.Tools
}

// access are the tools and the servers of a member.
func (m Member) access() []string {
	out := slices.Clone(m.tools())
	for _, s := range m.MCP {
		out = append(out, "server "+s)
	}
	return out
}

// web reports a worker that reads what strangers write. It never sees the project.
func (m Member) web(settings map[string]Reach) bool {
	return slices.ContainsFunc(m.tools(), func(t string) bool { r := reachOf(t, settings); return r.Stranger && r.Kind == Reads })
}

// changes reports a worker whose files are joined. The others make notes.
func (m Member) changes(settings map[string]Reach) bool {
	return !m.web(settings) && slices.ContainsFunc(m.tools(), func(t string) bool { return reachOf(t, settings).Kind == Changes })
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
			for _, t := range m.access() {
				if !slices.Contains(old.access(), t) {
					out = append(out, fmt.Sprintf("more access for %s: %s", m.Name, t))
				}
			}
			continue
		}
		// A new worker may have what one other worker has. Tools of two workers in
		// one hand are more than each of them had.
		if !slices.ContainsFunc(c.Workers, func(w Member) bool {
			return !slices.ContainsFunc(m.access(), func(t string) bool { return !slices.Contains(w.access(), t) })
		}) {
			out = append(out, fmt.Sprintf("more access for the new worker %s: %s", m.Name, strings.Join(m.access(), ", ")))
		}
	}
	return out
}
