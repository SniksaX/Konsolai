// Package interaction is the typed seam between core decisions and whatever
// frontend asks the user. It imports no terminal or ui package: a terminal, a
// scripted test double, or a non-interactive run can all implement Interactor.
package interaction

import (
	"context"
	"fmt"
	"strings"
)

// Kind names the question a core decision needs answered.
type Kind int

const (
	PlanApproval Kind = iota
	// ConfirmAction is a per-action confirmation after the plan (an ordinary
	// write or command the core asks about); it is not a plan approval.
	ConfirmAction
	OutsidePlan
	RemoteConfirm
	MCPPrivate
	SetConfirm
	IndexConfirm
	RunConfirm
	UndoConfirm
	SensitiveWrite
	RunWrittenFile
	// Clarify is the model's one clarifying question of an act or build turn:
	// three options, a free-text fourth, skip or cancel. It is never
	// auto-answered; with nobody to answer it is skipped.
	Clarify
)

// String returns the stable lowercase name of a Kind.
func (k Kind) String() string {
	switch k {
	case PlanApproval:
		return "plan_approval"
	case ConfirmAction:
		return "confirm_action"
	case OutsidePlan:
		return "outside_plan"
	case RemoteConfirm:
		return "remote_confirm"
	case MCPPrivate:
		return "mcp_private"
	case SetConfirm:
		return "set_confirm"
	case IndexConfirm:
		return "index_confirm"
	case RunConfirm:
		return "run_confirm"
	case UndoConfirm:
		return "undo_confirm"
	case SensitiveWrite:
		return "sensitive_write"
	case RunWrittenFile:
		return "run_written_file"
	case Clarify:
		return "clarify"
	default:
		return fmt.Sprintf("kind(%d)", int(k))
	}
}

// Choice is a neutral answer value. The wire names are stable so a frontend can
// map its own buttons onto them.
type Choice string

const (
	ChoiceApprove    Choice = "approve"
	ChoiceReject     Choice = "reject"
	ChoiceApproveAll Choice = "approve_all"
	ChoiceQuit       Choice = "quit"
	ChoiceYes        Choice = "yes"
	ChoiceNo         Choice = "no"
	// The clarifying question's answers: one of the three options, the typed
	// fourth answer ("something else", carried in Answer.Text) or skip.
	ChoiceOption1 Choice = "option_1"
	ChoiceOption2 Choice = "option_2"
	ChoiceOption3 Choice = "option_3"
	ChoiceOption4 Choice = "option_4"
	ChoiceSkip    Choice = "skip"
)

// ClarifyTextMax caps the typed answer of the clarifying question, in
// characters.
const ClarifyTextMax = 500

// Label returns the human label a frontend shows for one offered choice. The
// wire name stays the stable decision value; these labels mirror the terminal's
// prompt options ([y]es [n]o [a]ll [q]uit) and are never decision ids.
func (c Choice) Label() string {
	switch c {
	case ChoiceApprove, ChoiceYes:
		return "Yes"
	case ChoiceReject, ChoiceNo:
		return "No"
	case ChoiceApproveAll:
		return "Yes for all"
	case ChoiceQuit:
		return "Quit"
	case ChoiceOption1:
		return "1"
	case ChoiceOption2:
		return "2"
	case ChoiceOption3:
		return "3"
	case ChoiceOption4:
		return "Something else"
	case ChoiceSkip:
		return "Skip"
	default:
		return string(c)
	}
}

// Question is one typed question. Detail holds the preview, host, server or
// command text the prompt needs; Choices and Default let a frontend render its
// own controls, while the terminal adapter keeps the historical prompt text.
type Question struct {
	Kind    Kind
	Title   string
	Detail  string
	Choices []Choice
	Default Choice
	// Options are the texts of a Clarify question's three options, in the
	// order of option_1 to option_3; empty for every other kind. omitempty
	// keeps the confirm_required frame of every other kind as it was.
	Options []string `json:",omitempty"`
}

// Answer is one typed answer. Cancelled is true when the user dismissed the
// prompt (Ctrl+C, EOF, closed dialog); an adapter never reports cancelled as a
// chosen answer.
type Answer struct {
	Choice    Choice
	Cancelled bool
	// Text is the typed answer of a Clarify question's option_4; empty for
	// every other answer (ValidateText enforces it).
	Text string `json:",omitempty"`
}

