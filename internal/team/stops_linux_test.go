package team

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
)

// Stop ends the turn also while the lead waits until the question of a worker is answered.
func TestStopWhileTwoAsk(t *testing.T) {
	b := newBench(t, sample, nil)
	open := make(chan struct{}, 2)
	b.opts.Ask = func(ctx context.Context, _ string, _ interaction.Question) (interaction.Answer, error) {
		open <- struct{}{}
		<-ctx.Done()
		return interaction.Answer{}, ctx.Err()
	}
	team := b.start(card("api"))
	worker, endWorker := context.WithCancel(t.Context())
	defer endWorker()
	go func() { _, _ = team.ask(worker, "api", interaction.HostCommandQuestion("a", "b")) }()
	<-open
	turn, stop := context.WithCancel(t.Context())
	end := make(chan error, 1)
	go func() {
		_, err := team.ask(turn, leadName, interaction.HostCommandQuestion("c", "d"))
		end <- err
	}()
	stop()
	select {
	case err := <-end:
		if err == nil || len(open) > 0 {
			t.Errorf("the lead asked: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the lead still waits for the question of the worker")
	}
}

// "Keep nothing" ends the run also when the user stopped it before and it went on.
func TestKeepNothingAfterAStop(t *testing.T) {
	at := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {write("README.md", "Notes\n"), agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), joins("true")},
		"api":    {write("app/api.py", apiPy), hang(at), done("notes() is there.")},
	})
	b.opts.NoEnds = true
	b.user.answer = func(string, interaction.Question) interaction.Answer {
		if len(b.user.asked) == 1 {
			return interaction.Answer{Choice: interaction.ChoiceContinue}
		}
		return interaction.Answer{Choice: interaction.ChoiceReject}
	}
	team := b.start(card("api"))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { <-at; stop() }()
	_ = team.Run(ctx, "Make it.", func(bool) (context.Context, bool) { return t.Context(), true })
	b.status(team, map[string]Status{"api-1": Joined})
	if !team.Snapshot().Closed || len(b.user.asked) != 2 {
		t.Errorf("the run is not over after %q", b.user.kinds())
	}
	b.has(map[string]string{"README.md": "", "app/api.py": ""})
}

// A message that comes while the end waits for a worker is read before the end.
func TestTellAtTheEnd(t *testing.T) {
	at := make(chan struct{})
	var team *Team
	told := false
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "api-1", "worker": "api", "goal": "Make app/api.py."}), then(func() { <-at }, done("Done.")), done("Done.")},
		"api": {func(a asked) llm.Message {
			close(at)
			<-a.gone // the lead called finish again
			told = team.Tell("Use blue instead.")
			return llm.Message{}
		}},
	})
	team = b.start(card("api"))
	b.goOn(team)
	if !told || !strings.Contains(b.model.texts(leadName), "Use blue instead.") {
		t.Errorf("Tell said %v, and the lead read: %s", told, b.model.texts(leadName))
	}
}

// Marks of a conflict that stood in the project before are text like any other.
func TestTextAboutConflicts(t *testing.T) {
	const doc = "How to solve a conflict:\n\n<<<<<<< ours\nx = 1\n=======\nx = 2\n>>>>>>> theirs\n\n<<<<<<< joined\nx = 1\n=======\nx = 2\n>>>>>>> api\n"
	b := newBench(t, map[string]string{"docs/merge.md": doc}, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "One."}), do("team_wait", obj{}), do("team_join", obj{"task": "one"}), done("Done.")},
		"a":      {write("docs/merge.md", doc+"\nKeep both.\n"), done("Done.")},
	})
	b.run(card("a"))
	b.has(map[string]string{"docs/merge.md": doc + "\nKeep both.\n"})

	r, err := openRepo(t.Context(), t.TempDir()+"/work.git")
	if err != nil {
		t.Fatal(err)
	}
	more := strings.ReplaceAll(doc+"<<<<<<< project\nx\n=======\ny\n>>>>>>> team\n", "\n", "\r\n")
	data := map[string][]byte{blobHash([]byte(doc)): []byte(doc), blobHash([]byte(more)): []byte(more)}
	was, now := files{"a": {Hash: blobHash([]byte(doc))}}, files{"a": {Hash: blobHash([]byte(more))}}
	if _, err := r.commit(t.Context(), startLine, "s", nil, files{"a": was["a"], "b": now["a"]}, data); err != nil {
		t.Fatal(err)
	}
	if open, err := r.open(t.Context(), now, was, []string{"a"}); err != nil || !slices.Equal(open, []string{"a"}) {
		t.Errorf("one more conflict, with the line ends of Windows: %v, %v", open, err)
	}
}

// A crash in the middle of a line costs that line and not the one after it.
func TestTalkAfterACutLine(t *testing.T) {
	dir := t.TempDir()
	say := func(text string) {
		t.Helper()
		if err := addTalk(dir, "a", llm.Message{Role: llm.RoleUser, Content: text}); err != nil {
			t.Fatal(err)
		}
	}
	say("first")
	f, err := os.OpenFile(talkFile(dir, "a"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"role":"user","content":"cut`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	say("second")
	say("third")
	var got []string
	for _, m := range talkLines(dir, "a") {
		got = append(got, m.Content)
	}
	if !slices.Equal(got, []string{"first", "second", "third"}) {
		t.Errorf("%q", got)
	}
}

// What a wait would have told stays for the next turn when the user stops, and a tool
// that did its work says so also after a stop.
func TestStopLosesNoNews(t *testing.T) {
	b := newBench(t, sample, nil)
	team := b.start(card("api"))
	if err := team.change(func(s *State) { s.News = []News{{"one", "done"}} }); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if out, err := team.Wait(ctx); err == nil || len(team.Snapshot().News) != 1 {
		t.Errorf("the news are gone: %q, %v", out, err)
	}
	a, err := tool("t", "", `{"type":"object"}`, func(context.Context, struct{}) (string, error) { return "it is done", nil }).Prepare(`{}`)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := a.Run(ctx); err != nil || res.Output != "it is done" {
		t.Errorf("%+v, %v", res, err)
	}
}
