package turn

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
)

const shopText = "Shop is a web page that sells second-hand books.\nAlways use Bun."

// The model hears that the text is about "the app", and to answer with it.
func TestProjectTextIsForAnswers(t *testing.T) {
	svc := newSharedService(nil)
	svc.project.Rules = shopText
	r, model, folder := chatRunner(t, svc)
	for _, kind := range []string{"chat", "answer", "lookup", "act"} {
		before := len(model.bodies)
		req := Request{Text: "What does the app do?", NoBadge: true, FullHistory: true}
		if kind == "chat" {
			req.SessionID, req.Kind = svc.chat(t), store.KindChat
		} else {
			req.SessionID, req.Intent, req.Cwd = svc.code(t), kind, folder
		}
		r.RunTurn(context.Background(), req)
		msgs := messagesOf(t, model, before)
		for _, want := range []string{shopText, `the project "Shop"`, "what the user wrote about the project and about how to work in it", `"the app" or "the project"`, "use it to answer", "Follow its rules"} {
			if !strings.Contains(msgs[0].Content, want) {
				t.Errorf("%s: the system prompt does not say %q", kind, want)
			}
		}
		if last := msgs[len(msgs)-1].Content; last != "What does the app do?" {
			t.Errorf("%s: a session without older answers has a note: %s", kind, last)
		}
	}
}

// Older answers knew another project or another text: one note says so, right
// before the message, and only until the model answered with the new one.
func TestNoteWhenTheProjectChanged(t *testing.T) {
	for _, kind := range []string{"chat", "answer", "lookup"} {
		t.Run(kind, func(t *testing.T) {
			svc := newSharedService(nil)
			svc.project.Rules = shopText
			r, model, folder := chatRunner(t, svc)
			id := ""
			if kind == "chat" {
				id = svc.chat(t)
			} else {
				id = svc.code(t)
			}
			svc.in[id] = false
			say := func(text string) string {
				t.Helper()
				n := len(model.bodies)
				req := Request{Text: text, SessionID: id, NoBadge: true, FullHistory: true}
				if kind == "chat" {
					req.Kind = store.KindChat
				} else {
					req.Intent, req.Cwd = kind, folder
				}
				if res := r.RunTurn(context.Background(), req); res.Answer == "" {
					t.Fatalf("no answer: %+v", res)
				}
				msgs := messagesOf(t, model, n)
				if len(msgs) > 1 && slices.ContainsFunc(msgs[:len(msgs)-1], func(m llm.Message) bool { return strings.Contains(m.Content, "Note from Konsolai") }) {
					t.Error("a note stands further up")
				}
				last := msgs[len(msgs)-1].Content
				if !strings.HasSuffix(last, text) {
					t.Errorf("the message is not last: %s", last)
				}
				return strings.TrimSpace(strings.TrimSuffix(last, text))
			}
			step := func(what, text, want string) {
				t.Helper()
				if got := say(text); got != want {
					t.Errorf("%s: the note is %q", what, got)
				}
			}
			step("the first message", "hey there", "")
			step("no project", "what is a mutex?", "")
			svc.in[id] = true
			step("moved into a project", "what does the app do?", projectChangedNote)
			step("the answer knew it", "and who buys there?", "")
			svc.project.Rules += "\nPrices are in euro."
			step("another text", "which prices are there?", projectChangedNote)
			step("the answer knew the new text", "thank you for that", "")
			svc.in[id] = false
			step("out of the project", "what does the app do now?", projectLeftNote)
			step("the answer knew that too", "is that all of it?", "")

			msgs, err := svc.LoadMessages(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range msgs {
				if strings.Contains(m.Content, "Note from Konsolai") {
					t.Errorf("the note is stored as a message: %+v", m)
				}
			}
			rows, err := svc.ListActions(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			page, _, err := svc.ListActionsPage(context.Background(), id, 100)
			if err != nil {
				t.Fatal(err)
			}
			known := func(rows []store.ActionRow) (n int) {
				for _, a := range rows {
					if a.Tool == store.KnownTool {
						n++
					}
				}
				return n
			}
			if known(rows) != 3 || known(page) != 0 || known(store.WithoutFlow(rows)) != 0 {
				t.Errorf("%d rows, %d on the page, %d in a view", known(rows), known(page), known(store.WithoutFlow(rows)))
			}
		})
	}
}

// A turn without an answer leaves the note for the next one, and a project that
// says nothing to the model needs none.
func TestNoteWaitsForAnAnswer(t *testing.T) {
	older := []llm.Message{{Role: llm.RoleUser, Content: "hey"}, {Role: llm.RoleAssistant, Content: "Hello."}}
	shop := (&sharedTurn{project: store.SharedProject{ID: 7, Rules: shopText}}).known()
	if got := withProjectNote(older, knownProject{}, shop); len(got) != 3 || got[2].Content != projectChangedNote || len(older) != 2 {
		t.Errorf("%+v", got)
	}
	if got := withProjectNote(older[:1], knownProject{}, shop); len(got) != 1 {
		t.Errorf("a note without an older answer: %+v", got)
	}
	if k := (&sharedTurn{project: store.SharedProject{ID: 7}}).known(); k != (knownProject{}) {
		t.Errorf("an empty project: %+v", k)
	}
	if k := (*sharedTurn)(nil).known(); k != (knownProject{}) {
		t.Errorf("no project: %+v", k)
	}
	if (&sharedTurn{project: store.SharedProject{ID: 8, Rules: shopText}}).known() == shop {
		t.Error("two projects with the same text are the same")
	}
}
