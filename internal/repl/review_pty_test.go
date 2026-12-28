package repl

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/SniksaX/Konsolai/internal/ui/theme"
	"github.com/creack/pty"
)

const (
	reviewChoices = "[y] keep all, [c] change something, [n] keep nothing"
	changePrompt  = "what should change (empty goes back): "
)

// questionChild prints more lines than any screen has and asks through the
// editor, as the REPL does.
func questionChild(kind string) {
	if order, ok := strings.CutPrefix(kind, "check-"); ok {
		checkChild(order)
	}
	pastes := NewPasteStore()
	rd, err := NewReadline(nil, func() string { return "FOOTER_MARK" }, pastes, commands.Default())
	if err != nil {
		os.Stderr.WriteString(err.Error())
		os.Exit(1)
	}
	r := rd.(*rlReader)
	r.SetPlaceholder("ask anything")
	installEditorPromptReader(answerReader(r, pastes))
	ui.SetTerminalKeys(r.ReadKey, r.DropKeys)
	const lines = 2100
	diff := fmt.Sprintf("diff --git a/a.txt b/a.txt\n@@ -0,0 +1,%d @@\n", lines) + strings.Repeat("+a new line\n", lines)
	var q interaction.Question
	switch kind {
	case "review":
		q = interaction.ReviewQuestion("Keep these changes? 1 file", "Files:\n  new      a.txt", diff,
			[]interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceReject})
	case "groups":
		fmt.Print(diff)
		q = interaction.KeepFilesQuestion("Keep these files?", "", []string{"one", "two"})
	default:
		fmt.Print(diff)
		line, err := r.ReadLine(context.Background(), "› ")
		fmt.Printf("ANSWER=%q %v\n", pastes.Expand(line), err)
		os.Exit(0)
	}
	stop := make(chan struct{})
	go func() { // the welcome probe sets the hint whenever it ends
		for {
			select {
			case <-stop:
				return
			case <-time.After(5 * time.Millisecond):
				r.SetPlaceholder("ask anything")
			}
		}
	}()
	ans, err := ui.NewInteractor(ui.InteractorOptions{}).AskQuestion(context.Background(), q)
	close(stop)
	fmt.Printf("ANSWER=%s %q %v\n", ans.Choice, ans.Text, err)
	line, err := r.ReadLine(context.Background(), "› ")
	fmt.Printf("NEXT=%q %v\n", line, err)
	os.Exit(0)
}

// checkChild fills the screen and runs the last check as a turn does, with the
// hint before or after the spinner.
func checkChild(order string) {
	fmt.Print(strings.Repeat("a line above\n", 60))
	ctx, stop := ui.InterruptContext(context.Background())
	defer stop()
	check, cancel := context.WithCancel(ctx)
	sink := ui.NewEventSink(ui.EventSinkOptions{})
	if strings.HasSuffix(order, "-plain") {
		ui.SetSpinnerOff(true)
	}
	busy := func(on bool) { sink.Emit(event.Busy{ID: "last-check", Label: "running the check", On: on}) }
	spinnerFirst := strings.HasPrefix(order, "spinner")
	if spinnerFirst {
		busy(true)
		time.Sleep(200 * time.Millisecond)
	}
	skipped := make(chan bool, 1)
	go func() {
		skip := ui.NewInteractor(ui.InteractorOptions{}).WatchCheck(check, "npm test")
		cancel()
		skipped <- skip
	}()
	if !spinnerFirst {
		time.Sleep(200 * time.Millisecond)
		busy(true)
	}
	<-check.Done()
	// The sandbox takes a moment to end the command. The terminal prints its ^C
	// after the signal, and the spinner clears it.
	time.Sleep(200 * time.Millisecond)
	busy(false)
	fmt.Printf("AFTER skipped=%v stopped=%v\n", <-skipped, ctx.Err() != nil)
	os.Exit(0)
}

func startQuestionPTY(t *testing.T, kind, color string, rows, cols int) *ptyView {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestReviewChoicesOnPTY$")
	cmd.Env = append(ptyChildEnv(t), "KONSOLAI_PTY_CHILD=question-"+kind, color)
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = pt.Close()
		_ = cmd.Wait()
	})
	return startView(t, pt, rows, cols)
}

// noSpaces makes a text that wraps comparable with the one that was printed.
func noSpaces(s string) string { return strings.Join(strings.Fields(s), "") }

