package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCollapseFiles(t *testing.T) {
	tests := []struct {
		name    string
		sources []string
		n       int
		want    []string
	}{
		{name: "unique first occurrence", sources: []string{"b.go", "a.go", "b.go", "c.go", "a.go"}, n: 10, want: []string{"b.go", "a.go", "c.go"}},
		{name: "cut top", sources: []string{"a", "b", "c", "d"}, n: 2, want: []string{"a", "b"}},
		{name: "empty and blank skipped", sources: []string{"", " ", "a"}, n: 5, want: []string{"a"}},
		{name: "empty", sources: nil, n: 5, want: []string{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := collapseFiles(tc.sources, tc.n)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("collapse %v", got)
			}
		})
	}
}

func TestScoreQueryMultiExpected(t *testing.T) {
	tests := []struct {
		name       string
		q          Query
		top        []string
		candidates int
		wantRank   []int
		wantHit5   bool
		wantRec5   float64
		wantMRR    float64
		wantSmall  bool
	}{
		{name: "both expected hit", q: Query{ID: "q1", Expected: []string{"a.go", "b.go"}}, top: []string{"x.go", "a.go", "b.go"}, candidates: 50,
			wantRank: []int{2, 3}, wantHit5: true, wantRec5: 1, wantMRR: 0.5},
		{name: "one expected hit", q: Query{ID: "q1", Expected: []string{"a.go", "b.go"}}, top: []string{"a.go", "x.go"}, candidates: 50,
			wantRank: []int{1, 0}, wantHit5: true, wantRec5: 0.5, wantMRR: 1},
		{name: "none hit", q: Query{ID: "q1", Expected: []string{"a.go"}}, top: []string{"x.go", "y.go"}, candidates: 2,
			wantRank: []int{0}, wantHit5: false, wantRec5: 0, wantMRR: 0, wantSmall: true},
		{name: "rank above five", q: Query{ID: "q1", Expected: []string{"a.go"}}, top: []string{"1", "2", "3", "4", "5", "a.go"}, candidates: 50,
			wantRank: []int{6}, wantHit5: false, wantRec5: 0, wantMRR: 1.0 / 6.0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := scoreQuery(tc.q, tc.top, tc.candidates, 40)
			if !reflect.DeepEqual(res.Ranks, tc.wantRank) || res.Hit5 != tc.wantHit5 ||
				!closeFloat(res.Recall5, tc.wantRec5) || !closeFloat(res.MRR10, tc.wantMRR) || res.SmallScope != tc.wantSmall {
				t.Fatalf("score %+v", res)
			}
			if res.CandidateLT != (tc.candidates < 40) {
				t.Fatalf("candidate flag %+v", res)
			}
		})
	}
}

func TestBootstrapDeterminism(t *testing.T) {
	results := make([]QueryResult, 0, 10)
	for i := 0; i < 10; i++ {
		results = append(results, QueryResult{ID: "q" + string(rune('a'+i)), MRR10: float64(i) / 10, Recall5: float64(i%3) / 2, Hit5: i%2 == 0})
	}
	a := computeCIs(results)
	b := computeCIs(results)
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("bootstrap not deterministic:\n%+v\n%+v", a, b)
	}
	if a["overall"].N != 10 || a["overall"].MRR10.Low > a["overall"].MRR10.High {
		t.Fatalf("ci %+v", a["overall"])
	}
}

func TestLexicalTieBreakByPath(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"prometheus/b.go", "prometheus/a.go"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("package prometheus\n\nfunc NewRegistry() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := corpusFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	var chunks []lexChunk
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		chunks = append(chunks, lexChunk{path: rel, tokens: tokenize(string(raw))})
	}
	got := newBM25(chunks).rank("NewRegistry", 10)
	if len(got) != 2 || got[0] != "prometheus/a.go" {
		t.Fatalf("tie order %v, want a.go first", got)
	}
}

func TestReportJSONRoundTrip(t *testing.T) {
	report := &Report{CorpusSHA: "c", QueriesSHA: "q", SplitRule: splitRule, Mode: "lexical",
		Scope: "code", ChunkDepth: 40, BuildMS: 7, GoVersion: "go", ToolVersion: "v",
		Results:    []QueryResult{{ID: "q1", TopFiles: []string{"a.go"}, Ranks: []int{1}, Hit1: true}},
		Aggregates: aggregate([]QueryResult{{ID: "q1", Hit1: true, MRR10: 1}}),
		CIs:        computeCIs([]QueryResult{{ID: "q1", Hit1: true, MRR10: 1}}),
		Latency:    Latency{P50MS: 1, P95MS: 2}}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var back Report
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.Results, back.Results) || back.Aggregates.Overall.N != 1 || back.Latency.P95MS != 2 {
		t.Fatalf("round trip %+v", back)
	}
}

