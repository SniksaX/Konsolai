package web

import "testing"

func TestCanGoOnAfterAKeptStop(t *testing.T) {
	for reason, want := range map[string]bool{
		reasonDropped: true,
		keptAfterStop + "the connection to the provider dropped and did not come back · nobody checked the whole": true,
		keptAfterStop + "the model server is unreachable · nobody checked the whole":                              true,
		keptAfterStop + "it goes round in circles · nobody checked the whole":                                     false,
		"the step limit was reached": false,
	} {
		if got := canGoOn(reason); got != want {
			t.Errorf("%q: %v", reason, got)
		}
	}
}
