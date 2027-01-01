package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/trace"
)

// TestQuestionFrameAndReloadAgree: a page that reloads sees the same question
// as the one that got the frame.
func TestQuestionFrameAndReloadAgree(t *testing.T) {
	groups := interaction.KeepFilesQuestion("keep?", "Makefile", []string{"(project root) (1 file)"})
	groups.Matters, groups.Diff = []interaction.ReviewFile{{Path: "Makefile", Kind: "new", Matters: "can run code later"}}, "diff --git a/Makefile b/Makefile\n"
	for _, q := range []interaction.Question{
		interaction.HostCommandQuestion("this command gets the network", "curl example.test"),
		interaction.KeepFilesQuestion("keep?", "dist/a.js", []string{"dist (1 file)", "docs (2 files)"}),
		groups,
		interaction.ReviewQuestion("keep?", "check", "diff --git a/a b/a\n", []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceChange, interaction.ChoiceReject}),
	} {
		lt := &liveTurn{id: "t", cancelC: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = (&webTransport{turn: lt}).Ask(context.Background(), q)
		}()
		pending := func() json.RawMessage {
			lt.mu.Lock()
			defer lt.mu.Unlock()
			if len(lt.frames) == 0 {
				return nil
			}
			return lt.pendingQuestionJSONLocked()
		}
		var raw json.RawMessage
		for i := 0; i < 1000 && raw == nil; i++ {
			raw = pending()
			time.Sleep(time.Millisecond)
		}
		var reloaded map[string]any
		if err := json.Unmarshal(raw, &reloaded); err != nil {
			t.Fatal(err)
		}
		live := frameData(t, lt, "question")
		delete(live, "started_at")
		if !reflect.DeepEqual(live, reloaded) {
			t.Errorf("frame %v\nreload %v", live, reloaded)
		}
		if got, _ := reloaded["options"].([]any); len(got) != len(q.Options) {
			t.Errorf("%s: options %v", q.Kind, got)
		}
		if got, _ := reloaded["diff"].(string); got != q.Diff {
			t.Errorf("%s: diff %q", q.Kind, got)
		}
		if got := fmt.Sprint(reloaded["matters"]); strings.Contains(got, "can run code later") != (len(q.Matters) > 0) {
			t.Errorf("%s: matters %v", q.Kind, got)
		}
		close(lt.cancelC)
		<-done
	}
}

// TestAnsweredQuestionLosesItsText: a question shows real secrets. Once it is
// answered or stopped, no replay, trace or active turn has them.
func TestAnsweredQuestionLosesItsText(t *testing.T) {
	dir := t.TempDir()
	log, err := trace.Open(dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	trace.Install(log)
	defer log.Close()
	key := "sk-" + strings.Repeat("Q7", 20)
	review := interaction.ReviewQuestion("keep "+key+"?", "+KEY="+key, "+KEY="+key, []interaction.Choice{interaction.ChoiceApprove, interaction.ChoiceReject})
	review.Review = &interaction.Review{Check: &interaction.ReviewCheck{Output: key}}
	access := interaction.HostCommandQuestion("run with network", "+KEY="+key)
	access.Access = &interaction.Access{Command: key, Network: true}
	for _, q := range []interaction.Question{interaction.SensitiveWriteQuestion("write "+key, "+KEY="+key), review, access} {
		for _, stop := range []bool{false, true} {
			lt := &liveTurn{id: "t", cancelC: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = (&webTransport{turn: lt}).Ask(context.Background(), q)
			}()
			var id string
			for i := 0; i < 1000 && id == ""; i++ {
				time.Sleep(time.Millisecond)
				lt.mu.Lock()
				for id = range lt.pending {
				}
				lt.mu.Unlock()
			}
			if data := frameData(t, lt, "question"); data["detail"] != "+KEY="+key {
				t.Fatalf("the user does not see the real text: %v", data)
			}
			data := frameData(t, lt, "question")
			if facts := fmt.Sprint(data["review"], data["access"]); (q.Review != nil || q.Access != nil) != strings.Contains(facts, key) {
				t.Fatalf("%s: the facts are %s", q.Kind, facts)
			}
			if stop {
				close(lt.cancelC)
			} else if code, msg := lt.answer(id, interaction.Answer{Choice: interaction.ChoiceReject}); code != 204 {
				t.Fatal(msg)
			}
			<-done
			if q.Kind == interaction.KeepFiles {
				// The turn can go on, so every open page hears that it is over.
				if data := frameData(t, lt, "question_ended"); data["question_id"] != id {
					t.Errorf("stop %v: the end frame says %v", stop, data)
				}
			}
			lt.mu.Lock()
			for _, f := range lt.frames {
				if strings.Contains(string(f.data), key) {
					t.Errorf("stop %v: the %s frame still has the text", stop, f.typ)
				}
			}
			lt.mu.Unlock()
		}
	}
	if b, err := os.ReadFile(log.Path()); err != nil || strings.Contains(string(b), key) {
		t.Errorf("the trace has the text: %v", err)
	}
}

func TestLiveDiffIsMasked(t *testing.T) {
	key := "sk-" + strings.Repeat("Q7", 20)
	got := maskLiveEvent(event.FileChanged{Path: ".env", Diff: "@@ -0,0 +1,2 @@\n+KEY=" + key + "\n+plain\n"}).(event.FileChanged)
	if strings.Contains(got.Diff, key) || !strings.Contains(got.Diff, "+plain") {
		t.Fatalf("diff %q", got.Diff)
	}
}

func TestFolderChangeCountsItsFiles(t *testing.T) {
	changes := []store.FileChangeRow{
		{Seq: 1, Path: "node_modules", AfterHash: "folder:v1:4312:ab", Diff: "new folder: 4312 files, contents not stored\n"},
		{Seq: 2, Path: "a.go", AfterHash: "h", Diff: "--- a/a.go\n+++ b/a.go\n@@ -0,0 +1 @@\n+x\n"},
	}
	rows := pageFileChangeRows(changes)
	if rows[0].FileCount != 4312 || !rows[0].IsNew || rows[0].Added != 0 {
		t.Errorf("folder row %+v", rows[0])
	}
	if raw, _ := json.Marshal(rows[1]); strings.Contains(string(raw), "file_count") {
		t.Errorf("file row %s", raw)
	}
	if got := fallbackChangeBullets(changes, "/w"); got[0] != "- `node_modules` new folder, 4312 files" {
		t.Errorf("bullets %q", got)
	}
}

// TestSandboxBadge: bootstrap and status carry the label and why, or say that commands
// run in the sandbox. Without both the check is not done yet.
func TestSandboxBadge(t *testing.T) {
	label, on := "no sandbox", false
	srv, err := New(Options{CWD: t.TempDir(), Version: "test", History: "not-saved", Approval: "ask",
		Sandbox: func() string { return label }, SandboxOn: func() bool { return on },
		SandboxWhy: func() (string, string) { return "bubblewrap is not installed", "" }})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		label string
		on    bool
	}{{"no sandbox", false}, {"", false}, {"", true}} {
		want := c.label
		label, on = c.label, c.on
		for name, h := range map[string]http.HandlerFunc{"bootstrap": srv.bootstrap, "status": srv.status} {
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest(http.MethodGet, "/api/"+name, nil))
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got, there := body["sandbox"]
			if there != (want != "") || there && got != want {
				t.Errorf("%s with %q: %v", name, want, got)
			}
			if got := body["sandbox_why"]; (got == "bubblewrap is not installed") != (want != "") {
				t.Errorf("%s with %q: why %v", name, want, got)
			}
			if _, there := body["sandbox_fix"]; there {
				t.Errorf("%s: an empty fix is sent", name)
			}
			if got, there := body["sandbox_on"]; there != c.on || there && got != true {
				t.Errorf("%s: sandbox_on %v, want %v", name, got, c.on)
			}
		}
	}
}

// A file of build output has no diff in the text of the question, and the page
// can open it all the same.
func TestQuestionHasTheDiffsOfBuildOutput(t *testing.T) {
	q := interaction.ReviewQuestion("Keep these changes?", "Build output:", "diff --git a/x.js b/x.js\n+x\n", []interaction.Choice{interaction.ChoiceApprove})
	q.Review = &interaction.Review{ExtraDiff: "diff --git a/dist/a.js b/dist/a.js\n+a\n",
		Extras: []interaction.ReviewExtra{{Folder: "dist", Files: 1, Command: "npm run build", Names: []string{"dist/a.js"}}}}
	fields := questionFields(&pendingQuestion{id: "q", q: q})
	if fields["diff"] != q.Diff+q.Review.ExtraDiff {
		t.Errorf("diff %q", fields["diff"])
	}
	raw, err := json.Marshal(fields["review"])
	if err != nil || !strings.Contains(string(raw), `"extras":[{"folder":"dist","files":1,"command":"npm run build","names":["dist/a.js"]}]`) || strings.Contains(string(raw), "+a") {
		t.Errorf("%s %v", raw, err)
	}
}
