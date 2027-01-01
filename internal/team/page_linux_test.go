package team

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/sandbox"
	"github.com/SniksaX/Konsolai/internal/tools"
)

// server is a made-up MCP server with one tool that reads and one that sends.
type server struct {
	mu    sync.Mutex
	calls []string
	dead  bool
}

func (s *server) connect(strangers bool) func(context.Context, string, Member) ([]tools.Tool, map[string]Reach, error) {
	return func(context.Context, string, Member) ([]tools.Tool, map[string]Reach, error) {
		if s.dead {
			return nil, nil, errors.New("no answer in 2 seconds")
		}
		run := func(name string) func(context.Context, string) (string, error) {
			return func(_ context.Context, raw string) (string, error) {
				s.mu.Lock()
				defer s.mu.Unlock()
				s.calls = append(s.calls, name)
				return "ok " + name, nil
			}
		}
		const any = `{"type":"object"}`
		return []tools.Tool{readTool{simpleTool{name: "box__list", about: "Lists.", params: any, run: run("list")}}, simpleTool{name: "box__send", about: "Sends.", params: any, run: run("send")}},
			map[string]Reach{"box__list": {Kind: Reads, Private: true, Stranger: strangers}, "box__send": {Kind: Acts, Stranger: strangers}}, nil
	}
}

// readTool is a tool that only reads, like one of a server that the user trusts.
type readTool struct{ simpleTool }

func (r readTool) Prepare(raw string) (tools.Action, error) {
	a, err := r.simpleTool.Prepare(raw)
	return readAction{a}, err
}

type readAction struct{ tools.Action }

func (readAction) Kind() tools.ActionKind { return tools.ReadOnly }

func (s *server) got() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.calls, " ")
}

// A team without a folder has no copy, no shell and no file tool. The report of the lead
// is all it makes, and nobody is asked about files.
func TestNoFolder(t *testing.T) {
	b := newBench(t, nil, map[string][]step{
		leadName: {
			do("team_agree", obj{"sections": []obj{{"name": "Result", "text": "A letter."}}, "check": "true"}), do("team_agree", obj{"sections": []obj{{"name": "Result", "text": "A letter."}}}),
			give(order{"id": "facts", "title": "Collect the facts", "worker": "reader", "goal": "Say what is new."}, order{"id": "text", "worker": "writer", "goal": "Write it.", "needs": []string{"facts"}}),
			do("team_wait", obj{}), do("team_wait", obj{}), done("Dear all, it is spring."),
		},
		"reader": {done("It is spring.")},
		"writer": {done("Dear all.")},
	})
	b.opts.Project = ""
	c := pageCard(Member{Title: "Reader", May: MayRead, Model: "test"}, Member{Title: "Writer", May: MayRead, Model: "test"})
	team := b.run(c)
	b.status(team, map[string]Status{"facts": Joined, "text": Joined})
	if got := strings.Join(b.model.calls("reader")[0].Tools, " "); got != "finish cannot_do" {
		t.Errorf("the reader has %s", got)
	}
	if got := strings.Join(b.model.calls(leadName)[0].Tools, " "); strings.Contains(got, "team_join") || strings.Contains(got, "run_shell") || strings.Contains(got, "read_file") {
		t.Errorf("the lead has %s", got)
	}
	if text := b.model.calls("writer")[0].last().Content; !strings.Contains(text, "It is spring.") {
		t.Errorf("the writer lacks the notes: %s", text)
	}
	if got := b.user.kinds(); got != "" {
		t.Errorf("the user was asked %s", got)
	}
	if team.Report() != "Dear all, it is spring." {
		t.Errorf("the report is %q", team.Report())
	}
	if s := team.Snapshot(); len(s.Strangers) != 0 {
		t.Errorf("nobody read text of a stranger: %v", s.Strangers)
	}
	if board := team.Board(); board.Line.State != RunOver || board.Line.Workers != 2 || board.Members[1].Title != "Reader" || board.Tasks[0].Title != "Collect the facts" || !board.Paper {
		t.Errorf("%+v", board)
	}
}

