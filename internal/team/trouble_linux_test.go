package team

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/llm"
)

// deadModel makes the clients of one model talk to another server.
func deadModel(o *Options, name, url string) {
	model := o.Model
	o.Model = func(n, effort string) (Model, error) {
		if n != name {
			return model("test", effort)
		}
		c := llm.New(url, "/data/models/far-27b")
		c.SetRetry(0, 0)
		return Model{Client: c}, nil
	}
}

// A model that does not answer pauses the run with a plain sentence. It is nobody's failed
// try, the program's own error stands apart, and another model on the card helps.
func TestModelInTrouble(t *testing.T) {
	refuses := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "bad key", http.StatusUnauthorized) }))
	defer refuses.Close()
	dead := httptest.NewServer(nil)
	dead.Close()
	for name, one := range map[string]struct {
		url, who, says string
	}{
		"a worker":    {dead.URL, "api", "The model far-27b cannot be reached. If it needs a VPN, check that. Or choose another model."},
		"the lead":    {dead.URL, leadName, "The model far-27b cannot be reached. If it needs a VPN, check that. Or choose another model."},
		"a wrong key": {refuses.URL, "api", "The key for the model far-27b is not accepted."},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBench(t, sample, map[string][]step{
				leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
				"api":    {write("app/api.py", apiPy), done("notes() is there.")},
			})
			made := b.opts.Model
			deadModel(&b.opts, "far", one.url+"/v1")
			c := card("api")
			if one.who == leadName {
				c.Lead.Model = "far"
			} else {
				c.Workers[0].Model = "far"
			}
			team := b.start(c)
			ctx, stop := context.WithTimeout(t.Context(), time.Minute)
			defer stop()
			if err := team.Run(ctx, "Make it.", nil); !errors.Is(err, ErrHalted) {
				t.Fatalf("the run ended with %v", err)
			}
			line := team.Board().Line
			if line.State != RunPaused || !line.Trouble || !strings.HasPrefix(line.Why, one.says) {
				t.Errorf("the page shows %+v", line)
			}
			if strings.Contains(line.Why, "127.0.0.1") || line.Details == "" {
				t.Errorf("the address belongs to the details: %+v", line)
			}
			if k := team.Snapshot().task("api-1"); k != nil && (k.Status != Paused || k.Tries != 0) {
				t.Errorf("the task is %+v", k)
			}
			if got := b.user.kinds(); got != "" {
				t.Errorf("the user was asked %s", got)
			}
			team.Close()

			b.opts.Model = made
			again, err := GoOn(t.Context(), b.opts, card("api"))
			if err != nil {
				t.Fatal(err)
			}
			defer again.Close()
			b.goOn(again)
			b.status(again, map[string]Status{"api-1": Joined})
			if line := again.Board().Line; line.Trouble || line.Why != "" || line.Details != "" {
				t.Errorf("the reason stays after the end: %+v", line)
			}
		})
	}
}
