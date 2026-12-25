package tools

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"syscall"

	"github.com/SniksaX/Konsolai/internal/config"
)

const (
	exaURL = "https://mcp.exa.ai/mcp"
	// exaName is how the user sees who gets the words.
	exaName = "exa.ai"
	// exaObjective is required by Exa. It never holds text of the user.
	exaObjective = "Find pages that answer the query."
)

const exaLimit = "Exa's limit is reached; wait a few minutes, or go on without the search. " +
	"The user can add an Exa key with /set web key, or use a SearXNG server with /set web search searxng"

type dialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// ipv4Dial connects to one host over IPv4 only: without a key Exa answers 403
// to IPv6.
func ipv4Dial(host string, dial dialFunc) dialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if h, _, err := net.SplitHostPort(addr); err == nil && strings.EqualFold(h, host) {
			network = "tcp4"
		}
		return dial(ctx, network, addr)
	}
}

// privateDial refuses a public address: nobody was asked about the search.
func privateDial(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(strings.Split(host, "%")[0]); ip == nil || !ipRestricted(ip) {
		return errors.New("the address is not private any more")
	}
	return nil
}

// hostLocal reports a name that has private addresses only.
func hostLocal(ctx context.Context, host string) bool {
	ips, err := lookupIPs(ctx, host)
	for _, ip := range ips {
		if !ipRestricted(ip) {
			return false
		}
	}
	return err == nil && len(ips) > 0
}

// searchClient follows no redirect: it could take the words, or the key, to a
// host that nobody was asked about.
func searchClient(tr *http.Transport) *http.Client {
	tr.DisableKeepAlives = true
	return &http.Client{Timeout: webFetchTimeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// reachError is a request without an answer. The address is left out: it holds
// the words.
func reachError(server string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("cannot reach %s: %v; check the connection, or go on without the search", server, err)
}

type exaReply struct {
	Result *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	} `json:"result"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// exa calls the search tool of Exa's MCP server, with the user's key when the
// secrets file has one.
func (a *WebSearchAction) exa(ctx context.Context) ([]webResult, error) {
	address := a.search.ExaURL
	if address == "" {
		address = exaURL
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{
		"name": "web_search_exa", "arguments": map[string]any{"query": a.query, "objective": exaObjective, "numResults": a.count}}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("User-Agent", "konsolai")
	key, _ := config.ReadSecret(config.SearchKeyName)
	if key != "" {
		req.Header.Set("x-api-key", key)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = ipv4Dial(req.URL.Hostname(), (&net.Dialer{Timeout: webFetchTimeout}).DialContext)
	resp, err := searchClient(tr).Do(req)
	if err != nil {
		if key != "" {
			// Go names a bad header value in its error.
			return nil, errors.New(strings.ReplaceAll(reachError("Exa", err).Error(), key, "[key]"))
		}
		return nil, reachError("Exa", err)
	}
	defer resp.Body.Close()
	switch code := resp.StatusCode; {
	case code == http.StatusTooManyRequests:
		return nil, errors.New(exaLimit)
	case (code == http.StatusUnauthorized || code == http.StatusForbidden) && key != "":
		return nil, errors.New("Exa refused the key; the user can store another one with /set web key, or use a SearXNG server with /set web search searxng")
	case code == http.StatusForbidden:
		return nil, errors.New("Exa refused the search; without a key it answers only over IPv4, so a proxy or VPN can be the reason. " +
			"The user can add an Exa key with /set web key, or use a SearXNG server with /set web search searxng")
	case code != http.StatusOK:
		return nil, searchHTTPError("Exa", code)
	}
	reply, err := readExa(io.LimitReader(resp.Body, webFetchMax))
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	if reply.Result != nil {
		for _, c := range reply.Result.Content {
			if c.Type == "text" {
				text.WriteString(c.Text + "\n")
			}
		}
	}
	if reply.Error != nil || reply.Result.IsError {
		// Its text is not repeated: it can name the key.
		why := strings.ToLower(text.String())
		if reply.Error != nil {
			why = strings.ToLower(reply.Error.Message)
		}
		if strings.Contains(why, "rate limit") || strings.Contains(why, "429") {
			return nil, errors.New(exaLimit)
		}
		return nil, errors.New("Exa could not do this search; try other words once, or go on without it")
	}
	return exaResults(text.String()), nil
}

// readExa reads the one answer: plain JSON, or the first event with an answer.
func readExa(r io.Reader) (exaReply, error) {
	in := bufio.NewReader(r)
	var data strings.Builder
	parse := func() (reply exaReply, ok bool) {
		err := json.Unmarshal([]byte(data.String()), &reply)
		return reply, err == nil && (reply.Result != nil || reply.Error != nil)
	}
	for {
		line, err := in.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		field, value, _ := strings.Cut(line, ":")
		switch {
		case field == "data":
			data.WriteString(strings.TrimPrefix(value, " ") + "\n")
		case line == "":
			if reply, ok := parse(); ok {
				return reply, nil
			}
			data.Reset()
		case field != "event" && field != "id" && field != "retry" && field != "":
			data.WriteString(line + "\n") // plain JSON
		}
		if err != nil {
			if reply, ok := parse(); ok {
				return reply, nil
			}
			return exaReply{}, errors.New("the answer of Exa could not be read; try once more later, or go on without the search")
		}
	}
}

// exaStart is where a result starts. A page's own text can hold "---" or
// "Title:" too, so all the lines must be there.
var exaStart = regexp.MustCompile(`(?m)(?:\A\s*|^---[ \t]*\n[ \t]*\n)Title:[ \t]*(.*)\nURL:[ \t]*(\S*)[ \t]*$`)

func exaResults(text string) (out []webResult) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	starts := exaStart.FindAllStringSubmatchIndex(text, -1)
	for i, m := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		_, body, _ := strings.Cut(text[m[1]:end], "\nHighlights:")
		out = append(out, webResult{title: text[m[2]:m[3]], url: text[m[4]:m[5]], text: body})
	}
	return out
}

// searxng asks the user's own SearXNG server.
func (a *WebSearchAction) searxng(ctx context.Context) ([]webResult, error) {
	u, err := url.Parse(a.search.SearxngURL)
	if err != nil {
		return nil, errNoSearxngURL
	}
	u = u.JoinPath("search")
	u.RawQuery = url.Values{"q": {a.query}, "format": {"json"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errNoSearxngURL
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "konsolai")
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if a.local {
		tr.Proxy = nil
		tr.DialContext = (&net.Dialer{Timeout: webFetchTimeout, Control: privateDial}).DialContext
	}
	resp, err := searchClient(tr).Do(req)
	if err != nil {
		return nil, reachError("the SearXNG server", err)
	}
	defer resp.Body.Close()
	const formats = "add json to search.formats in its settings.yml"
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusForbidden:
		return nil, errors.New("the SearXNG server refused the search (403); it probably does not allow json: " + formats)
	case http.StatusTooManyRequests:
		return nil, errors.New("the SearXNG server got too many searches (429); wait a few minutes, or change its limiter")
	default:
		return nil, searchHTTPError("the SearXNG server", resp.StatusCode)
	}
	var reply struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, webFetchMax)).Decode(&reply); err != nil {
		return nil, errors.New("the answer of the SearXNG server is not json; check tools.web.searxng_url, and " + formats)
	}
	var out []webResult
	for _, r := range reply.Results {
		out = append(out, webResult{title: r.Title, url: r.URL, text: r.Content})
	}
	return out, nil
}
