package interaction

import "testing"

// TestChoiceLabel pins the human labels the web question card renders: the
// terminal's prompt options ([y]es [n]o [a]ll [q]uit), never the raw wire ids.
func TestChoiceLabel(t *testing.T) {
	cases := []struct {
		choice Choice
		want   string
	}{
		{ChoiceApprove, "Yes"},
		{ChoiceReject, "No"},
		{ChoiceApproveAll, "Yes for all"},
		{ChoiceQuit, "Quit"},
		{ChoiceYes, "Yes"},
		{ChoiceNo, "No"},
	}
	for _, tc := range cases {
		if got := tc.choice.Label(); got != tc.want {
			t.Fatalf("%q label %q, want %q", tc.choice, got, tc.want)
		}
	}
	for _, raw := range []Choice{ChoiceApprove, ChoiceReject, ChoiceApproveAll, ChoiceQuit, ChoiceYes, ChoiceNo} {
		if raw.Label() == string(raw) && raw != ChoiceYes && raw != ChoiceNo {
			t.Fatalf("choice %q label still equals its decision id", raw)
		}
	}
	if got := Choice("custom").Label(); got != "custom" {
		t.Fatalf("unknown choice label %q, want the raw value", got)
	}
}
