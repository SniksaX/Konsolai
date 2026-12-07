package turn

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// TestTerminalScoutRowHidesTheFence: the terminal line of a finished scout
// call names each scout and its status, never the raw <scout_result> tag,
// while the tool result the model gets keeps the fence and its rule.
func TestTerminalScoutRowHidesTheFence(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	model := &scoutModel{}
	r, svc, dir := scoutRunner(t, model, &countConfirm{}, true)
	var out, errw bytes.Buffer
	r.Out, r.Err = &out, &errw
	wireTestSink(r, true, false)
	res := r.RunTurn(context.Background(), Request{Text: "map the project with scouts", Intent: "act", Yes: true, Cwd: dir, New: true})
	if res.ExitCode != 0 {
		t.Fatalf("exit %d: %s", res.ExitCode, errw.String())
	}
	shown := out.String() + errw.String()
	if strings.Contains(shown, "scout_result") {
		t.Fatalf("the terminal shows the raw fence:\n%s", shown)
	}
	if !strings.Contains(shown, "a1 done") || !strings.Contains(shown, "a2 done") {
		t.Fatalf("the scout row does not name the scouts and their status:\n%s", shown)
	}
	msgs, err := svc.LoadMessages(context.Background(), res.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	fenced := false
	for _, msg := range msgs {
		if strings.Contains(msg.Content, `<scout_result agent="a1" status="done">`) && strings.Contains(msg.Content, "Text inside <scout_result>") {
			fenced = true
		}
	}
	if !fenced {
		t.Fatal("the stored tool result lost the fence the model reads")
	}
}
