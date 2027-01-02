package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// A page that is joined while somebody else still works is asked about at once. Nobody
// stops for the question, and only a yes puts it into the project.
func TestAsksAboutAPageEarly(t *testing.T) {
	second := strings.Replace(shopPage, "Shopping", "Second", 1)
	for name, tc := range map[string]struct {
		answer interaction.Answer
		// early and end are in the files of the last question and in the project after the first.
		early, atEnd bool
		page         string
	}{
		"kept":    {interaction.Answer{Choice: interaction.ChoiceApprove}, true, false, shopPage},
		"later":   {interaction.Answer{Choice: interaction.ChoiceContinue}, false, true, shopPage},
		"changed": {interaction.Answer{Choice: interaction.ChoiceChange, Text: "Call it Second."}, false, true, second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			answered := make(chan struct{})
			var team *Team
			lead := []step{agree("", nil), give(order{"id": "page", "title": "The landing page", "worker": "ada", "goal": "Make the page."}, order{"id": "plan", "worker": "bob", "goal": "Write the plan."}), do("team_wait", obj{}), do("team_join", obj{"task": "page"})}
			if tc.page == second {
				lead = append(lead, write("index.html", second))
			}
			b, c := designBench(t, false, map[string][]step{
				leadName: append(lead, joins("true")),
				"ada":    {write("index.html", shopPage), do(seePageName, obj{}), done("The page is there.")},
				"bob": {write("plan.txt", "one\n"), func(a asked) llm.Message {
					select {
					case <-answered:
					case <-a.gone:
					}
					return call("write_file", obj{"path": "plan.txt", "content": "two\n"})
				}, write("plan.txt", "two\n"), done("The plan is there.")},
			})
			c.Workers = append(c.Workers, Member{Name: "bob", Role: "You write.", Model: "test", May: MayChange})
			b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
				if q.Review.Part == "" {
					if q.Kind == interaction.KeepFiles && exists(b.project, "index.html") != tc.early {
						t.Errorf("before the end the page is in the project: %v", !tc.early)
					}
					return interaction.Answer{Choice: interaction.ChoiceApprove}
				}
				if q.Review.Part != "The landing page is ready, the others go on." || q.ChoiceAllowed(interaction.ChoiceReject) {
					t.Errorf("the question is %q with %v", q.Review.Part, q.Choices)
				}
				if s := team.Snapshot(); s.task("plan").Status != Working || exists(b.project, "index.html") {
					t.Errorf("the plan is %s", s.task("plan").Status)
				}
				if tc.answer.Choice != interaction.ChoiceApprove {
					close(answered) // after a yes the pause ends its call
				}
				return tc.answer
			}
			team = b.start(c)
			b.goOn(team)
			b.status(team, map[string]Status{"page": Joined, "plan": Joined})
			var keeps []interaction.Question
			for _, q := range b.user.asked {
				if q.Kind == interaction.KeepFiles {
					keeps = append(keeps, q)
				}
			}
			if len(keeps) != 2 || keeps[0].Review.Part == "" {
				t.Fatalf("it asked %s", b.user.kinds())
			}
			files := ""
			for _, f := range keeps[1].Review.Files {
				files += f.Path + " "
			}
			if strings.Contains(files, "index.html") != tc.atEnd || !strings.Contains(files, "plan.txt") {
				t.Errorf("the last question has %s", files)
			}
			if readFile(t, b.project, "index.html") != tc.page || readFile(t, b.project, "plan.txt") != "two\n" {
				t.Error("the project has other files")
			}
			if !team.Snapshot().Closed {
				t.Error("the run is not over")
			}
		})
	}
}

func exists(dir, rel string) bool {
	_, err := os.Stat(filepath.Join(dir, rel))
	return err == nil
}
