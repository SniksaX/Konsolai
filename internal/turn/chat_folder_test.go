package turn

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

func folderCall(id, name, args string) llm.ToolCall {
	return llm.ToolCall{ID: id, Type: "function", Function: llm.FunctionCall{Name: name, Arguments: args}}
}

// A chat of a project looks into its folder. It reads nothing outside, no key, and
// cannot change or run anything.
func TestChatReadsTheFolderOfItsProject(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "other.txt")
	folder := t.TempDir()
	for path, text := range map[string]string{
		filepath.Join(folder, "prices.txt"): "green tea costs seven euros",
		filepath.Join(folder, ".env"):       "API_KEY=abcdefghijklmnop123456",
		filepath.Join(folder, "id_rsa"):     "the private one",
		outside:                             "not of this project",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(folder, "link.txt")); err != nil {
		t.Fatal(err)
	}
	svc := newSharedService(nil)
	svc.project.Folder = folder
	calls := []llm.ToolCall{
		folderCall("list", "list_dir", `{"path":"."}`), folderCall("find", "find_files", `{"glob":"*.txt"}`),
		folderCall("search", "search", `{"pattern":"euros"}`), folderCall("read", "read_file", `{"path":"prices.txt"}`),
		folderCall("env", "read_file", `{"path":".env"}`), folderCall("key", "read_file", `{"path":"id_rsa"}`),
		folderCall("out", "read_file", `{"path":"`+outside+`"}`), folderCall("up", "list_dir", `{"path":".."}`), folderCall("link", "read_file", `{"path":"link.txt"}`),
		folderCall("write", "write_file", `{"path":"made","content":"x"}`), folderCall("run", "run_shell", `{"cmd":"touch made"}`),
	}
	r, model, _ := chatRunner(t, svc, llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}, llm.Message{Role: llm.RoleAssistant, Content: "Seven euros."})
	res := r.RunTurn(context.Background(), Request{Text: "what does green tea cost?", Kind: store.KindChat, SessionID: svc.chat(t)})
	if res.ExitCode != 0 || res.Answer != "Seven euros." {
		t.Fatalf("%+v", res)
	}
	want := []string{"find_files", "list_dir", "read_file", "recall", "search", "web_fetch", "web_search"}
	if got := model.offered(t)[0]; !slices.Equal(got, want) {
		t.Errorf("offered %q", got)
	}
	got := map[string]string{}
	for _, m := range messagesOf(t, model, 1) {
		if m.Role == llm.RoleTool {
			got[m.ToolCallID] = m.Content
		}
	}
	for id, part := range map[string]string{"list": "prices.txt", "find": "prices.txt", "search": "seven euros", "read": "seven euros"} {
		if !strings.Contains(got[id], part) {
			t.Errorf("%s: %q", id, got[id])
		}
	}
	if len(got) != len(calls) {
		t.Errorf("%d of %d calls were answered", len(got), len(calls))
	}
	for id, text := range got {
		for _, secret := range []string{"efghijklmnop", "the private one", "not of this project"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s gave %q", id, secret)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(folder, "made")); err == nil {
		t.Error("a chat wrote into the folder")
	}
}

// Without the folder, or with a no to the files of the project, a chat is as before.
func TestChatWithoutAFolderToRead(t *testing.T) {
	for name, folder := range map[string]string{"none": "", "gone": filepath.Join(t.TempDir(), "gone")} {
		svc := newSharedService(nil)
		svc.project.Folder = folder
		r, model, _ := chatRunner(t, svc)
		r.RunTurn(context.Background(), Request{Text: "hello", Kind: store.KindChat, SessionID: svc.chat(t)})
		if got := model.offered(t)[0]; !slices.Equal(got, []string{"recall", "web_fetch", "web_search"}) {
			t.Errorf("%s: %q", name, got)
		}
		if strings.Contains(model.bodies[0], "read_file") {
			t.Errorf("%s: the prompt names a tool that is not there", name)
		}
	}
	svc := newSharedService(nil)
	svc.project.Folder = t.TempDir()
	r, _, _ := chatRunner(t, svc)
	if _, list := r.chatFolder(&sharedTurn{project: svc.project, refused: "models.example"}); len(list) != 0 {
		t.Error("the user said no to the files of the project, and the chat reads the folder")
	}
}
