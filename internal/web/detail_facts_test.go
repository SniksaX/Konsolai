package web_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/SniksaX/Konsolai/internal/store"
)

// The session detail says where a command ran, the lines of each edit and the
// branch, and leaves away what it does not know.
func TestSessionDetailFacts(t *testing.T) {
	a := startRegenerateServer(t, approvalAnswerDecision)
	id := a.createSession("facts")
	facts := func() (branch any, known bool, rows string) {
		detail := a.sessionDetail(id)
		branch, known = detail["branch"]
		list, _ := detail["actions"].([]any)
		for _, item := range list {
			row, _ := item.(map[string]any)
			line, err := json.Marshal([]any{row["place"], row["added"], row["removed"], row["reason"]})
			if err != nil {
				t.Fatal(err)
			}
			rows += string(line)
		}
		return branch, known, rows
	}
	if branch, known, _ := facts(); branch != nil || !known {
		t.Errorf("without a repository: %v, %v", branch, known)
	}
	for i, in := range []store.ActionIn{
		{Tool: "run_shell", Args: []byte(`{"cmd":"true"}`), Meta: "exit 0", Place: "host"},
		{Tool: "run_shell", Args: []byte(`{"cmd":"true"}`), Meta: "exit 0"},
		{Tool: "run_shell", Args: []byte(`{"cmd":"sleep 9"}`), Meta: store.StoppedMeta, IsError: true, Place: "sealed"},
		{Tool: "edit_file", Args: []byte(`{"path":"a"}`), Meta: "+4 -0"},
		{Tool: "write_file", Args: []byte(`{"path":"b","content":"1\n2\n"}`), Meta: "4 B"},
		{Tool: "write_file", Args: []byte(`{"path":"c","content":"1\n2\n"}`), Meta: "+4 -0", IsError: true},
	} {
		in.SessionID, in.Seq, in.Kind, in.Decision = id, i+1, "mutating", "auto"
		if err := a.sessions.RecordAction(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(a.projectDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProject(t, a, ".git/HEAD", "ref: refs/heads/feat/x\n")
	branch, _, rows := facts()
	if branch != "feat/x" {
		t.Errorf("branch %v", branch)
	}
	want := `["host",null,null,null][null,null,null,null]["sealed",null,null,"stopped"][null,4,0,null][null,2,0,null][null,null,null,null]`
	if rows != want {
		t.Errorf("rows\n%s\nwant\n%s", rows, want)
	}
}
