package web

import "testing"

func TestReasonsOfTheModelLimits(t *testing.T) {
	spent := "konsolai: the model spent all its output on reasoning, also with more room and without thinking, and wrote no answer. The work so far stays."
	if got := classifyTurnError(spent); got != "the model spent all its output on reasoning" {
		t.Errorf("%q", got)
	}
	line := "konsolai: the daily limit of api would be passed: $2.00 a day, $1.9876 spent today. Nothing was sent, and the work so far stays. Change it with /set model day_limit api <usd>|off."
	if got, want := classifyTurnError(line), "the daily limit of api would be passed: $2.00 a day, $1.9876 spent today"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
