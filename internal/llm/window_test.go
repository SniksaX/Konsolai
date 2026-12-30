package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWhereTheWindowComesFrom(t *testing.T) {
	const silent = `{"data":[{"id":"m"}]}`
	for name, tc := range map[string]struct {
		models   string // what /models answers, "" is a 404
		settings int
		provider int
		fast     bool
		want     int
		from     WindowSource
	}{
		"the settings win":             {models: `{"data":[{"id":"m","max_model_len":9000}]}`, settings: 5000, provider: 128000, want: 5000, from: WindowFromSettings},
		"then the server":              {models: `{"data":[{"id":"m","max_model_len":9000}]}`, provider: 128000, want: 9000, from: WindowFromServer},
		"the server says it like this": {models: `{"data":[{"id":"m","context_length":7000}]}`, provider: 128000, want: 7000, from: WindowFromServer},
		"then the provider":            {models: silent, provider: 128000, want: 128000, from: WindowFromProvider},
		"also without a list":          {provider: 128000, want: 128000, from: WindowFromProvider},
		"else a guess":                 {models: silent, want: 32768, from: WindowGuessed},
		"a guess without a list":       {want: 32768, from: WindowGuessed},
		"a fast model":                 {models: silent, fast: true, want: 8192, from: WindowGuessed},
		"a fast model of a provider":   {models: silent, fast: true, provider: 128000, want: 128000, from: WindowFromProvider},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.models == "" || !strings.HasSuffix(r.URL.Path, "/models") {
					http.NotFound(w, r)
					return
				}
				_, _ = io.WriteString(w, tc.models)
			}))
			defer srv.Close()
			c := New(srv.URL+"/v1", "m")
			if tc.fast {
				c = NewFast(srv.URL+"/v1", "m")
			}
			c.SetProviderWindow(tc.provider)
			c.PinContext(tc.settings)
			turn := c.Copy()
			if n, _ := turn.Window(); tc.provider > 0 && tc.settings == 0 && n != tc.provider {
				t.Errorf("before the server was asked it is %d", n)
			}
			if _, err := turn.ResolveModel(context.Background()); err != nil {
				t.Fatal(err)
			}
			if n, from := turn.Window(); n != tc.want || from != tc.from {
				t.Fatalf("%d from %q, want %d from %q", n, from, tc.want, tc.from)
			}
			c.Learn(turn)
			if n, from := c.Window(); n != tc.want || from != tc.from {
				t.Fatalf("learned %d from %q", n, from)
			}
		})
	}
}

// One failed question must not fix the window for every later turn.
func TestUnreachedServerIsAskedAgain(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			panic(http.ErrAbortHandler)
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"m","max_model_len":9000}]}`)
	}))
	defer srv.Close()
	c := New(srv.URL+"/v1", "m")
	for _, want := range []struct {
		n    int
		from WindowSource
	}{{32768, WindowGuessed}, {9000, WindowFromServer}} {
		turn := c.Copy()
		if _, err := turn.ResolveModel(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n, from := turn.Window(); n != want.n || from != want.from {
			t.Fatalf("%d from %q, want %d from %q", n, from, want.n, want.from)
		}
		c.Learn(turn)
		down.Store(false)
	}
}
