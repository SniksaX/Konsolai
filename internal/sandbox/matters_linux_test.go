package sandbox

import (
	"strings"
	"testing"
)

// TestOnlyRunsLaterIsLate: a file is late only when nothing else is wrong with
// it. Git hooks, links and files with something hidden keep a question of their
// own.
func TestOnlyRunsLaterIsLate(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, map[string]string{"package.json": "{}\n", "docs/x": "x\n"})
		long := strings.Repeat("line\n", 808)
		b.run(`mkdir scripts .husky; echo 'echo a' > scripts/a.sh; printf 'a\342\200\256b\n' > scripts/hidden.sh; printf 'a\000b' > scripts/prog
echo '{"scripts":{"test":"x"}}' > package.json; echo x > .husky/pre-commit; echo x > lefthook.yml; echo x > .pre-commit-config.yaml; ln -s docs .github; printf 'a\342\200\256b\n' > plain.txt`)
		b.stage("scripts/long.sh", long)
		b.stage("long.txt", long)
		got := map[string]Held{}
		for _, h := range b.preview().Offers {
			got[h.Path] = h
		}
		for path, want := range map[string]struct {
			late            bool
			reason, matters string
		}{
			"scripts/a.sh":            {true, "scripts/ at the project root", "can run code later"},
			"scripts/long.sh":         {true, "scripts/ at the project root", "can run code later, 808 lines"},
			"package.json":            {true, "package.json scripts: ", "can run code later"},
			"long.txt":                {false, "", "808 lines"},
			"scripts/hidden.sh":       {false, "scripts/ at the project root; it has invisible characters", ""},
			"scripts/prog":            {false, "scripts/ at the project root; it is not text", ""},
			"plain.txt":               {false, "it has invisible characters", ""},
			".husky/pre-commit":       {false, ".husky/**", ""},
			"lefthook.yml":            {false, "lefthook.yml", ""},
			".pre-commit-config.yaml": {false, ".pre-commit-config.yaml", ""},
			".github":                 {false, "runs code later", ""},
		} {
			h, ok := got[path]
			if !ok || h.Late != want.late || !strings.Contains(h.Reason, want.reason) || (h.Reason == "") != (want.reason == "") || h.Matters() != want.matters {
				t.Errorf("%s: %v late %v, reason %q, matters %q", path, ok, h.Late, h.Reason, h.Matters())
			}
		}
	})
}

// TestHiddenTextFromTheNetworkIsHeld: a command with network left the file, and
// that does not take the reason away.
func TestHiddenTextFromTheNetworkIsHeld(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.runCmd(Command{Line: `printf 'a\342\200\256b\n' > got.txt`, Network: true})
		if o := b.preview().Offers; len(o) != 1 || o[0].Reason != hiddenChars {
			t.Errorf("%+v", o)
		}
	})
}

// TestKeepLeftoversShown: a yes to the question that showed a file is enough for
// exactly that version.
func TestKeepLeftoversShown(t *testing.T) {
	onEachParallel(t, func(t *testing.T, e *engine) {
		b := newBox(t, e, nil)
		b.run("mkdir scripts; echo 1 > scripts/a.sh; echo 1 > scripts/b.sh; echo x > lefthook.yml")
		r := b.request(nil)
		r.Shown = map[string]string{"scripts/b.sh": "another version"}
		for _, h := range b.preview().Offers {
			if h.Path == "scripts/a.sh" {
				r.Shown[h.Path] = h.Approval
			}
		}
		rep, err := b.l.KeepLeftovers(t.Context(), []string{"scripts", "lefthook.yml"}, r)
		if err != nil {
			t.Fatal(err)
		}
		want(t, "kept", kept(rep), "scripts/a.sh")
		want(t, "held", held(rep), "lefthook.yml scripts/b.sh")
	})
}

func TestMattersLongLines(t *testing.T) {
	h := Held{Change: Change{Path: "a.js", Diff: "@@ -0,0 +1 @@\n+" + strings.Repeat("x", 100<<10) + "\n"}}
	if got := h.Matters(); got != "100 KiB" {
		t.Error(got)
	}
	if got := h.Headed(); !strings.HasPrefix(got, "diff --git a/a.js b/a.js\n@@") {
		t.Error(got[:40])
	}
}
