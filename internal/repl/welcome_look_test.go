package repl

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/banner"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/SniksaX/Konsolai/internal/welcome"
	"github.com/creack/pty"
)

// lookScreen is a welcome on an emulated terminal, with an input box that
// follows the contract of the reader's Repaint: the whole box is drawn from the
// row of the cursor on, the upper rule first.
type lookScreen struct {
	st    *welcomeState
	out   bytes.Buffer
	typed string
	w, h  int
}

func (l *lookScreen) box() string {
	rule := strings.Repeat("─", l.w)
	input := "› " + l.typed
	down := theme.VisualLines(input, l.w)
	return "\r" + rule + "\n" + input + "\n" + rule + "\n~/app · main" +
		theme.CursorUp(1+down) + "\r\x1b[2C" // somewhere in the first row of the input
}

func (l *lookScreen) lines() []string {
	sc := newScreen(l.h, l.w)
	sc.feed(l.out.Bytes())
	return sc.lines()
}

func lookModels(embed welcome.Status) []welcome.Model {
	return []welcome.Model{
		{Name: "main-model", Role: "main", Status: welcome.StatusUp, Remote: true},
		{Role: "embed", Status: embed},
	}
}

func newLookScreen(t *testing.T, w, h int, typed string) *lookScreen {
	t.Helper()
	t.Setenv("COLUMNS", fmt.Sprint(w))
	t.Setenv("LINES", fmt.Sprint(h))
	t.Cleanup(theme.Force(false, false, "amber", theme.Dark))
	t.Cleanup(ui.SetLook(true))
	ui.HoldPrompt(true)
	t.Cleanup(func() { ui.HoldPrompt(false) })
	l := &lookScreen{w: w, h: h, typed: typed}
	l.st = &welcomeState{w: &l.out, snap: welcomeSnap{layout: "split"}}
	l.st.onRepaint = func() { l.out.WriteString(l.box()) }
	return l
}

// TestLookUpdateChangesTheRows: a late answer adds and removes rows above an
// input box in use. Nothing old stays, the box and the typed text stay whole.
func TestLookUpdateChangesTheRows(t *testing.T) {
	long := strings.Repeat("typed ", 25)
	steps := []welcome.Data{
		{Models: lookModels(welcome.StatusChecking)},
		{Models: lookModels(welcome.StatusDown)},
		{Models: lookModels(welcome.StatusDown), RecentKnown: true, Recent: []welcome.Recent{
			{N: 1, Title: "one"}, {N: 2, Title: "two"}, {N: 3, Title: "three"}}},
		{Models: lookModels(welcome.StatusUp), RecentKnown: true},
	}
	for _, size := range [][2]int{{120, 40}, {96, 30}, {80, 24}, {60, 24}, {60, 20}, {80, 12}} {
		for _, typed := range []string{"", "zqx", long} {
			t.Run(fmt.Sprintf("%dx%d_%d", size[0], size[1], len(typed)), func(t *testing.T) {
				l := newLookScreen(t, size[0], size[1], typed)
				for i, d := range steps {
					l.st.update(d)
					var want lookScreen
					want.w, want.h, want.typed = l.w, l.h, typed
					d.Limits = welcome.Limits{}
					welcome.Render(&want.out, d, "split", l.w, l.h)
					want.out.WriteString(want.box())
					got, exp := strings.Join(l.lines(), "\n"), strings.Join(want.lines(), "\n")
					if got != exp {
						t.Fatalf("step %d\n--- got\n%s\n--- want\n%s", i, got, exp)
					}
					if !strings.Contains(got, "main-model") {
						t.Fatalf("step %d: the welcome is gone:\n%s", i, got)
					}
				}
			})
		}
	}
}

func TestLookUpdateLeavesTheScreenAlone(t *testing.T) {
	l := newLookScreen(t, 96, 40, "")
	d := welcome.Data{Models: lookModels(welcome.StatusUp), Seq: 5}
	l.st.update(d)
	before := l.out.Len()
	d.Session.Memory, d.Seq = "3 facts · 1 sessions", 6 // not on this screen
	l.st.update(d)
	d.Models, d.Seq = lookModels(welcome.StatusChecking), 4 // older than the last one
	l.st.update(d)
	if l.out.Len() != before {
		t.Errorf("painted again: %q", l.out.Bytes()[before:])
	}
}

// TestLookUpdateWaitsForTheReader: a reader that can redraw the text above its
// box runs the paint itself, and the paint shows the newest answer. When the
// line ends first nothing is painted any more.
func TestLookUpdateWaitsForTheReader(t *testing.T) {
	l := newLookScreen(t, 96, 40, "zqx")
	var queue []func()
	l.st.redrawBox = func(draw func()) { queue = append(queue, draw) }
	rows := 0
	l.st.setOnRows(func(n int) { rows = n })
	l.st.update(welcome.Data{Models: lookModels(welcome.StatusChecking), Seq: 1})
	l.st.update(welcome.Data{Models: lookModels(welcome.StatusDown), Seq: 2})
	if l.out.Len() != 0 || len(queue) != 2 {
		t.Fatalf("%d paints queued, already written %q", len(queue), l.out.String())
	}
	queue[0]()
	l.out.WriteString(l.box())
	lines := l.lines()
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "Memory paused") || !strings.HasPrefix(lines[rows], "───") || !strings.Contains(lines[rows+1], "zqx") {
		t.Fatalf("%d rows:\n%s", rows, got)
	}
	l.st.freeze()
	before := l.out.Len()
	queue[1]()
	l.st.catchUp(&l.out)
	if l.out.Len() != before {
		t.Error("a frozen welcome was painted")
	}
}

