package web

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/SniksaX/Konsolai/internal/event"
	"github.com/SniksaX/Konsolai/internal/llm"
	"github.com/SniksaX/Konsolai/internal/store"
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
		"cannot be read":     {acts: []store.ActionRow{flowRow(8, `"x"`), flowRow(9, `{}`)}, want: [2]string{"null", "null"}},
		"past an older page": {acts: []store.ActionRow{flowRow(30, kept)}, before: 20, want: [2]string{"null", "null"}},
	} {
		turns := []turnStatsJSON{{UserSeq: 1}, {UserSeq: 10}}
		addTurnFlows(turns, c.before, c.acts, c.changes, c.more)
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
