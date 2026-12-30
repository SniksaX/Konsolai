package agent

import "testing"

// A failure is news when the model has not seen it in this round. What differs
// only in a time is the same, and so is the same command written with more
// spaces.
func TestNewFailure(t *testing.T) {
	s := &runState{}
	for i, c := range []struct {
		name, args, folder, cmd, output string
		want                            bool
	}{
		{"run_shell", "", "", "npm test", "1 failed: cart is empty in 12ms", true},
		{"run_shell", "", "", "npm test", "1 failed: cart is empty in 15ms", false},
		{"run_shell", "", "", "npm  test", "1 failed: cart is empty in 15ms", false},
		{"run_shell", "", "", "npm test", "1 failed: the total is wrong in 12ms", true},
		{"run_shell", "", "", "npm test", "2 failed: the total is wrong in 12ms", true},
		{"run_shell", "", "api", "npm test", "1 failed: cart is empty in 12ms", true},
		{"run_shell", "", "", "npm run lint", "1 failed: cart is empty in 12ms", true},
		{"read_file", `{"path":"a"}`, "", "", "no such file", true},
		{"read_file", `{"path":"a"}`, "", "", "no such file", false},
		{"read_file", `{"path":"b"}`, "", "", "no such file", true},
	} {
		if got := s.newFailure(c.name, c.args, c.folder, c.cmd, c.output); got != c.want {
			t.Errorf("%d: %s %s %q: news %v, want %v", i, c.name, c.cmd, c.output, got, c.want)
		}
	}
	s.nextRound()
	if !s.newFailure("run_shell", "", "", "npm test", "1 failed: cart is empty in 12ms") {
		t.Error("a new round starts without failures")
	}
}
