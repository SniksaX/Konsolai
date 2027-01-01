// Package interaction is the typed seam between core decisions and whatever
// frontend asks the user. It imports no terminal or ui package: a terminal, a
// scripted test double, or a non-interactive run can all implement Interactor.
package interaction

import (
	"context"
	"fmt"
	"slices"
	"strconv"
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
	// HostCommand asks before a command gets more than the sandbox gives: the
	// network, the whole machine, or a machine without a sandbox.
	HostCommand
	// KeepFiles asks once, at the end of a turn, which files that commands
	// changed outside the plan go to the project.
	KeepFiles
	// CheckRunning is shown while the last check of a turn runs, so that the
	// user can skip it. It goes away without an answer when the check ends.
	CheckRunning
	// ShowPlan asks in an Auto turn, before the first change, whether the user
	// agrees with the direction. A yes allows no file, no command and no network.
	ShowPlan
	// StartApp asks before an app starts on the user's machine, where it runs
	// until he stops it.
	StartApp
	// StartTeams asks before a general lead starts teams, or sends one back with a message
	// that the user did not see yet.
	StartTeams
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
	case HostCommand:
		return "host_command"
	case KeepFiles:
		return "keep_files"
	case CheckRunning:
		return "check_running"
	case ShowPlan:
		return "show_plan"
	case StartApp:
		return "start_app"
	case StartTeams:
		return "start_teams"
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
	// ChoiceKeepSome answers a KeepFiles question with some of its groups.
	// Answer.Text holds their numbers, such as "1,3".
	ChoiceKeepSome Choice = "keep_some"
	// ChoiceChange and ChoiceContinue answer the KeepFiles question of a
	// try-first turn. The turn goes on: with what the user typed (Answer.Text),
	// or as before with new limits. ChoiceChange answers a ShowPlan question too.
	ChoiceChange   Choice = "change"
	ChoiceContinue Choice = "continue"
	// ChoiceAlways answers a ChatRemoteQuestion for every chat, until the user
	// takes it back in the settings.
	ChoiceAlways Choice = "always"
)

// ChangeTextMax caps what the user types for ChoiceChange, in characters.
const ChangeTextMax = 4000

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
	case ChoiceKeepSome:
		return "Keep some"
	case ChoiceChange:
		return "Change something"
	case ChoiceContinue:
		return "Continue"
	case ChoiceAlways:
		return "Always for this host"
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
	// order of option_1 to option_3, or the groups of a KeepFiles question;
	// empty for every other kind. omitempty keeps the confirm_required frame of
	// every other kind as it was.
	Options []string `json:",omitempty"`
	// Diff holds the diffs of a ReviewQuestion, or of the files that a
	// HostCommand gets, one file after the other.
	Diff string `json:",omitempty"`
	// Matters are the files of a KeepFiles question with groups that the user
	// should look at first, with the reason in their Matters. Their diffs are in
	// Diff. A question with a Review has them there.
	Matters []ReviewFile `json:",omitempty"`
	// Plain says that Detail is a diff or Konsolai's own text and not the content
	// of a file, so that it gets no line numbers.
	Plain bool `json:",omitempty"`
	// Review holds the facts of the question at the end of a try-first turn, and
	// Access those of a HostCommand question. nil for every other question.
	Review *Review `json:",omitempty"`
	Access *Access `json:",omitempty"`
	// Plan is what a ShowPlan question shows, and nil for every other question.
	Plan *PlanCard `json:",omitempty"`
	// App is what a StartApp question is about, and nil for every other question.
	App *AppCard `json:",omitempty"`
	// Teams is what a StartTeams question is about, and nil for every other question.
	Teams *TeamsPlan `json:",omitempty"`
	// Shared is what a SharedFilesQuestion is about, and nil for every other
	// question.
	Shared *SharedCard `json:",omitempty"`
	// Undo says what an UndoConfirm question does to each file, for the terminal.
	Undo []UndoItem `json:"-"`
}

// UndoItem is one file of an UndoConfirm question.
type UndoItem struct{ Path, Text string }

