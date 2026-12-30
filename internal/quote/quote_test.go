package quote

import "testing"

func TestSplit(t *testing.T) {
	for message, want := range map[string][2]string{
		"":                             {"", ""},
		"why?":                         {"", "why?"},
		" why? ":                       {"", " why? "},
		"> one\n> two\n\nwhy?":         {"> one\n> two\n", "why?"},
		"> one\r\n>\r\n> two\r\n\r\nw": {"> one\r\n>\r\n> two\r\n", "w"},
		"> one\n> \n> two\nwhy?":       {"> one\n> \n> two\n", "why?"},
		"> one":                        {"> one", ""},
		"> one\n\nwhy?\n> two":         {"> one\n", "why?\n> two"},
		">one\n\nwhy?":                 {"", ">one\n\nwhy?"},
		"why?\n> one":                  {"", "why?\n> one"},
		"\n> one":                      {"", "\n> one"},
	} {
		quoted, rest := Split(message)
		if quoted != want[0] || quoted+rest != message || Without(message) != want[1] {
			t.Errorf("%q: %q and %q, without it %q", message, quoted, rest, Without(message))
		}
	}
}
