package turn

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
)

func TestWrongModelIDNamesTheCommand(t *testing.T) {
	for _, c := range []struct{ served, want string }{
		{"org/model-large", "\nTo use it: /set model id main org/model-large"},
		{"my model", "\nTo use it: /set model id main \"my model\""},
		{`my "model"`, `The server offers one model: my "model"`},
	} {
		err := &llm.NotServedError{Entry: "main", Model: "large", Endpoint: "http://127.0.0.1:1/v1", Served: []string{c.served}}
		for _, trace := range []bool{false, true} {
			if got := ModelErrorLine(err.Endpoint, err, trace); !strings.HasSuffix(got, c.want) || !strings.Contains(got, `"large" is not served at 127.0.0.1:1`) {
				t.Errorf("trace %v: %q", trace, got)
			}
		}
	}
	two := &llm.NotServedError{Entry: "main", Model: "large", Served: []string{"a", "b"}}
	if got := ModelErrorLine("http://127.0.0.1:1/v1", two, false); strings.Contains(got, "/set") || useModelFrom(two) != nil || useModelFrom(errors.New("x")) != nil {
		t.Errorf("several models: %q", got)
	}
}

// The result names the model only for a turn that failed for this reason.
func TestTurnResultNamesTheServedModel(t *testing.T) {
	served, chats := `{"id":"org/model-large"}`, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = io.WriteString(w, `{"data":[`+served+`]}`)
			return
		}
		chats++
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	t.Cleanup(srv.Close)
	run := func(id string) (Result, string) {
		client := llm.New(srv.URL+"/v1", id)
		client.SetModelName("main")
		client.SetRetry(0, 0)
		r := testRunner(t, client, autoConfirm{})
		var out bytes.Buffer
		r.Err = &out
		return r.RunTurn(context.Background(), Request{Text: "what is a mutex", Intent: "answer", New: true, Cwd: t.TempDir()}), out.String()
	}
	res, said := run("model-large")
	if res.ExitCode != 1 || res.UseModel == nil || *res.UseModel != (UseModel{Entry: "main", Model: "org/model-large", Wrong: "model-large"}) ||
		!strings.Contains(said, "/set model id main org/model-large") || chats != 0 {
		t.Fatalf("%+v %+v, %d chats\n%s", res, res.UseModel, chats, said)
	}
	if res, said = run("org/model-large"); res.ExitCode != 0 || res.UseModel != nil {
		t.Fatalf("%+v\n%s", res, said)
	}
	served = `{"id":"a"},{"id":"b"}`
	if res, said = run("model-large"); res.ExitCode != 1 || res.UseModel != nil || !strings.Contains(said, "a, b") {
		t.Fatalf("%+v\n%s", res, said)
	}
}
