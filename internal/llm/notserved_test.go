package llm

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOnlyOneServedModelIsOffered(t *testing.T) {
	for _, c := range []struct {
		entry  string
		served []string
		want   string
	}{
		{"main", []string{"org/model-large"}, "org/model-large"},
		{"main", []string{"/models/my model.gguf"}, "/models/my model.gguf"},
		{"main", []string{"a", "b"}, ""},
		{"main", nil, ""},
		{"", []string{"a"}, ""},
		{"main", []string{" a"}, ""},
		{"main", []string{"a\nb"}, ""},
		{"main", []string{"a\u202eb"}, ""},
		{"main", []string{strings.Repeat("a", maxOfferedID+1)}, ""},
	} {
		if got := (&NotServedError{Entry: c.entry, Model: "x", Served: c.served}).Only(); got != c.want {
			t.Errorf("%q %q: %q", c.entry, c.served, got)
		}
	}
	srv, _ := modelsServer(t, "org/model-large")
	client := New(srv.URL+"/v1", "model-large")
	client.SetModelName("main")
	_, err := client.ResolveModel(context.Background())
	var e *NotServedError
	if !errors.As(err, &e) || e.Only() != "org/model-large" || e.Model != "model-large" {
		t.Fatalf("%v", err)
	}
}