// Decision is the neutral meaning of an answer.
type Decision int

const (
	Approve Decision = iota
	Reject
	ApproveAll
	Quit
	Cancelled
)

// String returns the lowercase name of a Decision.
func (d Decision) String() string {
	switch d {
	case Approve:
		return "approve"
	case Reject:
		return "reject"
	case ApproveAll:
		return "approve_all"
	case Quit:
		return "quit"
	case Cancelled:
		return "cancelled"
	default:
		return fmt.Sprintf("decision(%d)", int(d))
	}
}

// Decision maps an answer onto the neutral decision core code branches on.
// An empty or unknown choice is treated as cancelled.
func (a Answer) Decision() Decision {
	if a.Cancelled {
		return Cancelled
	}
	switch a.Choice {
	case ChoiceApprove, ChoiceYes:
		return Approve
	case ChoiceReject, ChoiceNo:
		return Reject
	case ChoiceApproveAll:
		return ApproveAll
	case ChoiceQuit:
		return Quit
	default:
		return Cancelled
	}
}

// Interactor asks one typed question. A nil answer with an error means the
// prompt failed, not that the user declined.
type Interactor interface {
	Ask(ctx context.Context, q Question) (Answer, error)
}

func planChoices() []Choice {
	return []Choice{ChoiceApprove, ChoiceReject, ChoiceApproveAll, ChoiceQuit}
}

func confirmChoices() []Choice {
	return []Choice{ChoiceApprove, ChoiceReject, ChoiceApproveAll, ChoiceQuit}
}

// neverAutoChoices is the button set for a question that always needs the user:
// no approve-all, because a later question of the same kind still asks.
func neverAutoChoices() []Choice {
	return []Choice{ChoiceApprove, ChoiceReject, ChoiceQuit}
}

func yesNoChoices() []Choice {
	return []Choice{ChoiceYes, ChoiceNo}
}

// ConfirmActionQuestion asks to confirm one action (a write or a command) after
// the plan. Detail is the action preview; it is not a plan approval.
func ConfirmActionQuestion(title, preview string) Question {
	return Question{Kind: ConfirmAction, Title: title, Detail: preview, Choices: confirmChoices(), Default: ChoiceReject}
}

// PlanApprovalQuestion asks to approve a plan; Detail is the rendered preview.
func PlanApprovalQuestion(title, preview string) Question {
	return Question{Kind: PlanApproval, Title: title, Detail: preview, Choices: planChoices(), Default: ChoiceReject}
}

// OutsidePlanQuestion asks about an action outside the approved plan. The
// historical terminal prompt is the forced variant of the plan prompt.
func OutsidePlanQuestion(title, preview string) Question {
	return Question{Kind: OutsidePlan, Title: title, Detail: preview, Choices: planChoices(), Default: ChoiceReject}
}

// RunConfirmQuestion asks before running a fenced shell block.
func RunConfirmQuestion(title, preview string) Question {
	return Question{Kind: RunConfirm, Title: title, Detail: preview, Choices: confirmChoices(), Default: ChoiceReject}
}

// SetConfirmQuestion asks before a destructive /set operation.
func SetConfirmQuestion(title string) Question {
	return Question{Kind: SetConfirm, Title: title, Choices: confirmChoices(), Default: ChoiceReject}
}

// IndexConfirmQuestion asks before a slow index build.
func IndexConfirmQuestion(title string) Question {
	return Question{Kind: IndexConfirm, Title: title, Choices: confirmChoices(), Default: ChoiceReject}
}

// SensitiveWriteQuestion asks before a write that can run code later. It is
// NEVER auto-answerable: every frontend must ask the user even when approve-all
// or an auto-approve mode is set. The terminal prompt uses the historical
// confirmation bytes; a data frontend distinguishes the kind and its controls.
func SensitiveWriteQuestion(title, preview string) Question {
	return Question{Kind: SensitiveWrite, Title: title, Detail: preview, Choices: neverAutoChoices(), Default: ChoiceReject}
}

