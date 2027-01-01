package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/redact"
)

// WebSearchName is the tool that searches the web.
const WebSearchName = "web_search"

const (
	searchCount    = 5
	searchMaxCount = 10
	searchQueryMax = 300 // characters that leave the machine
	searchTextMax  = 600 // characters of one result
	searchTitleMax = 200
)

// Search is the web search of one turn. The scouts of the turn share it, so a
// no of the user counts for them too.
type Search struct {
	Provider   string // config.SearchExa or config.SearchSearxng
	SearxngURL string
	// AllowRemote is privacy.allow_remote.
	AllowRemote bool
	// MaxResults is tools.web.results; 0 is no cap.
	MaxResults int
	// ExaURL is another address for the tests; "" is the real one.
	ExaURL string
	// Chat names the chat whose answer counts, see config.RemoteScope; nil in a
	// terminal.
	Chat func() string
	off  atomic.Bool
}

func (s *Search) chat() string {
	if s.Chat == nil {
		return ""
	}
	return s.Chat()
}

// NewSearch returns the web search that the config wants, or nil for none.
func NewSearch(c config.Config) *Search {
	provider := c.WebSearch()
	if !c.WebOn() || provider == config.SearchOff {
		return nil
	}
	return &Search{Provider: provider, SearxngURL: strings.TrimSpace(c.Tools.Web.SearxngURL),
		AllowRemote: c.Privacy.AllowRemote, MaxResults: c.Tools.Web.Results}
}

// Every error says what to do next.
var (
	errSearchRefused = errors.New("the user said no to web search, so it is off for this turn; go on without it and say what you could not look up")
	errNoSearxngURL  = errors.New("web search uses SearXNG, but tools.web.searxng_url is not a web address; the user can set it with /set web searxng_url <url>, or use /set web search exa")
)

// Ask returns the question that the user must answer before the words of this
// search leave the machine: nil when there is nothing to ask. An error says why
// it cannot happen at all.
func (a *WebSearchAction) Ask(ctx context.Context) (*interaction.Question, error) {
	s := a.search
	if s.off.Load() {
		return nil, errSearchRefused
	}
	name, host := "Exa", exaName
	if s.Provider == config.SearchSearxng {
		u, err := url.Parse(s.SearxngURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return nil, errNoSearxngURL
		}
		if a.local = hostLocal(ctx, u.Hostname()); a.local {
			a.allowed = true
			return nil, nil
		}
		name, host = u.Host, u.Host
	}
	if !s.AllowRemote {
		return nil, fmt.Errorf("privacy.allow_remote is false, so no search may go to %s; go on without it. A SearXNG server on this machine or in the private network still works (tools.web.searxng_url)", host)
	}
	a.consent = "search " + host
	if _, agreed, _ := config.Runtime().Remote().ChatSnapshot(s.chat(), a.consent); agreed {
		a.allowed = true
		return nil, nil
	}
	q := interaction.SearchQuestion(name, host, a.query)
	return &q, nil
}

// Answered takes the answer to the question of Ask. A yes counts for this chat,
// in a terminal for this process, and a no for this turn.
func (a *WebSearchAction) Answered(yes bool) {
	if !yes {
		a.search.off.Store(true)
		return
	}
	// Its own name in the store: a yes to searches is no yes to a model there.
	config.Runtime().Remote().RememberChat(a.search.chat(), a.consent, true)
	a.allowed = true
}

type webSearchTool struct {
	search *Search
	busy   Busy
}

func (t *webSearchTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Type: "function", Function: llm.FunctionSpec{
		Name: WebSearchName,
		Description: "Search the web. Returns title, address and a short text of each result; open a page with web_fetch when you need more of it. " +
			"The words leave this machine: never put secrets, private names or file contents into the query.",
		Parameters: WithDescription(`{"type":"object","properties":{"query":{"type":"string","description":"What to find, in a few words. At most 300 characters."},"count":{"type":"integer","minimum":1,"maximum":10,"description":"How many results. Defaults to 5."}},"required":["query"]}`),
	}}
}

