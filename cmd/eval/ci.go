package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/store"
)

// ciProfile is the RAG profile name used by the CI-deterministic mode.
const ciProfile = "eval-ci"

// ciMode is the CI-reproducible product measurement: it indexes the frozen
// corpus into a throwaway schema of the test database using the real product
// chunker/index/vector/text/RRF pipeline, with a deterministic local hash
// embedder and rerank off. It needs no product config or network service.
func ciMode(opts options) (*Report, error) {
	dsn := strings.TrimSpace(os.Getenv("KONSOLAI_TEST_DATABASE_URL"))
	if dsn == "" {
		return nil, fmt.Errorf("eval: KONSOLAI_TEST_DATABASE_URL is required for ci mode; %s", testDatabaseRule)
	}
	adminCfg, err := testDatabaseConfig(dsn)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		return nil, fmt.Errorf("eval: connect test database: %w", err)
	}
	schema := fmt.Sprintf("eval_ci_%d_%d", os.Getpid(), time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		return nil, fmt.Errorf("eval: create temp schema: %w", err)
	}
	defer func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
	}()
	st, err := store.OpenWith(ctx, dsn, store.OpenOptions{SearchPath: schema})
	if err != nil {
		return nil, fmt.Errorf("eval: open test store: %w", err)
	}
	defer st.Close()

	corpusAbs, err := filepath.Abs(opts.corpus)
	if err != nil {
		return nil, fmt.Errorf("eval: resolve corpus: %w", err)
	}
	projectID, err := st.UpsertProject(ctx, corpusAbs, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("eval: upsert eval project: %w", err)
	}
	hash := startHashEmbedder()
	defer hash.Close()
	emb := embed.New(hash.url, "")
	tune := ciRagTune(opts.depth)
	buildStart := time.Now()
	stats, err := rag.IndexTune(ctx, st, emb, ciProfile, projectID, corpusAbs, "", tune, rag.IndexHooks{
		Yes:     true,
		Confirm: func(int, time.Duration) bool { return true },
	})
	buildMS := time.Since(buildStart).Milliseconds()
	if err != nil {
		return nil, fmt.Errorf("eval: index corpus: %w", err)
	}
	if stats.Indexed == 0 && stats.Chunks == 0 {
		return nil, fmt.Errorf("eval: index produced no chunks (indexed=%d failed=%d last_error=%v)", stats.Indexed, stats.Failed, stats.LastError)
	}
	queries, err := loadQueries(opts.queries)
	if err != nil {
		return nil, err
	}
	corpusSHA, err := corpusSHA(corpusAbs)
	if err != nil {
		return nil, err
	}
	queriesSHA, err := fileSHA(opts.queries)
	if err != nil {
		return nil, err
	}
	corpusFiles, err := corpusFiles(corpusAbs)
	if err != nil {
		return nil, err
	}
	candidateCounts := map[string]int{}
	for _, q := range queries {
		scope := scopeOf(q.Expected[0])
		if _, ok := candidateCounts[scope]; !ok {
			candidateCounts[scope] = filesUnder(corpusFiles, scope)
		}
	}
	results := make([]QueryResult, 0, len(queries))
	for _, q := range queries {
		t0 := time.Now()
		hits, err := rag.SearchTuneDepth(ctx, st, emb, nil, ciProfile, &projectID, q.Query, "code", opts.depth, tune)
		latency := time.Since(t0).Milliseconds()
		if err != nil {
			return nil, fmt.Errorf("eval: search %s: %w", q.ID, err)
		}
		sources := make([]string, 0, len(hits))
		for _, hit := range hits {
			if path := hitPath(hit.Ref); path != "" {
				sources = append(sources, path)
			}
		}
		candidates := candidateCounts[scopeOf(q.Expected[0])]
		res := scoreQuery(q, collapseFiles(sources, opts.topFiles), candidates, opts.depth)
		applyProduct(&res, scoreProductView(q, sources, opts.topFiles, productChunkDepth))
		res.LatencyMS = latency
		results = append(results, res)
	}
	results = deterministicResults(results)
	info := ciHashInfo()
	info.HealthMS = 0
	return &Report{
		CorpusSHA: corpusSHA, QueriesSHA: queriesSHA, SplitRule: splitRule,
		Mode: "ci", Scope: "code", ChunkDepth: opts.depth,
		Tune: tuneInfo(tune), Embed: info,
		BuildMS: buildMS, GoVersion: goVersion(), ToolVersion: toolVersion(),
		Results: results, Aggregates: aggregate(results), CIs: computeCIs(results),
		Latency: percentileLatency(results),
	}, nil
}
