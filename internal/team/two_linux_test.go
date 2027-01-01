package team

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// Two teams work in one project and change a file that nobody holds alone. The second one hears it at its
// question, brings the new version in and asks again. Nothing of the first is lost.
func TestTwoTeamsInOneProject(t *testing.T) {
	const before = "one\ntwo\nthree\nfour\nfive\n"
	for name, c := range map[string]struct{ first, second, solved, want string }{
		"other lines": {"ONE\ntwo\nthree\nfour\nfive\n", "one\ntwo\nthree\nfour\nFIVE\n", "", "ONE\ntwo\nthree\nfour\nFIVE\n"},
		"same line":   {"one\ntwo\nFIRST\nfour\nfive\n", "one\ntwo\nSECOND\nfour\nfive\n", "one\ntwo\nFIRST and SECOND\nfour\nfive\n", "one\ntwo\nFIRST and SECOND\nfour\nfive\n"},
		"deleted":     {"", "one\ntwo\nSECOND\nfour\nfive\n", "SECOND\n", "SECOND\n"},
	} {
		t.Run(name, func(t *testing.T) {
			lead := []step{agree("test -d .", nil), give(order{"id": "one", "worker": "a", "goal": "Change it."}), joins("test -d .")}
			b := newBench(t, map[string]string{"requirements.txt": before, "other.txt": "x\n"}, nil)
			first := func() {
				change := write("requirements.txt", c.first)
				if c.first == "" {
					change = shell("rm requirements.txt")
				}
				other := newModel(t, map[string][]step{leadName: lead, "a": {change, done("Done.")}})
				o := options(b.project, filepath.Join(tempDir(t), "run"), other.url, b.opts.Engine)
				o.Ask = (&user{}).ask
				team, err := New(t.Context(), o, card("a"))
				if err != nil {
					t.Fatal(err)
				}
				defer team.Close()
				if err := team.Run(t.Context(), "Make it.", nil); err != nil {
					t.Fatalf("the first team: %v", err)
				}
			}
			told := ""
			again := []step{
				func(a asked) llm.Message {
					for _, m := range a.Messages {
						if strings.Contains(m.Content, "changed in the project meanwhile") {
							told = m.Content
						}
					}
					return call("read_file", obj{"path": "requirements.txt"})
				},
			}
			if c.solved != "" {
				again = append(again, done("Too early."), write("requirements.txt", c.solved))
			}
			again = append(again, shell("test -d ."), do("finish", obj{"summary": "Both are in it.", "check": "test -d ."}))
			b.model.scripts = map[string][]step{
				leadName: append([]step{lead[0], lead[1], lead[2], lead[2], lead[2], lead[2], lead[2]}, again...),
				"a":      {write("requirements.txt", c.second), write("new.txt", "new\n"), then(first, done("Done."))},
			}
			b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
				if len(b.user.asked) == 1 {
					if q.Review == nil || strings.Join(q.Review.Conflicts, " ") != "requirements.txt" {
						t.Errorf("the first question does not name the file: %+v", q.Review)
					}
					if c.first != "" && readFile(t, b.project, "requirements.txt") != c.first {
						t.Error("the work of the first team is gone")
					}
					return interaction.Answer{Choice: interaction.ChoiceChange, Text: "Bring in the new version, then ask again."}
				}
				return interaction.Answer{Choice: interaction.ChoiceApprove}
			}
			team := b.run(card("a"))
			if got := b.user.kinds(); got != "lead:keep_files lead:keep_files" {
				t.Errorf("the questions: %s", got)
			}
			if got := readFile(t, b.project, "requirements.txt"); got != c.want {
				t.Errorf("the project has %q, want %q", got, c.want)
			}
			if readFile(t, b.project, "new.txt") != "new\n" {
				t.Error("a file that only the second team wrote is not there")
			}
			if !strings.Contains(told, "Your copy has the new versions now") || strings.Contains(told, "<<<<<<< project") != (c.solved != "") {
				t.Errorf("the lead was told: %s", told)
			}
			refused := strings.Contains(strings.Join(b.model.results(leadName), "\n"), "have an open conflict: requirements.txt")
			if refused != (c.solved != "") {
				t.Errorf("the end with an open conflict was refused: %v", refused)
			}
			if !team.Snapshot().Closed {
				t.Error("the run is not over")
			}
		})
	}
}

// A file that changed in the project between the start of a command and its end was made
// from a version that nobody has any more. The end still shows a conflict.
func TestChangedDuringACommand(t *testing.T) {
	b, slow := newBench(t, map[string]string{"requirements.txt": "one\n"}, nil), ownSeconds(1)
	b.model.scripts = map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Change it."}), joins("true")},
		"a":      {do("read_file", obj{"path": "requirements.txt"}), shell(`v=$(cat requirements.txt); sleep ` + slow + `; printf '%s\nmore\n' "$v" > requirements.txt`), done("Done.")},
	}
	team := b.start(card("a"))
	go func() {
		waitFor(t, "the command", func() bool { return running("sleep\x00" + slow) })
		writeFiles(t, b.project, map[string]string{"requirements.txt": "of the other team\n"})
	}()
	var lost bool
	b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
		lost = lost || q.Review == nil || strings.Join(q.Review.Conflicts, " ") != "requirements.txt"
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	_ = team.Run(t.Context(), "Make it.", nil)
	if lost || len(b.user.asked) == 0 || readFile(t, b.project, "requirements.txt") != "of the other team\n" {
		t.Errorf("no conflict was shown: %+v", b.user.asked)
	}
}
