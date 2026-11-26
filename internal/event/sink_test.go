package event

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestRecorderKeepsOrderAndCopy(t *testing.T) {
	var r Recorder
	stream := []Event{TextDelta{Text: "a"}, Notice{Level: LevelInfo, Text: "b"}}
	for _, e := range stream {
		r.Emit(e)
	}
	r.Emit(nil)
	got := r.Events()
	if !reflect.DeepEqual(got, stream) {
		t.Fatalf("events %#v", got)
	}
	got[0] = TextDelta{Text: "mutated"}
	if r.Events()[0] != stream[0] {
		t.Fatal("Events did not return a copy")
	}
	r.Reset()
	if len(r.Events()) != 0 {
		t.Fatal("Reset kept events")
	}
	var nilRec *Recorder
	nilRec.Emit(TextDelta{Text: "x"}) // nil-safe
}

func TestFanoutSendsToAllAndSkipsNil(t *testing.T) {
	var a, b Recorder
	f := Fanout{&a, nil, &b}
	e := Busy{ID: "b", Label: "thinking", On: true}
	f.Emit(e)
	if !reflect.DeepEqual(a.Events(), []Event{e}) || !reflect.DeepEqual(b.Events(), []Event{e}) {
		t.Fatalf("fanout a=%#v b=%#v", a.Events(), b.Events())
	}
}

func TestJSONLinesRoundTripsThroughDecode(t *testing.T) {
	var buf bytes.Buffer
	s := NewJSONLines(&buf)
	stream := samples()
	for _, e := range stream {
		s.Emit(e)
	}
	if s.Err() != nil || s.Count() != len(stream) {
		t.Fatalf("err=%v count=%d", s.Err(), s.Count())
	}
	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != len(stream) {
		t.Fatalf("lines %d want %d", len(lines), len(stream))
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, `{"version":1,"type":"`) {
			t.Fatalf("line %q", line)
		}
	}
	got, err := DecodeLines(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, stream) {
		t.Fatalf("decoded %#v", got)
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestJSONLinesKeepsFirstError(t *testing.T) {
	s := NewJSONLines(errWriter{})
	s.Emit(TextDelta{Text: "x"})
	s.Emit(TextDelta{Text: "y"})
	if s.Err() == nil || s.Count() != 0 {
		t.Fatalf("err=%v count=%d", s.Err(), s.Count())
	}
	var nilSink *JSONLines
	nilSink.Emit(TextDelta{Text: "x"}) // nil-safe
	if nilSink.Err() != nil {
		t.Fatal("nil sink error")
	}
	discard := NewJSONLines(nil)
	discard.Emit(TextDelta{Text: "x"})
	if discard.Err() != nil || discard.Count() != 1 {
		t.Fatalf("discard err=%v count=%d", discard.Err(), discard.Count())
	}
}

func TestDecodeLinesStopsOnBadLine(t *testing.T) {
	_, err := DecodeLines(io.NopCloser(strings.NewReader("{\"version\":1,\"type\":\"nope\",\"data\":{}}\n")))
	if err == nil {
		t.Fatal("bad line accepted")
	}
}
