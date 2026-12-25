package ui

import (
	"bytes"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/interaction"
)

func startQuestion() interaction.Question {
	return interaction.StartAppQuestion(interaction.AppCard{Command: "npm start", Folder: "web", Port: 3000, Replaces: "npm run old"})
}

func TestLookStartApp(t *testing.T) {
	scr := lookAt(t, 96, 40)
	open, then, a := asks(t, scr, startQuestion(), "y")
	for _, want := range []string{"Start this app on your machine?", "port 3000", "npm start", "It runs in web.", "outside the sandbox", "npm run old", "y start it · n do not start"} {
		if !strings.Contains(open, want) {
			t.Errorf("no %q in\n%s", want, open)
		}
	}
	if a.Choice != interaction.ChoiceApprove || !strings.Contains(then, "Start the app") {
		t.Errorf("%+v\n%s", a, then)
	}
	_, then, a = asks(t, scr, startQuestion(), "n")
	if a.Choice != interaction.ChoiceReject || !strings.Contains(then, "Not started") {
		t.Errorf("%+v\n%s", a, then)
	}
}

func TestPlainStartApp(t *testing.T) {
	for key, want := range map[string]interaction.Choice{"y": interaction.ChoiceApprove, "n": interaction.ChoiceReject} {
		var out bytes.Buffer
		// Not even a yes for everything answers this.
		in := NewInteractor(InteractorOptions{Out: &out, AutoApprove: func() bool { return true }})
		a, err := adapterAsk(t, in, startQuestion(), key)
		if err != nil || a.Choice != want {
			t.Errorf("%s: %+v, %v", key, a, err)
		}
		for _, part := range []string{"Start this app on your machine?", "  | npm start", "[y] start it [n] do not start"} {
			if !strings.Contains(out.String(), part) {
				t.Errorf("no %q in\n%s", part, out.String())
			}
		}
	}
}
