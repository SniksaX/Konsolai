// Package main is the K2 eval harness: it measures code retrieval on the frozen
// K1 dataset in eval/ and writes one JSON result per run. It never changes the
// product retriever or the frozen corpus.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	splitRule         = "sha256(id) mod 5 == 0 -> test, else train"
	defaultChunkDepth = 40
	defaultTopFiles   = 10
	// productChunkDepth is the number of ranked chunks the product really shows
	// the model; the product-view metrics collapse these to files.
	productChunkDepth = 6
	smallScopeFiles   = 10
	bootstrapRounds   = 1000
	bootstrapSeed     = 42
)

// Query is one frozen K1 row.
type Query struct {
	ID       string   `json:"id"`
	Query    string   `json:"query"`
	Expected []string `json:"expected"`
	Stratum  string   `json:"stratum"`
	Split    string   `json:"split"`
	Author   string   `json:"author"`
}

// QueryResult is one query's recorded result.
type QueryResult struct {
	ID       string   `json:"id"`
	Stratum  string   `json:"stratum"`
	Split    string   `json:"split"`
	Expected []string `json:"expected"`
	TopFiles []string `json:"top_files"`
	Ranks    []int    `json:"ranks"`
	Hit1     bool     `json:"hit_1"`
	Hit5     bool     `json:"hit_5"`
	Hit10    bool     `json:"hit_10"`
	Recall1  float64  `json:"recall_1"`
	Recall5  float64  `json:"recall_5"`
	Recall10 float64  `json:"recall_10"`
	MRR10    float64  `json:"mrr_10"`
	// Product view: the first 6 ranked chunks collapsed to files, the depth the
	// product really shows the model.
	ProductTopFiles []string `json:"product_top_files"`
	ProductHit1     bool     `json:"product_hit_1"`
	ProductHit5     bool     `json:"product_hit_5"`
	ProductHit10    bool     `json:"product_hit_10"`
	ProductRecall1  float64  `json:"product_recall_1"`
	ProductRecall5  float64  `json:"product_recall_5"`
	ProductRecall10 float64  `json:"product_recall_10"`
	CandidateN      int      `json:"candidate_files"`
	CandidateLT     bool     `json:"candidate_set_lt_k"`
	SmallScope      bool     `json:"small_scope"`
	LatencyMS       int64    `json:"latency_ms"`
}

// Metrics are the aggregate retrieval metrics of one group.
type Metrics struct {
	N              int     `json:"n"`
	Hit1           float64 `json:"hit_1"`
	Hit5           float64 `json:"hit_5"`
	Hit10          float64 `json:"hit_10"`
	Recall1        float64 `json:"recall_1"`
	Recall5        float64 `json:"recall_5"`
	Recall10       float64 `json:"recall_10"`
	MRR10          float64 `json:"mrr_10"`
	CandidateNMean float64 `json:"candidate_files_mean"`
}

// ProductMetrics are the hit/recall metrics of the product view (first 6
// chunks collapsed to files, the depth the model actually receives).
type ProductMetrics struct {
	N        int     `json:"n"`
	Hit1     float64 `json:"hit_1"`
	Hit5     float64 `json:"hit_5"`
	Hit10    float64 `json:"hit_10"`
	Recall1  float64 `json:"recall_1"`
	Recall5  float64 `json:"recall_5"`
	Recall10 float64 `json:"recall_10"`
}

// CI is one bootstrap percentile interval.
type CI struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
}

// CIGroup is the three intervaled metrics of one split.
type CIGroup struct {
	N       int `json:"n"`
	MRR10   CI  `json:"mrr_10"`
	Hit5    CI  `json:"hit_5"`
	Recall5 CI  `json:"recall_5"`
}

// Latency is retrieval-only timing; build time is recorded separately.
type Latency struct {
	P50MS float64 `json:"p50_ms"`
	P95MS float64 `json:"p95_ms"`
}

// EmbedInfo is the embed/rerank configuration (never a secret).
type EmbedInfo struct {
	URL        string `json:"url"`
	Rerank     bool   `json:"rerank"`
	HealthGET  string `json:"health_get"`
	HealthCode int    `json:"health_status"`
	HealthMS   int64  `json:"health_ms"`
}

