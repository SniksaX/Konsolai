package scout

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/redact"
)

// ErrNoAgent is a rename of an id the session never started.
var ErrNoAgent = errors.New("no such agent in this session")

// MaxNameLen caps an agent name in bytes.
const MaxNameLen = 32

// idShape is the shape of an agent id; a name never takes it, so a name can
// not pass for another agent.
var idShape = regexp.MustCompile(`^a[0-9]+$`)

// nameStop are the words a default name skips: question and filler words in
// English and French, which say little about the task.
var nameStop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for with from into that this what where which when how why who
	are was were has have does did can could should would will all any each some its your our their there here
	find list show check look tell give get read see search explain describe about please
	les des une est sont dans pour avec sur par que qui quoi comment trouve trouver liste lister montre
	cherche chercher explique lire`) {
		nameStop[w] = true
	}
}

// AgentNames holds the agent names of one session: the id stays the key
// everywhere, the name is what people read. Names are unique within the
// session and kept in memory only. A nil AgentNames is inert.
type AgentNames struct {
	mu   sync.Mutex
	byID map[string]string
	used map[string]string // name -> id
}

// NewAgentNames starts an empty session name set.
func NewAgentNames() *AgentNames {
	return &AgentNames{byID: map[string]string{}, used: map[string]string{}}
}

// Name is the agent's current name, empty when the id has none.
func (n *AgentNames) Name(id string) string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.byID[id]
}

// Assign gives the agent its default name, from the task (two or three words,
// slug style, made unique with a -2, -3 suffix) or the id itself. An agent
// that already has a name keeps it.
func (n *AgentNames) Assign(id, task string) string {
	if n == nil {
		return ""
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if name, ok := n.byID[id]; ok {
		return name
	}
	name := taskSlug(task)
	if name == "" {
		name = id
	}
	name = n.uniqueLocked(name, id)
	n.byID[id] = name
	n.used[name] = id
	return name
}

// Rename sets the agent's name: it is slugged and capped, must not be empty,
// shaped like an id or taken by another agent of the session.
func (n *AgentNames) Rename(id, name string) (string, error) {
	if n == nil {
		return "", ErrNoAgent
	}
	slug := slugWords(strings.Fields(nameFold(name)), 0)
	if slug == "" {
		return "", errors.New("name must have a letter or digit")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	old, ok := n.byID[id]
	if !ok {
		return "", fmt.Errorf("%s: %w", id, ErrNoAgent)
	}
	if slug == old {
		return slug, nil
	}
	if idShape.MatchString(slug) && slug != id {
		return "", fmt.Errorf("%s is another agent's id", slug)
	}
	if other, taken := n.used[slug]; taken && other != id {
		return "", fmt.Errorf("name %s is taken by %s", slug, other)
	}
	delete(n.used, old)
	n.byID[id] = slug
	n.used[slug] = id
	return slug, nil
}

func (n *AgentNames) uniqueLocked(name, id string) string {
	if other, taken := n.used[name]; !taken || other == id {
		return name
	}
	for i := 2; ; i++ {
		suffix := fmt.Sprintf("-%d", i)
		base := name
		if len(base)+len(suffix) > MaxNameLen {
			base = strings.TrimRight(capBytes(base, MaxNameLen-len(suffix)), "-")
		}
		cand := base + suffix
		if _, taken := n.used[cand]; !taken {
			return cand
		}
	}
}

// taskSlug is the default name of a task: its first three telling words
// (stop words and words under three letters left out), masked first so a
// secret in the task never becomes a name. Fewer than two words give "".
func taskSlug(task string) string {
	var words []string
	for _, w := range strings.Fields(nameFold(redact.String(task))) {
		if len([]rune(w)) < 3 || nameStop[w] || strings.Contains(w, "redacted") {
			continue
		}
		words = append(words, w)
		if len(words) == 3 {
			break
		}
	}
	if len(words) < 2 {
		return ""
	}
	return slugWords(words, 3)
}

// nameFold lowercases s and turns every rune that is not a letter or digit
// into a space.
func nameFold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return ' '
	}, s)
}

// slugWords joins words with "-" (at most max words when max > 0), capped at
// MaxNameLen bytes on a word or rune border.
func slugWords(words []string, max int) string {
	if max > 0 && len(words) > max {
		words = words[:max]
	}
	out := ""
	for _, w := range words {
		next := w
		if out != "" {
			next = out + "-" + w
		}
		if len(next) > MaxNameLen {
			if out == "" {
				return capBytes(w, MaxNameLen)
			}
			break
		}
		out = next
	}
	return out
}

// capBytes cuts s to at most n bytes on a rune border.
func capBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }
