package agent

import (
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// slowUser takes his time for each answer.
type slowUser struct {
	stubConfirm
	takes time.Duration
}

func (u slowUser) ConfirmForced(string, string) (interaction.Decision, string, error) {
	time.Sleep(u.takes)
	return u.d, "", nil
}

// TestToolTimeWithoutTheAnswer: a file that runs code later asks while its tool
// call runs. The time of the turn and of the call leaves the answer out.
func TestToolTimeWithoutTheAnswer(t *testing.T) {
	const takes = 300 * time.Millisecond
	rec, stats := &clarifyRecorder{}, &Stats{}
	_, _, err := setupCfg(t, []llm.Message{
		assistant(call("1", "write_file", `{"path":"package.json","content":"{\"scripts\":{\"postinstall\":\"make\"}}"}`)),
		assistant(call("2", "finish", `{"summary":"done"}`)),
	}, slowUser{stubConfirm{d: interaction.Approve}, takes}, Config{Recorder: rec, Stats: stats})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Questions == 0 || stats.AnswerTime < takes {
		t.Fatalf("nobody was asked: %+v", stats)
	}
	if stats.ToolTime >= takes || rec.actions[0].Duration >= takes {
		t.Errorf("the turn worked %s and the call %s, with an answer that took %s", stats.ToolTime, rec.actions[0].Duration, takes)
	}
}
