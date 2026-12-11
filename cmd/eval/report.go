package main

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/SniksaX/Konsolai/internal/rag"
)

// tuneInfo records the product tune knobs in the report (no secrets).
func tuneInfo(tune rag.Tune) TuneInfo {
	return TuneInfo{
		Chunk: map[string]int{
			"turn_tokens": tune.Chunk.TurnTokens, "web_tokens": tune.Chunk.WebTokens,
			"web_overlap_tokens": tune.Chunk.WebOverlapTokens, "go_max_decl_lines": tune.Chunk.GoMaxDeclLines,
			"go_split_window_lines": tune.Chunk.GoSplitWindowLines, "go_split_overlap_lines": tune.Chunk.GoSplitOverlapLines,
			"code_window_lines": tune.Chunk.CodeWindowLines, "code_overlap_lines": tune.Chunk.CodeOverlapLines,
		},
		Index: map[string]int{"max_file_kb": tune.Index.MaxFileKB},
		Search: map[string]int{
			"vector_top": tune.Search.VectorTop, "text_top": tune.Search.TextTop, "rrf_k": tune.Search.RRFK,
			"rerank_top": tune.Search.RerankTop, "k": tune.Search.K,
		},
	}
}

// printReport writes the stdout quality table first and the latency line last,
// so two runs can be diffed for quality without timing noise.
func printReport(out io.Writer, report *Report) {
	fmt.Fprintf(out, "mode: %s\nscope: %s\nchunk depth: %d\ntop files: %d\n", report.Mode, report.Scope, report.ChunkDepth, defaultTopFiles)
	fmt.Fprintf(out, "corpus sha256: %s\nqueries sha256: %s\nsplit: %s\n", report.CorpusSHA, report.QueriesSHA, report.SplitRule)
	if report.Embed.URL != "" {
		fmt.Fprintf(out, "embed: %s (%s, health %d) rerank=%t\n", report.Embed.URL, report.Embed.HealthGET, report.Embed.HealthCode, report.Embed.Rerank)
	}
	fmt.Fprintln(out)

	fmt.Fprintln(out, "stratum           n   hit@1   hit@5  hit@10 recall@1 recall@5 recall@10   mrr@10 cand_mean")
	printMetricsRow(out, "overall", report.Aggregates.Overall)
	strata := make([]string, 0, len(report.Aggregates.PerStratum))
	for name := range report.Aggregates.PerStratum {
		strata = append(strata, name)
	}
	sort.Strings(strata)
	for _, name := range strata {
		printMetricsRow(out, name, report.Aggregates.PerStratum[name])
	}
	splits := make([]string, 0, len(report.Aggregates.PerSplit))
	for name := range report.Aggregates.PerSplit {
		splits = append(splits, name)
	}
	sort.Strings(splits)
	for _, name := range splits {
		printMetricsRow(out, name, report.Aggregates.PerSplit[name])
	}
	fmt.Fprintln(out)
	// Product view: the top chunks the model really sees (first 6, collapsed).
	fmt.Fprintln(out, "product view (first 6 ranked chunks -> files)")
	fmt.Fprintln(out, "stratum           n   hit@1   hit@5  hit@10 recall@1 recall@5 recall@10")
	printProductRow(out, "overall", report.Aggregates.ProductOverall)
	for _, name := range strata {
		printProductRow(out, name, report.Aggregates.ProductPerStratum[name])
	}
	for _, name := range splits {
		printProductRow(out, name, report.Aggregates.ProductPerSplit[name])
	}
	fmt.Fprintln(out)
	ciGroups := make([]string, 0, len(report.CIs))
	for name := range report.CIs {
		ciGroups = append(ciGroups, name)
	}
	sort.Strings(ciGroups)
	for _, name := range ciGroups {
		group := report.CIs[name]
		fmt.Fprintf(out, "ci95 %-8s n=%3d mrr@10 [%.3f,%.3f] hit@5 [%.3f,%.3f] recall@5 [%.3f,%.3f]\n",
			name, group.N, group.MRR10.Low, group.MRR10.High,
			group.Hit5.Low, group.Hit5.High, group.Recall5.Low, group.Recall5.High)
	}
	_ = strings.TrimSpace
	// Latency is retrieval only and comes after the quality table.
	fmt.Fprintf(out, "latency: retrieval p50=%.0fms p95=%.0fms; build=%dms\n",
		report.Latency.P50MS, report.Latency.P95MS, report.BuildMS)
}

// printProductRow writes one product-view aggregate line.
func printProductRow(out io.Writer, name string, m ProductMetrics) {
	fmt.Fprintf(out, "%-14s %4d %7.3f %7.3f %7.3f %8.3f %8.3f %9.3f\n",
		name, m.N, m.Hit1, m.Hit5, m.Hit10, m.Recall1, m.Recall5, m.Recall10)
}

// resultName is <date>-<shortcommit>-<mode>.json.
func resultName(mode string) string {
	return timeNow().Format("2006-01-02") + "-" + shortCommit() + "-" + mode + ".json"
}

// printMetricsRow writes one aggregate line with fixed decimals.
func printMetricsRow(out io.Writer, name string, m Metrics) {
	fmt.Fprintf(out, "%-14s %4d %7.3f %7.3f %7.3f %8.3f %8.3f %9.3f %8.3f %9.1f\n",
		name, m.N, m.Hit1, m.Hit5, m.Hit10, m.Recall1, m.Recall5, m.Recall10, m.MRR10, m.CandidateNMean)
}