// Answer is one typed answer. Cancelled is true when the user dismissed the
// prompt (Ctrl+C, EOF, closed dialog); an adapter never reports cancelled as a
// chosen answer.
type Answer struct {
	Choice    Choice
	Cancelled bool
	// Text is the typed answer of a Clarify question's option_4 or the group
	// numbers of a KeepFiles question's keep_some; empty for every other answer
	// (ValidateText enforces it).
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
	case ChoiceApprove, ChoiceYes, ChoiceAlways:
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

// HostCommandQuestion asks to run one command with more than the sandbox
// gives. title says in plain words what the user allows. It is NEVER
// auto-answerable, and a yes counts for this command only. Set Diff when the
// command gets files that the user must see.
func HostCommandQuestion(title, command string) Question {
	return Question{Kind: HostCommand, Title: title, Detail: command, Choices: neverAutoChoices(), Default: ChoiceReject}
}

// KeepFilesQuestion asks which groups of files to keep. approve keeps all,
// reject keeps nothing. It is NEVER auto-answerable. Read the answer with
// KeptGroups: Decision has no value for some of them.
func KeepFilesQuestion(title, detail string, groups []string) Question {
	return Question{Kind: KeepFiles, Title: title, Detail: detail, Options: append([]string(nil), groups...),
		Choices: []Choice{ChoiceApprove, ChoiceKeepSome, ChoiceReject}, Default: ChoiceReject}
}

// ReviewQuestion is the KeepFiles question at the end of a try-first turn. It
// has no groups: a yes keeps everything that diff and detail show, except the
// Extras of its Review. keep_some does the same and keeps those extras too.
func ReviewQuestion(title, detail, diff string, choices []Choice) Question {
	return Question{Kind: KeepFiles, Title: title, Detail: detail, Diff: diff, Choices: choices, Default: ChoiceReject}
}

// CheckRunningQuestion lets the user skip the check that runs.
func CheckRunningQuestion(command string) Question {
	return Question{Kind: CheckRunning, Title: "Checking the result again", Detail: command, Choices: []Choice{ChoiceSkip}, Default: ChoiceSkip}
}

// KeptGroups returns the indexes of the groups a KeepFiles answer keeps.
func (q Question) KeptGroups(a Answer) []int {
	if q.Kind != KeepFiles || a.Cancelled {
		return nil
	}
	switch a.Choice {
	case ChoiceApprove:
		all := make([]int, len(q.Options))
		for i := range all {
			all[i] = i
		}
		return all
	case ChoiceKeepSome:
		groups, _ := q.groupNumbers(a.Text)
		return groups
	}
	return nil
}

// groups counts what the numbers of keep_some can name.
func (q Question) groups() int {
	if q.Review != nil {
		return len(q.Review.Extras)
	}
	return len(q.Options)
}

// groupNumbers reads "1,3" or "1 3" as indexes, sorted and without doubles.
func (q Question) groupNumbers(text string) ([]int, error) {
	var groups []int
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > q.groups() {
			return nil, fmt.Errorf("%q is not one of the numbers 1 to %d", f, q.groups())
		}
		groups = append(groups, n-1)
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("no group is chosen")
	}
	slices.Sort(groups)
	return slices.Compact(groups), nil
}

// ValidateText checks the typed text of an answer. It is allowed for a Clarify
// question's option_4, where it is trimmed, capped at ClarifyTextMax characters
// and must not be empty, and for a KeepFiles question's keep_some, where it
// must hold group numbers. ChoiceChange needs a text too. It returns the text
// to deliver.
func (q Question) ValidateText(c Choice, text string) (string, error) {
	if (q.Kind == KeepFiles || q.Kind == ShowPlan || q.Kind == StartTeams) && c == ChoiceChange {
		return typed(text, ChangeTextMax)
	}
	if q.Kind == KeepFiles && c == ChoiceKeepSome {
		groups, err := q.groupNumbers(text)
		if err != nil {
			return "", err
		}
		var numbers []string
		for _, i := range groups {
			numbers = append(numbers, strconv.Itoa(i+1))
		}
		return strings.Join(numbers, ","), nil
	}
	if text == "" {
		if q.Kind == Clarify && c == ChoiceOption4 {
			return "", fmt.Errorf("the typed answer is empty")
		}
		return "", nil
	}
	if q.Kind != Clarify || c != ChoiceOption4 {
		return "", fmt.Errorf("text is only accepted for something else")
	}
	return typed(text, ClarifyTextMax)
}

func typed(text string, most int) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", fmt.Errorf("the typed answer is empty")
	}
	if r := []rune(text); len(r) > most {
		text = strings.TrimSpace(string(r[:most]))
	}
	return text, nil
}

// UndoConfirmQuestion asks before undoing the last answer's file changes.
func UndoConfirmQuestion(title string) Question {
	return Question{Kind: UndoConfirm, Title: title, Choices: confirmChoices(), Default: ChoiceReject}
}

// RemoteConfirmQuestion asks to send prompts to a remote model host.
func RemoteConfirmQuestion(host string) Question {
	return RemoteQuestion(host, false)
}

// RemoteQuestion is RemoteConfirmQuestion for a turn that may send pictures too.
func RemoteQuestion(host string, pictures bool) Question {
	return Question{Kind: RemoteConfirm, Title: remoteTitle(host, pictures), Detail: host, Choices: yesNoChoices(), Default: ChoiceNo}
}