// A worker that only reads sees the project and makes notes for the others.
func TestReader(t *testing.T) {
	b := newBench(t, map[string]string{"a.txt": "blue\n"}, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "look", "worker": "reader", "goal": "Which color?"}, order{"id": "make", "worker": "maker", "goal": "Write b.txt.", "needs": []string{"look"}}),
			do("team_wait", obj{}), joins("true")},
		"reader": {do("read_file", obj{"path": "a.txt"}), done("a.txt says blue.")},
		"maker":  {write("b.txt", "blue\nblue\n"), done("Done.")},
	})
	team := b.run(pageCard(Member{Title: "Reader", May: MayRead, Model: "test"}, Member{Title: "Maker", May: MayChange, Model: "test"}))
	b.status(team, map[string]Status{"look": Joined, "make": Joined})
	if got := strings.Join(b.model.calls("reader")[0].Tools, " "); strings.Contains(got, "write_file") || strings.Contains(got, "run_shell") || !strings.Contains(got, "read_file") {
		t.Errorf("the reader has %s", got)
	}
	if text := b.model.calls("maker")[0].last().Content; !strings.Contains(text, "a.txt says blue.") {
		t.Errorf("the maker lacks the notes: %s", text)
	}
	if s := team.Snapshot(); len(s.Strangers) != 0 {
		t.Errorf("nobody read text of a stranger: %v", s.Strangers)
	}
	m := team.Board().Members
	if m[1].State != "done" || !m[1].Notes || m[2].Added != 2 || m[2].Removed != 0 || strings.Join(m[2].Files, " ") != "b.txt" {
		t.Errorf("%+v", m)
	}
}

// Point 4: what only reads runs, what acts outside asks each time and shows the whole
// call, and the lead has the tools of a server that shows nothing of strangers.
func TestServerForWorker(t *testing.T) {
	srv := &server{}
	b := newBench(t, sample, map[string][]step{
		leadName: {do("box__list", obj{}), agree("", nil), give(order{"id": "send", "worker": "db", "goal": "Send it."}), do("team_wait", obj{}), joins("true")},
		"db":     {do("box__list", obj{}), do("box__send", obj{"text": "one"}), do("box__send", obj{"text": "two"}), done("Sent one.")},
	})
	b.opts.Servers, b.opts.Connect = map[string]bool{"box": false}, srv.connect(false)
	n := 0
	b.user.answer = func(who string, q interaction.Question) interaction.Answer {
		if q.Kind != interaction.HostCommand {
			return interaction.Answer{Choice: interaction.ChoiceApprove}
		}
		if n++; !strings.Contains(q.Detail+q.Title, "Data worker") || !strings.Contains(q.Detail, `"text"`) || slices.Contains(q.Choices, interaction.ChoiceApproveAll) {
			t.Errorf("the question: %+v", q)
		}
		if n == 2 {
			return interaction.Answer{Choice: interaction.ChoiceReject}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	c := pageCard(Member{Title: "Data worker", May: MayChange, Model: "test", MCP: []string{"box"}})
	c.Workers[0].Name = "db"
	team := b.run(c)
	b.status(team, map[string]Status{"send": Joined})
	if got := srv.got(); got != "list list send" {
		t.Errorf("the server got %q", got)
	}
	if got := b.user.kinds(); strings.Count(got, "host_command") != 2 {
		t.Errorf("the user was asked %s", got)
	}
	if s := team.Snapshot(); len(s.Strangers) != 0 || len(s.Outside) != 1 {
		t.Errorf("%v %v", s.Strangers, s.Outside)
	}
}

// "Stop the team" in the question of a worker stops the run and not only the call. That is
// no failed try, and the run can go on.
func TestStopInAQuestion(t *testing.T) {
	srv := &server{}
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "send", "worker": "db", "goal": "Send it."}), joins("true")},
		"db":     {do("box__send", obj{"text": "one"}), done("It is not sent.")},
	})
	b.opts.Servers, b.opts.Connect = map[string]bool{"box": false}, srv.connect(false)
	b.user.answer = func(_ string, q interaction.Question) interaction.Answer {
		if q.Kind == interaction.HostCommand {
			return interaction.Answer{Choice: interaction.ChoiceQuit}
		}
		return interaction.Answer{Choice: interaction.ChoiceApprove}
	}
	ctx, quit := context.WithCancel(t.Context())
	defer quit()
	b.opts.Quit = quit
	c := pageCard(Member{Title: "db", May: MayChange, Model: "test", MCP: []string{"box"}})
	c.Limits.Tries = 1
	team := b.start(c)
	if err := team.Run(ctx, "Make it.", nil); err == nil || ctx.Err() == nil {
		t.Fatalf("the run ended with %v", err)
	}
	if k := team.Snapshot().task("send"); k.Status != Paused || k.Tries != 0 {
		t.Errorf("%+v", k)
	}
	if line := team.Board().Line; line.State == RunOver || line.Why != "" {
		t.Errorf("%+v", line)
	}
	team.Close()
	b.opts.Quit = nil
	again, err := Reopen(t.Context(), b.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	b.goOn(again)
	b.status(again, map[string]Status{"send": Joined})
	if got := srv.got(); got != "" {
		t.Errorf("the server got %q", got)
	}
}

// A worker that read a server of strangers cannot send any more, and the lead does not
// get that server.
func TestServerOfStrangers(t *testing.T) {
	srv := &server{}
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "mail", "worker": "mail", "goal": "Read it."}), do("team_wait", obj{}), do("box__send", obj{}), done("Read.")},
		"mail":   {do("box__list", obj{}), do("box__send", obj{"text": "one"}), do("read_file", obj{"path": "app/names.py"}), done("Two mails.")},
	})
	b.opts.Servers, b.opts.Connect = map[string]bool{"box": true}, srv.connect(true)
	team := b.run(pageCard(Member{Title: "Mail", May: MayWeb, Model: "test", MCP: []string{"box"}}))
	b.status(team, map[string]Status{"mail": Joined})
	if got := srv.got(); got != "list" {
		t.Errorf("the server got %q", got)
	}
	if got := b.user.kinds(); got != "" {
		t.Errorf("the user was asked %s", got)
	}
	if text := strings.Join(b.model.results("mail"), "\n"); !strings.Contains(text, "It cannot act outside in this run") {
		t.Errorf("the worker saw %s", text)
	}
	if got := strings.Join(b.model.calls(leadName)[0].Tools, " "); strings.Contains(got, "box__") {
		t.Errorf("the lead has %s", got)
	}
	if !team.Snapshot().Strangers[leadName] {
		t.Error("the lead read the notes, so it counts too")
	}
}

// A yes for a page counts once for a worker that also reads a server.
func TestPagesOfServerWorker(t *testing.T) {
	const far = "https://203.0.113.7/docs"
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "mail", "worker": "mail", "goal": "Read it."}), do("team_wait", obj{}), done("Read.")},
		"mail":   {do("web_fetch", obj{"url": far}), do("web_fetch", obj{"url": far + "/2"}), done("Two pages.")},
	})
	b.opts.WebCache = pages{far: "one", far + "/2": "two"}
	b.opts.Servers, b.opts.Connect = map[string]bool{"box": true}, (&server{}).connect(true)
	b.run(pageCard(Member{Title: "Mail", May: MayWeb, Model: "test", MCP: []string{"box"}}))
	if got := b.user.kinds(); got != "mail:host_command mail:host_command" {
		t.Errorf("the user was asked %s", got)
	}
}

