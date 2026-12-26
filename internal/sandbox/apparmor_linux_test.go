package sandbox

import (
	"os/exec"
	"strings"
	"testing"
)

// The fix is one command that lets only this program make a sandbox. A path
// that a shell or AppArmor would read in another way never gets into it.
func TestAppArmorFix(t *testing.T) {
	fix := appArmorFix("/home/anna/.local/bin/konsolai")
	_, command, _ := strings.Cut(fix, ": ")
	rule, _, _ := strings.Cut(command, " | ")
	out, err := exec.Command("sh", "-c", rule).Output()
	if want := "abi <abi/4.0>,\nprofile konsolai /home/anna/.local/bin/konsolai flags=(unconfined) { userns, }\n"; err != nil || string(out) != want {
		t.Errorf("the rule is %q, %v", out, err)
	}
	if strings.Contains(fix, "sysctl") {
		t.Errorf("it opens the whole system: %s", fix)
	}
	for _, odd := range []string{"", "konsolai", "/home/a b/konsolai", "/x/$(id)/k", "/x/k'", "/x/*", "/x/%s", "/x/{a,b}"} {
		if got := appArmorFix(odd); strings.Contains(got, "printf") {
			t.Errorf("%q is in the command: %s", odd, got)
		}
	}
}
