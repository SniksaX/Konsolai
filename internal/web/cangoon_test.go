package web

import "testing"

func TestCanGoOnAfterAKeptStop(t *testing.T) {
	for reason, want := range map[string]bool{
		reasonDropped: true,
		keptAfterStop + "the connection to the provider dropped and did not come back · nobody checked the whole":                                                                      true,
		keptAfterStop + "the model server is unreachable · nobody checked the whole":                                                                                                   true,
		keptAfterStop + "it goes round in circles · nobody checked the whole":                                                                                                          false,
		keptAfterStop + "the model server is not available right now · nobody checked the whole":                                                                                       true,
		classifyTurnError(`konsolai: the model server is not available right now. The work so far stays. Send "continue" to go on. (HTTP 500 at api.example: Internal error timeout)`): true,
		keptAfterStop + "the model spent all its output on reasoning, also with more room and without thinking · nobody checked the whole":                                             true,
		classifyTurnError("konsolai: the model spent all its output on reasoning, also with more room and without thinking, and wrote no answer."):                                     true,
		"the step limit was reached": false,
	} {
		if got := canGoOn(reason); got != want {
			t.Errorf("%q: %v", reason, got)
		}
	}
}
