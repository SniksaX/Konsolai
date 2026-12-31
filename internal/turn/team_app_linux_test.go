package turn

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/apps"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/tools"
)

func newTeamApp(t *testing.T) *boxTurn {
	b, _ := newTeamLook(t, false)
	m := apps.New()
	t.Cleanup(func() { m.Close(time.Second) })
	setup := b.setup
	b.setup = func(r *Runner) {
		if r.Client != nil { // apps() only asks for the apps
			setup(r)
		}
		r.Apps, r.Profile.Agent.Look = m, "off"
	}
	return b
}

// "Run the app" on a folder with only a page: the question of Code, and the page is
// there for the user.
func TestTeamStartsTheApp(t *testing.T) {
	b := newTeamApp(t)
	b.write("index.html", pageGood, b.dir)
	b.at(pick(interaction.ChoiceApprove, ""))
	b.run(matrixCall("s", tools.StartAppName, `{}`), finishAt("f", "The app runs.", nil))
	list := b.apps()
	if b.res.ExitCode != 0 || b.user.kinds() != "start_app" || len(list) != 1 || list[0].URL == "" || list[0].SessionID != b.res.SessionID {
		t.Fatalf("exit %d %s, asked %s, apps %+v\n%s", b.res.ExitCode, b.res.Reason, b.user.kinds(), list, b.warnings())
	}
	res, err := http.Get(list[0].URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Error(res.Status)
	}
	has(t, "what the lead is told", b.bodies[0], "never say that the app runs because of it", "call start_app: only that runs it for the user")
	has(t, "the history", b.stored(), "The app runs at "+list[0].URL)
}

// The files are not kept yet: nothing starts before the yes, and nothing after a no.
func TestTeamAppNeedsTheFiles(t *testing.T) {
	for choice, want := range map[interaction.Choice]string{interaction.ChoiceApprove: "keep_files start_app", interaction.ChoiceReject: "keep_files"} {
		b := newTeamApp(t)
		b.at(func(interaction.Question) interaction.Answer {
			if len(b.apps()) != 0 {
				t.Error("the app runs before the yes")
			}
			return interaction.Answer{Choice: choice}
		})
		b.run(write("w", "index.html", pageGood), matrixCall("s", tools.StartAppName, `{}`), finishAt("f", "The page is there.", nil))
		if got := b.user.kinds(); got != want || len(b.apps()) != strings.Count(want, "start_app") {
			t.Errorf("asked %s, want %s, apps %+v\n%s", got, want, b.apps(), b.warnings())
		}
		has(t, "what the lead was told", b.model(), "The app has not started yet: it needs the changes")
		if choice == interaction.ChoiceReject {
			has(t, "the history", b.stored(), "It was not started, because the changes were not kept.")
		}
	}
}

// The start command of finish gives the button, and the button needs no model.
func TestTeamStartButton(t *testing.T) {
	b := newTeamApp(t)
	b.at(pick(interaction.ChoiceApprove, ""))
	b.run(write("w", "index.html", pageGood), finishAt("f", "The page is there.", map[string]any{"start_command": "python3 -m http.server 8000 --bind 127.0.0.1", "start_port": 8000}))
	if b.res.Start == nil || b.user.kinds() != "keep_files" {
		t.Fatalf("start %+v, asked %s\n%s", b.res.Start, b.user.kinds(), b.warnings())
	}
}
