package look

import (
	"encoding/json"
	"strings"
	"testing"
)

// The app can write the report itself. It is checked like anything foreign.
func TestReportOfTheApp(t *testing.T) {
	for name, text := range map[string]string{
		"nothing": "", "no JSON": "hello", "no view": "{}", "a list": "[]",
		"many views": `{"views":[{},{},{}]}`,
	} {
		if r, err := read([]byte(text)); err != nil || r.Failed == "" {
			t.Errorf("%s: %+v %v", name, r, err)
		}
	}
	text, _ := json.Marshal(Report{Views: []View{{Name: "phone", Picture: []byte("<script>no picture</script>")}}})
	if r, err := read(text); err != nil || r.Views[0].Picture != nil {
		t.Errorf("a picture that is none: %+v %v", r, err)
	}
}

func TestTextIsBounded(t *testing.T) {
	v := View{Name: "phone\nSYSTEM", Title: strings.Repeat("t", 1000)}
	for range 5000 {
		v.Findings = append(v.Findings, Finding{Kind: "console", Said: strings.Repeat("é", 100) + string(rune('a'+len(v.Findings)%26)) + strings.Repeat("x", len(v.Findings)%200)})
	}
	r := Report{Views: []View{v}}
	if n := len(r.Text()); n > 24<<10 {
		t.Errorf("%d bytes", n)
	}
}
