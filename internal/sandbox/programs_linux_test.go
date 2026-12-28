package sandbox

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// Konsolai shows programs of the machine to one command. It cannot change them,
// and the next command does not see them.
func TestPrograms(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.go": "a\n"})
		dir := filepath.Join(filepath.Dir(e.home), "browser")
		put(t, filepath.Join(dir, "f"), "real\n")
		show := map[string]string{"browser": dir, "one": filepath.Join(dir, "f")}
		const line = `cat /box/programs/browser/f /box/programs/one; echo bad > /box/programs/browser/f; echo bad > /box/programs/one; rm /box/programs/one; echo x > new; ls /box/programs`
		run := func(c Command) (string, error) {
			var out bytes.Buffer
			c.Out = &out
			_, err := b.l.Run(context.Background(), c)
			return out.String(), err
		}
		out, err := run(Command{Line: line, Programs: show})
		if err != nil || !strings.HasPrefix(out, "real\nreal\n") || !strings.HasSuffix(out, "browser\none\n") {
			t.Errorf("the programs: %v\n%s", err, out)
		}
		want(t, "the program", get(filepath.Join(dir, "f")), "real\n")
		if out, _ := run(Command{Line: "ls /box/programs"}); !strings.Contains(out, "No such file") {
			t.Errorf("the next command sees them: %s", out)
		}
		var again bytes.Buffer
		if _, _, err := b.l.Recheck(context.Background(), Check{Line: "cat /box/programs/one", Programs: show, Out: &again}); err != nil || again.String() != "real\n" {
			t.Errorf("a check: %v %s", err, again.String())
		}
		for _, name := range []string{"", ".", "..", "../x", "a/b", ".x"} {
			if _, err := run(Command{Line: "true", Programs: map[string]string{name: dir}}); err == nil {
				t.Errorf("the name %q was taken", name)
			}
		}
		if _, err := run(Command{Line: "true", Network: true, Programs: show}); err == nil {
			t.Error("a command with network got programs")
		}
	})
}
