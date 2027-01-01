package llm

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// A connection that is gone, as after a change of the network, comes back in most cases.
// A call waits for it and then goes on, instead of spending its tries on nothing. It waits
// only for a server that answered before: an address with a mistake fails at once.
const (
	offlineWait  = time.Minute     // what one call waits in all
	offlineEvery = 2 * time.Second // between two looks
	offlineDial  = 3 * time.Second // for one look
	offlineTimes = 3               // how often one call goes on after a wait
)

// offline is the wait of one call.
type offline struct {
	left  time.Duration
	times int
}

func (c *Client) answeredBefore() *atomic.Bool {
	b, _ := c.llmPolicy().Shared("answered\x00"+strings.TrimRight(c.baseURL, "/"), func() any { return new(atomic.Bool) }).(*atomic.Bool)
	if b == nil {
		return new(atomic.Bool)
	}
	return b
}

// reaches opens a connection to the server, or to the proxy before it, and sends nothing.
func (c *Client) reaches(ctx context.Context) bool {
	if c.dial != nil {
		return c.dial(ctx)
	}
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return true
	}
	if proxy, err := http.ProxyFromEnvironment(&http.Request{URL: u}); err == nil && proxy != nil {
		u = proxy
	}
	port := u.Port()
	if port == "" {
		if port = "443"; u.Scheme == "http" {
			port = "80"
		}
	}
	conn, err := (&net.Dialer{Timeout: offlineDial}).DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// waitOnline waits after a call that failed because of the connection. again says that the
// connection was gone and is back. Without it the other rules decide.
func (c *Client) waitOnline(ctx context.Context, o *offline, failed error, tell func(Retry)) (again bool, err error) {
	if c.retries <= 0 || o.times >= offlineTimes || o.left <= 0 || IsUnavailable(failed) || !ConnectionFailed(failed) ||
		!c.answeredBefore().Load() || c.reaches(ctx) {
		return false, nil
	}
	o.times++
	if tell != nil {
		tell(Retry{Attempt: o.times, Of: offlineTimes, Wait: o.left, Err: failed, Offline: true})
	}
	every := offlineEvery
	if c.offlineEvery > 0 {
		every = c.offlineEvery
	}
	for o.left > 0 {
		began := time.Now()
		if err := pause(ctx, every); err != nil {
			return false, err
		}
		back := c.reaches(ctx)
		o.left -= time.Since(began)
		if back {
			// What is left from before the break leads nowhere.
			c.httpClient().CloseIdleConnections()
			return true, nil
		}
	}
	return false, ctx.Err()
}
