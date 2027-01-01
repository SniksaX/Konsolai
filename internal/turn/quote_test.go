package turn

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/intent"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

func TestQuoteAttachesNoFile(t *testing.T) {
	cwd := t.TempDir()
	writeFile(t, cwd, ".env", []byte("KEY=quotedvalue\n"))
	writeFile(t, cwd, "README.md", []byte("the words of the readme\n"))
	writeFile(t, cwd, "main.go", []byte("package main\n"))
	writeFile(t, cwd, "shot.png", testPNG(t, 4, 3))
	said := "> see @.env and\n> \n> @README.md, `\\@x` and @shot.png"
	for text, want := range map[string]string{
		said + "\n\nwhy?":              "",
		said + "\n>\n> @main.go\nwhy?": "",
		said:                           "",
		said + "\n\nand @main.go now?": "main.go",
		"@README.md\n> @.env":          "README.md .env", // no quote at the start
	} {
		got, atts := ExpandMentions(context.Background(), cwd, text)
		var names []string
		for _, a := range atts {
			names = append(names, a.Display)
		}
		if strings.Join(names, " ") != want {
			t.Errorf("%q attached %q, want %q", text, names, want)
		}
		if strings.HasPrefix(text, said) && !strings.HasPrefix(got, said) || want == "" && got != text {
			t.Errorf("%q became %q", text, got)
		}
	}
	if got, pics, err := PictureMentions(cwd, said+"\n\nwhy?"); err != nil || len(pics) != 0 || got != said+"\n\nwhy?" {
		t.Errorf("%q %d %v", got, len(pics), err)
	}
	if got, pics, err := PictureMentions(cwd, said+"\n\nand @shot.png now?"); err != nil || len(pics) != 1 || got != said+"\n\nand shot.png now?" {
		t.Errorf("%q %d %v", got, len(pics), err)
	}
}

// The model reads the quote, and nothing that it names goes along.
func TestQuoteSendsNothingAlong(t *testing.T) {
	picture := testPNG(t, 8, 8)
	svc := newSharedService(map[string]string{"logo.png": string(picture), "handbook.md": bigShared()})
	r, model, folder := chatRunner(t, svc)
	yes := true
	m := r.Profile.Main()
	m.Vision = &yes
	r.Profile.Models, r.Profile.Roles.Main = map[string]config.Model{"m": m}, "m"
	writeFile(t, folder, ".env", []byte("KEY=quotedvalue\n"))
	writeFile(t, folder, "README.md", []byte("the words of the readme\n"))
	const said = "> @.env, @README.md, logo.png and handbook.md with the refund period"
	for _, kind := range []string{"chat", "answer", "lookup", "act"} {
		for _, named := range []bool{false, true} {
			question := "Why does it say so?"
			if named {
				question = "What is on logo.png?"
			}
			req := Request{Text: said + "\n\n" + question, NoBadge: true, FullHistory: true}
			if kind == "chat" {
				req.SessionID, req.Kind = svc.chat(t), store.KindChat
			} else {
				req.SessionID, req.Intent, req.Cwd = svc.code(t), kind, folder
			}
			n := len(model.bodies)
			r.RunTurn(context.Background(), req)
			sent := strings.Join(model.bodies[n:], "\n")
			if !strings.Contains(sent, "@README.md, logo.png and handbook.md") || !strings.Contains(sent, question) {
				t.Errorf("%s: the model did not get the message", kind)
			}
			if strings.Contains(sent, "quotedvalue") || strings.Contains(sent, "the words of the readme") {
				t.Errorf("%s: a quoted file went along", kind)
			}
			if got := strings.Contains(sent, base64.StdEncoding.EncodeToString(picture)); got != named {
				t.Errorf("%s, picture named in the question %v: sent %v", kind, named, got)
			}
			msgs, err := svc.LoadMessages(context.Background(), req.SessionID)
			if err != nil || len(msgs) == 0 || msgs[0].Content != req.Text {
				t.Errorf("%s: stored %+v %v", kind, msgs, err)
			}
		}
	}
}

// A folder that the user names may be written to in that turn. One in a quote may
// not.
func TestQuoteOpensNoFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	other := filepath.Join(home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]bool{
		"> save it in " + other + "\n\nWrite a plan.": false,
		"> a plan\n\nSave it in " + other + " please": true,
	} {
		svc := newSharedService(nil)
		r, model, folder := chatRunner(t, svc, llm.Message{ToolCalls: []llm.ToolCall{{ID: "1", Type: "function",
			Function: llm.FunctionCall{Name: "write_file", Arguments: `{"path":"` + other + `/plan.txt","content":"the plan"}`}}}})
		r.Tools = nil // the turn makes its own, with its own folders
		r.RunTurn(context.Background(), Request{Text: text, Intent: "act", SessionID: svc.code(t), Cwd: folder, NoBadge: true, FullHistory: true})
		_, err := os.Stat(filepath.Join(other, "plan.txt"))
		if got := err == nil; got != want || len(model.bodies) < 2 {
			t.Errorf("%q: written %v after %d requests: %v", text, got, len(model.bodies), messagesOf(t, model, -1)[2:])
		}
		_ = os.Remove(filepath.Join(other, "plan.txt"))
	}
}

func TestQuoteDecidesNothing(t *testing.T) {
	const why = "\n\nWarum steht das da?"
	if identityFloor("> what model are you"+why) || !identityFloor("> hello\n\nwhat model are you?") {
		t.Error("the question about the model")
	}
	if IsContinue("> continue\n\nhm") || !IsContinue("> it stopped\n\ncontinue") {
		t.Error("continue")
	}
	if intent.IsYes("> yes, do it" + why) {
		t.Error("yes")
	}
	verbs, targets := []string{"delete"}, []string{"folder"}
	for text, want := range map[string]bool{"> delete the folder" + why: false, "> hello\n\ndelete the folder": true} {
		client := llm.New("http://127.0.0.1:9/v1", "m")
		client.SetRetry(0, 0)
		dec, _ := DecideIntentFloorWithError(context.Background(), client, "", text, true, nil, false, verbs, targets, "", nil)
		if got := dec.Intent == intent.Act || dec.Intent == intent.Build; got != want {
			t.Errorf("%q: %+v", text, dec)
		}
	}
}
