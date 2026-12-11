package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/SniksaX/Konsolai/internal/embed"
)

// TestProductViewMetric pins the product view: only the first 6 ranked chunks
// are shown to the model, so an expected file that appears first at chunk 7 is
// missed by the product view but present in the deep top 10.
func TestProductViewMetric(t *testing.T) {
	q := Query{ID: "q1", Expected: []string{"wanted.go"}}
	chunkPaths := []string{"a.go", "b.go", "c.go", "d.go", "e.go", "f.go", "wanted.go"}
	deep := scoreQuery(q, collapseFiles(chunkPaths, 10), 50, 40)
	if !deep.Hit10 {
		t.Fatalf("the deep top 10 should hit: %+v", deep)
	}
	product := scoreProductView(q, chunkPaths, 10, productChunkDepth)
	if product.hit10 || product.recall10 != 0 {
		t.Fatalf("the product view must not see chunk 7: %+v", product)
	}
	// A file in the first 6 chunks is seen by both.
	chunkPaths[0] = "wanted.go"
	if product := scoreProductView(q, chunkPaths, 10, productChunkDepth); !product.hit1 || product.recall1 != 1 {
		t.Fatalf("product view missed chunk 1: %+v", product)
	}
}

// TestHashEmbedderDeterministic proves the local embedder depends only on the
// text: same inputs give byte-identical vectors, and the response is 1024-dim.
func TestHashEmbedderDeterministic(t *testing.T) {
	if got := len(hashEmbedding("any text")); got != hashEmbeddingDim {
		t.Fatalf("dimension %d", got)
	}
	a := hashEmbedding("Where is NewPedanticRegistry defined?")
	b := hashEmbedding("Where is NewPedanticRegistry defined?")
	c := hashEmbedding("a different input")
	if !reflect.DeepEqual(a, b) {
		t.Fatal("hash embedding is not deterministic")
	}
	if reflect.DeepEqual(a, c) {
		t.Fatal("different inputs produced the same vector")
	}
	server := startHashEmbedder()
	defer server.Close()
	client := embed.New(server.url, "")
	first, err := client.Embed(context.Background(), []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Embed(context.Background(), []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) || len(first[0]) != hashEmbeddingDim {
		t.Fatalf("embedder response not deterministic: %v", first)
	}
}

// fixtureReport builds a minimal results report for gate/baseline tests.
func fixtureReport(mrr, hit5, recall5 float64) *Report {
	r := QueryResult{ID: "q1", Stratum: "identifier", Split: "train", MRR10: mrr, Recall5: recall5, Hit5: hit5 > 0}
	report := &Report{Mode: "ci", CorpusSHA: "corpus", QueriesSHA: "queries", ChunkDepth: 40,
		Results: []QueryResult{r}}
	report.Aggregates = aggregate(report.Results)
	return report
}

func fixtureBaseline(report *Report) *Baseline {
	b := buildBaseline(report)
	b.CorpusSHA = "corpus"
	b.QueriesSHA = "queries"
	return b
}

// TestBaselineThresholdBoundary pins the 0.02 bound: exactly 0.02 drop passes,
// a larger drop fails, and a dataset hash change always fails.
func TestBaselineThresholdBoundary(t *testing.T) {
	base := &Baseline{Mode: "ci", CorpusSHA: "corpus", QueriesSHA: "queries",
		Overall: Metrics{MRR10: 0.80, Hit5: 0.80, Recall5: 0.80}}
	report := func(mrr, hit5, recall5 float64) *Report {
		return &Report{Mode: "ci", CorpusSHA: "corpus", QueriesSHA: "queries",
			Aggregates: Aggregates{Overall: Metrics{MRR10: mrr, Hit5: hit5, Recall5: recall5}}}
	}
	tests := []struct {
		name   string
		mutate func(*Report)
		wantOK bool
	}{
		{name: "same metrics", mutate: func(*Report) {}, wantOK: true},
		{name: "exact threshold drop", mutate: func(*Report) {}, wantOK: true},
		{name: "beyond threshold mrr drop", mutate: func(r *Report) { r.Aggregates.Overall.MRR10 = 0.7799 }, wantOK: false},
		{name: "beyond threshold hit drop", mutate: func(r *Report) { r.Aggregates.Overall.Hit5 = 0.7799 }, wantOK: false},
		{name: "beyond threshold recall drop", mutate: func(r *Report) { r.Aggregates.Overall.Recall5 = 0.7799 }, wantOK: false},
		{name: "dataset hash changed", mutate: func(r *Report) { r.QueriesSHA = "other" }, wantOK: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			current := report(0.80, 0.80, 0.80)
			if tc.name == "exact threshold drop" {
				current.Aggregates.Overall = Metrics{MRR10: 0.78, Hit5: 0.78, Recall5: 0.78}
			}
			tc.mutate(current)
			var out bytes.Buffer
			ok, err := checkBaseline(&out, base, current)
			if err != nil {
				t.Fatal(err)
			}
			if ok != tc.wantOK {
				t.Fatalf("gate ok=%v want %v:\n%s", ok, tc.wantOK, out.String())
			}
		})
	}
}

// TestBaselineHashMismatchMessage proves the gate names the dataset hash rule.
func TestBaselineHashMismatchMessage(t *testing.T) {
	base := fixtureBaseline(fixtureReport(0.8, 1, 0.8))
	current := fixtureReport(0.8, 1, 0.8)
	current.CorpusSHA = "changed"
	var out bytes.Buffer
	if ok, _ := checkBaseline(&out, base, current); ok {
		t.Fatal("a corpus hash change must fail")
	}
	if !strings.Contains(out.String(), "corpus sha256 changed") {
		t.Fatalf("gate output %q", out.String())
	}
}

// TestPairedBootstrapDeterministic proves the paired delta intervals are
// deterministic for the same inputs and detect a clear shift.
func TestPairedBootstrapDeterministic(t *testing.T) {
	pairs := make([]paired, 0, 12)
	for i := 0; i < 12; i++ {
		a := QueryResult{ID: string(rune('a' + i)), MRR10: 0.2, Recall5: 0.1, Hit5: false}
		b := QueryResult{ID: a.ID, MRR10: 0.9, Recall5: 0.9, Hit5: true}
		pairs = append(pairs, paired{id: a.ID, a: a, b: b})
	}
	metric := compareMetrics[0]
	d1, l1, h1 := pairedDeltaCI(pairs, metric)
	d2, l2, h2 := pairedDeltaCI(pairs, metric)
	if d1 != d2 || l1 != l2 || h1 != h2 {
		t.Fatal("paired bootstrap is not deterministic")
	}
	if !(l1 > 0 && h1 > 0) {
		t.Fatalf("a clear shift should exclude zero: delta %.3f [%.3f,%.3f]", d1, l1, h1)
	}
}

// TestRenderContainsMarkdownTables pins the renderer to an existing report.
func TestRenderContainsMarkdownTables(t *testing.T) {
	report := fixtureReport(0.8, 1, 0.8)
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/results.json"
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := renderMode(&out, path); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"| stratum |", "**Product view", "### `ci`"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("render misses %q:\n%s", want, out.String())
		}
	}
}
