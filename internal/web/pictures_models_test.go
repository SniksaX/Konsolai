package web

import (
	"net/http"
	"slices"
	"testing"
)

// The page can switch to a configured model that reads pictures, also when it
// has no role. The other models without a role stay out of the list.
func TestModelsThatReadPicturesAreListed(t *testing.T) {
	ss := newSettingsServer(t, `profiles:
  default:
    models:
      plain: {endpoint: "http://127.0.0.1:1/v1", model: plain}
      eyes: {endpoint: "http://127.0.0.1:1/v1", model: big-eyes, vision: true}
      other: {endpoint: "http://127.0.0.1:1/v1", model: other}
    roles: {main: plain}
`)
	ss.srv.setModels([]Model{{Name: "main", Model: "plain"}})
	list := func() (names []string) {
		resp, raw := ss.do(t, http.MethodGet, "/api/status", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", resp.StatusCode, raw)
		}
		for _, m := range decode[struct {
			Models []struct {
				Name   string `json:"name"`
				Vision bool   `json:"vision"`
			} `json:"models"`
		}](t, raw).Models {
			if m.Vision {
				m.Name += "+"
			}
			names = append(names, m.Name)
		}
		return names
	}
	if got := list(); !slices.Equal(got, []string{"main", "eyes+"}) {
		t.Errorf("models = %v", got)
	}
	for selected, want := range map[string]bool{"main": false, "eyes": true} {
		if _, can := ss.srv.readsPictures(selected); can != want {
			t.Errorf("%s reads pictures: %v", selected, can)
		}
	}
	for selected, want := range map[string]int{"eyes": http.StatusCreated, "other": http.StatusBadRequest} {
		if resp, raw := ss.do(t, http.MethodPost, "/api/turns", `{"text":"hello","model":"`+selected+`"}`); resp.StatusCode != want {
			t.Errorf("a turn with %s: %d %s", selected, resp.StatusCode, raw)
		}
	}
	ss.srv.setModels([]Model{{Name: "main", Model: "plain"}, {Name: "eyes", Model: "big-eyes"}})
	if got := list(); !slices.Equal(got, []string{"main", "eyes+"}) {
		t.Errorf("listed twice: %v", got)
	}
}
