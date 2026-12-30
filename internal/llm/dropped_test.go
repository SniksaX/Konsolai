package llm

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// cutServer answers chat call k (from 1) with answers[k-1], and every later one
// with the last. An answer is written as it stands, and then the connection is
// cut, or closed without a word when it ends in "close".
func cutServer(t *testing.T, answers ...string) (*Client, *atomic.Int32) {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		k := int(n.Add(1))
		answer, clean := strings.CutSuffix(answers[min(k, len(answers))-1], "close")
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if answer == "" && !clean {
			_ = conn.(*net.TCPConn).SetLinger(0) // a reset
			return
		}
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n")
		if clean {
			fmt.Fprint(conn, "Connection: close\r\n\r\n"+answer)
			return
		}
		fmt.Fprintf(conn, "Transfer-Encoding: chunked\r\n\r\n%x\r\n%s\r\n", len(answer), answer)
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "m")
	c.PinContext(8192)
	c.SetRetry(3, time.Millisecond)
	return c, &n
}

const (
	sseText   = `data: {"choices":[{"delta":{"content":"%s"}}]}` + "\n\n"
	sseStop   = `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	sseDone   = "data: [DONE]\n\n"
	sseHalf   = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"run_shell","arguments":"{\"command\":\"rm "}}]}}]}` + "\n\n"
	sseRest   = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"old\"}"}}]},"finish_reason":"tool_calls"}]}` + "\n\n"
	keepAlive = ": keep-alive\n\n"
)

func sayText(s string) string { return fmt.Sprintf(sseText, s) }

func TestDroppedConnectionIsTriedAgain(t *testing.T) {
	good := sayText("whole") + sseStop + sseDone
	for name, cut := range map[string]string{
		"before the answer":          "",
		"closed before the answer":   "close",
		"while it waits":             keepAlive,
		"in the middle":              sayText("half"),
		"closed in the middle":       sayText("half") + "close",
		"inside a line":              sayText("half") + `data: {"choices":[{"del`,
		"closed inside a line":       sayText("half") + `data: {"choices":[{"del` + "close",
		"in a tool call":             sseHalf,
		"closed inside a tool call":  sseHalf + "close",
		"in the middle of its words": sayText("half") + sayText("half"),
	} {
		t.Run(name, func(t *testing.T) {
			c, n := cutServer(t, cut, cut, good)
			var tries []string
			shown := ""
			msg, _, err := c.StreamTools(context.Background(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{
				OnRetry: func(r Retry) {
					tries = append(tries, fmt.Sprintf("%d of %d: %s", r.Attempt, r.Of, r.Why()))
					shown = ""
				},
			}, func(s string) error { shown += s; return nil })
			if err != nil {
				t.Fatal(err)
			}
			if msg.Content != "whole" || shown != "whole" || len(msg.ToolCalls) != 0 {
				t.Fatalf("answer %q, shown %q, calls %v", msg.Content, shown, msg.ToolCalls)
			}
			want := []string{"1 of 3: the connection to the provider dropped", "2 of 3: the connection to the provider dropped"}
			if n.Load() != 3 || !slices.Equal(tries, want) {
				t.Fatalf("%d calls, tries %q", n.Load(), tries)
			}
		})
	}
}

// Behind the finish reason the answer is complete, so nothing runs twice.
func TestDropAfterTheAnswerCountsAsComplete(t *testing.T) {
	for name, cut := range map[string]string{
		"text":            sayText("whole") + sseStop,
		"closed":          sayText("whole") + sseStop + "close",
		"in the usage":    sayText("whole") + sseStop + `data: {"usage":{"prom`,
		"only [DONE]":     sayText("whole") + sseDone,
		"with keep-alive": keepAlive + sayText("whole") + sseStop,
	} {
		t.Run(name, func(t *testing.T) {
			c, n := cutServer(t, cut)
			msg, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
			if err != nil || msg.Content != "whole" || n.Load() != 1 {
				t.Fatalf("%q, %v, %d calls", msg.Content, err, n.Load())
			}
		})
	}
	c, n := cutServer(t, sseHalf+sseRest)
	msg, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if err != nil || n.Load() != 1 || len(msg.ToolCalls) != 1 || msg.ToolCalls[0].Function.Arguments != `{"command":"rm old"}` {
		t.Fatalf("%+v, %v, %d calls", msg, err, n.Load())
	}
}

func TestDroppedForGood(t *testing.T) {
	c, n := cutServer(t, sseHalf)
	msg, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{})
	if !IsDropped(err) || !ConnectionFailed(err) || n.Load() != 4 {
		t.Fatalf("%v, %d calls", err, n.Load())
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatalf("a half tool call came out: %+v", msg.ToolCalls)
	}

	c, n = cutServer(t, "")
	c.SetRetry(0, 0)
	if _, _, err := c.Complete(context.Background(), nil, nil, ChatOptions{}); !IsDropped(err) || n.Load() != 1 {
		t.Fatalf("no extra tries: %v, %d calls", err, n.Load())
	}
}

func TestRetryPausesGrow(t *testing.T) {
	c := New("http://127.0.0.1:1/v1", "m")
	if c.retries != 3 {
		t.Fatalf("%d extra tries by default", c.retries)
	}
	var got []time.Duration
	for k := 1; k <= 4; k++ {
		got = append(got, c.retryPause(k))
	}
	if want := []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 15 * time.Second}; !slices.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestStopEndsTheWait(t *testing.T) {
	c, n := cutServer(t, sayText("half"))
	c.SetRetry(3, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, _, err := c.Complete(ctx, nil, nil, ChatOptions{OnRetry: func(Retry) { cancel() }})
	if !errors.Is(err, context.Canceled) || ConnectionFailed(err) || n.Load() != 1 {
		t.Fatalf("%v, %d calls", err, n.Load())
	}
}
