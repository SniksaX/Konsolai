package repl

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/testsupport/vt"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/creack/pty"
)

// boxChild reads lines with the box of the look as Run does. SIGUSR1 lets
// another goroutine print a notice, SIGUSR2 repaints what stands above.
func boxChild() {
	pastes := NewPasteStore()
	rd, err := NewReadline(nil, nil, pastes, commands.Default())
	if err != nil {
		panic(err)
	}
	r := rd.(*rlReader)
	r.SetPlaceholder("ask anything")
	r.SetBox(func() string { return "try first" }, func() footerInfo {
		return footerInfo{Cwd: "/x/slug-demo", Model: "deepseek-flash", Remote: true}
	})
	ui.SetBoxHooks(ui.BoxHooks{Erase: func(line string) { r.EraseFrame(os.Stdout, line) }, Above: r.Above})
	if os.Getenv("BOX_LAST_ROW") != "" {
		fmt.Print(strings.Repeat("an old line\n", 60))
	}
	fmt.Print("start one\nstart two\n")
	r.SetOnClear(func() { fmt.Print("start one\nstart two\n") })
	sig := make(chan os.Signal, 16)
	signal.Notify(sig, syscall.SIGUSR1, syscall.SIGUSR2)
	go func() {
		n := 0
		for s := range sig {
			n++
			n := n
			if s == syscall.SIGUSR2 {
				r.Redraw(func() { fmt.Printf("\x1b[2A\x1b[0Jlate one\nlate %d\n", n) })
				continue
			}
			fmt.Fprintf(ui.BackgroundWriter(os.Stderr), "notice %d\n", n)
		}
	}()
	if os.Getenv("BOX_STORM") != "" {
		go func() {
			for i := 0; ; i++ {
				fmt.Fprintf(ui.BackgroundWriter(os.Stderr), "storm %d\n", i)
				// The next one waits until this one is drawn. A computer that is
				// busy would else draw notices only, and never read a key.
				for waits := true; waits; {
					time.Sleep(3 * time.Millisecond)
					r.box.mu.Lock()
					waits = len(r.box.notes) > 0
					r.box.mu.Unlock()
				}
			}
		}()
	}
	for {
		var line string
		var err error
		if os.Getenv("BOX_ANSWER") != "" {
			fmt.Print("a frame\n")
			line, err = r.ReadAnswer(context.Background(), "› ")
			r.EraseFrame(os.Stdout, line)
			fmt.Print("\x1b[1A\x1b[0J")
			fmt.Printf("ANSWER=%q\n\n", line)
		} else {
			line, err = r.ReadLine(context.Background(), "› ")
			full := pastes.Expand(line)
			r.EraseFrame(os.Stdout, full)
			if strings.TrimSpace(line) == "" && err == nil {
				continue
			}
			echoInput(os.Stdout, full)
			fmt.Printf("\nGOT=%q\n\n", full)
		}
		if err != nil {
			os.Exit(0)
		}
	}
}

// boxTerm drives a boxChild and shows what the user sees.
type boxTerm struct {
	t    *testing.T
	cmd  *exec.Cmd
	pt   *os.File
	mu   sync.Mutex
	term *vt.Screen
	raw  bytes.Buffer
}

func startBox(t *testing.T, rows, cols int, env ...string) *boxTerm {
	t.Helper()
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestBoxChild$")
	cmd.Env = append(ptyChildEnv(t), append([]string{"KONSOLAI_PTY_CHILD=box", "COLORTERM=truecolor"}, env...)...)
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = pt.Close()
		_ = cmd.Wait()
	})
	b := &boxTerm{t: t, cmd: cmd, pt: pt, term: vt.New(cols, rows)}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := pt.Read(buf)
			b.mu.Lock()
			b.raw.Write(buf[:n])
			_, _ = b.term.Write(buf[:n])
			b.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return b
}

