package repl

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	_ "github.com/SniksaX/Konsolai/internal/testsupport/gitenv" // git stays in the folders of the tests
	"github.com/SniksaX/Konsolai/internal/turn"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
)

func theme0(s string) string { return theme.StripANSI(s) }

// lookEchoAt is lookEcho on a terminal of that width.
func lookEchoAt(text string, cols int) string {
	prev, had := os.LookupEnv("COLUMNS")
	os.Setenv("COLUMNS", strconv.Itoa(cols))
	defer func() {
		if os.Unsetenv("COLUMNS"); had {
			os.Setenv("COLUMNS", prev)
		}
	}()
	return lookEcho(text)
}

// inLook turns the look on, in the colors of the target files.
func inLook(t *testing.T, cols int) {
	t.Helper()
	t.Cleanup(ui.SetLook(true))
	t.Cleanup(theme.Force(true, true, "amber", theme.Dark))
	t.Setenv("COLUMNS", strconv.Itoa(cols))
}

// demoRepo is ~/slug-demo on main, with a new file when dirty.
func demoRepo(t *testing.T, dirty bool) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "slug-demo")
	cmd := exec.Command("git", "init", "-q", "-b", "main", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("needs git: %v %s", err, out)
	}
	if dirty {
		if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dirtyMu.Lock()
	dirtyAt = time.Time{}
	dirtyMu.Unlock()
	return dir
}

func lookReader(t *testing.T, reg *commands.Registry, word string, f footerInfo) *rlReader {
	t.Helper()
	quietStdout(t)
	rd, err := NewReadline(nil, nil, nil, reg)
	if err != nil {
		t.Fatal(err)
	}
	r := rd.(*rlReader)
	r.look = true
	r.SetBox(func() string { return word }, func() footerInfo { return f })
	return r
}

// boxText is the whole box as it stands on the screen.
func boxText(r *rlReader, text string) string {
	below := strings.TrimSuffix(r.below(), "\n")
	return wordRule(r.boxWord(), boxWidth()) + "\n" + inputPrompt(false, "") + text + "\n" + below + "\n"
}

var sgrRe = regexp.MustCompile(`^\x1b\[([0-9;]*)m`)