// TuneInfo records the product tune knobs a run used (no secrets).
type TuneInfo struct {
	Chunk  map[string]int `json:"chunk"`
	Index  map[string]int `json:"index"`
	Search map[string]int `json:"search"`
}

// Aggregates holds the overall, per-stratum and per-split metrics.
type Aggregates struct {
	Overall    Metrics            `json:"overall"`
	PerStratum map[string]Metrics `json:"per_stratum"`
	PerSplit   map[string]Metrics `json:"per_split"`
	// Product view aggregates (first 6 chunks collapsed to files).
	ProductOverall    ProductMetrics            `json:"product_overall"`
	ProductPerStratum map[string]ProductMetrics `json:"product_per_stratum"`
	ProductPerSplit   map[string]ProductMetrics `json:"product_per_split"`
}

// Report is one results JSON file.
type Report struct {
	CorpusSHA   string             `json:"corpus_sha256"`
	QueriesSHA  string             `json:"queries_sha256"`
	SplitRule   string             `json:"split_rule"`
	Mode        string             `json:"mode"`
	Scope       string             `json:"scope"`
	ChunkDepth  int                `json:"chunk_depth"`
	Tune        TuneInfo           `json:"tune"`
	Embed       EmbedInfo          `json:"embed"`
	BuildMS     int64              `json:"build_ms"`
	GoVersion   string             `json:"go_version"`
	ToolVersion string             `json:"tool_version"`
	Results     []QueryResult      `json:"results"`
	Aggregates  Aggregates         `json:"aggregates"`
	CIs         map[string]CIGroup `json:"cis"`
	Latency     Latency            `json:"latency"`
}

// loadQueries reads the frozen JSONL file.
func loadQueries(path string) ([]Query, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("eval: open queries: %w", err)
	}
	defer f.Close()
	var out []Query
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024), 1<<20)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		var q Query
		if err := json.Unmarshal([]byte(text), &q); err != nil {
			return nil, fmt.Errorf("eval: queries line %d: %w", line, err)
		}
		if q.ID == "" || q.Query == "" || len(q.Expected) == 0 || q.Stratum == "" || q.Split == "" {
			return nil, fmt.Errorf("eval: queries line %d: incomplete row", line)
		}
		out = append(out, q)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("eval: read queries: %w", err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("eval: no queries in %s", path)
	}
	return out, nil
}