type webSearchArgs struct {
	Described
	Query string `json:"query"`
	Count int    `json:"count"`
}

// WebSearchAction is one search. The agent asks the user first, see Ask.
type WebSearchAction struct {
	search  *Search
	query   string
	count   int
	busy    Busy
	consent string // the name of the user's answer in the store
	allowed bool   // the words may leave
	local   bool   // they stay in the private network
}

func (t *webSearchTool) Prepare(rawArgs string) (Action, error) {
	var args webSearchArgs
	dec := json.NewDecoder(strings.NewReader(rawArgs))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&args); err != nil {
		return nil, fmt.Errorf("tools: decode web_search: %w", err)
	}
	// Masked before the cut: half of a key no longer looks like one.
	query := cutText(collapseSpace(redact.String(args.Query)), searchQueryMax)
	if query == "" {
		return nil, errors.New("tools: web_search: query is required")
	}
	count := args.Count
	if count <= 0 {
		count = searchCount
	}
	count = min(count, searchMaxCount)
	if most := t.search.MaxResults; most > 0 {
		count = min(count, most)
	}
	return &WebSearchAction{search: t.search, query: query, count: count, busy: t.busy}, nil
}

func (a *WebSearchAction) Summary() string  { return "search the web: " + a.query }
func (a *WebSearchAction) Preview() string  { return "" }
func (a *WebSearchAction) Kind() ActionKind { return ReadOnly }

// webResult is one hit of a search.
type webResult struct{ title, url, text string }

func (a *WebSearchAction) Run(ctx context.Context) (Result, error) {
	fail := func(err error) (Result, error) {
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		return Result{Output: "error: " + err.Error(), IsError: true}, nil
	}
	if !a.allowed {
		q, err := a.Ask(ctx)
		if err != nil {
			return fail(err)
		}
		if q != nil {
			return fail(errors.New("the user must allow web search first, and nobody can answer here, so nothing was searched; go on without it. " +
				"The user can allow it in a chat, or use a SearXNG server in the private network (tools.web.searxng_url)"))
		}
	}
	if a.busy != nil {
		defer a.busy("searching the web")()
	}
	find := a.exa
	if a.search.Provider == config.SearchSearxng {
		find = a.searxng
	}
	found, err := find(ctx)
	if err != nil {
		return fail(err)
	}
	var b strings.Builder
	n := 0
	for _, r := range found {
		u, err := url.Parse(strings.TrimSpace(r.url))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		if n++; n > 1 {
			b.WriteString("\n\n")
		}
		title := cutText(collapseSpace(r.title), searchTitleMax)
		if title == "" {
			title = u.Host
		}
		fmt.Fprintf(&b, "%d. %s\n   %s", n, title, u)
		if text := cutText(collapseSpace(r.text), searchTextMax); text != "" {
			b.WriteString("\n   " + text)
		}
		if n == a.count {
			break
		}
	}
	if n == 0 {
		return Result{Output: "No results. Try other or fewer words.", Meta: "no results"}, nil
	}
	out := fenceWeb("search", a.query, b.String())
	meta := fmt.Sprintf("%d results", n)
	if n == 1 {
		meta = "1 result"
	}
	return Result{Output: out, Meta: meta, Bytes: len(out), Lines: strings.Count(out, "\n")}, nil
}

// cutText keeps the first characters of a text.
func cutText(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most]))
	}
	return s
}

// searchHTTPError is what a status other than 200 means for a search.
func searchHTTPError(server string, status int) error {
	if status >= 300 && status < 400 {
		return fmt.Errorf("%s sent the search on to another address, which is not followed; the address in the settings must be the final one", server)
	}
	return fmt.Errorf("%s answered HTTP %d (%s); try once more later, or go on without the search", server, status, http.StatusText(status))
}
