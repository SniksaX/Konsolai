package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/SniksaX/Konsolai/internal/corestate"
)

// slotServer is a llama.cpp-like server: /slots lists n slots (n < 0 answers
// 501, as a server started without --slots does) and every chat body is kept.
type slotServer struct {
	mu         sync.Mutex
	bodies     []map[string]any
	slotsReads atomic.Int32
}

func newSlotServer(t *testing.T, n int) (*slotServer, string) {
	t.Helper()
	s := &slotServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/slots":
			s.slotsReads.Add(1)
			if n < 0 {
				w.WriteHeader(http.StatusNotImplemented)
				return
			}
			slots := make([]map[string]any, n)
			for i := range slots {
				slots[i] = map[string]any{"id": i, "is_processing": false}
			}
			_ = json.NewEncoder(w).Encode(slots)
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			s.mu.Lock()
			s.bodies = append(s.bodies, body)
			s.mu.Unlock()
			_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return s, srv.URL + "/v1"
}

// Nothing reaches a server before the policy, which can be the user's yes to a
// remote one, allows it: not the question for its slots either.
func TestNoSlotsRequestBeforeThePolicy(t *testing.T) {
	s, url := newSlotServer(t, 4)
	c := slotClient(url, corestate.New(corestate.Options{}), StickyAuto)
	refused := errors.New("refused")
	c.SetPolicy(func() error { return refused })
	ask := func() error {
		_, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{})
		return err
	}
	if err := ask(); !errors.Is(err, refused) || s.slotsReads.Load() != 0 {
		t.Fatalf("error %v, %d slot requests before the yes", err, s.slotsReads.Load())
	}
	c.SetPolicy(func() error { return nil })
	if err := ask(); err != nil || s.slotsReads.Load() != 1 {
		t.Fatalf("error %v, %d slot requests after the yes", err, s.slotsReads.Load())
	}
}

func (s *slotServer) lastSlot() (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.bodies[len(s.bodies)-1]["id_slot"]
	f, _ := v.(float64)
	return f, ok
}

func slotClient(url string, rt *corestate.Runtime, mode string) *Client {
	c := New(url, "m")
	c.PinContext(8192)
	c.SetRuntime(rt)
	c.SetConcurrency(3)
	c.SetStickySlots(mode)
	return c
}

func say(t *testing.T, c *Client) {
	t.Helper()
	if _, _, err := c.Complete(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}); err != nil {
		t.Fatal(err)
	}
}

// TestStickySlotsWithSlotsEndpoint: auto reads /slots once per endpoint; the
// lead sends id_slot 0 and each agent's child client its own slot; the slot
// count sizes the endpoint limiter.
func TestStickySlotsWithSlotsEndpoint(t *testing.T) {
	srv, url := newSlotServer(t, 4)
	rt := corestate.New(corestate.Options{})
	lead := slotClient(url, rt, "auto")
	say(t, lead)
	if slot, ok := srv.lastSlot(); !ok || slot != 0 {
		t.Fatalf("lead id_slot %v %v, want 0", slot, ok)
	}
	seen := map[float64]bool{}
	for i := 0; i < 3; i++ {
		child := lead.Child()
		say(t, child)
		say(t, child)
		slot, ok := srv.lastSlot()
		if !ok || slot == 0 || seen[slot] {
			t.Fatalf("child %d id_slot %v %v, want its own non-zero slot", i, slot, ok)
		}
		seen[slot] = true
	}
	if lead.limiter().Max() != 4 {
		t.Fatalf("limiter max %d, want the 4 server slots", lead.limiter().Max())
	}
	other := slotClient(url, rt, "auto")
	say(t, other)
	if n := srv.slotsReads.Load(); n != 1 {
		t.Fatalf("/slots read %d times, want once per endpoint", n)
	}
	lead.SetMaxParallel(2)
	if lead.limiter().Max() != 2 {
		t.Fatal("agents.max_parallel does not win over the slot count")
	}
}

// TestStickySlotsWithoutSlotsEndpoint: auto sends nothing when /slots cannot
// be read, and the limiter keeps the host default.
func TestStickySlotsWithoutSlotsEndpoint(t *testing.T) {
	srv, url := newSlotServer(t, -1)
	rt := corestate.New(corestate.Options{})
	lead := slotClient(url, rt, "auto")
	say(t, lead)
	say(t, lead.Child())
	srv.mu.Lock()
	for _, b := range srv.bodies {
		if _, ok := b["id_slot"]; ok {
			t.Fatalf("id_slot sent without a readable /slots: %v", b)
		}
	}
	srv.mu.Unlock()
	if lead.limiter().Max() != 3 {
		t.Fatalf("limiter max %d, want the host default 3", lead.limiter().Max())
	}
}

// TestStickySlotsOffAndNoAgents: off never reads /slots nor sends id_slot,
// and neither does a client without agents (no limiter).
func TestStickySlotsOffAndNoAgents(t *testing.T) {
	srv, url := newSlotServer(t, 4)
	rt := corestate.New(corestate.Options{})
	off := slotClient(url, rt, "off")
	say(t, off)
	say(t, off.Child())
	plain := New(url, "m")
	plain.PinContext(8192)
	plain.SetStickySlots("auto")
	say(t, plain)
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, b := range srv.bodies {
		if _, ok := b["id_slot"]; ok {
			t.Fatalf("id_slot sent: %v", b)
		}
	}
	if srv.slotsReads.Load() != 0 {
		t.Fatal("/slots read with sticky slots off or agents disabled")
	}
}

// TestStickySlotsOnWithoutSlotsEndpoint: on assigns slots even when /slots is
// unreadable, within the endpoint limit.
func TestStickySlotsOnWithoutSlotsEndpoint(t *testing.T) {
	srv, url := newSlotServer(t, -1)
	rt := corestate.New(corestate.Options{})
	lead := slotClient(url, rt, "on")
	say(t, lead)
	if slot, ok := srv.lastSlot(); !ok || slot != 0 {
		t.Fatalf("lead id_slot %v %v, want 0", slot, ok)
	}
	child := lead.Child()
	say(t, child)
	if slot, ok := srv.lastSlot(); !ok || slot < 1 || slot > 2 {
		t.Fatalf("child id_slot %v %v, want 1..2 (limit 3)", slot, ok)
	}
}

// A fresh client marked as an agent takes its own slot, never the lead's 0.
func TestStickySlotsFreshAgentClient(t *testing.T) {
	srv, url := newSlotServer(t, 4)
	rt := corestate.New(corestate.Options{})
	say(t, slotClient(url, rt, "auto"))
	if slot, ok := srv.lastSlot(); !ok || slot != 0 {
		t.Fatalf("lead id_slot %v %v, want 0", slot, ok)
	}
	agent := slotClient(url, rt, "auto")
	agent.AsAgent()
	say(t, agent)
	if slot, ok := srv.lastSlot(); !ok || slot < 1 || slot > 3 {
		t.Fatalf("agent id_slot %v %v, want 1..3", slot, ok)
	}
}
