package interaction

import (
	"fmt"
	"strings"
	"testing"
)

func TestKindString(t *testing.T) {
	want := map[Kind]string{
		PlanApproval:  "plan_approval",
		OutsidePlan:   "outside_plan",
		RemoteConfirm: "remote_confirm",
		MCPPrivate:    "mcp_private",
		SetConfirm:    "set_confirm",
		IndexConfirm:  "index_confirm",
		RunConfirm:    "run_confirm",
		UndoConfirm:   "undo_confirm",
		HostCommand:   "host_command",
		KeepFiles:     "keep_files",
		CheckRunning:  "check_running",
	}
	for kind, name := range want {
		if got := kind.String(); got != name {
			t.Errorf("%d => %q want %q", int(kind), got, name)
		}
	}
	if got := Kind(99).String(); !strings.Contains(got, "99") {
		t.Errorf("unknown kind %q", got)
	}
}

func TestAnswerDecision(t *testing.T) {
	cases := []struct {
		answer Answer
		want   Decision
	}{
		{Answer{Choice: ChoiceApprove}, Approve},
		{Answer{Choice: ChoiceYes}, Approve},
		{Answer{Choice: ChoiceReject}, Reject},
		{Answer{Choice: ChoiceNo}, Reject},
		{Answer{Choice: ChoiceApproveAll}, ApproveAll},
		{Answer{Choice: ChoiceQuit}, Quit},
		{Answer{Cancelled: true, Choice: ChoiceApprove}, Cancelled},
		{Answer{}, Cancelled},
		{Answer{Choice: Choice("bogus")}, Cancelled},
	}
	for _, tc := range cases {
		if got := tc.answer.Decision(); got != tc.want {
			t.Errorf("%+v => %v want %v", tc.answer, got, tc.want)
		}
	}
	for d, name := range map[Decision]string{
		Approve: "approve", Reject: "reject", ApproveAll: "approve_all",
		Quit: "quit", Cancelled: "cancelled",
	} {
		if got := d.String(); got != name {
			t.Errorf("decision %q want %q", got, name)
		}
	}
	if got := Decision(99).String(); !strings.Contains(got, "99") {
		t.Errorf("unknown decision %q", got)
	}
}

func TestQuestionConstructors(t *testing.T) {
	plan := PlanApprovalQuestion("summary", "preview text")
	if plan.Kind != PlanApproval || plan.Title != "summary" || plan.Detail != "preview text" {
		t.Fatalf("plan %+v", plan)
	}
	if len(plan.Choices) != 4 || plan.Default != ChoiceReject {
		t.Fatalf("plan choices %+v", plan)
	}
	outside := OutsidePlanQuestion("s", "p")
	if outside.Kind != OutsidePlan || len(outside.Choices) != 4 {
		t.Fatalf("outside %+v", outside)
	}
	for _, q := range []Question{
		SetConfirmQuestion("set"), IndexConfirmQuestion("index"), UndoConfirmQuestion("undo"),
	} {
		if q.Detail != "" || len(q.Choices) != 4 || q.Default != ChoiceReject {
			t.Fatalf("%v %+v", q.Kind, q)
		}
	}
	run := RunConfirmQuestion("run", "cmd")
	if run.Kind != RunConfirm || run.Detail != "cmd" {
		t.Fatalf("run %+v", run)
	}
	remote := RemoteConfirmQuestion("example.test")
	if remote.Kind != RemoteConfirm || remote.Default != ChoiceNo || len(remote.Choices) != 2 {
		t.Fatalf("remote %+v", remote)
	}
	if !strings.Contains(remote.Title, "example.test") || !strings.Contains(remote.Title, "prompts and file contents") {
		t.Fatalf("remote title %q", remote.Title)
	}
	if remote.Subject() != "example.test" {
		t.Fatalf("remote subject %q", remote.Subject())
	}
	mcp := MCPPrivateQuestion("srv")
	if mcp.Kind != MCPPrivate || mcp.Default != ChoiceNo || mcp.Detail != "srv" {
		t.Fatalf("mcp %+v", mcp)
	}
	if !strings.Contains(mcp.Title, "MCP results from srv") {
		t.Fatalf("mcp title %q", mcp.Title)
	}
}

func TestQuestionChoices(t *testing.T) {
	q := RemoteConfirmQuestion("h")
	if !q.ChoiceAllowed(ChoiceYes) || !q.ChoiceAllowed(ChoiceNo) {
		t.Fatal("yes/no must be offered")
	}
	if q.ChoiceAllowed(ChoiceApproveAll) {
		t.Fatal("remote must not offer approve-all")
	}
	open := Question{}
	if !open.ChoiceAllowed(Choice("anything")) {
		t.Fatal("an empty choice list offers everything")
	}
	if got := (Question{Title: " title only "}).Subject(); got != "title only" {
		t.Fatalf("subject %q", got)
	}
}

