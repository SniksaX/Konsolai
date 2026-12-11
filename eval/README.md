# K1 RAG evaluation dataset

This directory holds the labelled retrieval dataset for Konsolai's code RAG. The
corpus is `prometheus/client_golang` at the release commit in `corpus.lock`
(Apache-2.0); it is not vendored. Fetch it with:

```sh
./eval/fetch-corpus.sh
```

`internal/rag` indexes project files under a root/filter, skips binary and
oversized files, chunks Go files by top-level declarations and other text
generically. A hit is a chunk with a JSON ref `{path,start_line,end_line,symbol}`.
Because line ranges move when a file changes, the label unit here is the
repo-relative **file path**; line ranges are only diagnostics.

## Labelling rule

Labels are assigned by reading the code at the pinned commit, never by running
Konsolai's retriever or any other mechanism being measured. For a query, list
every file that must be read to answer it. A cross-file query lists all files
involved. All 50 rows were drafted by an LLM from the pinned source; the
`author` field says `agent` for every row. The maintainer reviewed them on
2026-12-11: review status is **reviewed**.

## Workflow

1. `eval/queries.draft.jsonl` holds the complete drafted set; `eval/queries.jsonl`
   is the frozen file the harness reads. Both have the same 50 labelled rows.
2. The maintainer reviewed the labels on 2026-12-11; the frozen file, split and
   split rule are unchanged. The empty authoring template in this directory is
   kept for reference; it is not part of the dataset.
3. `queries.jsonl` contains 50 rows: identifier 13, behaviour 13, rare-term 12,
   cross-file 12, with every expected path checked against the locked corpus.
4. Do not edit the frozen file after the maintainer review without updating the
   review status and the split in the same change.

## Split

The split is deterministic and frozen once committed:

```text
sha256(id) mod 5 == 0 -> "test", else "train"
```

It is stratified so each stratum has at least 2 test queries. With the current
ids the rule yields 36 train and 14 test (28%); the validator accepts the
10-30% band and warns outside the preferred 20%. The split is not tuned on the
test rows.

## Validate

```sh
go run ./cmd/eval-validate
```

The validator checks JSONL syntax, unique ids and queries, non-empty expected
paths, every expected path exists in the fetched corpus, allowed strata
(`identifier`, `behaviour`, `rare-term`, `cross-file`) and splits
(`train`, `test`), per-stratum/split counts and the test fraction. It warns
when fewer than 10 candidate files exist in a query's top-level scope (that
query is then trivially easy to retrieve). It exits non-zero on any error.

`go run ./cmd/eval-validate -final` requires exactly 50 rows and at least two
test rows in every stratum.

## K2 eval harness

`make eval` (or `go run ./cmd/eval --mode lexical|default`) measures the product
code retriever and a lexical baseline on the frozen rows above. Results land in
`eval/results/<date>-<shortcommit>-<mode>.json`; the stdout quality table comes
before the single retrieval-latency line so two runs can be diffed for quality
without timing noise.

- Scope is `code`; each query requests a chunk depth of 40 and the ranked
  chunks are collapsed to unique files by first occurrence, then cut to the top
  10 files. Quality is hit@1/5/10, recall@1/5/10 and MRR@10, with overall,
  per-stratum (n shown) and train/test aggregates and deterministic bootstrap
  95% intervals (1000 resamples, seed 42) for MRR@10, hit@5 and recall@5.
- `default` mode loads the product config (never edits it), probes
  `GET <roles.embed>/health`, and indexes the corpus with `rag.IndexTune` /
  `rag.SearchTune` in a throwaway schema of the database named by
  `KONSOLAI_TEST_DATABASE_URL` (the database name must contain "test"; the
  product database is never used). `--check-embed` reports whether the default
  mode is available; `make eval` runs the default mode only when it is.
- `lexical` mode is labelled `baseline-lexical-eval-only`: no database, the
  product chunker with the builtin tune, deterministic BM25 (score desc, path
  asc) and the same depth/collapse/top-10 rule.
- The report records the corpus and query SHA-256, split rule, mode, scope,
  chunk depth, chunk/index/search tune knobs, embed URL (userinfo masked),
  rerank on/off, embed health status and ms, per-query top files and ranks,
  candidate-scope flags, retrieval latency p50/p95, build time, Go version and
  tool version. It carries no secrets and no per-query timestamps.
