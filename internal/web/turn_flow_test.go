package web

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/interaction"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
	"github.com/SniksaX/Konsolai/internal/turn"
)

func flowRow(seq int, args string) store.ActionRow {
	return store.ActionRow{Seq: seq, Tool: store.FlowTool, Args: []byte(args)}
}

// TestTurnFlow: each turn gets its own flow row with the values that were
// recorded, and "undone" only when that is certain.
func TestTurnFlow(t *testing.T) {
	const kept = `{"flow":"try_first","steps":7,"questions":1,"work_ms":5,"answer_ms":6,"check":"exit 0","kept":3,"outcome":"kept"}`
	const keptJSON = `{"flow":"try_first","outcome":"kept","kept":3,"check":"exit 0","steps":7}`
	const undone = `{"flow":"try_first","outcome":"kept","kept":3,"check":"exit 0","steps":7,"undone":true}`
	left := []store.FileChangeRow{{Seq: 4}}
	for name, c := range map[string]struct {
		acts    []store.ActionRow
		changes []store.FileChangeRow
		more    bool
		before  int
		want    [2]string // of the turns that start at 1 and 10
	}{
		"no row":             {acts: []store.ActionRow{{Seq: 5, Tool: "run_shell", Args: []byte(kept)}}, want: [2]string{"null", "null"}},
		"kept":               {acts: []store.ActionRow{flowRow(9, kept)}, changes: left, want: [2]string{keptJSON, "null"}},
		"undone":             {acts: []store.ActionRow{flowRow(9, kept)}, want: [2]string{undone, "null"}},
		"another turn's row": {acts: []store.ActionRow{flowRow(9, kept)}, changes: []store.FileChangeRow{{Seq: 12}}, want: [2]string{undone, "null"}},
		"a cut list":         {acts: []store.ActionRow{flowRow(9, kept)}, changes: []store.FileChangeRow{{Seq: 12}}, more: true, want: [2]string{keptJSON, "null"}},
		"dropped": {acts: []store.ActionRow{flowRow(9, `{"flow":"try_first","steps":2,"check":"none","kept":0,"outcome":"dropped"}`)},
			want: [2]string{`{"flow":"try_first","outcome":"dropped","kept":0,"check":"none","steps":2}`, "null"}},
		"plan first": {acts: []store.ActionRow{flowRow(15, `{"flow":"plan_first","steps":2,"outcome":"finished"}`)},
			want: [2]string{"null", `{"flow":"plan_first","outcome":"finished","steps":2}`}},
		"auto, stopped at the plan": {acts: []store.ActionRow{flowRow(9, `{"flow":"auto","steps":0,"plans":1,"plan":"stopped","outcome":"stopped"}`)},
			want: [2]string{`{"flow":"auto","outcome":"stopped","steps":0}`, "null"}},
		"cannot be read":     {acts: []store.ActionRow{flowRow(8, `"x"`), flowRow(9, `{}`)}, want: [2]string{"null", "null"}},
		"past an older page": {acts: []store.ActionRow{flowRow(30, kept)}, before: 20, want: [2]string{"null", "null"}},
	} {
		turns := []turnStatsJSON{{UserSeq: 1}, {UserSeq: 10}}
		addTurnFlows(turns, c.before, c.acts, nil, c.changes, c.more)
		for i, want := range c.want {
			if got, _ := json.Marshal(turns[i].Flow); string(got) != want {
				t.Errorf("%s, turn %d:\n got %s\nwant %s", name, i+1, got, want)
			}
		}
	}
	if raw, _ := json.Marshal(turnStatsJSON{}); json.Valid(raw) && string(raw) != `{"turn":0,"user_seq":0,"duration_ms":0,"prompt_tokens":0,"completion_tokens":0,"model_calls":0,"actions":0,"files_changed":0}` {
		t.Errorf("a turn without a flow row changed: %s", raw)
	}
}

// TestUndoNoteIsNotPartOfTheTurn: an undo an hour later does not make the turn
// an hour long.
func TestUndoNoteIsNotPartOfTheTurn(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	for _, words := range []string{undoneLast, undoneEarlier} {
		turns := turnStatsList([]store.Message{
			{Seq: 1, Role: "user", CreatedAt: t0},
			{Seq: 2, Role: "system", Content: llm.Outcome("kept. x").Content, CreatedAt: t0.Add(3 * time.Second)},
			{Seq: 3, Role: "system", Content: llm.Outcome(words + "x").Content, CreatedAt: t0.Add(time.Hour)},
		}, 1, nil, nil, nil)
		if len(turns) != 1 || turns[0].DurationMS != 3000 {
			t.Errorf("%+v", turns)
		}
	}
}