// RunWrittenFileQuestion asks before running a file the model wrote earlier in
// the same turn. It is NEVER auto-answerable: approve-all, a plan approval,
// --yes and a non-interactive run all refuse or require the user.
func RunWrittenFileQuestion(file, command string) Question {
	return RunWrittenFileSummaryQuestion("this runs a file written earlier in this turn: "+file, command)
}

// RunWrittenFileSummaryQuestion is the same question when the caller already
// built the full title (agent.Confirmer's ConfirmRunWritten passes the display
// summary). Detail is the command.
func RunWrittenFileSummaryQuestion(summary, command string) Question {
	return Question{Kind: RunWrittenFile, Title: summary, Detail: command, Choices: confirmChoices(), Default: ChoiceReject}
}

// ClarifyQuestion is the model's clarifying question with its three options.
func ClarifyQuestion(question string, options []string) Question {
	return Question{Kind: Clarify, Title: question, Options: append([]string(nil), options...),
		Choices: []Choice{ChoiceOption1, ChoiceOption2, ChoiceOption3, ChoiceOption4, ChoiceSkip}, Default: ChoiceSkip}
}

// ValidateText checks the typed text of an answer: it is allowed only for a
// Clarify question's option_4, where it is trimmed, capped at ClarifyTextMax
// characters and must not be empty. It returns the text to deliver.
func (q Question) ValidateText(c Choice, text string) (string, error) {
	if text == "" {
		if q.Kind == Clarify && c == ChoiceOption4 {
			return "", fmt.Errorf("the typed answer is empty")
		}
		return "", nil
	}
	if q.Kind != Clarify || c != ChoiceOption4 {
		return "", fmt.Errorf("text is only accepted for something else")
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("the typed answer is empty")
	}
	if r := []rune(text); len(r) > ClarifyTextMax {
		text = strings.TrimSpace(string(r[:ClarifyTextMax]))
	}
	return text, nil
}

// UndoConfirmQuestion asks before undoing the last answer's file changes.
func UndoConfirmQuestion(title string) Question {
	return Question{Kind: UndoConfirm, Title: title, Choices: confirmChoices(), Default: ChoiceReject}
}

// RemoteConfirmQuestion asks to send prompts to a remote model host.
func RemoteConfirmQuestion(host string) Question {
	return Question{Kind: RemoteConfirm, Title: remoteTitle(host), Detail: host, Choices: yesNoChoices(), Default: ChoiceNo}
}

// MCPPrivateQuestion asks to send a private MCP server's results to a remote model.
func MCPPrivateQuestion(server string) Question {
	return Question{Kind: MCPPrivate, Title: mcpTitle(server), Detail: server, Choices: yesNoChoices(), Default: ChoiceNo}
}

func remoteTitle(host string) string {
	return fmt.Sprintf("this sends your prompts and file contents to %s", host)
}

func mcpTitle(server string) string {
	return fmt.Sprintf("this sends MCP results from %s to the remote model", server)
}

// Subject returns the host or server a remote/private question is about.
func (q Question) Subject() string {
	if q.Detail != "" {
		return q.Detail
	}
	return strings.TrimSpace(q.Title)
}

// NeverAutoAnswered reports whether a frontend must refuse to answer this
// question from approve-all or auto-approve state, so the answer is always an
// explicit user decision: the code-running writes (sensitive_write,
// run_written_file), the remote-model confirmation and the private-MCP-server
// consent. Both consents send data off the machine (G2), so approve-all memory,
// a configured all_safe approval mode and the --yes flag never approve them;
// only an explicit yes (or, for the remote model, the configured privacy
// setting) does. A non-interactive frontend refuses instead of asking.
func (q Question) NeverAutoAnswered() bool {
	return q.Kind == SensitiveWrite || q.Kind == RunWrittenFile ||
		q.Kind == RemoteConfirm || q.Kind == MCPPrivate
}

// ChoiceAllowed reports whether a choice is offered by the question.
func (q Question) ChoiceAllowed(c Choice) bool {
	if len(q.Choices) == 0 {
		return true
	}
	for _, offered := range q.Choices {
		if offered == c {
			return true
		}
	}
	return false
}