- Honesty limits of these numbers: identifier and rare-term rows are lexically
  easy (an exact symbol or error string is likely to match the lexical half);
  per-stratum test counts are 2 to 5 rows, so per-stratum numbers are
  descriptive only; the frozen test fraction is 30% (15/50, from the frozen
  sha256(id) mod 5 rule, not from tuning); q016 and q024 sit in small scopes
  (fewer than 10 candidate files) and are close to trivial. The lexical baseline
  is a reference, not a product feature.

## K4 gate and modes

`cmd/eval` has three modes:

- `default`: the product pipeline with the configured product embed service and
  the profile tune (raises the local copy of the candidate pools to the
  requested depth). It needs `roles.embed`, a reachable service and
  `KONSOLAI_TEST_DATABASE_URL`; it is the manual/local measurement.
- `ci`: the same product ranking pipeline (real `rag.IndexTune`,
  `rag.SearchTuneDepth`, RRF, text search and chunking) against the real
  pgvector test database, with a deterministic local hash embedder
  (`hash-embedder:local:1024`, integer token hashes, 1024 dimensions, rerank
  off) and a throwaway schema that is dropped afterwards. It needs only
  `KONSOLAI_TEST_DATABASE_URL` (the database name must contain "test"). This is
  the gate mode: it is run-to-run deterministic (verified byte-identical
  quality tables) and is the only mode CI gates on.
- `lexical`: the no-database `baseline-lexical-eval-only` BM25 reference.

Every mode reports the main depth@40 metrics and a **product view**: the first
6 ranked chunks collapsed to unique files, the depth the product actually feeds
the model, with its own hit/recall@1,5,10 rows in the JSON and quality table.
`-render <results.json>` prints the markdown tables for docs; it never runs a
retrieval mode. `-compare a.json b.json` prints the paired bootstrap
(seed 42, 1000 resamples over query ids, delta = b - a) 95% intervals for
mrr@10/hit@5/recall@5 overall and per split, only for intervals that exclude
zero.

The committed gate is `eval/baseline.json`: mode `ci`, corpus SHA-256, queries
SHA-256, Go version and the overall/per-stratum metrics rounded to 4 decimals.
`go run ./cmd/eval --mode ci --check eval/baseline.json` fails (exit 1) when a
dataset hash changed or an overall mrr@10/hit@5/recall@5 metric dropped by more
than **0.02 absolute**; latency is never gated. `-update-baseline` writes a new
baseline from a `ci` or `lexical` run and is refused in CI; baselines are
updated locally by a maintainer in the same change as the measured retrieval
change, never by CI itself. CI's `eval` job caches `eval/corpus` by the SHA-256
of `eval/corpus.lock`, fetches the pinned corpus and runs the `ci` gate.

The dataset and split remain frozen. Do not tune retrieval on the `test` split;
use the `train` rows, and report both splits with their small per-stratum n.
## Limits of the dataset

- The identifier and rare-term strata are template-shaped and lexically easy:
  an exact symbol or error string is likely to be matched by the lexical half
  of the retriever, so they measure less than the behaviour and cross-file
  strata.
- Test counts per stratum are small (2 to 5 rows), so per-stratum numbers are
  descriptive only; do not rank strategies on a single stratum.
- The requested fix pass described a 28% test fraction. Before replacing the
  near-duplicates this set was 14/50 (28%); the required replacements q051 and
  q052 hash to `test` under the frozen sha256(id) mod 5 rule, so the frozen set
  is 35 train and 15 test (30%). The rule and ids are unchanged; the fraction
  follows from them, not from tuning. The split must not be changed now.
- q016 (push/push.go) and q024 (promauto/auto.go) live in small scopes (fewer
  than 10 candidate files); treat their retrieval scores as close to trivial.
- All 50 rows are LLM-drafted with `author:"agent"` and then reviewed by the
  maintainer (review recorded 2026-12-11).

## Honesty notes

- No number here comes from the retriever; labels come from the pinned source.
- Every expected path is checked to exist at the locked commit.
- Candidate scope is the first path component of the expected files; a query
  with fewer than 10 files there is reported because it cannot measure much.
- Do not tune on the test split. The split and labels are frozen once
  `queries.jsonl` is committed.