// painted lists the letters of each line with their color, so that two texts
// compare the same however the colors are grouped.
func painted(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		var b strings.Builder
		color := "0"
		for line != "" {
			if m := sgrRe.FindStringSubmatch(line); m != nil {
				if color = m[1]; color == "" {
					color = "0"
				}
				line = line[len(m[0]):]
				continue
			}
			r := []rune(line)[0]
			line = line[len(string(r)):]
			if r == ' ' {
				b.WriteString(" ")
				continue
			}
			fmt.Fprintf(&b, "%c<%s>", r, color)
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func compareLook(t *testing.T, got, want string) {
	t.Helper()
	if theme0(strings.TrimRight(got, "\n")) != theme0(strings.TrimRight(want, "\n")) {
		t.Fatalf("got\n%s\nwant\n%s", theme0(got), theme0(want))
	}
	g, w := painted(got), painted(want)
	for i := range w {
		if g[i] != w[i] {
			t.Fatalf("the colors of line %d:\ngot  %s\nwant %s", i+1, g[i], w[i])
		}
	}
}

func TestLookBoxMatchesTheTargets(t *testing.T) {
	for _, tc := range []struct {
		file, word string
		cols       int
		dirty, ctx bool
		hint       bool
	}{
		{"look-start.ansi", "try first", 96, false, false, true},
		{"look-after.ansi", "try first", 96, false, true, true},
		{"look-answer.ansi", "", 96, true, true, false},
		{"look-answer-60.ansi", "", 60, true, true, false},
	} {
		t.Run(tc.file, func(t *testing.T) {
			f := footerInfo{Cwd: demoRepo(t, tc.dirty), Model: "deepseek-flash", Remote: true, CtxPct: 6, ShowCtx: tc.ctx}
			inLook(t, tc.cols)
			r := lookReader(t, nil, tc.word, f)
			r.box.answer = tc.word == ""
			text := ""
			if tc.hint {
				text = theme.Style(theme.Muted, "ask anything")
			}
			want := golden(t, tc.file)
			if tc.cols == 60 { // the word remote stays
				want = strings.Replace(want, "       deepseek-flash", "deepseek-flash "+theme.Style(theme.Warn, "remote"), 1)
			}
			compareLook(t, boxText(r, text), want)
		})
	}
}

func TestLookMenuMatchesTheTarget(t *testing.T) {
	inLook(t, 96)
	arg := func(n string) []commands.Arg { return []commands.Arg{{Name: n}} }
	cmds := []commands.Command{
		{Name: "undo", Summary: "Restore files changed in recent sessions"},
		{Name: "diff", Summary: "Show file diffs from a session", Args: arg("n")},
		{Name: "doctor", Summary: "Check config, endpoints, database, and local tools"},
		{Name: "set flow", Summary: "try_first or plan_first"},
		{Name: "history", Summary: "List recent sessions", Args: arg("n")},
		{Name: "theme", Summary: "List palettes or apply one", Args: arg("name")},
	}
	for i := range 33 {
		cmds = append(cmds, commands.Command{Name: fmt.Sprintf("other%d", i), Summary: "x"})
	}
	r := lookReader(t, commands.New(cmds...), "try first", footerInfo{Model: "deepseek-flash", Remote: true})
	r.menu.Sync("/")
	r.menu.sel = 0
	var got []string
	for _, l := range strings.Split(boxText(r, "/"), "\n") {
		if !strings.Contains(l, "/other") {
			got = append(got, l)
		}
	}
	// The menu shows 8 rows, as it always did, and says that ? has details.
	want := strings.Replace(golden(t, "look-commands.ansi"), "33 more", "31 more", 1)
	want = strings.Replace(want, "esc closes\x1b[0m"+strings.Repeat(" ", len(" · ? details")-1), "esc closes · ? details\x1b[0m", 1)
	compareLook(t, strings.Join(got, "\n"), want)
}

func TestLookEchoMatchesTheTarget(t *testing.T) {
	inLook(t, 96)
	compareLook(t, lookEcho(`Add vitest and write tests for slug.js. slug("Hello Big World") must give "hello-big-world". If the tests fail, fix slug.js.`),
		golden(t, "look-echo.ansi"))
}

func TestLookEchoKeepsEverything(t *testing.T) {
	inLook(t, 40)
	for text, want := range map[string]string{
		"/undo":                               "› /undo",
		"a\n    b\n\n\tc":                     "› a\n      b\n\n      c",
		"see /" + strings.Repeat("x", 40):     "› see\n  /" + strings.Repeat("x", 33) + "\n  xxxxxxx",
		"red \x1b[31mtext\x1b[0m\x07\r\nnext": "› red text\n  next",
		"two  spaces":                         "› two  spaces",
	} {
		if got := theme0(lookEcho(text)); got != want {
			t.Errorf("%q\ngot  %q\nwant %q", text, got, want)
		}
	}
}

// The status line has one row at every width, and what the user must know is
// the last thing to go.
func TestLookStatusNeverWraps(t *testing.T) {
	dir := demoRepo(t, true)
	deep := filepath.Join(dir, strings.Repeat("a-long-folder-name/", 6))
	for _, f := range []footerInfo{
		{Cwd: dir, Model: "org/deepseek-flash", Remote: true, CtxPct: 6, ShowCtx: true},
		{Cwd: deep, Model: "a-model-with-a-very-long-name-that-has-no-end-in-sight", Remote: true, CtxPct: 91, ShowCtx: true,
			Effort: "max", Sandbox: "container, no inner sandbox", Down: true, Role: "fast"},
		{Cwd: dir, Model: "m\x1b[2Jx", Role: "local"},
		{},
	} {
		for cols := 20; cols <= 130; cols++ {
			inLook(t, cols)
			got := theme0(formatFooter(f))
			if w := theme.DisplayWidth(got); w != min(cols, 100) || strings.ContainsAny(got, "\n\x1b") {
				t.Fatalf("%d columns: %d in %q", cols, w, got)
			}
			if f.Remote && !strings.Contains(got, "remote") {
				t.Fatalf("%d columns lost remote: %q", cols, got)
			}
			if f.Sandbox != "" && cols >= 60 && !(strings.Contains(got, "no sandbox") || strings.Contains(got, "no inner sandbox")) ||
				f.Down && cols >= 48 && !strings.Contains(got, "●") {
				t.Fatalf("%d columns lost a warning: %q", cols, got)
			}
		}
	}
}

func TestLookStatusSaysWhatApplies(t *testing.T) {
	inLook(t, 100)
	base := footerInfo{Cwd: "/x", Model: "m", Routing: "fast"}
	end := func(change func(*footerInfo)) string {
		f := base
		change(&f)
		return strings.TrimSpace(strings.TrimPrefix(theme0(formatFooter(f)), "/x"))
	}
	for want, change := range map[string]func(*footerInfo){
		"m":                               func(*footerInfo) {},
		"m · effort low":                  func(f *footerInfo) { f.Effort = "low" },
		"m · no sandbox":                  func(f *footerInfo) { f.Sandbox = "no sandbox" },
		"m · container, no inner sandbox": func(f *footerInfo) { f.Sandbox = "container, no inner sandbox" },
		"m · ● main down":                 func(f *footerInfo) { f.Down = true },
		"m · fast":                        func(f *footerInfo) { f.Role = "fast" },
		"m · ctx ▰▰▰▰▱▱▱▱ 50%":            func(f *footerInfo) { f.CtxPct, f.ShowCtx = 50, true },
	} {
		if got := end(change); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	for _, f := range []footerInfo{{Effort: "medium"}, {Role: "main"}} {
		if got := end(func(g *footerInfo) { g.Effort, g.Role = f.Effort, f.Role }); got != "m" {
			t.Errorf("%+v shows %q", f, got)
		}
	}
	// A narrow row drops the context, but not one that is filling up.
	t.Setenv("COLUMNS", "60")
	if got := end(func(f *footerInfo) { f.CtxPct, f.ShowCtx = 6, true }); got != "m" {
		t.Errorf("60 columns: %q", got)
	}
	if got := end(func(f *footerInfo) { f.CtxPct, f.ShowCtx = 88, true }); got != "m · ctx 88%" {
		t.Errorf("60 columns, full: %q", got)
	}
}

// The model that answered is named with its role, unless that is main.
func TestLookRoleIsOfTheAnswer(t *testing.T) {
	inLook(t, 100)
	prof := config.Builtin()
	prof.Models["small"] = config.Model{Endpoint: "http://127.0.0.1:1/v1", Model: "small"}
	prof.Roles.Fast = "small"
	st := &session{cwd: "/x"}
	if got := servingFooter(st, &turn.Runner{}, prof); strings.Contains(got, "fast") {
		t.Errorf("before the first answer: %q", got)
	}
	if got := servingFooter(st, &turn.Runner{Serving: agent.Model{ID: "small", Role: "fast"}}, prof); !strings.HasSuffix(got, "small · fast") {
		t.Errorf("after a fast answer: %q", got)
	}
}

type flowEngine struct {
	sandbox.Engine
	state sandbox.State
	hold  chan struct{}
	bad   string
}

func (e flowEngine) Status(context.Context) sandbox.Status {
	<-e.hold
	return sandbox.Status{State: e.state}
}

func (e flowEngine) CheckProject(dir string) error {
	if dir == e.bad {
		return sandbox.ErrUnsafeProject
	}
	return nil
}

// The word is that of the flow the next turn takes, also after /set.
func TestFlowWord(t *testing.T) {
	inLook(t, 96)
	dir := t.TempDir()
	open := make(chan struct{})
	close(open)
	word := func(engine sandbox.Engine, change func(*config.Config)) string {
		prof := config.Builtin()
		prof.Agent.Flow, prof.Safety.Sandbox = "try_first", "auto"
		change(&prof)
		woke := make(chan struct{}, 1)
		flow := &nextFlow{ctx: context.Background(), cfg: Config{Runner: &turn.Runner{Profile: prof, Sandbox: engine}},
			wake: func() { woke <- struct{}{} }}
		st := &session{cwd: dir}
		w := boxWordOf(st, flow)
		if flow.asked {
			<-woke
			w = boxWordOf(st, flow)
		}
		return w
	}
	none := func(*config.Config) {}
	if got := word(flowEngine{hold: open}, none); got != wordTry {
		t.Errorf("with a sandbox: %q", got)
	}
	auto := func(c *config.Config) { c.Agent.Flow = "auto" }
	if got := word(flowEngine{hold: open}, auto); got != wordAuto {
		t.Errorf("auto with a sandbox: %q", got)
	}
	if got := word(flowEngine{hold: open, state: sandbox.Unavailable}, auto); got != wordPlan {
		t.Errorf("auto without a sandbox: %q", got)
	}
	for name, got := range map[string]string{
		"setting":        word(flowEngine{hold: open}, func(c *config.Config) { c.Agent.Flow = "plan_first" }),
		"sandbox off":    word(flowEngine{hold: open}, func(c *config.Config) { c.Safety.Sandbox = "off" }),
		"approve":        word(flowEngine{hold: open}, func(c *config.Config) { c.Agent.Approve = "in_plan" }),
		"no engine":      word(nil, none),
		"unavailable":    word(flowEngine{hold: open, state: sandbox.Unavailable}, none),
		"container":      word(flowEngine{hold: open, state: sandbox.Container}, none),
		"unsafe project": word(flowEngine{hold: open, bad: dir}, none),
	} {
		if got != wordPlan {
			t.Errorf("%s: %q", name, got)
		}
	}

	prof := config.Builtin()
	prof.Agent.Flow = "try_first"
	run := &turn.Runner{Profile: prof, Sandbox: flowEngine{hold: make(chan struct{})}}
	flow := &nextFlow{ctx: context.Background(), cfg: Config{Runner: run}, wake: func() {}}
	st := &session{cwd: dir}
	if got := boxWordOf(st, flow); got != wordTry { // the check must not hold up the box
		t.Errorf("while the machine is checked: %q", got)
	}
	run.Profile.Agent.Flow = "plan_first"
	if got := boxWordOf(st, flow); got != wordPlan {
		t.Errorf("after /set flow: %q", got)
	}
	st.shell = true
	if got := boxWordOf(st, flow); got != "shell" {
		t.Errorf("shell mode: %q", got)
	}
}

// Every row of every menu fits, and nothing in it can move the cursor.
func TestLookMenusFit(t *testing.T) {
	evil := "\x1b[2J\x07" + strings.Repeat("long text ", 20)
	ch := []commands.Choice{
		{Value: "model" + evil, Description: evil, Current: func() string { return evil }},
		{Value: "theme", Description: "colors", Current: func() string { return "amber" }, Next: []commands.Choice{{Value: "x"}},
			Detail: func() string { return theme.Style(theme.Muted, "path  ui.theme") + "\x1b[2J" }},
	}
	reg := commands.New(commands.Command{Name: "set", Summary: "Show or change a setting", Tree: func(*commands.Env) []commands.Choice { return ch }})
	for _, cols := range []int{20, 48, 60, 80, 96, 120} {
		inLook(t, cols)
		r := lookReader(t, reg, "try first", footerInfo{Model: "deepseek-flash", Remote: true})
		r.menu.Sync("/set ")
		r.menu.sel, r.menu.detail = 1, true
		below := theme0(r.below())
		if strings.ContainsAny(below, "\x1b\x07") {
			t.Fatalf("a control character: %q", below)
		}
		for _, l := range strings.Split(below, "\n") {
			if theme.DisplayWidth(l) > min(cols, 100) {
				t.Fatalf("%d columns: %q", cols, l)
			}
		}
		if cols >= 60 && (!strings.Contains(below, " › theme") || !strings.Contains(below, "amber\n") ||
			!strings.Contains(below, "path  ui.theme") || !strings.Contains(below, "enter opens it · tab fills it in · esc closes")) {
			t.Fatalf("%d columns:\n%s", cols, below)
		}
	}
}

func TestLookFileMenu(t *testing.T) {
	inLook(t, 96)
	dir := t.TempDir()
	for name, body := range map[string]string{"a.txt": "one\n\x1b[2Jtwo\n", "b\x1b[31m.txt": "x\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := lookReader(t, nil, "try first", footerInfo{Model: "m"})
	r.at.SetRoot(func() string { return dir })
	r.at.Sync("look at @", 9)
	for r.at.sel < 0 || r.at.rows[r.at.sel].rel != "a.txt" {
		r.at.Down()
	}
	r.at.Question()
	below := theme0(r.below())
	if strings.Contains(below, "\x1b") || !strings.Contains(below, " › a.txt") || !strings.Contains(below, "2 lines") ||
		!strings.Contains(below, "\n   one") || !strings.Contains(below, "enter or tab attaches it · esc closes · ? details") {
		t.Fatalf("%s", below)
	}
	for !r.at.rows[r.at.sel].dir {
		r.at.Down()
	}
	if below = theme0(r.below()); !strings.Contains(below, "enter or tab opens it") {
		t.Fatalf("%s", below)
	}
}

func TestQuestionAboveTheBox(t *testing.T) {
	inLook(t, 60)
	quietStdout(t)
	if got := questionAbove("choice [y/c/n]: "); got != "choice [y/c/n]: " {
		t.Fatalf("%q", got)
	}
	if got := theme0(questionAbove("this sends your prompts and file contents to a-host.example [y/N]: ")); got != "› " {
		t.Fatalf("%q", got)
	}
}
