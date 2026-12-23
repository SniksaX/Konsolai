package tools

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/SniksaX/Konsolai/internal/safety"
)

// A command the classifier cannot prove read-only is mutating (it asks) in an
// act turn and refused in a lookup turn.
func TestShellDisguisedCommandsNeedApproval(t *testing.T) {
	root := t.TempDir()
	g, err := safety.New(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"env touch made.txt", "sed -Ei s/a/b/ f.txt", "sort -o out.txt f.txt", "python3 evil.py --version",
		"git diff --output=main.go", "rg --pre ./x foo", "cat ~/.s{s,x}h/config", "cat $KONSOLAI_TEST_UNSET/.ssh/config",
	} {
		args, _ := json.Marshal(map[string]string{"cmd": cmd})
		if _, err := newShell(g, nil, true, false).Prepare(string(args)); !errors.Is(err, ErrLookupMutating) {
			t.Errorf("lookup %q: got %v, want ErrLookupMutating", cmd, err)
		}
		a, err := newShell(g, nil, false, false).Prepare(string(args))
		if err != nil {
			t.Errorf("act %q: %v", cmd, err)
			continue
		}
		if a.Kind() != Mutating {
			t.Errorf("act %q: kind %v, want Mutating", cmd, a.Kind())
		}
	}
}
