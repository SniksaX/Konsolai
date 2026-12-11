package main

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/rag"
)

// lexicalMode is the deterministic no-DB baseline (labelled
// "baseline-lexical-eval-only" in the report). It uses the product chunker with
// the builtin tune, BM25 over lower-case tokens and the same chunk-depth
// collapse as the default mode.
func lexicalMode(opts options) (*Report, error) {
	start := time.Now()
	queries, err := loadQueries(opts.queries)
	if err != nil {
		return nil, err
	}
	corpusSHA, err := corpusSHA(opts.corpus)
	if err != nil {
		return nil, err
	}
	queriesSHA, err := fileSHA(opts.queries)
	if err != nil {
		return nil, err
	}
	tune := rag.TuneFrom(config.Builtin())
	files, err := corpusFiles(opts.corpus)
	if err != nil {
		return nil, err
	}
	var chunks []lexChunk
	for _, rel := range files {
		raw, err := os.ReadFile(filepath.Join(opts.corpus, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("eval: read corpus file %s: %w", rel, err)
		}
		if !looksText(raw) {
			continue
		}
		for _, c := range rag.ChunkFileTune(rel, string(raw), tune) {
			chunks = append(chunks, lexChunk{path: c.Path, tokens: tokenize(c.Content)})
		}
	}
	buildMS := time.Since(start).Milliseconds()
	index := newBM25(chunks)
	candidateCounts := map[string]int{}
	for _, q := range queries {
		scope := scopeOf(q.Expected[0])
		if _, ok := candidateCounts[scope]; !ok {
			candidateCounts[scope] = filesUnder(files, scope)
		}
	}

	results := make([]QueryResult, 0, len(queries))
	for _, q := range queries {
		t0 := time.Now()
		ranked := index.rank(q.Query, opts.depth)
		top := collapseFiles(ranked, opts.topFiles)
		candidates := candidateCounts[scopeOf(q.Expected[0])]
		latency := time.Since(t0).Milliseconds()
		res := scoreQuery(q, top, candidates, opts.depth)
		applyProduct(&res, scoreProductView(q, ranked, opts.topFiles, productChunkDepth))
		res.LatencyMS = latency
		results = append(results, res)
	}
	results = deterministicResults(results)
	report := &Report{
		CorpusSHA: corpusSHA, QueriesSHA: queriesSHA, SplitRule: splitRule,
		Mode: "baseline-lexical-eval-only", Scope: "code", ChunkDepth: opts.depth,
		Tune: tuneInfo(tune), BuildMS: buildMS,
		GoVersion: goVersion(), ToolVersion: toolVersion(),
		Results: results, Aggregates: aggregate(results), CIs: computeCIs(results),
		Latency: percentileLatency(results),
	}
	return report, nil
}

// lexChunk is one chunk in the lexical baseline.
type lexChunk struct {
	path   string
	tokens []string
}

// corpusFiles lists the corpus files deterministically, skipping .git.
func corpusFiles(root string) ([]string, error) {
	var files []string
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
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("eval: list corpus: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// looksText rejects binary files cheaply, matching the product indexer's rule.
func looksText(raw []byte) bool {
	if len(raw) == 0 {
		return true
	}
	window := raw
	if len(window) > 512 {
		window = window[:512]
	}
	return !bytes.ContainsRune(window, 0)
}

// tokenize lower-cases text and splits it on every non letter/digit rune.
func tokenize(text string) []string {
	out := make([]string, 0, 64)
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		out = append(out, strings.ToLower(b.String()))
		b.Reset()
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return out
}

// scopeOf is the candidate scope of one expected path: its directory, like the
// K1 validator's scopeFiles.
func scopeOf(expected string) string {
	scope := filepath.Dir(filepath.Clean(filepath.FromSlash(expected)))
	if scope == "." {
		return ""
	}
	return filepath.ToSlash(scope)
}

// filesUnder counts the corpus files under one scope directory (recursive),
// matching the K1 validator's scopeFiles walk.
func filesUnder(files []string, scope string) int {
	if scope == "" {
		return len(files)
	}
	prefix := scope + "/"
	count := 0
	for _, rel := range files {
		if strings.HasPrefix(rel, prefix) {
			count++
		}
	}
	return count
}

// bm25 is a deterministic BM25 index over chunks.
type bm25 struct {
	paths  []string
	docs   []bm25Doc
	df     map[string]int
	avgLen float64
}

type bm25Doc struct {
	tf     map[string]int
	length int
}

func newBM25(chunks []lexChunk) *bm25 {
	b := &bm25{df: map[string]int{}}
	var totalLen int
	for _, c := range chunks {
		tf := map[string]int{}
		for _, tok := range c.tokens {
			tf[tok]++
		}
		b.paths = append(b.paths, c.path)
		b.docs = append(b.docs, bm25Doc{tf: tf, length: len(c.tokens)})
		totalLen += len(c.tokens)
		for tok := range tf {
			b.df[tok]++
		}
	}
	if len(chunks) > 0 {
		b.avgLen = float64(totalLen) / float64(len(chunks))
	}
	return b
}

// rank scores every chunk and returns the chunk source paths ordered by score
// desc, then path asc, cut at depth. Ties are deterministic.
func (b *bm25) rank(query string, depth int) []string {
	terms := tokenize(query)
	if len(b.docs) == 0 || len(terms) == 0 || depth < 1 {
		return nil
	}
	n := float64(len(b.docs))
	const k1, bb = 1.2, 0.75
	type scored struct {
		score float64
		path  string
	}
	scores := make([]scored, 0, len(b.docs))
	for i, doc := range b.docs {
		var score float64
		for _, term := range terms {
			tf := doc.tf[term]
			if tf == 0 {
				continue
			}
			df := b.df[term]
			idf := math.Log(1 + (n-float64(df)+0.5)/(float64(df)+0.5))
			denom := float64(tf) + k1*(1-bb+bb*float64(doc.length)/b.avgLen)
			score += idf * float64(tf) * (k1 + 1) / denom
		}
		scores = append(scores, scored{score: score, path: b.paths[i]})
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].score == scores[j].score {
			return scores[i].path < scores[j].path
		}
		return scores[i].score > scores[j].score
	})
	out := make([]string, 0, depth)
	for _, hit := range scores {
		out = append(out, hit.path)
		if len(out) >= depth {
			break
		}
	}
	return out
}