func TestBoxChild(t *testing.T) {
	switch os.Getenv("KONSOLAI_PTY_CHILD") {
	case "box":
		boxChild()
	case "box-run":
		welcomeRepaintChild()
	case "box-down":
		prof := config.Builtin()
		prof.SetMain("http://127.0.0.1:1/v1", "main-model", false)
		prof.Roles.Fast, prof.UI.ClearOnStart, prof.UI.Banner = "", false, false
		cwd, _ := os.UserHomeDir()
		env := &commands.Env{Profile: prof, Out: os.Stdout, Err: os.Stderr, Cwd: cwd, ConfigPath: filepath.Join(cwd, "none.yaml")}
		os.Exit(Run(context.Background(), Config{Env: env, Model: "main-model", Out: os.Stdout, Err: os.Stderr}))
	default:
		t.Skip("only the child of the box tests")
	}
}

func (b *boxTerm) send(keys string) {
	b.t.Helper()
	if _, err := b.pt.Write([]byte(keys)); err != nil {
		b.t.Fatal(err)
	}
}

// settle sends keys and waits until the program has drawn its answer to them.
func (b *boxTerm) settle(keys string) {
	b.t.Helper()
	size := func() int {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.raw.Len()
	}
	start := size()
	b.send(keys)
	deadline := time.Now().Add(2 * ptyTimeout())
	for seen, quiet := start, time.Now(); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if n := size(); n != seen {
			seen, quiet = n, time.Now()
		} else if n != start && time.Since(quiet) > 200*time.Millisecond {
			return
		}
	}
	b.t.Fatalf("no answer to %q", keys)
}

func (b *boxTerm) signal(s syscall.Signal) {
	b.t.Helper()
	if err := b.cmd.Process.Signal(s); err != nil {
		b.t.Fatal(err)
	}
}

func (b *boxTerm) resize(rows, cols int) {
	b.t.Helper()
	b.mu.Lock()
	b.term.Resize(cols, rows)
	b.mu.Unlock()
	if err := pty.Setsize(b.pt, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)}); err != nil {
		b.t.Fatal(err)
	}
}

// boxOf takes the box apart. It fails unless there is exactly one, in one piece,
// with the cursor in it. above is what stands over it.
func boxOf(v *vt.Screen, word string) (above, text, menu []string, last string, err error) {
	all := strings.Split(v.All(), "\n")
	w, _ := v.Size()
	at, _ := v.Cursor()
	at += v.Scrolled()
	head := "─ " + word + " "
	top, low := -1, -1
	for i, l := range all {
		if strings.HasPrefix(l, head) {
			if top >= 0 {
				return nil, nil, nil, "", fmt.Errorf("two boxes")
			}
			top = i
		} else if strings.Contains(l, "──") && !strings.ContainsAny(l, "╭╰") { // the start screen has frames
			if low >= 0 || top < 0 {
				return nil, nil, nil, "", fmt.Errorf("a rule too many")
			}
			low = i
		}
	}
	width := min(w, 100)
	switch {
	case top < 0 || low < 0:
		return nil, nil, nil, "", fmt.Errorf("no whole box")
	case all[low] != strings.Repeat("─", width) || all[top] != head+strings.Repeat("─", width-len([]rune(head))):
		return nil, nil, nil, "", fmt.Errorf("a rule has another width")
	case len(all) != low+2:
		return nil, nil, nil, "", fmt.Errorf("%d rows below the lower rule, want 1", len(all)-low-1)
	case at <= top || at >= low:
		return nil, nil, nil, "", fmt.Errorf("the cursor is outside")
	}
	text = all[top+1 : low]
	for i, l := range text {
		if l == "" && i+2 < len(text) && text[len(text)-1] == "" && strings.HasPrefix(text[i+1], " ") {
			text, menu = text[:i], text[i+1:len(text)-1]
			break
		}
	}
	return all[:top], text, menu, all[low+1], nil
}

