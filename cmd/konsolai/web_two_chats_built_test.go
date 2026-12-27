package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// farHost is a remote host that does not exist: its requests go to the proxy of
// the test, which notes them and answers.
const farHost = "models.example"

type farModel struct {
	*httptest.Server
	mu   sync.Mutex
	sent []string // the bodies
}

func newFarModel(t *testing.T) *farModel {
	f := &farModel{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data":[{"id":"test","max_model_len":32768}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.sent = append(f.sent, string(raw))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"index":0,"delta":{"content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

// got counts the requests that have a text in them.
func (f *farModel) got(text string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, body := range f.sent {
		if strings.Contains(body, text) {
			n++
		}
	}
	return n
}

func (f *farModel) bodies() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

type waitingTurn struct {
	Turn     string `json:"turn_id"`
	Session  string `json:"session_id"`
	Question *struct {
		ID    string `json:"question_id"`
		Kind  string `json:"kind"`
		Title string `json:"title"`
	} `json:"pending_question"`
}

func (w *builtWeb) turns() []waitingTurn {
	w.t.Helper()
	_, body := w.call(http.MethodGet, "/api/turns/active", "")
	var out struct {
		Turns []waitingTurn `json:"turns"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	return out.Turns
}

func farWeb(t *testing.T) (*builtWeb, *farModel) {
	t.Helper()
	far := newFarModel(t)
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "konsolai"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := "defaults:\n  models:\n    big: {endpoint: \"http://" + farHost + "/v1\", model: test}\n  roles: {main: big}\n  rag: {enabled: false}\n  agents: {mode: off}\n"
	if err := os.WriteFile(filepath.Join(xdg, "konsolai", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return startBuiltWeb(t, xdg, t.TempDir(), "HTTP_PROXY="+far.URL, "http_proxy="+far.URL), far
}

// asks waits until a turn has a question, and returns its id.
func (w *builtWeb) asks(turn string) string {
	w.t.Helper()
	for end := time.Now().Add(scaledTestWait(10 * time.Second)); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for _, active := range w.turns() {
			if active.Turn == turn && active.Question != nil {
				if active.Question.Kind != "remote_confirm" || active.Question.Title != "Allow remote model host "+farHost+"?" {
					w.t.Fatalf("the question is %+v", *active.Question)
				}
				return active.Question.ID
			}
		}
	}
	w.t.Fatal("the chat got no question")
	return ""
}

func (w *builtWeb) decide(turn, question, decision string) int {
	w.t.Helper()
	code, _ := w.call(http.MethodPost, "/api/turns/"+turn+"/answer", fmt.Sprintf(`{"question_id":%q,"decision":%q}`, question, decision))
	return code
}

// TestAYesCountsForTheChatThatAsked runs three chats at once with a model on the
// same remote host. Each has its own question, and an answer reaches no other.
func TestAYesCountsForTheChatThatAsked(t *testing.T) {
	w, far := farWeb(t)
	alpha, chat := w.startTurn("", "answer", "ALPHA is my question")
	bravo, _ := w.startTurn("", "answer", "BRAVO is another question")
	charlie, refused := w.startTurn("", "answer", "CHARLIE is the third")
	a, b, c := w.asks(alpha), w.asks(bravo), w.asks(charlie)
	if a == b || b == c || a == c {
		t.Fatal("two chats have the same question")
	}

	// The question of one chat cannot be answered in another one.
	if code := w.decide(bravo, a, "yes"); code != http.StatusBadRequest {
		t.Fatalf("a yes in the wrong chat: %d", code)
	}
	if code := w.decide(alpha, a, "yes"); code != http.StatusNoContent {
		t.Fatalf("yes: %d", code)
	}
	w.finish(alpha)
	if far.got("ALPHA") == 0 {
		t.Fatal("the yes sent nothing")
	}
	if w.asks(bravo) != b || w.asks(charlie) != c || far.got("BRAVO")+far.got("CHARLIE") != 0 {
		t.Fatal("the yes of one chat reached another one")
	}
	w.decide(charlie, c, "no")
	w.finish(charlie)
	if w.asks(bravo) != b || far.got("BRAVO")+far.got("CHARLIE") != 0 {
		t.Fatal("the no of one chat reached another one")
	}
	w.decide(bravo, b, "yes")
	w.finish(bravo)
	if far.got("BRAVO") == 0 || far.got("CHARLIE") != 0 {
		t.Fatalf("sent for the yes: %d, for the no: %d", far.got("BRAVO"), far.got("CHARLIE"))
	}

	// The answers stay in their chats, and a new chat has its own question.
	again, _ := w.startTurn(chat, "answer", "DELTA goes on")
	w.finish(again)
	no, _ := w.startTurn(refused, "answer", "ECHO goes on")
	w.finish(no)
	if far.got("DELTA") == 0 || far.got("ECHO") != 0 {
		t.Fatalf("later messages: %d after the yes, %d after the no", far.got("DELTA"), far.got("ECHO"))
	}
	fresh, _ := w.startTurn("", "answer", "FOXTROT is new")
	w.asks(fresh)
	if far.got("FOXTROT") != 0 {
		t.Fatal("a new chat sent something before its question")
	}
}

// TestAStopAtTheRemoteQuestionSendsNothing also asks again with the next
// message: a stop is no answer.
func TestAStopAtTheRemoteQuestionSendsNothing(t *testing.T) {
	w, far := farWeb(t)
	alpha, chat := w.startTurn("", "answer", "ALPHA is my question")
	bravo, _ := w.startTurn("", "answer", "BRAVO is another question")
	w.asks(alpha)
	b := w.asks(bravo)
	if code, body := w.call(http.MethodPost, "/api/turns/"+alpha+"/cancel", ""); code >= 300 {
		t.Fatalf("stop: %d %s", code, body)
	}
	if stream := w.finish(alpha); !strings.Contains(stream, "canceled by user") {
		t.Fatalf("the turn ended otherwise: %s", stream)
	}
	if w.asks(bravo) != b {
		t.Fatal("the stop of one chat took the question of another one")
	}
	next, _ := w.startTurn(chat, "answer", "ALPHA once more")
	q := w.asks(next)
	if len(far.bodies()) != 0 {
		t.Fatal("a stopped question sent something")
	}
	w.decide(next, q, "yes")
	w.finish(next)
	if far.got("ALPHA once more") == 0 || far.got("BRAVO") != 0 {
		t.Fatal("the answer after a stop did not count for its chat")
	}
}

// TestARemoteQuestionInTwoTabsAndAfterAReload reads the events like two tabs do.
func TestARemoteQuestionInTwoTabsAndAfterAReload(t *testing.T) {
	w, far := farWeb(t)
	alpha, _ := w.startTurn("", "answer", "ALPHA is my question")
	bravo, _ := w.startTurn("", "answer", "BRAVO is another question")
	a, b := w.asks(alpha), w.asks(bravo)
	tabs := make(chan string, 2)
	for range 2 {
		go func() { tabs <- w.finish(alpha) }()
	}
	// A reloaded page finds each question in its own chat.
	if w.asks(alpha) != a || w.asks(bravo) != b {
		t.Fatal("a reload changed the questions")
	}
	if first, second := w.decide(alpha, a, "yes"), w.decide(alpha, a, "yes"); first != http.StatusNoContent || second != http.StatusBadRequest {
		t.Fatalf("an answer in each tab: %d and %d", first, second)
	}
	for range 2 {
		stream := <-tabs
		if !strings.Contains(stream, a) || strings.Contains(stream, b) {
			t.Fatal("a tab shows the question of the other chat")
		}
		if ended := strings.Index(stream, "event: question_ended"); ended < 0 || ended > strings.Index(stream, "event: turn_ended") {
			t.Fatal("a tab did not hear that the question is over")
		}
	}
	if far.got("BRAVO") != 0 {
		t.Fatal("the other chat sent something")
	}
}

// TestAChatThatIsClosedWhileItAsks takes its question with it.
func TestAChatThatIsClosedWhileItAsks(t *testing.T) {
	w, far := farWeb(t)
	alpha, chat := w.startTurn("", "answer", "ALPHA is my question")
	bravo, _ := w.startTurn("", "answer", "BRAVO is another question")
	w.asks(alpha)
	b := w.asks(bravo)
	// The tab goes away. The chat waits, and cannot be deleted while it does.
	ctx, closeTab := context.WithCancel(w.ctx)
	tab, err := http.NewRequestWithContext(ctx, http.MethodGet, w.base+"/events?turn="+alpha, nil)
	if err != nil {
		t.Fatal(err)
	}
	tab.Header.Set("X-Konsolai-Key", w.key)
	resp, err := w.client.Do(tab)
	if err != nil {
		t.Fatal("the tab did not open")
	}
	closeTab()
	resp.Body.Close()
	w.asks(alpha)
	if code, body := w.call(http.MethodDelete, "/api/sessions/"+chat, ""); code != http.StatusConflict {
		t.Fatalf("delete while it asks: %d %s", code, body)
	}
	w.call(http.MethodPost, "/api/turns/"+alpha+"/cancel", "")
	w.finish(alpha)
	if code, body := w.call(http.MethodDelete, "/api/sessions/"+chat, ""); code >= 300 {
		t.Fatalf("delete: %d %s", code, body)
	}
	if w.asks(bravo) != b || len(far.bodies()) != 0 {
		t.Fatal("the closed chat answered for another one")
	}
	w.decide(bravo, b, "yes")
	w.finish(bravo)
	if far.got("BRAVO") == 0 || far.got("ALPHA") != 0 {
		t.Fatalf("sent %d for the open chat and %d for the closed one", far.got("BRAVO"), far.got("ALPHA"))
	}
}
