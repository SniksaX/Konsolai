package welcome

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func look(t *testing.T) {
	t.Helper()
	plain(t)
	t.Cleanup(ui.SetLook(true))
}

// lookData is the data of the target.
func lookData() Data {
	return Data{
		Host: "api.example.com",
		Models: []Model{
			{Name: "deepseek-flash", Role: "main", Status: StatusUp, Remote: true},
			{Name: "small", Role: "fast", Status: StatusUp},
			{Role: "embed", Status: StatusUp},
			{Role: "rerank", Status: StatusUp},
		},
		Session:      Session{Dir: "~/slug-demo", Branch: "main", GitKnown: true, Memory: "412 facts · 2 sessions"},
		MCP:          MCPCount{Up: 1, Total: 3},
		SandboxState: SandboxOn,
		TryFirst:     true,
		RecentKnown:  true,
		Recent: []Recent{
			{N: 1, Title: "Fix the welcome screen before the theme preview", Intent: "build", Age: "5m"},
			{N: 2, Title: "Look up the theme roles", Intent: "lookup", Age: "2h"},
			{N: 3, Title: "Why does the retry test fail once a week?", Intent: "answer", Age: "1d"},
		},
		Tip:     "/undo reverts the last file change",
		Version: "v0.1.0-3-gab12cd3",
	}
}

func lookFixtures() map[string]Data {
	out := map[string]Data{"fine": lookData()}
	add := func(name string, change func(*Data)) {
		d := lookData()
		change(&d)
		out[name] = d
	}
	add("no_sandbox", func(d *Data) {
		d.SandboxState, d.Sandbox = SandboxNone, "no sandbox"
		d.SandboxWhy, d.SandboxFix = "bubblewrap is not installed", "install bubblewrap"
	})
	add("memory_paused", func(d *Data) { d.Models[2].Status = StatusDown })
	add("mcp", func(d *Data) {
		d.MCPTrouble = []MCPTrouble{{Name: "files", Outside: true}, {Name: "search", Down: true}, {Name: "wiki", Down: true, Outside: true}}
	})
	add("db_offline", func(d *Data) {
		d.MemoryOff, d.Recent, d.RecentKnown = "the database does not answer", nil, false
	})
	add("no_git", func(d *Data) {
		d.Session.Branch, d.Session.GitKnown = "not a git repo", false
	})
	add("no_sessions", func(d *Data) { d.Recent = nil })
	add("checking", func(d *Data) {
		for i := range d.Models {
			d.Models[i].Status = StatusChecking
		}
		d.Session.GitKnown, d.SandboxState, d.Recent, d.RecentKnown = false, SandboxChecking, nil, false
	})
	add("busy", func(d *Data) {
		d.Session.Changed, d.Session.Dirty, d.Session.Ahead, d.Session.Behind = 12, true, 3, 1
		d.TryFirst = false
		d.Models[0].Status = StatusAuth
		d.Models[1].Status, d.Models[1].Code = StatusDown, 503
		d.Models[3].Status = StatusTimeout
		d.Recent[1].Dir = "/srv/work/customers/theme-roles"
	})
	return out
}

func TestLookGoldens(t *testing.T) {
	look(t)
	for name, d := range lookFixtures() {
		for _, w := range []int{60, 80, 96, 120} {
			got := renderString(d, "split", w, 40)
			if !widthOK(t, got, min(w, lookMax)) {
				t.Errorf("%s is wider than %d:\n%s", name, w, got)
			}
			path := filepath.Join("testdata", fmt.Sprintf("look_%s_w%d.golden", name, w))
			if *updateGolden || os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				continue
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s\n%s", path, firstDiff(got, string(want)))
			}
		}
	}
}

// TestLookIsTheTarget compares the screen with the design, text and colors. The
// one accepted difference is the session number for /resume.
func TestLookIsTheTarget(t *testing.T) {
	look(t)
	d := lookFixtures()["memory_paused"]
	want, err := os.ReadFile("testdata/look_target.txt")
	if err != nil {
		t.Fatal(err)
	}
	unnumbered := func(s string) []string {
		lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
		for i, ln := range lines {
			for _, n := range []string{"1", "2", "3"} {
				if rest, ok := strings.CutPrefix(ln, n+" ›"); ok {
					ln = "  ›" + rest
				}
			}
			lines[i] = strings.TrimRight(ln, " ")
		}
		return lines
	}
	got := renderString(d, "split", 96, 40)
	for _, n := range []string{"\n1 › Fix", "\n2 › Look", "\n3 › Why"} {
		if !strings.Contains(got, n) {
			t.Errorf("no session number %q", n)
		}
	}
	if g, w := unnumbered(got), unnumbered(string(want)); strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Errorf("text differs\n%s", firstDiff(strings.Join(g, "\n"), strings.Join(w, "\n")))
	}

	t.Cleanup(theme.Force(true, true, "amber", theme.Dark))
	colors, err := os.ReadFile("testdata/look_target.ansi")
	if err != nil {
		t.Fatal(err)
	}
	gotLines := strings.Split(renderString(d, "split", 96, 40), "\n")[6:17]
	for i, ln := range strings.Split(strings.TrimRight(string(colors), "\n"), "\n") {
		g, w := colorCells(gotLines[i]), colorCells(ln)
		for c := 1; c < max(len(g), len(w)); c++ { // column 0 has the number
			if c >= len(g) || c >= len(w) || g[c] != w[c] {
				t.Errorf("line %d column %d differs:\n%q\n%q", i+7, c, gotLines[i], ln)
				break
			}
		}
	}
}