func TestLookRedrawChecksGitAgain(t *testing.T) {
	l := newLookScreen(t, 96, 40, "")
	dir := t.TempDir()
	l.st.snap.in.CWD = dir
	l.st.snap.data = welcome.Data{Session: welcome.Session{Dir: "~/app", Branch: "main", GitKnown: true}, Models: lookModels(welcome.StatusUp)}
	var b bytes.Buffer
	l.st.redraw(&b)
	if got := b.String(); strings.Contains(got, "clean") || !strings.Contains(got, "not a git repository") {
		t.Errorf("stale git state:\n%s", got)
	}
}

func TestMCPTrouble(t *testing.T) {
	env := mcpWelcomeEnv(t)
	files := env.Profile.MCP.Servers["files"]
	files.Args = []string{t.TempDir()}
	env.Profile.MCP.Servers["files"] = files
	env.MCP = fakeMCPKnown{"files": "not connected", "web": "down"}
	got := fmt.Sprintf("%+v", mcpTrouble(env))
	if want := "[{Name:files Down:false Outside:true} {Name:web Down:true Outside:false}]"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	env.MCP = nil
	env.Cwd = files.Args[0]
	if got := mcpTrouble(env); len(got) != 0 {
		t.Errorf("trouble without a reason: %+v", got)
	}
}

func TestWelcomeInputSaysWhyMemoryIsOff(t *testing.T) {
	env := mcpWelcomeEnv(t)
	env.Profile.Database.URL = ""
	if got := welcomeInput(env, banner.Info{}).MemoryOff; got != "no database is configured" {
		t.Errorf("%q", got)
	}
}

// TestLookWelcomePTY types into the real reader while the answers come late and
// add a row. The box stands on the last rows of the small terminal.
func TestLookWelcomePTY(t *testing.T) {
	if os.Getenv("KONSOLAI_PTY_CHILD") == "welcome-look" {
		lookWelcomeChild()
		return
	}
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	for _, size := range [][2]int{{120, 40}, {96, 30}, {80, 22}, {60, 24}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			cols, rows := size[0], size[1]
			dir := filepath.Join(t.TempDir(), "app")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestLookWelcomePTY$")
			cmd.Env = append(ptyChildEnv(t), "KONSOLAI_PTY_CHILD=welcome-look", "COLORTERM=truecolor", "KONSOLAI_THEME_CWD="+dir)
			ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				_ = cmd.Process.Kill()
				_ = ptmx.Close()
				_ = cmd.Wait()
			}()
			v := startView(t, ptmx, rows, cols)
			v.expect("checking", screenHasAll("main-model", "checking"))
			v.typeKeys("zqx", nil)
			v.expect("the late answers", screenHasAll("online", "Embed down", "zqx"))
			time.Sleep(200 * time.Millisecond)
			v.typeKeys("y", func(sc *screen) bool { return strings.Contains(sc.dump(), "zqxy") })
			dump := v.shot().dump()
			for _, once := range []string{"main-model        online", "Embed down", "zqxy", "Memory offline", "not a git repository"} {
				if n := strings.Count(dump, once); n != 1 {
					t.Errorf("%q is %d times on the screen:\n%s", once, n, dump)
				}
			}
			if n := strings.Count(dump, "›"); n != 1 && cols > 60 || n != 2 && cols == 60 {
				t.Errorf("%d marks, want one prompt:\n%s", n, dump)
			}
			if strings.Contains(dump, "checking") {
				t.Errorf("an old row stayed:\n%s", dump)
			}
		})
	}
}

func lookWelcomeChild() {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(1200 * time.Millisecond)
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"main-model","max_model_len":4096}]}`))
			return
		}
		http.Error(w, "no", http.StatusServiceUnavailable)
	}))
	prof := config.Builtin()
	prof.SetMain(slow.URL+"/v1", "main-model", false)
	prof.UI.ProbeDeadlineMS = 100
	prof.UI.StartupCapMS = 100
	prof.UI.ProbeTimeoutMS = 5000
	prof.UI.ModelSlowMS = 9000
	prof.Roles.Fast = ""
	prof.Database.URL = ""
	prof.Roles.Embed = slow.URL
	prof.UI.Welcome = "split"
	env := &commands.Env{Profile: prof, Out: os.Stdout, Err: os.Stderr, Cwd: os.Getenv("KONSOLAI_THEME_CWD"), Version: "vtest"}
	os.Exit(Run(context.Background(), Config{
		Env: env, Reg: commands.Default(), Version: "vtest", Model: "main-model", Out: os.Stdout, Err: os.Stderr,
	}))
}