// A server that does not answer ends its task at once and with the reason. The others go
// on.
func TestDeadServer(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "db", "goal": "Look."}, order{"id": "two", "worker": "maker", "goal": "Write."}), joins("true")},
		"maker":  {write("b.txt", "b\n"), done("Done.")},
	})
	b.opts.Servers, b.opts.Connect = map[string]bool{"box": false}, (&server{dead: true}).connect(false)
	c := pageCard(Member{Title: "db", May: MayChange, Model: "test", MCP: []string{"box"}}, Member{Title: "maker", May: MayChange, Model: "test"})
	team := b.run(c)
	b.status(team, map[string]Status{"one": Failed, "two": Joined})
	if k := team.Snapshot().task("one"); !strings.Contains(k.Why, "a server does not answer: box: no answer in 2 seconds") || k.Tries != 0 {
		t.Errorf("%+v", k)
	}
	if text := b.model.calls(leadName)[0].Messages[0].Content; !strings.Contains(text, "do not answer now") || !strings.Contains(text, "box") {
		t.Error("the lead must know that the server is away")
	}
}

// Point 5: the limit of a day pauses the whole run. It is no failed try, the user reads
// which limit it was, and the run goes on later.
func TestDayLimitPauses(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), joins("true")},
		"a":      {write("a.txt", "a\n"), write("a2.txt", "a\n"), done("Done.")},
	})
	var full atomic.Bool
	model := b.opts.Model
	b.opts.Model = func(name, effort string) (Model, error) {
		m, err := model(name, effort)
		m.Spend = func(string, int, int) (func(), error) {
			if full.Load() {
				return nil, &llm.DayLimitError{Name: "small", Limit: 2, Spent: 2}
			}
			return func() {}, nil
		}
		return m, err
	}
	b.model.scripts["a"][1] = func(asked) llm.Message { full.Store(true); return write("a2.txt", "a\n")(asked{}) }
	c := card("a")
	c.Limits.Tries = 1
	team := b.start(c)
	err := team.Run(t.Context(), "Make it.", nil)
	if !errors.Is(err, ErrHalted) || !strings.Contains(err.Error(), "the daily limit of small") {
		t.Fatalf("the run ended with %v", err)
	}
	if k := team.Snapshot().task("one"); k.Status != Paused || k.Tries != 0 {
		t.Errorf("%+v", k)
	}
	if line := team.Board().Line; line.State != RunPaused || line.Limit != LimitDay || !strings.Contains(line.Why, "the daily limit of small") || !strings.Contains(line.Why, "more money for the team does not help") {
		t.Errorf("%+v", line)
	}
	if got := b.user.kinds(); got != "" {
		t.Errorf("the user was asked %s", got)
	}
	team.Close()
	full.Store(false)
	again, err := Reopen(t.Context(), b.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	b.goOn(again)
	b.status(again, map[string]Status{"one": Joined})
	for _, f := range []string{"a.txt", "a2.txt"} {
		if readFile(t, b.project, f) != "a\n" {
			t.Errorf("%s is missing", f)
		}
	}
}

// More money counts at once, also for a run that works.
func TestMoreMoney(t *testing.T) {
	b := newBench(t, sample, map[string][]step{leadName: {agree("", nil), agree("", nil), done("Nothing to do.")}})
	priced(&b.opts, "", 1e4) // a call costs a dollar
	c := card("a")
	c.Limits.Money = 2.5
	team := b.start(c)
	b.model.scripts[leadName][1] = func(a asked) llm.Message {
		if err := team.MoreMoney(1); err != nil || team.Board().Limits.Money != 2.5 {
			t.Error("less money must not count now")
		}
		if err := team.MoreMoney(9); err != nil {
			t.Error(err)
		}
		return agree("", nil)(a)
	}
	b.goOn(team)
	if line := team.Board().Line; line.Money != 9 || line.Spent < 2.9 {
		t.Errorf("%+v", line)
	}
}

