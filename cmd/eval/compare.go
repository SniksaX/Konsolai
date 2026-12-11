package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"sort"
)

// compareMetric is one paired metric of the comparison.
type compareMetric struct {
	name string
	get  func(QueryResult) float64
}

var compareMetrics = []compareMetric{
	{name: "mrr@10", get: func(r QueryResult) float64 { return r.MRR10 }},
	{name: "hit@5", get: func(r QueryResult) float64 { return boolFloat(r.Hit5) }},
	{name: "recall@5", get: func(r QueryResult) float64 { return r.Recall5 }},
}

// paired is one query present in both reports.
type paired struct {
	id string
	a  QueryResult
	b  QueryResult
}

// loadReport reads one results JSON.
func loadReport(path string) (*Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("eval: read results %s: %w", path, err)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		return nil, fmt.Errorf("eval: decode results %s: %w", path, err)
	}
	return &report, nil
}

// pairReports joins the two reports by query id, preserving the a-report order.
func pairReports(a, b *Report) ([]paired, error) {
	byID := map[string]QueryResult{}
	for _, r := range b.Results {
		byID[r.ID] = r
	}
	out := make([]paired, 0, len(a.Results))
	for _, r := range a.Results {
		other, ok := byID[r.ID]
		if !ok {
			return nil, fmt.Errorf("eval: query %s is missing from the second report", r.ID)
		}
		out = append(out, paired{id: r.ID, a: r, b: other})
	}
	if len(out) != len(b.Results) {
		return nil, fmt.Errorf("eval: the reports cover different query sets (%d vs %d)", len(a.Results), len(b.Results))
	}
	return out, nil
}

// pairedDeltaCI is the deterministic paired bootstrap delta (b - a) and its
// percentile 95% interval, using the same seed and resample count as the
// quality CIs.
func pairedDeltaCI(pairs []paired, metric compareMetric) (delta, low, high float64) {
	if len(pairs) == 0 {
		return 0, 0, 0
	}
	rng := rand.New(rand.NewSource(bootstrapSeed))
	samples := make([]float64, 0, bootstrapRounds)
	var sum float64
	for _, p := range pairs {
		sum += metric.get(p.b) - metric.get(p.a)
	}
	delta = sum / float64(len(pairs))
	for round := 0; round < bootstrapRounds; round++ {
		var sampled float64
		for i := 0; i < len(pairs); i++ {
			p := pairs[rng.Intn(len(pairs))]
			sampled += metric.get(p.b) - metric.get(p.a)
		}
		samples = append(samples, sampled/float64(len(pairs)))
	}
	return delta, percentile(samples, 0.025), percentile(samples, 0.975)
}

// compareMode prints the paired-bootstrap deltas (b - a) of two results files,
// overall and per split, and only the entries whose interval excludes zero.
func compareMode(out io.Writer, aPath, bPath string) error {
	a, err := loadReport(aPath)
	if err != nil {
		return err
	}
	b, err := loadReport(bPath)
	if err != nil {
		return err
	}
	pairs, err := pairReports(a, b)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "compare: a=%s b=%s (delta = b - a)\n", aPath, bPath)
	fmt.Fprintln(out, "paired bootstrap: seed 42, 1000 resamples; showing intervals that exclude 0")
	splits := map[string][]paired{"overall": pairs}
	for _, p := range pairs {
		if p.a.Split == "" || p.a.Split != p.b.Split {
			continue
		}
		splits[p.a.Split] = append(splits[p.a.Split], p)
	}
	groups := make([]string, 0, len(splits))
	for name := range splits {
		groups = append(groups, name)
	}
	sort.Strings(groups)
	fmt.Fprintln(out, "group     metric     n     delta      95% CI")
	for _, group := range groups {
		groupPairs := splits[group]
		for _, metric := range compareMetrics {
			delta, low, high := pairedDeltaCI(groupPairs, metric)
			if low <= 0 && high >= 0 {
				continue
			}
			fmt.Fprintf(out, "%-9s %-9s %4d %+9.4f  [%+0.4f,%+0.4f]\n", group, metric.name, len(groupPairs), delta, low, high)
		}
	}
	return nil
}
