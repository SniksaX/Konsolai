package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/staging"
)

// A program for processes in the sandbox says nothing about the machine, and the
// result tells the model so.
func TestProcessNote(t *testing.T) {
	const saw = "saw only this command's sandbox"
	const alone = "as a command of its own"
	for _, c := range []struct {
		cmd, needs string
		boxOnly    bool
		name       string // "" is no note
		alone      bool
	}{
		{cmd: "pkill -f vite", name: "pkill"},
		{cmd: "kill 4242; echo stopped", name: "kill"},
		{cmd: "pkill -f vite", needs: "network", name: "pkill"},
		{cmd: "pgrep -af node || echo none", name: "pgrep", alone: true},
		{cmd: "ss -ltnp > ports.txt", name: "ss", alone: true},
		{cmd: "ss -ltnp > ports.txt", boxOnly: true, name: "ss"},
		{cmd: "ss -ltnp > ports.txt", needs: "network"},
		{cmd: "node a.js & sleep 1; curl -s localhost:3000; kill %1"},
		{cmd: "cat > stop.sh <<'EOF'\npkill node\nEOF"},
		{cmd: "echo pkill"},
	} {
		box := testBox(staging.Options{})
		box.BoxOnly = c.boxOnly
		args := map[string]string{"cmd": c.cmd}
		if c.needs != "" {
			args["needs"] = c.needs
		}
		a, err := prepareIn(t, box, false, args)
		if err != nil {
			t.Fatalf("%s: %v", c.cmd, err)
		}
		if !a.Boxed() {
			t.Fatalf("%s does not run in the sandbox", c.cmd)
		}
		note := a.processNote()
		if (note != "") != (c.name != "") || c.name != "" && !strings.Contains(note, "note: "+c.name+" "+saw) || strings.Contains(note, alone) != c.alone {
			t.Errorf("%s: %q", c.cmd, note)
		}
	}
	// The model reads it with the result.
	a, err := prepareIn(t, staging.New(staging.Options{Open: func() (sandbox.Layer, error) { return &recordingLayer{}, nil }}), false, map[string]string{"cmd": "pkill -f vite"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := a.Run(context.Background()); err != nil || !strings.Contains(r.Output, saw) {
		t.Errorf("%q %v", r.Output, err)
	}
}

// What the description says about a look at the machine is true.
func TestLooksAtTheMachine(t *testing.T) {
	for _, cmd := range []string{"ps aux", "pgrep -af node", "ss -ltnp | grep 3000", "lsof -i :3000"} {
		a, err := prepareIn(t, testBox(staging.Options{}), false, map[string]string{"cmd": cmd})
		if err != nil {
			t.Fatal(err)
		}
		if a.place != asCheck && systemTool(strings.Fields(cmd)[0]) != "" {
			t.Errorf("%s runs in place %d", cmd, a.place)
		}
	}
}