// Without room for one more copy a task waits, and the first one always starts.
func TestMemoryWaits(t *testing.T) {
	var most, now atomic.Int32
	work := func(name string) []step {
		return []step{func(a asked) llm.Message {
			most.Store(max(most.Load(), now.Add(1)))
			time.Sleep(100 * time.Millisecond)
			now.Add(-1)
			return write(name+".txt", "x\n")(a)
		}, done("Done.")}
	}
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("true", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}, order{"id": "two", "worker": "b", "goal": "Write."}, order{"id": "three", "worker": "c", "goal": "Write."}), joins("true")},
		"a":      work("a"), "b": work("b"), "c": work("c"),
	})
	b.opts.Room = func() bool { return false }
	var waited atomic.Bool
	var team *Team
	b.opts.Board = func() {
		if team != nil && len(team.tight) > 0 { // with the state locked
			waited.Store(true)
		}
	}
	team = b.start(card("a", "b", "c"))
	b.goOn(team)
	b.status(team, map[string]Status{"one": Joined, "two": Joined, "three": Joined})
	if most.Load() != 1 || !waited.Load() {
		t.Errorf("%d worked at the same time, waited %v", most.Load(), waited.Load())
	}
}

// A message of the user reaches the lead before its next step, also while it waits, and
// it cannot finish over it.
func TestTell(t *testing.T) {
	var team *Team
	hold := make(chan struct{})
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), func(a asked) llm.Message {
			time.AfterFunc(200*time.Millisecond, func() {
				if !team.Tell("Make it blue.") {
					t.Error("the lead must hear")
				}
			})
			return do("team_wait", obj{})(a)
		}, func(a asked) llm.Message {
			if a.last().Content != "Make it blue." {
				t.Errorf("the lead saw %q", a.last().Content)
			}
			close(hold)
			return do("team_wait", obj{})(a)
		}, joins("true")},
		"a": {func(a asked) llm.Message { <-hold; return write("a.txt", "a\n")(a) }, done("Done.")},
	})
	team = b.start(card("a"))
	if team.Tell("Too early.") {
		t.Error("nobody hears before the turn")
	}
	b.goOn(team)
	b.status(team, map[string]Status{"one": Joined})
	if team.Tell("Too late.") {
		t.Error("nobody hears after the turn")
	}
}

// With "The lead may change the team" off there is no tool for it.
func TestFixedCard(t *testing.T) {
	b := newBench(t, sample, map[string][]step{leadName: {done("Nothing to do.")}})
	c := card("a")
	c.Fixed = true
	team := b.run(c)
	if got := strings.Join(b.model.calls(leadName)[0].Tools, " "); strings.Contains(got, "team_card") {
		t.Errorf("the lead has %s", got)
	}
	if _, err := team.ChangeCard(t.Context(), []byte("name: sample-team\ngoal: x\nlead: {model: test}\nworkers: [{name: a, model: test}]\nlimits: {money: 1, workers: 1, tries: 1}\n")); err == nil {
		t.Error("the card must stay")
	}
}

// The board holds names and numbers, and never the content of a file.
func TestBoardHoldsNoContent(t *testing.T) {
	b := newBench(t, sample, map[string][]step{
		leadName: {agree("true", nil), give(order{"id": "one", "worker": "a", "goal": "Write."}), joins("true")},
		"a":      {write("a.txt", "the plan is blue\n"), done("I wrote that the plan is blue.")},
	})
	team := b.run(card("a"))
	board := team.Board()
	raw, err := json.Marshal(board)
	if err != nil || strings.Contains(string(raw), "blue") || !strings.Contains(string(raw), "a.txt") {
		t.Errorf("%s %v", raw, err)
	}
	if len(board.Lead) != 3 || board.Lead[0].What != "agreement" || board.Lead[2].Task != "one" || board.Lead[2].To.IsZero() || len(board.Tasks[0].Spans) != 1 || board.Tasks[0].Spans[0].To.IsZero() {
		t.Errorf("%+v", board)
	}
	if st := boxState(b.opts.Engine); st != sandbox.Active {
		t.Error(st)
	}
	if len(Talk(b.opts.Dir, "a")) == 0 || Talk(b.opts.Dir, "../a") != nil {
		t.Error("the talk of a worker")
	}
}

func boxState(e sandbox.Engine) sandbox.State { return e.Status(context.Background()).State }