// inputBox is what stands between the last two rules, when the cursor is there.
// In the look the rules are at most 100 columns wide and the upper one has a
// word.
func inputBox(sc *screen) string {
	var rules []int
	for i, line := range sc.lines() {
		if strings.Count(line, "─") == sc.w || strings.HasPrefix(line, "─") && strings.HasSuffix(line, "─") &&
			theme.DisplayWidth(line) == min(sc.w, 100) {
			rules = append(rules, i)
		}
	}
	if len(rules) < 2 {
		return ""
	}
	top, end := rules[len(rules)-2], rules[len(rules)-1]
	if sc.r <= top || sc.r >= end {
		return ""
	}
	return strings.Join(sc.lines()[top+1:end], " ")
}

// The choices of the last question are readable at the bottom of a full screen,
// each time it is asked, and after the answer.
func TestReviewChoicesOnPTY(t *testing.T) {
	if kind, ok := strings.CutPrefix(os.Getenv("KONSOLAI_PTY_CHILD"), "question-"); ok {
		questionChild(kind)
	}
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	for _, size := range [][2]int{{24, 80}, {40, 110}, {60, 200}, {24, 40}} {
		for _, color := range []string{"NO_COLOR=1", "COLORTERM=truecolor"} {
			t.Run(fmt.Sprintf("%dx%d %s", size[0], size[1], color), func(t *testing.T) {
				v := startQuestionPTY(t, "review", color, size[0], size[1])
				rule, change := strings.Repeat("─", size[1]), strings.TrimSpace(changePrompt)
				if color != "NO_COLOR=1" {
					rule = theme.StripANSI(wordRule("your answer", min(size[1], 100)))
					if size[1] < len(changePrompt)+8 {
						change = "›" // the question stands above the box
					}
				}
				asked := func(times int) func(*screen) bool {
					return func(sc *screen) bool {
						return strings.Count(noSpaces(sc.dump()), noSpaces(reviewChoices)) == times &&
							inputBox(sc) == "choice [y/c/n]:" && strings.Contains(sc.dump(), "FOOTER_MARK")
					}
				}
				sc := v.expect("choices and prompt", asked(1))
				if !strings.Contains(noSpaces(sc.dump()), noSpaces("? Keep these changes? 1 file"+reviewChoices+rule+"choice")) {
					failScreen(t, "the choices are not between the question and the box", sc, v.raw())
				}
				v.write("what\r")
				v.expect("choices after an unreadable line", asked(2))
				v.write("c\r")
				v.expect("text prompt", func(sc *screen) bool { return inputBox(sc) == change })
				v.write("\r")
				v.expect("choices after going back", asked(3))
				v.write("y\r")
				sc = v.expect("answer", screenHasAll("ANSWER=approve", "› ask anything"))
				if n := strings.Count(noSpaces(sc.dump()), noSpaces(reviewChoices)); n != 3 {
					failScreen(t, fmt.Sprintf("the choices are there %d times after the answer, want 3", n), sc, v.raw())
				}
			})
		}
	}
}

// Every prompt of the editor is there on the last row of a full screen, also
// one that wraps, and the output above stays.
func TestPromptOnTheLastRowOnPTY(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	for _, tc := range []struct {
		kind, prompt, above string
		cols                int
	}{
		{"main", "› ask anything", "+a new line", 80},
		{"main", "› ask anything", "+a new line", 12}, // only the hint wraps
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 80},
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 40},
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 50},
	} {
		t.Run(fmt.Sprintf("%s %d", tc.kind, tc.cols), func(t *testing.T) {
			v := startQuestionPTY(t, tc.kind, "NO_COLOR=1", 24, tc.cols)
			v.expect("prompt", func(sc *screen) bool {
				// A prompt that wraps stands there twice. No hint follows it.
				return strings.HasSuffix(noSpaces(inputBox(sc)), noSpaces(tc.prompt)) && strings.Contains(sc.dump(), tc.above)
			})
			v.write("n\r")
			v.expect("answer", screenHas("ANSWER="))
		})
	}
}

// Ctrl+C at a question gives the main prompt its hint back.
func TestHintAfterAStoppedQuestionOnPTY(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	v := startQuestionPTY(t, "review", "NO_COLOR=1", 24, 80)
	v.expect("question", func(sc *screen) bool { return inputBox(sc) == "choice [y/c/n]:" })
	v.write("\x03")
	v.expect("main prompt", func(sc *screen) bool {
		return strings.Contains(sc.dump(), "ANSWER=") && inputBox(sc) == "› ask anything"
	})
}

