package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"sort"
)

// Baseline is the committed eval gate: the CI-deterministic metrics a PR must
// not drop beyond the threshold. All floats are rounded to 4 decimals.
type Baseline struct {
	Mode       string `json:"mode"`
	CorpusSHA  string `json:"corpus_sha256"`
	QueriesSHA string `json:"queries_sha256"`
	GoVersion  string `json:"go_version"`
	ChunkDepth int    `json:"chunk_depth"`
	TopFiles   int    `json:"top_files"`

	Overall    Metrics            `json:"overall"`
	PerStratum map[string]Metrics `json:"per_stratum"`
	// Product view (first 6 chunks collapsed to files).
	ProductOverall    ProductMetrics            `json:"product_overall"`
	ProductPerStratum map[string]ProductMetrics `json:"product_per_stratum"`
}

// baselineThreshold is the allowed absolute drop of an overall gated metric;
// a drop greater than this fails the gate. Latency is never gated.
const baselineThreshold = 0.02

// round4 rounds to four decimals, the baseline comparison precision.
func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// buildBaseline projects a results report into the committed baseline shape.
func buildBaseline(report *Report) *Baseline {
	if report == nil {
		return nil
	}
	overall := report.Aggregates.Overall
	overall.Hit1, overall.Hit5, overall.Hit10 = round4(overall.Hit1), round4(overall.Hit5), round4(overall.Hit10)
	overall.Recall1, overall.Recall5, overall.Recall10 = round4(overall.Recall1), round4(overall.Recall5), round4(overall.Recall10)
	overall.MRR10 = round4(overall.MRR10)
	overall.CandidateNMean = round4(overall.CandidateNMean)
	strata := map[string]Metrics{}
	for name, m := range report.Aggregates.PerStratum {
		m.Hit1, m.Hit5, m.Hit10 = round4(m.Hit1), round4(m.Hit5), round4(m.Hit10)
		m.Recall1, m.Recall5, m.Recall10 = round4(m.Recall1), round4(m.Recall5), round4(m.Recall10)
		m.MRR10 = round4(m.MRR10)
		m.CandidateNMean = round4(m.CandidateNMean)
		strata[name] = m
	}
	product := report.Aggregates.ProductOverall
	product.Hit1, product.Hit5, product.Hit10 = round4(product.Hit1), round4(product.Hit5), round4(product.Hit10)
	product.Recall1, product.Recall5, product.Recall10 = round4(product.Recall1), round4(product.Recall5), round4(product.Recall10)
	productStrata := map[string]ProductMetrics{}
	for name, m := range report.Aggregates.ProductPerStratum {
		m.Hit1, m.Hit5, m.Hit10 = round4(m.Hit1), round4(m.Hit5), round4(m.Hit10)
		m.Recall1, m.Recall5, m.Recall10 = round4(m.Recall1), round4(m.Recall5), round4(m.Recall10)
		productStrata[name] = m
	}
	return &Baseline{Mode: report.Mode, CorpusSHA: report.CorpusSHA, QueriesSHA: report.QueriesSHA,
		GoVersion: report.GoVersion, ChunkDepth: report.ChunkDepth, TopFiles: defaultTopFiles,
		Overall: overall, PerStratum: strata, ProductOverall: product, ProductPerStratum: productStrata}
}

// writeBaseline writes one baseline JSON file.
func writeBaseline(path string, baseline *Baseline) error {
	raw, err := json.MarshalIndent(baseline, "", "  ")
	if err != nil {
		return fmt.Errorf("eval: marshal baseline: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return fmt.Errorf("eval: write baseline: %w", err)
	}
	return nil
}

// loadBaseline reads one committed baseline.
func loadBaseline(path string) (*Baseline, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("eval: read baseline: %w", err)
	}
	var baseline Baseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		return nil, fmt.Errorf("eval: decode baseline: %w", err)
	}
	if baseline.Mode == "" || baseline.CorpusSHA == "" || baseline.QueriesSHA == "" {
		return nil, fmt.Errorf("eval: baseline %s is incomplete", path)
	}
	return &baseline, nil
}

// gateMetrics are the three overall metrics the gate protects.
type gateMetric struct {
	name string
	get  func(Metrics) float64
}

var gateMetrics = []gateMetric{
	{name: "mrr@10", get: func(m Metrics) float64 { return m.MRR10 }},
	{name: "hit@5", get: func(m Metrics) float64 { return m.Hit5 }},
	{name: "recall@5", get: func(m Metrics) float64 { return m.Recall5 }},
}

// checkBaseline compares a fresh report against the committed baseline and
// prints the diff table. A dataset hash change or an overall gated-metric drop
// greater than baselineThreshold fails.
func checkBaseline(out io.Writer, baseline *Baseline, report *Report) (bool, error) {
	if baseline == nil || report == nil {
		return false, fmt.Errorf("eval: nil baseline or report")
	}
	failed := false
	if baseline.CorpusSHA != report.CorpusSHA {
		fmt.Fprintf(out, "GATE FAIL corpus sha256 changed: baseline %s current %s\n", baseline.CorpusSHA, report.CorpusSHA)
		failed = true
	}
	if baseline.QueriesSHA != report.QueriesSHA {
		fmt.Fprintf(out, "GATE FAIL queries sha256 changed: baseline %s current %s\n", baseline.QueriesSHA, report.QueriesSHA)
		failed = true
	}
	fmt.Fprintln(out, "gate metric      baseline  current    delta  status")
	for _, metric := range gateMetrics {
		base := round4(metric.get(baseline.Overall))
		cur := round4(metric.get(report.Aggregates.Overall))
		delta := round4(cur - base)
		status := "ok"
		if round4(base-cur) > baselineThreshold {
			status = "FAIL"
			failed = true
		}
		fmt.Fprintf(out, "%-14s %9.4f %8.4f %+8.4f  %s\n", metric.name, base, cur, delta, status)
	}
	if failed {
		return false, nil
	}
	fmt.Fprintf(out, "gate passed (threshold %.2f abs drop, latency not gated)\n", baselineThreshold)
	return true, nil
}

// printBaselineDiff prints the current-vs-baseline per-stratum table for the
// overall metrics (documentation; not gated).
func printBaselineDiff(out io.Writer, baseline *Baseline, report *Report) {
	names := make([]string, 0, len(baseline.PerStratum))
	for name := range baseline.PerStratum {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		return
	}
	fmt.Fprintln(out, "per-stratum mrr@10 (current vs baseline)")
	for _, name := range names {
		base := baseline.PerStratum[name]
		cur := report.Aggregates.PerStratum[name]
		fmt.Fprintf(out, "  %-12s %8.4f -> %8.4f\n", name, round4(base.MRR10), round4(cur.MRR10))
	}
}
