package apps

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"time"
)

var (
	// reAddress is an address of this machine, and reListens a port without one.
	reAddress = regexp.MustCompile(`(?i)\b(https?)://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):([0-9]{2,5})\b`)
	reListens = regexp.MustCompile(`(?i)(?:\b(?:listening|running|started|serving|server|ready|available)\b[^\n]{0,60}?)(?:\bport[ :=]*|(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\s):)([0-9]{2,5})\b`)
)

// place is where an app says that it answers.
type place struct {
	port   int
	scheme string
}

// places reads the places from an output, addresses first.
func places(output string) (list []place) {
	add := func(scheme, port string) {
		n, _ := strconv.Atoi(port)
		if n > 0 && n < 1<<16 && !slices.ContainsFunc(list, func(p place) bool { return p.port == n }) {
			list = append(list, place{n, scheme})
		}
	}
	for _, m := range reAddress.FindAllStringSubmatch(output, -1) {
		scheme := "http"
		if m[1] == "https" || m[1] == "HTTPS" {
			scheme = "https"
		}
		add(scheme, m[2])
	}
	for _, m := range reListens.FindAllStringSubmatch(output, -1) {
		add("http", m[1])
	}
	return list
}

// answers reports whether something accepts connections on a port of this
// machine.
func answers(port int) bool {
	for _, host := range []string{"127.0.0.1", "::1"} {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 300*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return true
		}
	}
	return false
}

// look finds the address of the app. The given port counts first. With last, or
// without a given port, so does one that the app names itself.
func (p *process) look(port int, last bool) bool {
	text, _ := p.out.text()
	said := places(text)
	try := said
	if port > 0 {
		given := place{port, "http"}
		if i := slices.IndexFunc(said, func(s place) bool { return s.port == port }); i >= 0 {
			given = said[i]
		}
		if try = []place{given}; last {
			try = append(try, said...)
		}
	}
	for _, at := range try {
		if !answers(at.port) {
			continue
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.info.State == Ended || p.stopping {
			return true
		}
		p.info.State, p.info.Port, p.info.URL = Running, at.port, fmt.Sprintf("%s://localhost:%d", at.scheme, at.port)
		return true
	}
	return false
}

// wait returns when the app answers, when it ended, or after most. An app
// without an address runs then too, and gets one as soon as its port answers.
func (p *process) wait(ctx context.Context, port int, most, later time.Duration) error {
	limit := time.NewTimer(most)
	defer limit.Stop()
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-p.done:
			return nil
		case <-limit.C:
			if p.look(port, true) {
				return nil
			}
			p.mu.Lock()
			if p.info.State == Starting {
				p.info.State = Running
			}
			p.mu.Unlock()
			go p.waitLonger(port, later)
			return nil
		case <-tick.C:
			if p.look(port, false) {
				// A port that answers says nothing when the command just failed.
				select {
				case <-p.done:
				case <-time.After(pollEvery):
				}
				return nil
			}
		}
	}
}

func (p *process) waitLonger(port int, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-tick.C:
			if p.look(port, true) {
				return
			}
		}
	}
}
