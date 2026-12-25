package interaction

import (
	"fmt"
	"strings"
)

// AppCard is the app of a StartApp question. Its texts are already safe to
// show: hidden characters in them are marked.
type AppCard struct {
	Command string `json:"command"`
	// Folder is where it runs, relative to the project: "." for its root.
	Folder string `json:"folder"`
	// Port is where it answers, or 0 when that is not known.
	Port int `json:"port"`
	// Replaces is the command of the app that is stopped first, or "".
	Replaces string `json:"replaces"`
}

// StartAppQuestion asks before an app starts. It is NEVER auto-answerable, and a
// yes counts for this start only.
func StartAppQuestion(a AppCard) Question {
	return Question{Kind: StartApp, Title: "Start this app on your machine?", Detail: a.text(), Plain: true, App: &a,
		Choices: []Choice{ChoiceApprove, ChoiceReject}, Default: ChoiceReject}
}

func (a AppCard) text() string {
	var b strings.Builder
	b.WriteString("It runs outside the sandbox, with your access to files and network, until you stop it or Konsolai ends.\n")
	if a.Folder != "." {
		b.WriteString("Folder: " + a.Folder + "\n")
	}
	if a.Port > 0 {
		fmt.Fprintf(&b, "Port: %d\n", a.Port)
	}
	if a.Replaces != "" {
		b.WriteString("Stops first the app that runs now:\n" + marked(a.Replaces))
	}
	// The command comes last and marked, so that no line of it can pass for one
	// of Konsolai.
	b.WriteString("Command:\n" + marked(a.Command))
	return strings.TrimSuffix(b.String(), "\n")
}

func marked(text string) string {
	return "  | " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n  | ") + "\n"
}