// expect waits until the box is whole and check says "".
func (b *boxTerm) expect(what, word string, check func(above, text, menu []string, last string) string) {
	b.t.Helper()
	deadline := time.Now().Add(2 * ptyTimeout())
	why := ""
	for time.Now().Before(deadline) {
		b.mu.Lock()
		above, text, menu, last, err := boxOf(b.term, word)
		b.mu.Unlock()
		if err != nil {
			why = err.Error()
		} else if why = check(above, text, menu, last); why == "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.t.Fatalf("%s: %s\n%s\n--- raw ---\n%s", what, why, b.term.All(), rawTail(b.raw.Bytes()))
}

func (b *boxTerm) gone(what, want string) {
	b.t.Helper()
	deadline := time.Now().Add(2 * ptyTimeout())
	for time.Now().Before(deadline) {
		b.mu.Lock()
		all := b.term.All()
		b.mu.Unlock()
		if strings.Contains(all, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.t.Fatalf("%s: no %q\n%s", what, want, b.term.All())
}

// typed compares the text of the box, whatever the rows are.
func typed(text []string, want string) string {
	if got := noSpaces(strings.Join(text, "")); got != noSpaces("› "+want) {
		return fmt.Sprintf("the box has %q, want %q", got, want)
	}
	return ""
}

func aboveEnds(above []string, want ...string) string {
	if len(above) < len(want) || strings.Join(above[len(above)-len(want):], "|") != strings.Join(want, "|") {
		return fmt.Sprintf("above stands %q, want %q", above[max(len(above)-len(want), 0):], want)
	}
	return ""
}

var boxSizes = []int{120, 96, 80, 60}

// A notice of another goroutine goes above the box. What was typed stays, the
// box is there once, and the line can still be sent.
func TestNoticeWhileTypingOnPTY(t *testing.T) {
	long := strings.Repeat("wrap this text ", 14) + "end"
	for _, cols := range boxSizes {
		for _, last := range []bool{false, true} {
			for _, tc := range []struct{ name, keys, text, got string }{
				{"empty", "", "ask anything", ""},
				{"short", "hello there", "hello there", "hello there"},
				{"wrapped", long, long, long},
				{"full row", strings.Repeat("x", cols-2), strings.Repeat("x", cols-2), strings.Repeat("x", cols-2)},
				{"lines", "one\ntwo\n\nfour", "one two four", "one\ntwo\n\nfour"},
				{"cursor above", "one\ntwo\x1b[A", "one two", "one\ntwo"},
				{"menu", "/s", "/s", ""},
				{"menu row", "/the\x1b[B", "/theme", ""},
			} {
				t.Run(fmt.Sprintf("%d last=%v %s", cols, last, tc.name), func(t *testing.T) {
					var env []string
					if last {
						env = append(env, "BOX_LAST_ROW=1")
					}
					b := startBox(t, 24, cols, env...)
					menu := strings.HasPrefix(tc.keys, "/")
					check := func(want ...string) func(above, text, menu []string, last string) string {
						return func(above, text, rows []string, last string) string {
							if s := typed(text, tc.text); s != "" {
								return s
							}
							if menu != (len(rows) > 0) {
								return fmt.Sprintf("menu %q", rows)
							}
							if !menu && !strings.HasSuffix(last, "deepseek-flash remote") || menu && !strings.HasPrefix(last, "enter ") {
								return "last row " + last
							}
							return aboveEnds(above, want...)
						}
					}
					b.expect("box", "try first", func(_, text, _ []string, _ string) string { return typed(text, "ask anything") })
					if tc.keys != "" {
						b.settle(tc.keys)
					}
					b.expect("typed", "try first", check("start one", "start two"))
					b.mu.Lock()
					row, col := b.term.Cursor()
					b.mu.Unlock()
					b.signal(syscall.SIGUSR1)
					b.expect("first notice", "try first", check("start two", "notice 1", ""))
					b.signal(syscall.SIGUSR1)
					b.expect("second notice", "try first", check("start two", "notice 1", "notice 2", ""))
					b.mu.Lock()
					if r, c := b.term.Cursor(); last && !menu && r != row || c != col {
						t.Errorf("the cursor went from %d %d to %d %d", row, col, r, c)
					}
					b.mu.Unlock()
					if menu || tc.got == "" {
						return
					}
					b.send("\r")
					b.gone("sent", "GOT=")
					b.expect("next box", "try first", func(above, text, _ []string, _ string) string {
						if n := strings.Count(strings.Join(above, "\n"), "notice "); n != 2 {
							return fmt.Sprintf("%d notices", n)
						}
						if !strings.Contains(noSpaces(strings.Join(above, "")), noSpaces(fmt.Sprintf("notice 2 › %s GOT=", tc.got))) {
							return "the sent text is not complete below the notices"
						}
						return typed(text, "ask anything")
					})
				})
			}
		}
	}
}

// Many notices at once, while keys come in, lose nothing and break nothing.
func TestNoticeStormOnPTY(t *testing.T) {
	b := startBox(t, 24, 80, "BOX_STORM=1", "BOX_LAST_ROW=1")
	b.gone("box", "─ try first ")
	want := strings.Repeat("abcdefghi ", 12) + "z"
	for _, k := range want {
		b.send(string(k))
		time.Sleep(2 * time.Millisecond)
	}
	b.gone("typed", "z")
	b.send("\r")
	b.gone("sent", "GOT=\"abc")
	next, all := b.storm()
	flat := noSpaces(strings.Join(all, ""))
	if next < 20 || strings.Count(flat, noSpaces(want)) != 2 || strings.Count(flat, "─tryfirst─") > 1 {
		t.Fatalf("%d notices\n%s", next, strings.Join(all, "\n"))
	}
}

// A notice that comes while Enter is pressed is shown, also for an empty line.
func TestNoticeAtEnterOnPTY(t *testing.T) {
	b := startBox(t, 24, 80, "BOX_STORM=1", "BOX_LAST_ROW=1")
	const lines = 15
	last := "start two"
	for i := range lines {
		// Keys that come before the next box is open are no keys for it.
		for deadline := time.Now().Add(2 * ptyTimeout()); ; time.Sleep(5 * time.Millisecond) {
			b.mu.Lock()
			all := b.term.All()
			b.mu.Unlock()
			if _, below, sent := strings.Cut(all, last); sent && strings.Contains(below, "› ask anything") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("no box after %q\n%s", last, all)
			}
		}
		b.send(fmt.Sprintf("\r\rline%d\r", i))
		last = fmt.Sprintf("GOT=\"line%d\"", i)
	}
	b.gone("sent", last)
	next, all := b.storm()
	flat := noSpaces(strings.Join(all, ""))
	if next < lines || strings.Count(flat, "GOT=") != lines || strings.Count(flat, "─tryfirst─") > 1 {
		t.Fatalf("%d notices\n%s", next, strings.Join(all, "\n"))
	}
}

// storm stops the program and returns how many notices are on the screen, and
// its rows. It fails when one is missing.
func (b *boxTerm) storm() (count int, rows []string) {
	b.t.Helper()
	time.Sleep(100 * time.Millisecond)
	b.signal(syscall.SIGSTOP)
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	defer b.mu.Unlock()
	rows = strings.Split(b.term.All(), "\n")
	for _, l := range rows {
		var n int
		if _, err := fmt.Sscanf(l, "storm %d", &n); err != nil {
			continue
		}
		if n != count {
			b.t.Fatalf("notice %d after %d\n%s", n, count-1, strings.Join(rows, "\n"))
		}
		count++
	}
	return count, rows
}

// Text that another part repaints above the box leaves the box whole.
func TestRedrawAboveTheBoxOnPTY(t *testing.T) {
	b := startBox(t, 24, 80)
	b.expect("box", "try first", func(_, text, _ []string, _ string) string { return typed(text, "ask anything") })
	b.send("some text")
	ok := func(want ...string) func(above, text, menu []string, last string) string {
		return func(above, text, _ []string, _ string) string {
			if s := typed(text, "some text"); s != "" {
				return s
			}
			if len(above) != len(want) {
				return fmt.Sprintf("above %q", above)
			}
			return aboveEnds(above, want...)
		}
	}
	b.expect("typed", "try first", ok("start one", "start two"))
	b.signal(syscall.SIGUSR2)
	b.expect("late repaint", "try first", ok("late one", "late 1"))
	b.signal(syscall.SIGUSR1)
	b.expect("notice", "try first", ok("late one", "late 1", "notice 2", ""))
	b.signal(syscall.SIGUSR2)
	b.expect("repaint over a notice", "try first", ok("late one", "late 3", "notice 2", ""))
	b.send("\x0c")
	b.expect("ctrl+l", "try first", ok("start one", "start two"))
}

// The box follows the width of the terminal, with a menu and with long text.
func TestBoxResizeOnPTY(t *testing.T) {
	text := strings.Repeat("some words ", 25) + "end"
	b := startBox(t, 30, 120)
	b.expect("box", "try first", func(_, text, _ []string, _ string) string { return typed(text, "ask anything") })
	b.send(text)
	for _, cols := range []int{120, 90, 60, 100, 72, 140} {
		if cols != 120 {
			b.resize(30, cols)
		}
		b.expect(fmt.Sprint(cols), "try first", func(above, got, _ []string, _ string) string {
			if len(above) != 2 {
				return fmt.Sprintf("above %q", above)
			}
			return typed(got, text)
		})
	}
	b.send("\r")
	b.gone("sent", "GOT=")
}

// A long, a multi-line and a folded text are erased completely, nothing above
// is, and the sent text stands there in full.
func TestSubmittedTextOnPTY(t *testing.T) {
	var many []string
	for i := range 15 {
		many = append(many, fmt.Sprintf("  line %d of a paste", i))
	}
	for _, cols := range boxSizes {
		for _, last := range []string{"", "1"} {
			for name, text := range map[string]string{
				"long":        strings.Repeat("0123456789 ", 40) + "end",
				"one word":    strings.Repeat("x", 3*cols),
				"exact":       strings.Repeat("y", cols-2),
				"lines":       "first\n    second\n\nlast " + strings.Repeat("w ", cols),
				"folded":      strings.Join(many, "\n"),
				"wide":        strings.Repeat("ab 漢字 ", 30),
				"only spaces": "   ",
			} {
				t.Run(fmt.Sprintf("%d last=%s %s", cols, last, name), func(t *testing.T) {
					b := startBox(t, 40, cols, "BOX_LAST_ROW="+last)
					b.expect("box", "try first", func(_, text, _ []string, _ string) string { return typed(text, "ask anything") })
					b.send("\x1b[200~" + strings.ReplaceAll(text, "\n", "\r") + "\x1b[201~")
					if name == "folded" {
						b.gone("folded", "[pasted #1 · 15 lines]")
					}
					b.send("\r")
					want := []string{"start two"}
					if name != "only spaces" {
						b.gone("sent", "GOT=")
						want = append(want, strings.Split(theme0(lookEchoAt(text, cols)), "\n")...)
						want = append(want, "")
					}
					b.expect("after", "try first", func(above, text, _ []string, _ string) string {
						at := -1
						for i, l := range above {
							if l == "start two" {
								at = i
							}
						}
						if at < 0 || above[at-1] != "start one" {
							return "the text above is damaged"
						}
						for i, w := range want {
							if at+i >= len(above) || strings.TrimRight(w, " ") != above[at+i] {
								return fmt.Sprintf("row %d is not %q", at+i, w)
							}
						}
						return typed(text, "ask anything")
					})
				})
			}
		}
	}
}

// The box of a question has its own word and no hint, and it goes away when the
// question is replaced.
func TestAnswerBoxOnPTY(t *testing.T) {
	b := startBox(t, 24, 96, "BOX_ANSWER=1", "BOX_LAST_ROW=1")
	empty := func(above, text, _ []string, _ string) string { return typed(text, "") }
	b.expect("question", "your answer", empty)
	b.signal(syscall.SIGUSR1)
	b.expect("notice", "your answer", func(above, text, menu []string, last string) string {
		if s := aboveEnds(above, "a frame", "notice 1", ""); s != "" {
			return s
		}
		return empty(above, text, menu, last)
	})
}

func TestAnswerIsErasedOnPTY(t *testing.T) {
	b := startBox(t, 24, 96, "BOX_ANSWER=1", "BOX_LAST_ROW=1")
	b.expect("question", "your answer", func(_, text, _ []string, _ string) string { return typed(text, "") })
	b.send("y\r")
	b.expect("replaced", "your answer", func(above, _, _ []string, _ string) string {
		return aboveEnds(above, "start one", "start two", `ANSWER="y"`, "", "a frame")
	})
}

// The box as the program itself opens it, with the start screen painted again
// while the user types. It has no sandbox, so a plan comes first.
func TestBoxOfTheProgramOnPTY(t *testing.T) {
	for _, cols := range []int{120, 60} {
		t.Run(strconv.Itoa(cols), func(t *testing.T) {
			home := t.TempDir()
			b := startBox(t, 40, cols, "KONSOLAI_PTY_CHILD=box-run", "HOME="+home, "KONSOLAI_THEME_CWD="+home,
				"KONSOLAI_THEME_CFG="+filepath.Join(home, "none.yaml"), "INPUTRC=/dev/null")
			b.expect("the start", "plan first", func(_, text, _ []string, last string) string {
				if !strings.Contains(last, "main-model") {
					return "status line " + last
				}
				return typed(text, "ask anything")
			})
			b.send("zqx")
			time.Sleep(1200 * time.Millisecond) // the late probe answers in this time
			b.expect("after the late probe", "plan first", func(_, text, _ []string, _ string) string { return typed(text, "zqx") })
			b.settle("\x03")
			b.expect("Ctrl+C keeps the text above", "plan first", func(above, text, _ []string, _ string) string {
				if s := strings.Join(above, "\n"); strings.Count(s, "› zqx") != 1 {
					return "the text is not there once"
				}
				return typed(text, "ask anything")
			})
			b.settle("\x03")
			b.expect("Ctrl+C on nothing", "plan first", func(above, text, _ []string, _ string) string {
				return aboveEnds(above, "press Ctrl+D or type /exit to quit", "") + typed(text, "ask anything")
			})
			b.settle("\r")
			b.expect("an empty line leaves nothing", "plan first", func(above, text, _ []string, _ string) string {
				return aboveEnds(above, "press Ctrl+D or type /exit to quit", "") + typed(text, "ask anything")
			})
			b.send("/cmd\r")
			b.expect("shell mode", "shell", func(above, _, _ []string, _ string) string {
				if !strings.Contains(strings.Join(above, "\n"), "› /cmd") {
					return "no echo"
				}
				return ""
			})
		})
	}
}

// The warnings of the probes come with the next prompt, as they always did,
// and the status line says that the main model is down.
func TestProbeWarningAboveTheBoxOnPTY(t *testing.T) {
	b := startBox(t, 24, 96, "KONSOLAI_PTY_CHILD=box-down", "INPUTRC=/dev/null")
	b.expect("the start", "plan first", func(_, text, _ []string, _ string) string { return typed(text, "ask anything") })
	time.Sleep(500 * time.Millisecond) // the probe is refused at once
	b.settle("\r")
	b.expect("the warning", "plan first", func(above, text, _ []string, last string) string {
		if n := strings.Count(strings.Join(above, "\n"), "main model unreachable at 127.0.0.1"); n != 1 {
			return fmt.Sprintf("%d warnings", n)
		}
		if !strings.Contains(last, "● main down") {
			return "status line " + last
		}
		return typed(text, "ask anything")
	})
}
