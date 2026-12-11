package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/configsvc"
	"github.com/SniksaX/Konsolai/internal/embed"
	"github.com/SniksaX/Konsolai/internal/rag"
	"github.com/SniksaX/Konsolai/internal/store"
)

// testDatabaseRule is the exact guard message for the configured DSN.
const testDatabaseRule = `KONSOLAI_TEST_DATABASE_URL must name a database containing "test" (the harness never uses the product database)`

// loadProfile loads the product configuration without editing the file.
func loadProfile(opts options) (config.Config, error) {
	svc := configsvc.New(configsvc.Options{Flag: opts.configPath, Profile: opts.profile})
	profile, err := svc.Load()
	if err != nil {
		return config.Config{}, fmt.Errorf("eval: load product config: %w", err)
	}
	return profile, nil
}

// checkEmbed reports whether the product embed service is configured and its
// GET /health answers 200. It never touches the database.
func checkEmbed(opts options) int {
	profile, err := loadProfile(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if strings.TrimSpace(profile.EmbedURL()) == "" {
		fmt.Fprintln(os.Stderr, "eval: default mode unavailable: roles.embed is not configured")
		return 2
	}
	health, err := embedHealth(context.Background(), profile.EmbedURL())
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval: default mode unavailable: %v\n", err)
		return 2
	}
	if health.code != http.StatusOK {
		fmt.Fprintf(os.Stderr, "eval: default mode unavailable: GET %s answered %d\n", health.url, health.code)
		return 2
	}
	fmt.Printf("embed ready: %s health %d in %dms\n", health.url, health.code, health.ms)
	return 0
}

// embedHealthResult is one GET /health probe.
type embedHealthResult struct {
	url  string
	code int
	ms   int64
}

// embedHealth probes <embed base>/health with a short timeout.
func embedHealth(ctx context.Context, embedURL string) (embedHealthResult, error) {
	target := strings.TrimRight(embedURL, "/") + "/health"
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return embedHealthResult{}, fmt.Errorf("eval: embed health request: %w", err)
	}
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return embedHealthResult{url: target, ms: ms}, fmt.Errorf("eval: GET %s: %w", target, err)
	}
	defer resp.Body.Close()
	return embedHealthResult{url: target, code: resp.StatusCode, ms: ms}, nil
}

// defaultMode indexes the corpus in a throwaway schema of the test database and
// measures the product retriever.
func defaultMode(opts options) (*Report, error) {
	profile, err := loadProfile(opts)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(profile.EmbedURL()) == "" {
		return nil, fmt.Errorf("eval: embed service not configured: set roles.embed in the product config")
	}
	dsn := strings.TrimSpace(os.Getenv("KONSOLAI_TEST_DATABASE_URL"))
	if dsn == "" {
		return nil, fmt.Errorf("eval: KONSOLAI_TEST_DATABASE_URL is required for default mode; %s", testDatabaseRule)
	}
	adminCfg, err := testDatabaseConfig(dsn)
	if err != nil {
		return nil, err
	}
	health, err := embedHealth(context.Background(), profile.EmbedURL())
	if err != nil {
		return nil, err
	}
	if health.code != http.StatusOK {
		return nil, fmt.Errorf("eval: embed health GET %s answered %d", health.url, health.code)
	}

	ctx := context.Background()
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		return nil, fmt.Errorf("eval: connect test database: %w", err)
	}
	schema := fmt.Sprintf("eval_%d_%d", os.Getpid(), time.Now().UnixNano())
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
	emb := embed.New(profile.EmbedURL(), profile.RerankURL())
	tune := rag.TuneFrom(profile)
	// Depth 40 needs both halves and the rerank pool to be at least that deep;
	// the profile's product defaults (30/30/20) would otherwise cap the pool.
	if tune.Search.VectorTop < opts.depth {
		tune.Search.VectorTop = opts.depth
	}
	if tune.Search.TextTop < opts.depth {
		tune.Search.TextTop = opts.depth
	}
	if tune.Search.RerankTop < opts.depth {
		tune.Search.RerankTop = opts.depth
	}
	buildStart := time.Now()
	stats, err := rag.IndexTune(ctx, st, emb, profile.Name, projectID, corpusAbs, "", tune, rag.IndexHooks{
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
	var reranker rag.Reranker
	if strings.TrimSpace(profile.RerankURL()) != "" {
		reranker = emb
	}
	results := make([]QueryResult, 0, len(queries))
	for _, q := range queries {
		t0 := time.Now()
		hits, err := rag.SearchTuneDepth(ctx, st, emb, reranker, profile.Name, &projectID, q.Query, "code", opts.depth, tune)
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
		top := collapseFiles(sources, opts.topFiles)
		candidates := candidateCounts[scopeOf(q.Expected[0])]
		res := scoreQuery(q, top, candidates, opts.depth)
		applyProduct(&res, scoreProductView(q, sources, opts.topFiles, productChunkDepth))
		res.LatencyMS = latency
		results = append(results, res)
	}
	results = deterministicResults(results)
	return &Report{
		CorpusSHA: corpusSHA, QueriesSHA: queriesSHA, SplitRule: splitRule,
		Mode: "default", Scope: "code", ChunkDepth: opts.depth,
		Tune: tuneInfo(tune),
		Embed: EmbedInfo{URL: maskURL(profile.EmbedURL()), Rerank: reranker != nil,
			HealthGET: health.url, HealthCode: health.code, HealthMS: health.ms},
		BuildMS: buildMS, GoVersion: goVersion(), ToolVersion: toolVersion(),
		Results: results, Aggregates: aggregate(results), CIs: computeCIs(results),
		Latency: percentileLatency(results),
	}, nil
}

// testDatabaseConfig parses the test DSN and refuses a database whose name does
// not contain "test": the harness must never touch the product database.
func testDatabaseConfig(dsn string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("eval: parse test database URL: %w", err)
	}
	if !strings.Contains(cfg.ConnConfig.Database, "test") {
		return nil, fmt.Errorf("eval: refusing database %q: %s", cfg.ConnConfig.Database, testDatabaseRule)
	}
	return cfg, nil
}

// hitPath decodes the code chunk ref's path.
func hitPath(ref json.RawMessage) string {
	var parsed struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(ref, &parsed); err != nil {
		return ""
	}
	return parsed.Path
}

// maskURL removes userinfo from a URL so a report never carries a secret.
func maskURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if parsed.User != nil {
		parsed.User = url.User("***")
	}
	return parsed.String()
}