// A text that grows by several rows at once on the last rows of a full screen
// is there completely, between its two rules, and stays so after the next key.
func TestPasteOnTheLastRowOnPTY(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	lines := func(n, width int) string {
		var s []string
		for i := 1; i <= n; i++ {
			s = append(s, fmt.Sprintf("L%d%s", i, strings.Repeat("x", width)))
		}
		return strings.Join(s, "\r")
	}
	for _, tc := range []struct{ name, text, after, shown string }{
		{"3 lines", lines(3, 3), "", ""},
		{"10 lines", lines(10, 3), "", ""},
		{"10 lines that wrap", lines(10, 90), "", ""},
		{"blank lines first", "\r\r\r\r" + lines(3, 3), "", ""},
		{"one long line", "A" + strings.Repeat("b", 700) + "Z", "", ""},
		{"40 lines", lines(40, 3), "", "[pasted #1 · 40 lines]"},
		{"15 lines unfolded", lines(15, 3), "\x1a", ""},
		{"typed", strings.ReplaceAll(lines(4, 90), "\r", "\n"), "", ""}, // Ctrl+J between the lines; every key draws the box again
	} {
		for _, kind := range []string{"main", "review"} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				v := startQuestionPTY(t, kind, "NO_COLOR=1", 24, 80)
				prompt, hint := "› ", "ask anything"
				if kind == "review" {
					prompt, hint = changePrompt, ""
					v.expect("choices", func(sc *screen) bool { return inputBox(sc) == "choice [y/c/n]:" })
					v.write("c\r")
				}
				v.expect("prompt", func(sc *screen) bool { return inputBox(sc) == strings.TrimSpace(prompt+hint) })
				shown := tc.shown
				if shown == "" {
					shown = tc.text
				}
				box := func(more string) func(*screen) bool {
					return func(sc *screen) bool {
						return noSpaces(inputBox(sc)) == noSpaces(prompt+shown+more) && strings.Contains(sc.dump(), "FOOTER_MARK")
					}
				}
				if tc.name == "typed" {
					v.write(tc.text)
				} else {
					v.write("\x1b[200~" + tc.text + "\x1b[201~")
				}
				if tc.after != "" {
					v.expect("folded paste", func(sc *screen) bool { return strings.Contains(inputBox(sc), "[pasted #1") })
					v.write(tc.after)
				}
				v.expect("the whole paste", box(""))
				v.write("Q")
				v.expect("the paste and a key", box("Q"))
				v.write("\r")
				v.expect("answer", screenHas("ANSWER="))
			})
		}
	}
}

// The hint of the last check stands once on its own line, the spinner below it,
// and Ctrl+C leaves nothing glued to what comes next.
func TestCheckHintOnPTY(t *testing.T) {
	if _, err := os.Stat("/dev/ptmx"); err != nil {
		t.Skip("no /dev/ptmx")
	}
	const hint = "checking the result again (Ctrl+C skips only this check): npm test"
	for _, order := range []string{"spinner", "hint", "spinner-plain", "hint-plain"} {
		t.Run(order, func(t *testing.T) {
			v := startQuestionPTY(t, "check-"+order, "NO_COLOR=1", 24, 80)
			plain := strings.HasSuffix(order, "-plain")
			at := func(sc *screen) int {
				if strings.Count(sc.dump(), "checking the result again") != 1 {
					return -1
				}
				i := slices.Index(sc.lines(), hint)
				if i < 1 || sc.lines()[i-1] != "a line above" {
					return -1
				}
				return i
			}
			v.expect("hint and spinner", func(sc *screen) bool {
				i := at(sc)
				return i > 0 && strings.Contains(sc.lines()[i+1], " running the check") != plain
			})
			time.Sleep(300 * time.Millisecond) // the skip is ready, the spinner ran on
			v.write("\x03")
			v.expect("the end", func(sc *screen) bool {
				i := at(sc)
				if i < 1 {
					return false
				}
				rest := strings.Join(sc.lines()[i+1:], "\n")
				if plain { // the echo of the terminal has a line too
					rest = strings.TrimPrefix(rest, "^C\n")
				}
				return strings.TrimSpace(rest) == "AFTER skipped=true stopped=false"
			})
		})
	}
}