// colorCells is each visible character of a line with its color.
func colorCells(s string) []string {
	var out []string
	color := ""
	for len(s) > 0 {
		if rest, ok := strings.CutPrefix(s, "\x1b["); ok {
			code, after, _ := strings.Cut(rest, "m")
			if color, s = code, after; code == "0" {
				color = ""
			}
			continue
		}
		r := []rune(s)[0]
		if r == ' ' {
			out = append(out, " ")
		} else {
			out = append(out, color+string(r))
		}
		s = s[len(string(r)):]
	}
	return out
}

// TestLookFits: nothing wraps, and the input box has room at every size. A fact
// or a problem is never dropped.
func TestLookFits(t *testing.T) {
	look(t)
	for name, d := range lookFixtures() {
		for w := 40; w <= 130; w += 5 {
			for h := 10; h <= 50; h++ {
				got := renderString(d, "split", w, h)
				if !widthOK(t, got, min(w, lookMax)) {
					t.Fatalf("%s %dx%d:\n%s", name, w, h, got)
				}
				if rows := strings.Count(got, "\n"); w >= 60 && h >= 22 && rows > h-lookRest {
					t.Errorf("%s %dx%d has %d rows:\n%s", name, w, h, rows, got)
				}
				for _, want := range []string{"slug-demo", "deepseek-flash", "remote", "andbox", "KONSOLAI"} {
					if want == "KONSOLAI" && strings.Contains(got, "█") {
						continue
					}
					if !strings.Contains(got, want) {
						t.Errorf("%s %dx%d misses %q:\n%s", name, w, h, want, got)
					}
				}
				for _, m := range d.MCPTrouble {
					if !strings.Contains(got, m.Name) {
						t.Errorf("%dx%d misses the MCP server %s", w, h, m.Name)
					}
				}
			}
		}
	}
}

func TestLookLeavesTheCountsOut(t *testing.T) {
	look(t)
	for name, d := range lookFixtures() {
		got := renderString(d, "", 120, 40)
		for _, gone := range []string{"/3 up", "/4 up", "configured", "facts", "v0.1.0", "ab12cd3", "your terminal agent"} {
			if strings.Contains(got, gone) {
				t.Errorf("%s still shows %q:\n%s", name, gone, got)
			}
		}
	}
}

// TestLookKeepsTheOtherLayouts: frame and minimal do not know the look.
func TestLookKeepsTheOtherLayouts(t *testing.T) {
	plain(t)
	for _, layout := range []string{"frame", "minimal"} {
		for _, w := range []int{80, 140} {
			want := renderString(allUp(), layout, w, 40)
			restore := ui.SetLook(true)
			got := renderString(allUp(), layout, w, 40)
			restore()
			if got != want {
				t.Errorf("%s at %d changed\n%s", layout, w, firstDiff(got, want))
			}
		}
	}
}