// TestTryFirstReachesThePage: a frame when the value is known or changes, and
// the value in the active turn for a page that reloads.
func TestTryFirstReachesThePage(t *testing.T) {
	lt := &liveTurn{id: "t", cancelC: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
	view := func() any {
		raw, err := json.Marshal(lt.view())
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		_ = json.Unmarshal(raw, &v)
		return v["try_first"]
	}
	if got := view(); got != nil {
		t.Errorf("try_first %v before it is known", got)
	}
	// As the core finds it: behind the plain sink interface.
	sink, ok := event.Sink(&webSink{turn: lt}).(interface{ TryFirst(on bool) })
	if !ok {
		t.Fatal("the page's sink does not take the value")
	}
	for i, on := range []bool{false, true} {
		sink.TryFirst(on)
		sink.TryFirst(on)
		if len(lt.frames) != i+1 || lt.frames[i].typ != "turn_flow" {
			t.Fatalf("%d frames after %v", len(lt.frames), on)
		}
		var env struct {
			Version int             `json:"version"`
			Type    string          `json:"type"`
			Data    map[string]bool `json:"data"`
		}
		if err := json.Unmarshal(lt.frames[i].data, &env); err != nil || env.Version != event.Version || env.Type != "turn_flow" || len(env.Data) != 1 || env.Data["try_first"] != on {
			t.Errorf("frame %s %v", lt.frames[i].data, err)
		}
		if got := view(); got != on {
			t.Errorf("try_first %v, want %v", got, on)
		}
	}
}

func TestKeptNoticeOnTheWire(t *testing.T) {
	lt := &liveTurn{id: "t", cancelC: make(chan struct{}), subs: map[chan struct{}]struct{}{}}
	sink := &webSink{turn: lt}
	sink.Emit(event.Notice{Level: event.LevelInfo, Text: "kept 3 files", Kept: &event.Kept{Size: []string{"3 files"}, Commit: true}})
	sink.Emit(event.Notice{Level: event.LevelInfo, Text: "x"})
	for i, want := range []string{
		`{"version":1,"type":"notice","data":{"level":"info","text":"kept 3 files","kept":{"size":["3 files"],"commit":true,"undo":false}}}`,
		`{"version":1,"type":"notice","data":{"level":"info","text":"x"}}`,
	} {
		if got := string(lt.frames[i].data); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

// TestTurnTimeWithoutAnswers: the time of a stored turn goes to its flow row and
// leaves out the user's answers. A row of an older version changes nothing.
func TestTurnTimeWithoutAnswers(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	row := func(after time.Duration, args string) store.ActionRow {
		r := flowRow(5, args)
		if after > 0 {
			at := t0.Add(after)
			r.StartedAt = &at
		}
		r.DurationMS = 3_600_000 // the row's own time is not on the clock
		return r
	}
	for name, c := range map[string]struct {
		rows []store.ActionRow
		want int64
	}{
		"no row":           {nil, 20_000},
		"old row":          {[]store.ActionRow{row(0, `{"flow":"try_first","answer_ms":15000,"outcome":"kept"}`)}, 20_000},
		"asked":            {[]store.ActionRow{row(time.Minute, `{"flow":"try_first","answer_ms":45000,"outcome":"kept"}`)}, 15_000},
		"another turn":     {[]store.ActionRow{row(time.Minute, `{"answer_ms":45000}`)}, 15_000},
		"lookup, then act": {[]store.ActionRow{row(30*time.Second, `{"answer_ms":5000}`), row(time.Minute, `{"flow":"plan_first","answer_ms":45000}`)}, 10_000},
		"a wrong clock":    {[]store.ActionRow{row(time.Second, `{"answer_ms":45000}`)}, 0},
	} {
		turns := turnStatsList([]store.Message{
			{Seq: 1, Role: "user", CreatedAt: t0}, {Seq: 2, Role: "assistant", Content: "x", CreatedAt: t0.Add(20 * time.Second)},
		}, 1, nil, nil, nil)
		addTurnFlows(turns, 0, c.rows, nil, nil, false)
		if turns[0].DurationMS != c.want {
			t.Errorf("%s: %d ms, want %d", name, turns[0].DurationMS, c.want)
		}
	}
}

// TestTurnTimeAfterAChange: a change that the user typed at the question is a
// message of its own, so one turn is two on the page. Each has its own working
// time, also when the changes came back later.
func TestTurnTimeAfterAChange(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 14, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	action := func(seq int, tool string, start, took int, args string) store.ActionRow {
		when := at(start)
		return store.ActionRow{Seq: seq, Tool: tool, Args: []byte(args), StartedAt: &when, DurationMS: int64(took) * 1000}
	}
	question := func(seq, start, took int) store.ActionRow { return action(seq, store.QuestionTool, start, took, `{}`) }
	// 36 s of work, 439 s until the change is typed, 20 s of work, 100 s for the yes.
	msgs := []store.Message{
		{Seq: 1, Role: "user", CreatedAt: at(0)}, {Seq: 2, Role: "assistant", Content: "x", CreatedAt: at(36)},
		{Seq: 4, Role: "system", CreatedAt: at(475)}, {Seq: 5, Role: "user", CreatedAt: at(475)},
		{Seq: 6, Role: "assistant", Content: "y", CreatedAt: at(495)}, {Seq: 8, Role: "system", CreatedAt: at(595)},
	}
	asked := []store.ActionRow{question(3, 36, 439), question(7, 495, 100)}
	flow := action(9, store.FlowTool, 595, 0, `{"flow":"try_first","answer_ms":539000,"outcome":"kept"}`)
	for name, c := range map[string]struct {
		asked, flows []store.ActionRow
		want         [2]int64
	}{
		"while it still works": {asked[:1], nil, [2]int64{36_000, 120_000}},
		"at the end":           {asked, []store.ActionRow{flow}, [2]int64{36_000, 20_000}},
		"brought back later": {append(slices.Clone(asked), question(10, 900, 50)), []store.ActionRow{flow,
			action(11, store.FlowTool, 950, 0, `{"flow":"try_first","answer_ms":50000,"outcome":"kept","brought_back":true}`)}, [2]int64{36_000, 20_000}},
		"a question without a row":           {asked, []store.ActionRow{action(9, store.FlowTool, 595, 0, `{"flow":"try_first","answer_ms":544000,"outcome":"kept"}`)}, [2]int64{36_000, 15_000}},
		"a question from before the message": {append([]store.ActionRow{question(2, -10, 5)}, asked...), []store.ActionRow{flow}, [2]int64{36_000, 20_000}},
	} {
		turns := turnStatsList(msgs, 1, nil, nil, nil)
		addTurnFlows(turns, 0, c.flows, c.asked, nil, false)
		if got := [2]int64{turns[0].DurationMS, turns[1].DurationMS}; got != c.want {
			t.Errorf("%s: %v ms, want %v", name, got, c.want)
		}
	}
	// The first half is on an older page.
	turns := turnStatsList(msgs[3:], 2, nil, nil, nil)
	addTurnFlows(turns, 0, []store.ActionRow{flow}, asked, nil, false)
	if len(turns) != 1 || turns[0].DurationMS != 20_000 {
		t.Errorf("only the second half: %+v", turns)
	}
}

// TestLiveTurnTimeWithoutAnswers: an open question stops the clock of the running
// turn, the card of the last check does not, and turn_ended says the same.
func TestLiveTurnTimeWithoutAnswers(t *testing.T) {
	var lt *liveTurn // set before the turn runs
	near := func(what string, ms int64, want time.Duration) {
		t.Helper()
		if diff := time.Duration(ms)*time.Millisecond - want; diff < 0 || diff > time.Minute {
			t.Errorf("%s: %d ms, want %s", what, ms, want)
		}
	}
	// answered puts a question that has been open for an hour, and answers it.
	answered := func(ask interaction.Interactor, q interaction.Question, waiting time.Duration) {
		done := make(chan struct{})
		go func() { defer close(done); _, _ = ask.Ask(context.Background(), q) }()
		id := ""
		for id == "" {
			time.Sleep(time.Millisecond)
			lt.mu.Lock()
			for _, p := range lt.pending {
				id, p.since = p.id, p.since.Add(-time.Hour)
			}
			lt.mu.Unlock()
		}
		near("open "+q.Kind.String(), lt.view().WaitedMS, waiting)
		if code, why := lt.answer(id, interaction.Answer{Choice: q.Choices[0]}); code != 204 {
			t.Errorf("%d %s", code, why)
		}
		<-done
	}
	s := &Server{opts: Options{StartTurn: func(_ context.Context, _ TurnRequest, _ event.Sink, ask interaction.Interactor) turn.Result {
		answered(ask, interaction.HostCommandQuestion("x", "make"), time.Hour)
		answered(ask, interaction.CheckRunningQuestion("make"), time.Hour)
		answered(ask, interaction.HostCommandQuestion("x", "make"), 2*time.Hour)
		return turn.Result{}
	}}}
	lt, ctx := s.newTurn(context.Background(), "s", "", TurnRequest{})
	lt.startedAt = lt.startedAt.Add(-3 * time.Hour)
	s.runTurn(ctx, TurnRequest{}, lt)
	for _, f := range lt.frames {
		if f.typ != "turn_ended" {
			continue
		}
		var env struct {
			Data turnEndedData `json:"data"`
		}
		if err := json.Unmarshal(f.data, &env); err != nil {
			t.Fatal(err)
		}
		near("the end", env.Data.DurationMS, time.Hour)
		return
	}
	t.Error("the turn did not end")
}