func fileSHA(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("eval: read %s: %w", path, err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// corpusSHA hashes the sorted corpus tree (relative path and content).
func corpusSHA(root string) (string, error) {
	type entry struct{ path, sha string }
	var entries []entry
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		sha, err := fileSHA(path)
		if err != nil {
			return err
		}
		entries = append(entries, entry{path: filepath.ToSlash(rel), sha: sha})
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("eval: hash corpus: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00%s\n", e.path, e.sha)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// collapseFiles folds ranked chunk sources to unique files by first occurrence
// and cuts the top n.
func collapseFiles(sources []string, n int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, n)
	for _, source := range sources {
		source = filepath.ToSlash(strings.TrimSpace(source))
		if source == "" || seen[source] {
			continue
		}
		seen[source] = true
		out = append(out, source)
		if len(out) >= n {
			break
		}
	}
	return out
}

// rankedFile is one retrieved file after chunk collapse.
type rankedFile struct {
	path  string
	score float64
}

// uniqueFiles folds scored chunks by path: the first (best-ranked) occurrence
// wins, then cuts the top n.
func uniqueFiles(ranked []rankedFile, n int) []rankedFile {
	seen := map[string]bool{}
	out := make([]rankedFile, 0, n)
	for _, hit := range ranked {
		if hit.path == "" || seen[hit.path] {
			continue
		}
		seen[hit.path] = true
		out = append(out, hit)
		if len(out) >= n {
			break
		}
	}
	return out
}

func rankOfExpected(top, expected []string) int {
	for i, path := range top {
		for _, want := range expected {
			if filepath.ToSlash(want) == path {
				return i + 1
			}
		}
	}
	return 0
}

func expectedRecall(top, expected []string) float64 {
	if len(expected) == 0 {
		return 0
	}
	got := 0
	for _, want := range expected {
		for _, path := range top {
			if filepath.ToSlash(want) == path {
				got++
				break
			}
		}
	}
	return float64(got) / float64(len(expected))
}

// productScore is the product-view result of one query.
type productScore struct {
	top      []string
	hit1     bool
	hit5     bool
	hit10    bool
	recall1  float64
	recall5  float64
	recall10 float64
}

// scoreProductView collapses the first productDepth ranked chunks to unique
// files (the product shows the model its top chunks, not 40) and scores it.
func scoreProductView(q Query, chunkPaths []string, topFiles, productDepth int) productScore {
	chunks := chunkPaths
	if len(chunks) > productDepth {
		chunks = chunks[:productDepth]
	}
	top := collapseFiles(chunks, topFiles)
	rank := rankOfExpected(top, q.Expected)
	return productScore{top: top,
		hit1: rank <= 1 && rank > 0, hit5: rank <= 5 && rank > 0, hit10: rank <= 10 && rank > 0,
		recall1:  expectedRecall(top[:minInt(1, len(top))], q.Expected),
		recall5:  expectedRecall(top[:minInt(5, len(top))], q.Expected),
		recall10: expectedRecall(top[:minInt(10, len(top))], q.Expected)}
}

// applyProduct fills the product-view fields of one result.
func applyProduct(res *QueryResult, ps productScore) {
	res.ProductTopFiles = ps.top
	res.ProductHit1, res.ProductHit5, res.ProductHit10 = ps.hit1, ps.hit5, ps.hit10
	res.ProductRecall1, res.ProductRecall5, res.ProductRecall10 = ps.recall1, ps.recall5, ps.recall10
}

// scoreQuery fills one query's metrics and trivial-scope flags. candidates is
// the number of corpus files in the scope of the first expected file.
func scoreQuery(q Query, top []string, candidates, chunkDepth int) QueryResult {
	rank := rankOfExpected(top, q.Expected)
	res := QueryResult{ID: q.ID, Stratum: q.Stratum, Split: q.Split,
		Expected: append([]string(nil), q.Expected...), TopFiles: append([]string(nil), top...),
		CandidateN: candidates, CandidateLT: candidates < chunkDepth, SmallScope: candidates < smallScopeFiles}
	res.Ranks = make([]int, 0, len(q.Expected))
	for _, want := range q.Expected {
		found := 0
		for i, path := range top {
			if path == filepath.ToSlash(want) {
				found = i + 1
				break
			}
		}
		res.Ranks = append(res.Ranks, found)
	}
	if rank > 0 {
		res.Hit1 = rank <= 1
		res.Hit5 = rank <= 5
		res.Hit10 = rank <= 10
		res.MRR10 = 1 / float64(rank)
	}
	res.Recall1 = expectedRecall(top[:minInt(1, len(top))], q.Expected)
	res.Recall5 = expectedRecall(top[:minInt(5, len(top))], q.Expected)
	res.Recall10 = expectedRecall(top[:minInt(10, len(top))], q.Expected)
	return res
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func metricsOf(results []QueryResult) Metrics {
	var m Metrics
	if len(results) == 0 {
		return m
	}
	m.N = len(results)
	var candidateSum int
	for _, r := range results {
		if r.Hit1 {
			m.Hit1++
		}
		if r.Hit5 {
			m.Hit5++
		}
		if r.Hit10 {
			m.Hit10++
		}
		m.Recall1 += r.Recall1
		m.Recall5 += r.Recall5
		m.Recall10 += r.Recall10
		m.MRR10 += r.MRR10
		candidateSum += r.CandidateN
	}
	n := float64(m.N)
	m.Hit1 /= n
	m.Hit5 /= n
	m.Hit10 /= n
	m.Recall1 /= n
	m.Recall5 /= n
	m.Recall10 /= n
	m.MRR10 /= n
	m.CandidateNMean = float64(candidateSum) / n
	return m
}

// productMetricsOf aggregates the product-view fields.
func productMetricsOf(results []QueryResult) ProductMetrics {
	var m ProductMetrics
	if len(results) == 0 {
		return m
	}
	m.N = len(results)
	n := float64(m.N)
	for _, r := range results {
		if r.ProductHit1 {
			m.Hit1++
		}
		if r.ProductHit5 {
			m.Hit5++
		}
		if r.ProductHit10 {
			m.Hit10++
		}
		m.Recall1 += r.ProductRecall1
		m.Recall5 += r.ProductRecall5
		m.Recall10 += r.ProductRecall10
	}
	m.Hit1 /= n
	m.Hit5 /= n
	m.Hit10 /= n
	m.Recall1 /= n
	m.Recall5 /= n
	m.Recall10 /= n
	return m
}

func aggregate(results []QueryResult) Aggregates {
	out := Aggregates{Overall: metricsOf(results), PerStratum: map[string]Metrics{}, PerSplit: map[string]Metrics{},
		ProductOverall: productMetricsOf(results), ProductPerStratum: map[string]ProductMetrics{}, ProductPerSplit: map[string]ProductMetrics{}}
	byStratum := map[string][]QueryResult{}
	bySplit := map[string][]QueryResult{}
	for _, r := range results {
		byStratum[r.Stratum] = append(byStratum[r.Stratum], r)
		bySplit[r.Split] = append(bySplit[r.Split], r)
	}
	for name, group := range byStratum {
		out.PerStratum[name] = metricsOf(group)
		out.ProductPerStratum[name] = productMetricsOf(group)
	}
	for name, group := range bySplit {
		out.PerSplit[name] = metricsOf(group)
		out.ProductPerSplit[name] = productMetricsOf(group)
	}
	return out
}

// percentile returns the p-quantile (0..1) of a sorted copy.
func percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	if len(cp) == 1 {
		return cp[0]
	}
	pos := p * float64(len(cp)-1)
	lo, hi := int(math.Floor(pos)), int(math.Ceil(pos))
	if lo == hi {
		return cp[lo]
	}
	frac := pos - float64(lo)
	return cp[lo]*(1-frac) + cp[hi]*frac
}

// bootstrapCI computes the deterministic percentile 95 CI of one metric.
func bootstrapCI(results []QueryResult, metric func(QueryResult) float64) CI {
	if len(results) == 0 {
		return CI{}
	}
	rng := rand.New(rand.NewSource(bootstrapSeed))
	samples := make([]float64, 0, bootstrapRounds)
	for round := 0; round < bootstrapRounds; round++ {
		var sum float64
		for i := 0; i < len(results); i++ {
			sum += metric(results[rng.Intn(len(results))])
		}
		samples = append(samples, sum/float64(len(results)))
	}
	return CI{Low: percentile(samples, 0.025), High: percentile(samples, 0.975)}
}

func deterministicResults(results []QueryResult) []QueryResult {
	out := append([]QueryResult(nil), results...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func computeCIs(results []QueryResult) map[string]CIGroup {
	results = deterministicResults(results)
	out := map[string]CIGroup{
		"overall": {N: len(results),
			MRR10:   bootstrapCI(results, func(r QueryResult) float64 { return r.MRR10 }),
			Hit5:    bootstrapCI(results, func(r QueryResult) float64 { return boolFloat(r.Hit5) }),
			Recall5: bootstrapCI(results, func(r QueryResult) float64 { return r.Recall5 })},
	}
	bySplit := map[string][]QueryResult{}
	for _, r := range results {
		bySplit[r.Split] = append(bySplit[r.Split], r)
	}
	for split, group := range bySplit {
		out[split] = CIGroup{N: len(group),
			MRR10:   bootstrapCI(group, func(r QueryResult) float64 { return r.MRR10 }),
			Hit5:    bootstrapCI(group, func(r QueryResult) float64 { return boolFloat(r.Hit5) }),
			Recall5: bootstrapCI(group, func(r QueryResult) float64 { return r.Recall5 })}
	}
	return out
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func percentileLatency(results []QueryResult) Latency {
	values := make([]float64, 0, len(results))
	for _, r := range results {
		values = append(values, float64(r.LatencyMS))
	}
	return Latency{P50MS: percentile(values, 0.50), P95MS: percentile(values, 0.95)}
}

func writeReport(dir string, report *Report) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("eval: create results dir: %w", err)
	}
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", fmt.Errorf("eval: marshal report: %w", err)
	}
	raw = append(raw, '\n')
	path := filepath.Join(dir, resultName(report.Mode))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return "", fmt.Errorf("eval: write report: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", fmt.Errorf("eval: publish report: %w", err)
	}
	return path, nil
}
