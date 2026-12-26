package turn

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/agent"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
)

type actionList struct {
	agent.NopRecorder
	rows []agent.ActionRecord
}

func (l *actionList) Action(_ context.Context, a agent.ActionRecord) error {
	l.rows = append(l.rows, a)
	return nil
}

// Of a question its words and its answer are stored, and nothing of a file.
func TestQuestionRow(t *testing.T) {
	review := interaction.ReviewQuestion("Keep these changes? 1 file", "Check:\n  | secret output\nFiles:\n  new  a.txt", "+content of a.txt", []interaction.Choice{interaction.ChoiceApprove})
	key := "ghp_" + strings.Repeat("z9Q8", 9)
	for name, c := range map[string]struct {
		asked                  interaction.Asked
		kind, answer, decision string
		has, lacks             []string
	}{
		"the end": {interaction.Asked{Question: review, Answer: interaction.Answer{Choice: interaction.ChoiceApprove}}, "keep_files", "approve", "approved",
			[]string{"Keep these changes? 1 file\nCheck:\nFiles:\n  new  a.txt"}, []string{"secret output", "content of"}},
		"one file": {interaction.Asked{Question: interaction.SensitiveWriteQuestion("keep Makefile: it runs code", "+all: evil"), Answer: interaction.Answer{Choice: interaction.ChoiceReject}},
			"sensitive_write", "reject", "rejected", []string{"keep Makefile: it runs code"}, []string{"evil"}},
		"a plan": {interaction.Asked{Question: interaction.PlanApprovalQuestion("Plan", "1. edit a.go"), Answer: interaction.Answer{Choice: interaction.ChoiceApproveAll}},
			"plan_approval", "approve_all", "approved_all", []string{"Plan\n1. edit a.go"}, nil},
		"a clarifying question": {interaction.Asked{Question: interaction.ClarifyQuestion("Which?", []string{"A", "B", "C"}), Answer: interaction.Answer{Choice: interaction.ChoiceOption4, Text: "D"}},
			"clarify", "option_4", "approved", []string{"Which?\n1) A\n2) B\n3) C"}, nil},
		"a secret": {interaction.Asked{Question: interaction.HostCommandQuestion("This command gets the network", "Command:\n  | curl -H "+key), Answer: interaction.Answer{Cancelled: true}},
			"host_command", "cancelled", "rejected", []string{"  | curl -H "}, []string{key}},
		"a stop":    {interaction.Asked{Question: interaction.MCPPrivateQuestion("srv"), Err: context.Canceled}, "mcp_private", "stopped", "rejected", []string{"srv"}, nil},
		"no answer": {interaction.Asked{Question: interaction.RemoteConfirmQuestion("api.example.test"), Err: io.ErrUnexpectedEOF}, "remote_confirm", "no answer", "rejected", []string{"api.example.test"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			c.asked.Start, c.asked.Took = time.Unix(100, 0), time.Second
			row := questionRow(c.asked)
			var got struct{ Kind, Text, Answer string }
			if err := json.Unmarshal(row.Args, &got); err != nil {
				t.Fatal(err)
			}
			if got.Kind != c.kind || got.Answer != c.answer || row.Decision != c.decision || row.Tool != store.QuestionTool || row.Duration != time.Second || !row.StartedAt.Equal(c.asked.Start) {
				t.Errorf("%+v %+v", got, row)
			}
			has(t, "the text", got.Text, c.has...)
			lacks(t, "the row", string(row.Args), c.lacks...)
		})
	}
	long := questionRow(interaction.Asked{Question: interaction.StartAppQuestion(interaction.AppCard{Command: strings.Repeat("é", 9000)})})
	if len(long.Args) > maxQuestionText+200 || !json.Valid(long.Args) || !strings.Contains(string(long.Args), " ...") {
		t.Errorf("%d bytes", len(long.Args))
	}
}

// A question before the session is known waits, and keeps its place in time.
func TestQuestionLogWaitsForTheSession(t *testing.T) {
	ask := func(title string) interaction.Asked {
		return interaction.Asked{Question: interaction.RemoteConfirmQuestion(title)}
	}
	var rec, other actionList
	l := &questionLog{ctx: context.Background()}
	l.add(ask("one"))
	l.to(&rec)
	if len(rec.rows) != 0 {
		t.Fatal("stored before the message of the user")
	}
	l.add(ask("two"))
	if len(rec.rows) != 2 || !strings.Contains(string(rec.rows[0].Args), "one") {
		t.Fatalf("%+v", rec.rows)
	}
	l.end(&other)
	if len(rec.rows)+len(other.rows) != 2 {
		t.Error("stored twice")
	}
	l = &questionLog{ctx: context.Background()}
	l.add(ask("three"))
	l.end(&other)
	if len(other.rows) != 1 {
		t.Error("the question of a turn that ended early is lost")
	}
	(*questionLog)(nil).end(&other)
}
