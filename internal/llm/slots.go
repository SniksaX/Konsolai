package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Sticky slots (llm.sticky_slots): on a llama.cpp server each agent keeps its
// own slot, so its prompt cache survives between its calls. The lead uses
// slot 0 and each agent's child client takes the next free one. Only clients
// with the endpoint limiter (agents enabled) take part.
const (
	StickyAuto = "auto"
	StickyOn   = "on"
	StickyOff  = "off"
)

// slotInfo is one endpoint's slot count (read once from /slots, 0 when the
// endpoint does not serve it) and the next agent slot to hand out.
type slotInfo struct {
	once  sync.Once
	count int
	mu    sync.Mutex
	next  int
}

// take hands out the next agent slot in 1..n-1, wrapping; 0 when the server
// has a single slot.
func (s *slotInfo) take(n int) int {
	if n <= 1 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	if s.next >= n {
		s.next = 1
	}
	return s.next
}

// SetStickySlots sets the sticky slot mode: auto (use slots when the server
// lists them), on (always, within the endpoint limit) or off. Anything else,
// and the zero value, is off.
func (c *Client) SetStickySlots(mode string) {
	if c == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case StickyAuto:
		mode = StickyAuto
	case StickyOn:
		mode = StickyOn
	default:
		mode = StickyOff
	}
	c.stateMu.Lock()
	c.sticky = mode
	c.stateMu.Unlock()
}

func (c *Client) stickyMode() string {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.sticky
}

// slotsInfo is the endpoint's shared slot record, read from the server once;
// nil when sticky slots are off or the client has no endpoint limiter.
func (c *Client) slotsInfo() *slotInfo {
	mode := c.stickyMode()
	if (mode != StickyAuto && mode != StickyOn) || c.Concurrency() <= 0 {
		return nil
	}
	key := "slots\x00" + strings.TrimRight(c.baseURL, "/")
	info, _ := c.llmPolicy().Shared(key, func() any { return &slotInfo{} }).(*slotInfo)
	if info == nil {
		return nil
	}
	info.once.Do(func() { info.count = c.readSlots() })
	return info
}

// serverSlots is the endpoint's slot count when it is known; 0 otherwise.
func (c *Client) serverSlots() int {
	if info := c.slotsInfo(); info != nil {
		return info.count
	}
	return 0
}

// idSlot is the id_slot this client sends, if any: 0 for the lead, a fixed
// slot of its own for an agent's child client.
func (c *Client) idSlot() (int, bool) {
	info := c.slotsInfo()
	if info == nil {
		return 0, false
	}
	n := info.count
	if n <= 0 {
		if c.stickyMode() != StickyOn {
			return 0, false
		}
		n = c.endpointMax(c.Concurrency())
	}
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if !c.agentSlot {
		return 0, true
	}
	if c.slot < 0 {
		c.slot = info.take(n)
	}
	return c.slot, true
}

// readSlots asks the server for its slot list (llama.cpp GET /slots, at the
// server root or under the API base). It returns the number of slots, or 0
// when the endpoint is missing, disabled or not a list.
func (c *Client) readSlots() int {
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	root := strings.TrimSuffix(c.baseURL, "/v1")
	for _, u := range []string{root + "/slots", c.baseURL + "/slots"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			continue
		}
		if _, err := c.authorize(req); err != nil {
			continue
		}
		resp, err := c.httpClient().Do(req)
		if err != nil {
			continue
		}
		var slots []json.RawMessage
		ok := resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&slots) == nil
		resp.Body.Close()
		if ok && len(slots) > 0 {
			return len(slots)
		}
	}
	return 0
}

// AsAgent marks a fresh client as an agent's, so it takes a slot of its own
// instead of the lead's slot 0. Child clients are agents already.
func (c *Client) AsAgent() {
	if c == nil {
		return
	}
	c.stateMu.Lock()
	c.agentSlot = true
	c.slot = -1
	c.stateMu.Unlock()
}
