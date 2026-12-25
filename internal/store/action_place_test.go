package store

import (
	"context"
	"testing"
)

func TestActionPlace(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	id, err := s.CreateSession(ctx, NewSession{Profile: "p", CWD: "/tmp/place", Mode: "code", Title: "place"})
	if err != nil {
		t.Fatal(err)
	}
	code := 1
	for i, in := range []ActionIn{
		{Tool: "run_shell", Meta: "exit 1", ExitCode: &code, Place: "host"},
		{Tool: "run_shell", Meta: "exit 0"},
		{Tool: "run_shell", Meta: "no folder x" + actionPlaceMarker + "sealed", Decision: "invalid"},
		{Tool: "run_shell", Meta: "timed out 5s" + actionPlaceMarker + "sealed", IsError: true, Place: "host"},
		{Tool: "run_shell", Meta: StoppedMeta, IsError: true, Decision: "auto", Place: "network"},
	} {
		in.SessionID, in.Seq, in.Kind = id, i+1, "mutating"
		if in.Decision == "" {
			in.Decision = "auto"
		}
		if err := s.RecordAction(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ListActions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	page, _, err := s.ListActionsPage(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, list := range [][]ActionRow{rows, page} {
		if len(list) != 5 {
			t.Fatalf("%d rows", len(list))
		}
		for i, want := range [][2]string{{"exit 1", "host"}, {"exit 0", ""}, {"no folder x\nsealed", ""}, {"timed out 5s\nsealed", "host"}, {StoppedMeta, "network"}} {
			if list[i].Meta != want[0] || list[i].Place != want[1] {
				t.Errorf("row %d: meta %q place %q, want %q", i, list[i].Meta, list[i].Place, want)
			}
		}
		if list[4].ExitCode != nil {
			t.Errorf("a stopped command got exit %d", *list[4].ExitCode)
		}
	}
}
