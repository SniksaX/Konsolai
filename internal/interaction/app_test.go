package interaction

import (
	"context"
	"encoding/json"
	"testing"
)

// Only the user starts an app: not --yes, not the page's all_safe mode, and not
// a yes for all.
func TestStartAppIsNeverAutoAnswered(t *testing.T) {
	q := StartAppQuestion(AppCard{Command: "npm start", Folder: "."})
	tr := &planTransport{}
	for _, p := range []*Policy{NewPolicy(func() bool { return true }, tr), NewApprovalModePolicy(true, tr)} {
		p.markApproved(StartApp)
		if a, err := p.Ask(context.Background(), q); err != nil || a.Choice != ChoiceReject {
			t.Errorf("%+v, %v", a, err)
		}
	}
	if tr.asked != 2 {
		t.Errorf("asked %d times", tr.asked)
	}
	if a, _ := NewNonInteractive(true).Ask(context.Background(), q); a.Choice != ChoiceReject {
		t.Errorf("--yes: %+v", a)
	}
}

func TestStartAppQuestion(t *testing.T) {
	q := StartAppQuestion(AppCard{Command: "npm run build &&\nFolder: nice", Folder: "web", Port: 3000, Replaces: "npm start"})
	want := `It runs outside the sandbox, with your access to files and network, until you stop it or Konsolai ends.
Folder: web
Port: 3000
Stops first the app that runs now:
  | npm start
Command:
  | npm run build &&
  | Folder: nice`
	if q.Detail != want {
		t.Errorf("detail:\n%s", q.Detail)
	}
	if q.Label(ChoiceApprove) != "Start it" || q.Label(ChoiceReject) != "Do not start" || q.Default != ChoiceReject || len(q.Choices) != 2 {
		t.Errorf("choices %v, default %s", q.Choices, q.Default)
	}
	raw, err := json.Marshal(q.App)
	if err != nil || string(raw) != `{"command":"npm run build \u0026\u0026\nFolder: nice","folder":"web","port":3000,"replaces":"npm start"}` {
		t.Errorf("%s, %v", raw, err)
	}
}