// The question at the end of a try-first turn takes a text with "change" only,
// and no group numbers.
func TestReviewAnswer(t *testing.T) {
	q := ReviewQuestion("Keep?", "", "", []Choice{ChoiceApprove, ChoiceChange, ChoiceReject})
	if got, err := q.ValidateText(ChoiceChange, "  use two "); err != nil || got != "use two" {
		t.Errorf("%q %v", got, err)
	}
	if got, err := q.ValidateText(ChoiceChange, strings.Repeat("é", ChangeTextMax+5)); err != nil || len([]rune(got)) != ChangeTextMax {
		t.Errorf("%d characters, %v", len([]rune(got)), err)
	}
	if _, err := q.ValidateText(ChoiceChange, " \n "); err == nil {
		t.Error("an empty change was accepted")
	}
	for _, c := range []Choice{ChoiceApprove, ChoiceContinue, ChoiceKeepSome} {
		if _, err := q.ValidateText(c, "1"); err == nil {
			t.Errorf("%s took a text", c)
		}
	}
	if q.ChoiceAllowed(ChoiceContinue) || q.ChoiceAllowed(ChoiceKeepSome) || !q.ChoiceAllowed(ChoiceChange) {
		t.Errorf("choices %v", q.Choices)
	}
}

// TestKeepFilesAnswer: only known group numbers reach the turn, and "yes"
// means every group.
func TestKeepFilesAnswer(t *testing.T) {
	q := KeepFilesQuestion("Keep?", "", []string{"dist", "node_modules", "src"})
	for text, want := range map[string]string{"1,3": "1,3", " 3 1,1 ": "1,3", "2": "2"} {
		if got, err := q.ValidateText(ChoiceKeepSome, text); err != nil || got != want {
			t.Errorf("%q: %q %v", text, got, err)
		}
	}
	for _, text := range []string{"", " , ", "0", "4", "-1", "src", "1;2", "../x"} {
		if got, err := q.ValidateText(ChoiceKeepSome, text); err == nil {
			t.Errorf("%q was accepted as %q", text, got)
		}
	}
	if _, err := q.ValidateText(ChoiceApprove, "1"); err == nil {
		t.Error("a text was accepted with yes")
	}
	for name, c := range map[string]struct {
		answer Answer
		want   string
	}{
		"all":       {Answer{Choice: ChoiceApprove}, "[0 1 2]"},
		"some":      {Answer{Choice: ChoiceKeepSome, Text: "3,1"}, "[0 2]"},
		"none":      {Answer{Choice: ChoiceReject}, "[]"},
		"bad text":  {Answer{Choice: ChoiceKeepSome, Text: "9"}, "[]"},
		"cancelled": {Answer{Choice: ChoiceApprove, Cancelled: true}, "[]"},
		"other":     {Answer{Choice: ChoiceQuit}, "[]"},
	} {
		if got := fmt.Sprint(q.KeptGroups(c.answer)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	if got := ConfirmActionQuestion("x", "").KeptGroups(Answer{Choice: ChoiceApprove}); got != nil {
		t.Errorf("another kind keeps %v", got)
	}
}

// The last question of a turn has no groups. The numbers of keep_some name its
// extras there, and without extras there is no such answer.
func TestReviewExtrasAnswer(t *testing.T) {
	q := ReviewQuestion("Keep?", "", "", []Choice{ChoiceApprove, ChoiceKeepSome, ChoiceReject})
	q.Review = &Review{Extras: []ReviewExtra{{Folder: ".next", Files: 11791}, {Tests: true, Files: 1}}}
	if text, err := q.ValidateText(ChoiceKeepSome, "2 1"); err != nil || text != "1,2" {
		t.Errorf("%q %v", text, err)
	}
	for _, bad := range []string{"", "0", "3", "x"} {
		if _, err := q.ValidateText(ChoiceKeepSome, bad); err == nil {
			t.Errorf("%q is an answer", bad)
		}
	}
	if got := q.KeptGroups(Answer{Choice: ChoiceKeepSome, Text: "2"}); len(got) != 1 || got[0] != 1 {
		t.Errorf("%v", got)
	}
	if got := q.KeptGroups(Answer{Choice: ChoiceApprove}); len(got) != 0 {
		t.Errorf("a yes to the changes keeps %v too", got)
	}
}