// TestLexicalTinyCorpusRun runs the whole lexical mode on a tiny fixture
// corpus and checks the deterministic quality fields.
func TestLexicalTinyCorpusRun(t *testing.T) {
	root := t.TempDir()
	corpus := filepath.Join(root, "corpus")
	writeFixture(t, filepath.Join(corpus, "prometheus", "registry.go"), "package prometheus\n\n// NewRegistry builds a registry.\nfunc NewRegistry() {}\n")
	writeFixture(t, filepath.Join(corpus, "prometheus", "metric.go"), "package prometheus\n\n// NewCounter builds a counter.\nfunc NewCounter() {}\n")
	writeFixture(t, filepath.Join(corpus, "prometheus", "push", "push.go"), "package push\n\n// Push sends metrics.\nfunc Push() {}\n")
	queries := filepath.Join(root, "queries.jsonl")
	q := `{"id":"q001","query":"Where is NewRegistry defined?","expected":["prometheus/registry.go"],"stratum":"identifier","split":"train","author":"agent"}` + "\n" +
		`{"id":"q002","query":"How does push send metrics?","expected":["prometheus/push/push.go"],"stratum":"behaviour","split":"test","author":"agent"}` + "\n"
	if err := os.WriteFile(queries, []byte(q), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := options{mode: "lexical", corpus: corpus, queries: queries, depth: 40, topFiles: 10}
	report, err := lexicalMode(opts)
	if err != nil {
		t.Fatal(err)
	}
	if report.Aggregates.Overall.N != 2 || len(report.Results) != 2 {
		t.Fatalf("report %+v", report.Aggregates)
	}
	if !report.Results[0].Hit1 || report.Results[0].TopFiles[0] != "prometheus/registry.go" {
		t.Fatalf("q001 %+v", report.Results[0])
	}
	if report.Results[1].SmallScope != true { // push scope has one file
		t.Fatalf("q002 scope flag %+v", report.Results[1])
	}
	if report.Mode != "baseline-lexical-eval-only" || report.ChunkDepth != 40 || report.Scope != "code" {
		t.Fatalf("report header %+v", report)
	}
	// A second run has the same quality (latency excluded).
	second, err := lexicalMode(opts)
	if err != nil {
		t.Fatal(err)
	}
	for i := range report.Results {
		if report.Results[i].Hit1 != second.Results[i].Hit1 || !reflect.DeepEqual(report.Results[i].TopFiles, second.Results[i].TopFiles) {
			t.Fatalf("quality not deterministic at %d", i)
		}
	}
	if !reflect.DeepEqual(report.CIs, second.CIs) || !reflect.DeepEqual(report.Aggregates, second.Aggregates) {
		t.Fatal("aggregates or CIs not deterministic")
	}
}

func TestTestDatabaseConfig(t *testing.T) {
	tests := []struct {
		name    string
		dsn     string
		wantErr string
	}{
		{name: "test database", dsn: "postgres://postgres:ktest@localhost:55433/konsolai_test?sslmode=disable"},
		{name: "missing database", dsn: "postgres://postgres:ktest@localhost:55433/", wantErr: "refusing database"},
		{name: "product database", dsn: "postgres://postgres:ktest@localhost:55433/konsolai", wantErr: "refusing database"},
		{name: "bad url", dsn: "://not-a-url", wantErr: "parse test database URL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := testDatabaseConfig(tc.dsn)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ConnConfig.Database != "konsolai_test" {
				t.Fatalf("database %q", cfg.ConnConfig.Database)
			}
		})
	}
}

func TestResultName(t *testing.T) {
	oldNow, oldCommit := timeNow, shortCommit
	timeNow = func() time.Time { return time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC) }
	shortCommit = func() string { return "abc1234" }
	defer func() { timeNow, shortCommit = oldNow, oldCommit }()
	if got := resultName("lexical"); got != "2026-12-11-abc1234-lexical.json" {
		t.Fatalf("result name %q", got)
	}
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func closeFloat(a, b float64) bool {
	diff := a - b
	return diff > -1e-9 && diff < 1e-9
}
