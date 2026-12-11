package main

import (
	"fmt"
	"io"
	"sort"
)

// renderMode writes the markdown tables of one results file for docs/eval.md.
// It only formats an existing report; it never runs a retrieval mode.
func renderMode(out io.Writer, path string) error {
	report, err := loadReport(path)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "### `%s` (%s)\n\n", report.Mode, report.Scope)
	fmt.Fprintf(out, "- corpus sha256: `%s`\n- queries sha256: `%s`\n- chunk depth: %d, top files: %d, build: %d ms\n",
		report.CorpusSHA, report.QueriesSHA, report.ChunkDepth, defaultTopFiles, report.BuildMS)
	fmt.Fprintf(out, "- go: `%s`, tool: `%s`\n\n", report.GoVersion, report.ToolVersion)
	fmt.Fprintln(out, "| stratum | n | hit@1 | hit@5 | hit@10 | recall@1 | recall@5 | recall@10 | mrr@10 |")
	fmt.Fprintln(out, "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
	writeRenderRow(out, "overall", report.Aggregates.Overall)
	strata := sortedMetricKeys(report.Aggregates.PerStratum)
	for _, name := range strata {
		writeRenderRow(out, name, report.Aggregates.PerStratum[name])
	}
	splits := sortedMetricKeys(report.Aggregates.PerSplit)
	for _, name := range splits {
		writeRenderRow(out, name, report.Aggregates.PerSplit[name])
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, "**Product view (first 6 ranked chunks to files)**")
	fmt.Fprintln(out)
	fmt.Fprintln(out, "| stratum | n | hit@1 | hit@5 | hit@10 | recall@1 | recall@5 | recall@10 |")
	fmt.Fprintln(out, "| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
	writeRenderProductRow(out, "overall", report.Aggregates.ProductOverall)
	productStrata := make([]string, 0, len(report.Aggregates.ProductPerStratum))
	for name := range report.Aggregates.ProductPerStratum {
		productStrata = append(productStrata, name)
	}
	sort.Strings(productStrata)
	for _, name := range productStrata {
		writeRenderProductRow(out, name, report.Aggregates.ProductPerStratum[name])
	}
	fmt.Fprintf(out, "\n- retrieval latency: p50 %.0f ms, p95 %.0f ms\n", report.Latency.P50MS, report.Latency.P95MS)
	return nil
}

func writeRenderRow(out io.Writer, name string, m Metrics) {
	fmt.Fprintf(out, "| %s | %d | %.3f | %.3f | %.3f | %.3f | %.3f | %.3f | %.3f |\n",
		name, m.N, m.Hit1, m.Hit5, m.Hit10, m.Recall1, m.Recall5, m.Recall10, m.MRR10)
}

func writeRenderProductRow(out io.Writer, name string, m ProductMetrics) {
	fmt.Fprintf(out, "| %s | %d | %.3f | %.3f | %.3f | %.3f | %.3f | %.3f |\n",
		name, m.N, m.Hit1, m.Hit5, m.Hit10, m.Recall1, m.Recall5, m.Recall10)
}

func sortedMetricKeys(m map[string]Metrics) []string {
	keys := make([]string, 0, len(m))
	for name := range m {
		keys = append(keys, name)
	}
	sort.Strings(keys)
	return keys
}
