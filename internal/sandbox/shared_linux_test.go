package sandbox

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The shared files can be read in the sealed copy, not changed, and a command
// with network does not see them.
func TestSharedFilesAreReadOnly(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"a.txt": "a\n"})
		calls := 0
		b.reopen(Turn{Shared: func(context.Context) ([]SharedFile, error) {
			if calls++; calls == 1 {
				return nil, errors.New("the database is away")
			}
			return []SharedFile{{"notes.md", []byte("shared words\n")}, {"my logo.png", []byte("png")}}, nil
		}})
		if _, err := b.l.Run(context.Background(), Command{Line: "true"}); err == nil || !strings.Contains(err.Error(), "shared files could not be read") {
			t.Fatalf("%v", err)
		}
		out, code := b.run(`cat ` + SharedDir + `/notes.md; ls ` + SharedDir + `; cp "` + SharedDir + `/my logo.png" logo.png && cat logo.png`)
		if code != 0 || !strings.Contains(out, "shared words\nmy logo.png\nnotes.md\npng") {
			t.Fatalf("%d %s", code, out)
		}
		for _, line := range []string{"echo x > notes.md", "echo x >> notes.md", "rm -f notes.md", "touch new", "chmod 777 notes.md", "mv notes.md x"} {
			if out, code := b.run("cd " + SharedDir + " && " + line); code == 0 {
				t.Errorf("%s worked: %s", line, out)
			}
		}
		if out, _ := b.run("cat " + SharedDir + "/notes.md"); out != "shared words\n" {
			t.Errorf("%q", out)
		}
		if out, _ := b.runCmd(Command{Line: "ls " + SharedDir, Network: true}); strings.Contains(out, "notes.md") {
			t.Errorf("a command with network sees them: %s", out)
		}
		if out, _ := b.run("cat logo.png; ls " + SharedDir); !strings.Contains(out, "notes.md") {
			t.Errorf("after a command with network they are gone: %s", out)
		}
		if calls != 2 {
			t.Errorf("read %d times", calls)
		}
	})
}

func TestSharedFileNamesStayInTheirFolder(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.reopen(Turn{Shared: func(context.Context) ([]SharedFile, error) { return []SharedFile{{"../tmp/x", nil}}, nil }})
		if _, err := b.l.Run(context.Background(), Command{Line: "true"}); err == nil {
			t.Fatal("a name with a folder was written")
		}
	})
}
