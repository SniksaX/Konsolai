package llm

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTroubleOf(t *testing.T) {
	h := func(status int, body string) error {
		return fmt.Errorf("agent: %w", &HTTPError{Status: status, Body: body})
	}
	for name, one := range map[string]struct {
		err  error
		want Trouble
	}{
		"nothing":        {nil, ""},
		"a stop":         {context.Canceled, ""},
		"no route":       {fmt.Errorf("llm: chat: %w", &net.OpError{Op: "dial", Net: "tcp", Err: fmt.Errorf("connect: no route to host")}), Unreachable},
		"dial timeout":   {fmt.Errorf(`llm: chat: Post "http://models.example/v1": dial tcp 192.0.2.1:80: i/o timeout`), Unreachable},
		"silence":        {ErrIdleTimeout, Unreachable},
		"key":            {h(401, "bad key"), WrongKey},
		"forbidden":      {h(403, "no"), WrongKey},
		"empty account":  {h(402, "Insufficient Balance"), NoMoney},
		"quota":          {h(429, `{"error":{"code":"insufficient_quota"}}`), NoMoney},
		"too fast":       {h(429, "slow down"), ""},
		"unknown model":  {h(404, `{"error":{"message":"The model x does not exist"}}`), UnknownModel},
		"not served":     {&NotServedError{Model: "x"}, UnknownModel},
		"bad request":    {h(400, "messages must not be empty"), ""},
		"server problem": {h(503, "busy"), Broken},
		"cut off":        {ErrTruncated, ""},
	} {
		if got := TroubleOf(one.err); got != one.want {
			t.Errorf("%s is %q, want %q", name, got, one.want)
		}
	}
}

func TestFailHook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"data":[{"id":"x"}]}`)
			return
		}
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	for model, want := range map[string]Trouble{"x": WrongKey, "y": UnknownModel} {
		c := New(srv.URL+"/v1", model)
		var got Trouble
		c.SetFailHook(func(err error) { got = TroubleOf(err) })
		if _, _, err := c.Complete(t.Context(), []Message{{Role: RoleUser, Content: "hi"}}, nil, ChatOptions{}); err == nil || got != want {
			t.Errorf("the hook of %s heard %q, want %q", model, got, want)
		}
	}
}
