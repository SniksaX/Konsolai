package result

import (
	"errors"
	"reflect"
	"testing"
)

func sampleItems() []Item {
	return []Item{
		Text{Text: "hello", Markdown: true},
		Table{
			NoPad:   true,
			Columns: []Column{{Header: "name", Align: AlignLeft}, {Header: "count", Align: AlignRight}},
			Rows: [][]Cell{
				{{Text: "a", Style: StyleMuted}, {Text: "1"}},
				{{Text: "b", Style: StyleAccent}, {Text: "22", Style: StyleSuccess}},
			},
		},
		Heading{Text: "stats  week"},
		Runs{Runs: []Run{{Text: "  /help"}, {Text: " <n>", Style: StyleMeta}, {Text: "  Show this list", Style: StyleMuted}}},
		KeyValues{Rows: []KeyValue{{Key: "version", Value: "dev"}, {Key: "model", Value: "m", Style: StyleMuted}}},
		List{Items: []string{"one", "two"}, Ordered: true},
		Diff{Files: []FileDiff{{Path: "a.txt", Diff: "--- a\n+++ b\n"}, {Path: "b.txt"}}},
		Status{Checks: []Check{
			{Level: LevelOK, Label: "config", Detail: "/tmp/config.yaml"},
			{Level: LevelWarn, Label: "database", Detail: "not configured", Fix: "database.url"},
			{Level: LevelFail, Label: "main endpoint", Detail: "unreachable", Fix: "roles.main"},
		}},
		Notice{Level: LevelWarn, Text: "careful"},
		Progress{Label: "indexing", Current: 2, Total: 5},
		Error{Text: "boom"},
	}
}

func TestItemRoundTripPerType(t *testing.T) {
	for _, want := range sampleItems() {
		want := want
		t.Run(Type(want), func(t *testing.T) {
			data, err := MarshalItem(want)
			if err != nil {
				t.Fatal(err)
			}
			got, err := UnmarshalItem(data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip %#v, want %#v", got, want)
			}
		})
	}
}

func TestResultRoundTrip(t *testing.T) {
	want := Result{
		Items:    sampleItems(),
		ExitCode: 1,
		SideEffects: []SideEffect{
			{Kind: "write", Path: "a.txt", Detail: "2 bytes"},
		},
	}
	data, err := Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip %#v, want %#v", got, want)
	}
}

func TestJSONRejectsBadStreams(t *testing.T) {
	if _, err := UnmarshalItem([]byte(`{"version":2,"type":"text","data":{}}`)); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("bad version: %v", err)
	}
	if _, err := UnmarshalItem([]byte(`{"version":1,"type":"nope","data":{}}`)); !errors.Is(err, ErrUnknownType) {
		t.Fatalf("bad type: %v", err)
	}
	if _, err := MarshalItem(nil); !errors.Is(err, ErrNilItem) {
		t.Fatalf("nil item: %v", err)
	}
	if _, err := Unmarshal([]byte(`{"version":2,"items":[]}`)); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("bad result version: %v", err)
	}
}

func TestEmptyResultRoundTrip(t *testing.T) {
	data, err := Marshal(Result{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Unmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 0 || got.ExitCode != 0 || len(got.SideEffects) != 0 {
		t.Fatalf("empty result %#v", got)
	}
}
