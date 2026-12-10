package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, queries []Query, mutate func(dir string)) (dir string, args []string) {
	t.Helper()
	dir = t.TempDir()
	for _, path := range []string{"a.go", "b.go", "sub/c.go"} {
		full := filepath.Join(dir, "corpus", filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("package fixture\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var lines []string
	for _, q := range queries {
		raw, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(raw))
	}
	if err := os.WriteFile(filepath.Join(dir, "queries.draft.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(dir)
	}
	return dir, nil
}

func baseQueries() []Query {
	return []Query{
		{ID: "q001", Query: "where is a", Expected: []string{"a.go"}, Stratum: "identifier", Split: "train", Author: "agent"},
		{ID: "q002", Query: "where is b", Expected: []string{"b.go"}, Stratum: "behaviour", Split: "train", Author: "agent"},
		{ID: "q003", Query: "why c", Expected: []string{"sub/c.go"}, Stratum: "rare-term", Split: "train", Author: "agent"},
		{ID: "q004", Query: "across a and b", Expected: []string{"a.go", "b.go"}, Stratum: "cross-file", Split: "train", Author: "agent"},
		{ID: "q006", Query: "where is a again", Expected: []string{"a.go"}, Stratum: "identifier", Split: "test", Author: "agent"},
	}
}

func TestValidateDraftOK(t *testing.T) {
	dir, _ := writeFixture(t, baseQueries(), nil)
	var out, errw bytes.Buffer
	if code := run(nil, &out, &errw, dir); code != 0 {
		t.Fatalf("run = %d, stderr %s", code, errw.String())
	}
	for _, want := range []string{"OK: 5 queries", "identifier", "behaviour", "rare-term", "cross-file"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("output misses %q: %s", want, out.String())
		}
	}
}

func TestValidateErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func([]Query) []Query
		wantErr string
	}{
		{"duplicate id", func(qs []Query) []Query { qs[1].ID = qs[0].ID; return qs }, "duplicate id"},
		{"duplicate text", func(qs []Query) []Query { qs[1].Query = qs[0].Query; return qs }, "duplicate query text"},
		{"empty expected", func(qs []Query) []Query { qs[0].Expected = nil; return qs }, "expected is empty"},
		{"missing path", func(qs []Query) []Query { qs[0].Expected = []string{"missing.go"}; return qs }, "does not exist"},
		{"bad stratum", func(qs []Query) []Query { qs[0].Stratum = "nope"; return qs }, "unknown stratum"},
		{"bad split", func(qs []Query) []Query { qs[0].Split = "dev"; return qs }, "split must be train or test"},
		{"rule mismatch", func(qs []Query) []Query { qs[0].Split = "test"; return qs }, "does not match sha256"},
		{"bad author", func(qs []Query) []Query { qs[0].Author = "robot"; return qs }, "author must be"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, _ := writeFixture(t, tc.mutate(baseQueries()), nil)
			var out, errw bytes.Buffer
			if code := run(nil, &out, &errw, dir); code == 0 {
				t.Fatalf("run accepted invalid data; stdout %s", out.String())
			}
			if !strings.Contains(errw.String(), tc.wantErr) {
				t.Fatalf("stderr misses %q: %s", tc.wantErr, errw.String())
			}
		})
	}
}

func TestValidateInvalidJSON(t *testing.T) {
	dir, _ := writeFixture(t, baseQueries(), func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, "queries.draft.jsonl"), []byte("{not json}\n"), 0o644)
	})
	var out, errw bytes.Buffer
	if code := run(nil, &out, &errw, dir); code == 0 || !strings.Contains(errw.String(), "invalid JSON") {
		t.Fatalf("run = %d, stderr %s", code, errw.String())
	}
}

func TestValidateFinalRequiresFiftyAndTwoTestPerStratum(t *testing.T) {
	dir, _ := writeFixture(t, baseQueries(), func(dir string) {
		body, err := os.ReadFile(filepath.Join(dir, "queries.draft.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), body, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	var out, errw bytes.Buffer
	if code := run([]string{"-final"}, &out, &errw, dir); code == 0 {
		t.Fatalf("final mode accepted the draft: %s", out.String())
	}
	if !strings.Contains(errw.String(), "final set must have 50 queries") {
		t.Fatalf("stderr misses final count: %s", errw.String())
	}
}

func TestExpectedSplitRule(t *testing.T) {
	if got := expectedSplit("q006"); got != "test" {
		t.Fatalf("q006 split = %q, want test", got)
	}
	if got := expectedSplit("q001"); got != "train" {
		t.Fatalf("q001 split = %q, want train", got)
	}
}
