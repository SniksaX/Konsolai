package repl

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/commands"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/ui"
	"github.com/creack/pty"
)

const reviewChoices = "[y] keep all, [c] change something, [n] keep nothing"

// questionChild prints more lines than any screen has and asks through the
// editor, as the REPL does.
func questionChild(kind string) {
	rd, err := NewReadline(nil, func() string { return "FOOTER_MARK" }, nil, commands.Default())
	if err != nil {
		os.Stderr.WriteString(err.Error())
		os.Exit(1)
	}
	r := rd.(*rlReader)
	r.SetPlaceholder("ask anything")
	installEditorPromptReader(r.ReadLine)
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
		fmt.Printf("ANSWER=%q %v\n", line, err)
		os.Exit(0)
	}
	ans, err := ui.NewInteractor(ui.InteractorOptions{}).AskQuestion(context.Background(), q)
	fmt.Printf("ANSWER=%s %v\n", ans.Choice, err)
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
func inputBox(sc *screen) string {
	var rules []int
	for i, line := range sc.lines() {
		if strings.Count(line, "─") == sc.w {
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
				asked := func(times int) func(*screen) bool {
					return func(sc *screen) bool {
						return strings.Count(noSpaces(sc.dump()), noSpaces(reviewChoices)) == times &&
							strings.HasPrefix(inputBox(sc), "choice [y/c/n]: ") && strings.Contains(sc.dump(), "FOOTER_MARK")
					}
				}
				sc := v.expect("choices and prompt", asked(1))
				if rule := strings.Repeat("─", size[1]); !strings.Contains(noSpaces(sc.dump()), noSpaces("? Keep these changes? 1 file"+reviewChoices+rule+"choice")) {
					failScreen(t, "the choices are not between the question and the box", sc, v.raw())
				}
				v.write("what\r")
				v.expect("choices after an unreadable line", asked(2))
				v.write("c\r")
				v.expect("text prompt", func(sc *screen) bool { return strings.HasPrefix(inputBox(sc), "what should change") })
				v.write("\r")
				v.expect("choices after going back", asked(3))
				v.write("y\r")
				sc = v.expect("answer", screenHas("ANSWER=approve <nil>"))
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
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 80},
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 40},
		{"groups", "keep [y] all, [n] none, or numbers like 1,3: ", "2) two", 50}, // only the placeholder wraps
	} {
		t.Run(fmt.Sprintf("%s %d", tc.kind, tc.cols), func(t *testing.T) {
			v := startQuestionPTY(t, tc.kind, "NO_COLOR=1", 24, tc.cols)
			v.expect("prompt", func(sc *screen) bool {
				return strings.Contains(noSpaces(inputBox(sc)), noSpaces(tc.prompt)) && strings.Contains(sc.dump(), tc.above)
			})
			v.write("n\r")
			v.expect("answer", screenHas("ANSWER="))
		})
	}
}
