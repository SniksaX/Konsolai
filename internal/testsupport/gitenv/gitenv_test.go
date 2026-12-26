package gitenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const inHook = "KONSOLAI_TEST_IN_HOOK"

// The test runs itself again as a hook would, with GIT_DIR on a repository that
// must stay as it is.
func TestGitStaysInItsFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	if dir := os.Getenv(inHook); dir != "" {
		for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Test"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		return
	}
	real, own := t.TempDir(), t.TempDir()
	if out, err := exec.Command("git", "init", "-q", real).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	config := func(dir string) string {
		body, err := os.ReadFile(filepath.Join(dir, ".git", "config"))
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	before := config(real)
	cmd := exec.Command(os.Args[0], "-test.run", "^TestGitStaysInItsFolder$")
	cmd.Env = append(os.Environ(), inHook+"="+own, "GIT_DIR="+filepath.Join(real, ".git"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if config(real) != before {
		t.Errorf("the config of the other repository changed:\n%s", config(real))
	}
	if !strings.Contains(config(own), "name = Test") {
		t.Errorf("the own config is\n%s", config(own))
	}
}

// Git knows best which variables belong to one repository.
func TestPlacesAreThoseOfGit(t *testing.T) {
	out, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		t.Skipf("needs git: %v", err)
	}
	// These hold settings and objects, and name no repository.
	fine := []string{"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_INTERNAL_SUPER_PREFIX"}
	for _, name := range strings.Fields(string(out)) {
		if !slices.Contains(Places, name) && !slices.Contains(fine, name) {
			t.Errorf("%s is not in Places", name)
		}
	}
}