// ChatRemoteQuestion is RemoteQuestion where chats run side by side. Only this
// question has ChoiceAlways: the ones about a session that ran on this machine,
// shared files, private MCP results and a search are about something else than
// the host.
func ChatRemoteQuestion(host string, pictures bool) Question {
	what := "The request leaves"
	if pictures {
		what = "The request and its pictures leave"
	}
	return Question{Kind: RemoteConfirm, Title: "Allow remote model host " + host + "?",
		Detail: what + " this machine for this host.", Choices: append(yesNoChoices(), ChoiceAlways), Default: ChoiceNo}
}

// Who of a session wants to send something to a remote model.
const (
	RemoteMain   = "main"
	RemoteFast   = "fast"
	RemoteAgents = "agents"
)

// SessionRemoteQuestion asks before something of a session that runs on this
// machine goes to a remote model.
func SessionRemoteQuestion(who, model, host string, pictures bool) Question {
	what := "with the file contents and command output in it"
	if pictures {
		what = "with the pictures, file contents and command output in it"
	}
	q := Question{Kind: RemoteConfirm, Choices: yesNoChoices(), Default: ChoiceNo,
		Title:  fmt.Sprintf("Send this session to %s at %s?", model, host),
		Detail: "Until now it ran on this machine. The whole conversation goes there, " + what + "."}
	switch who {
	case RemoteFast:
		q.Title = fmt.Sprintf("Send your messages to the fast model %s at %s?", model, host)
		q.Detail = "This session runs on this machine. The fast model decides how to handle a message. With a no, the model of this session does that too."
	case RemoteAgents:
		q.Title = fmt.Sprintf("Let sub-agents send files to %s at %s?", model, host)
		q.Detail = "This session runs on this machine, and its sub-agents use a remote model. With a no, it works without sub-agents."
	}
	return q
}

// SharedCard are the facts of a SharedFilesQuestion.
type SharedCard struct {
	Project string   `json:"project"`
	Host    string   `json:"host"`
	Files   []string `json:"files"`
}

// SharedFilesQuestion asks before the shared files of a project go to a remote
// host for the first time.
func SharedFilesQuestion(project, host string, files []string) Question {
	what := fmt.Sprintf("Its %d files leave", len(files))
	if len(files) == 1 {
		what = "Its file leaves"
	}
	return Question{Kind: RemoteConfirm, Choices: yesNoChoices(), Default: ChoiceNo,
		Title: fmt.Sprintf("May %s read the files of %s?", host, project),
		Detail: what + " this machine. A yes counts for every session of the project, and for files that you add later, until you take it back in the web page. " +
			"With a no, this session goes on without them. What you wrote about the project goes along either way.",
		Shared: &SharedCard{Project: project, Host: host, Files: files}}
}

// TeamReportsQuestion asks before the general lead sends the reports of the teams to
// another computer.
func TeamReportsQuestion(host string) Question {
	return Question{Kind: RemoteConfirm, Choices: yesNoChoices(), Default: ChoiceNo, Title: "Send the reports of your teams to " + host + "?",
		Detail: "The general lead works with a model there. It gets what the teams reported and what you write here, never the files. A yes counts for this conversation."}
}

// SearchQuestion asks before the first web search with a provider. host is who
// gets the words, and query are those of the first search.
func SearchQuestion(provider, host, query string) Question {
	detail := "The words of each search go to " + host + ". Your files do not."
	if query != "" {
		detail += "\nThe first search: " + query
	}
	return Question{Kind: RemoteConfirm, Title: "Search the web with " + provider + "?",
		Detail: detail, Choices: yesNoChoices(), Default: ChoiceNo}
}

// MCPPrivateQuestion asks to send a private MCP server's results to a remote model.
func MCPPrivateQuestion(server string) Question {
	return Question{Kind: MCPPrivate, Title: mcpTitle(server), Detail: server, Choices: yesNoChoices(), Default: ChoiceNo}
}

func remoteTitle(host string, pictures bool) string {
	if pictures {
		return fmt.Sprintf("this sends your prompts, file contents and pictures to %s", host)
	}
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
// run_written_file), what leaves the sandbox (host_command, keep_files), the
// plan of an Auto turn (show_plan), an app that keeps running (start_app), the
// teams that a general lead starts (start_teams), the
// remote-model confirmation and the private-MCP-server consent. Both consents send data off the machine (G2), so approve-all memory,
// a configured all_safe approval mode and the --yes flag never approve them;
// only an explicit yes (or, for the remote model, the configured privacy
// setting) does. A non-interactive frontend refuses instead of asking.
func (q Question) NeverAutoAnswered() bool {
	return q.Kind == SensitiveWrite || q.Kind == RunWrittenFile ||
		q.Kind == RemoteConfirm || q.Kind == MCPPrivate ||
		q.Kind == HostCommand || q.Kind == KeepFiles || q.Kind == CheckRunning ||
		q.Kind == ShowPlan || q.Kind == StartApp || q.Kind == StartTeams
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
