package redact

import (
	"strings"
	"testing"
)

func TestTokensInAddressesAndHeaders(t *testing.T) {
	const token = "tok3nMadeUp0123456789"
	for _, in := range []string{
		"origin\thttps://" + token + "@example.com/x.git (fetch)", "https://user:" + token + "@example.com",
		"Authorization: Basic " + token + "==", "extraheader = AUTHORIZATION: basic " + token, "Authorization: token " + token,
	} {
		if got := String(in); strings.Contains(got, token) {
			t.Errorf("%q became %q", in, got)
		}
	}
	for _, in := range []string{"https://user@example.com/x", "https://example.com/a-long-name-with-many-letters/x@1.2.3", "see Authorization: Basic"} {
		if got := String(in); got != in {
			t.Errorf("%q became %q", in, got)
		}
	}
}