func TestLookMainModelStates(t *testing.T) {
	look(t)
	for want, m := range map[string]Model{
		"remote, online":                         {Status: StatusUp, Remote: true},
		"remote, slow":                           {Status: StatusSlow, Remote: true},
		"remote, checking":                       {Status: StatusChecking, Remote: true},
		"auth failed, set the key with /set key": {Status: StatusAuth},
		"down, gpu-box does not answer":          {Status: StatusDown},
		"down, gpu-box answered http 500":        {Status: StatusDown, Code: 500},
	} {
		m.Role, m.Name = "main", "m"
		got := renderString(Data{Host: "gpu-box", Models: []Model{m}}, "split", 96, 40)
		if !strings.Contains(got, "  m                 "+want+"\n") {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// TestLookDropsControlCharacters: names and titles come from files, from the
// database and from git.
func TestLookDropsControlCharacters(t *testing.T) {
	look(t)
	bad := "a\x1b[2Jb\x07c\rd\ne\u202ef\u009bg"
	d := lookData()
	d.Session.Dir, d.Session.Branch, d.Host = "~/"+bad, bad, bad
	d.Models[0].Name, d.Models[0].Status = bad, StatusDown
	d.Recent = []Recent{{N: 1, Title: bad, Long: bad, Intent: bad, Age: bad, Dir: "/" + bad}}
	d.MCPTrouble = []MCPTrouble{{Name: bad, Down: true}}
	d.SandboxState, d.SandboxWhy, d.SandboxFix, d.MemoryOff = SandboxNone, bad, bad, bad
	clean := d
	for _, w := range []int{60, 96} {
		got := renderString(clean, "split", w, 40)
		if strings.ContainsAny(got, "\x1b\x07\r\u202e\u009b") {
			t.Errorf("control characters at %d: %q", w, got)
		}
		if !widthOK(t, got, w) {
			t.Errorf("too wide at %d:\n%s", w, got)
		}
	}
}

func TestLookLongNames(t *testing.T) {
	look(t)
	d := lookData()
	d.Models[0].Name = "a-very-long-model-name-with-a-date-2026-01-01"
	d.Session.Branch = strings.Repeat("feature/", 20)
	d.Session.Changed, d.Session.Ahead = 3, 2
	d.Recent[0].Long = strings.Repeat("long title ", 30)
	d.Recent[1].Long = strings.Repeat("日本", 60)
	for _, w := range []int{60, 80, 96} {
		got := renderString(d, "split", w, 40)
		if !widthOK(t, got, w) {
			t.Errorf("too wide at %d:\n%s", w, got)
		}
		for _, want := range []string{d.Models[0].Name, "remote, online", "3 files changed", "2 ahead", "…"} {
			if !strings.Contains(got, want) {
				t.Errorf("%d misses %q:\n%s", w, want, got)
			}
		}
	}
}

type brokenStore struct{ MemorySource }

func (brokenStore) WelcomeMemory(context.Context, string, *int64) (int, int, error) {
	return 0, 0, errors.New("no connection")
}

type emptyStore struct{ MemorySource }

func (emptyStore) WelcomeMemory(context.Context, string, *int64) (int, int, error) { return 0, 0, nil }
func (emptyStore) WelcomeRecent(context.Context, string, *int64, string, int) ([]store.WelcomeRow, store.WelcomeRow, bool, error) {
	return nil, store.WelcomeRow{}, false, nil
}

// TestLookGather follows the facts from their hooks to the screen.
func TestLookGather(t *testing.T) {
	look(t)
	gather := func(in Input) string {
		in.CWD, in.ProbeBudget = t.TempDir(), 10*time.Second
		d, err := Gather(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		Render(&b, d, "split", 96, 40)
		return b.String()
	}
	has := func(got string, wants ...string) {
		t.Helper()
		for _, w := range wants {
			if !strings.Contains(got, w) {
				t.Errorf("no %q in\n%s", w, got)
			}
		}
	}
	has(gather(Input{Store: brokenStore{}, Sandbox: func(context.Context) string { return "" }}),
		"Memory offline    the database does not answer", "Sandbox on        asks for a plan first", "not a git repository", "No main model")
	has(gather(Input{MemoryOff: "no database is configured"}), "Memory offline    no database is configured")
	has(gather(Input{Store: emptyStore{},
		Sandbox:    func(context.Context) string { return "no sandbox" },
		SandboxWhy: func(context.Context) (string, string) { return "bubblewrap is not installed", "install bubblewrap" },
		MCPTrouble: func() []MCPTrouble { return []MCPTrouble{{Name: "files", Outside: true}} },
	}), "no sessions yet", "No sandbox        commands run on your machine", "bubblewrap is not installed", "fix: install bubblewrap",
		"MCP files         rooted outside this project")
}

// TestRecheckReadsGitAgain: the screen after /clear must not say "clean" of a
// project that has changed since the start.
func TestRecheckReadsGitAgain(t *testing.T) {
	d := Data{Session: Session{Branch: "main", GitKnown: true, Changed: 4, Ahead: 2}, SandboxState: SandboxOn}
	got := Recheck(context.Background(), Input{CWD: t.TempDir(), Sandbox: func(context.Context) string { return "no sandbox" }}, d)
	if s := got.Session; s.Branch != "not a git repo" || s.GitKnown || s.Changed != 0 || s.Ahead != 0 {
		t.Errorf("git %+v", s)
	}
	if got.SandboxState != SandboxNone {
		t.Errorf("sandbox %q", got.SandboxState)
	}
}

// Without the search in the memory, a missing embed model pauses nothing.
func TestLookEmbedWithoutTheSearch(t *testing.T) {
	d := Data{Models: []Model{{Role: "embed", Status: StatusDown}}}
	for off, want := range map[bool]string{false: "Memory paused", true: "Embed down"} {
		if d.SearchOff = off; modelTrouble(d)[0].name.text != want {
			t.Errorf("search off %v: %+v", off, modelTrouble(d))
		}
	}
}

// A long command would wrap here, and a copy of it would not run.
func TestLongSandboxFixIsInDoctor(t *testing.T) {
	d := Data{SandboxState: SandboxNone, SandboxWhy: "blocked", SandboxFix: "run this: " + strings.Repeat("x ", 50)}
	f, _ := sandboxFact(d)
	if got := strings.Join(f.below, "|"); got != "blocked|fix: /doctor shows the command|"+strings.Join(noSandboxAsks, "|") {
		t.Errorf("got %q", got)
	}
	d.SandboxFix = "install the bubblewrap package, then start Konsolai again"
	if f, _ = sandboxFact(d); f.below[1] != "fix: "+d.SandboxFix {
		t.Errorf("a short fix is hidden: %q", f.below)
	}
}
