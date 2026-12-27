package look

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// browser talks to Chromium through two pipes. A port would be open to the app
// that runs in the same box.
type browser struct {
	w  io.Writer
	mu sync.Mutex
	n  int
	// waiting are the calls without an answer yet.
	waiting map[int]chan answer
	// on gets every event, in order.
	on   func(session, method string, params json.RawMessage)
	gone chan struct{}
}

type answer struct {
	Result json.RawMessage
	Error  *struct{ Message string }
}

var (
	errGone = errors.New("the browser ended")
	errSlow = errors.New("the page does not answer")
)

// maxMessage is the longest message of the browser: a picture in base64.
const maxMessage = 32 << 20

func newBrowser(w io.Writer, r *os.File, on func(string, string, json.RawMessage)) *browser {
	b := &browser{w: w, waiting: map[int]chan answer{}, on: on, gone: make(chan struct{})}
	go b.read(r)
	return b
}

func (b *browser) read(r io.Reader) {
	defer close(b.gone)
	in := bufio.NewReaderSize(r, 1<<16)
	var text []byte
	for {
		part, err := in.ReadSlice(0)
		if text = append(text, part...); errors.Is(err, bufio.ErrBufferFull) && len(text) < maxMessage {
			continue
		} else if err != nil {
			return
		}
		var m struct {
			ID        int
			SessionID string
			Method    string
			Params    json.RawMessage
			answer
		}
		err = json.Unmarshal(text[:len(text)-1], &m)
		if text = text[:0]; err != nil {
			continue
		}
		if m.ID == 0 {
			b.on(m.SessionID, m.Method, m.Params)
			continue
		}
		b.mu.Lock()
		c := b.waiting[m.ID]
		delete(b.waiting, m.ID)
		b.mu.Unlock()
		if c != nil {
			c <- m.answer
		}
	}
}

// send calls the browser and does not wait. The answer comes in the channel.
func (b *browser) send(session, method string, params any) (int, chan answer) {
	c := make(chan answer, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.n++
	b.waiting[b.n] = c
	m := map[string]any{"id": b.n, "method": method}
	if params != nil {
		m["params"] = params
	}
	if session != "" {
		m["sessionId"] = session
	}
	text, _ := json.Marshal(m)
	_, _ = b.w.Write(append(text, 0))
	return b.n, c
}

func (b *browser) call(session, method string, params, into any, limit time.Duration) error {
	id, c := b.send(session, method, params)
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case a := <-c:
		if a.Error != nil {
			return errors.New(method + ": " + a.Error.Message)
		}
		if into == nil {
			return nil
		}
		return json.Unmarshal(a.Result, into)
	case <-b.gone:
		return errGone
	case <-timer.C:
		b.mu.Lock()
		delete(b.waiting, id)
		b.mu.Unlock()
		return errSlow
	}
}
