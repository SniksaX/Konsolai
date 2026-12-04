package app

import "github.com/SniksaX/Konsolai/internal/interaction"

// The web local-service question (WEB-32b/B6): a check command that failed
// because a local service is not reachable is surfaced to the page as ONE
// ordinary question frame, so the existing answer route (POST
// /api/turns/{id}/answer) resolves it. The three choices are the note's exact
// buttons; "Start it and retry" waits for the click and the core re-runs the
// check once (the core never starts a service).
const (
	// ServiceHintRetryChoice re-runs the failed check once.
	ServiceHintRetryChoice interaction.Choice = "Start it and retry"
	// ServiceHintContinueChoice continues without the check.
	ServiceHintContinueChoice interaction.Choice = "Continue without this check"
	// ServiceHintStopChoice stops the turn.
	ServiceHintStopChoice interaction.Choice = "Stop"
)

// ServiceHintQuestion builds the page question for one failed local-service
// check. The kind is RemoteConfirm on purpose: it is the existing never-auto
// question kind, so the page approval mode cannot answer it silently; the
// title/detail carry the local-service wording and the choices are the three
// exact buttons.
func ServiceHintQuestion(cmd, hostPort string) interaction.Question {
	return interaction.Question{
		Kind:    interaction.RemoteConfirm,
		Title:   cmd + " needs a service on " + hostPort + " that isn't reachable.",
		Detail:  "Start it and retry / Continue without this check / Stop",
		Choices: []interaction.Choice{ServiceHintRetryChoice, ServiceHintContinueChoice, ServiceHintStopChoice},
		Default: ServiceHintContinueChoice,
	}
}
