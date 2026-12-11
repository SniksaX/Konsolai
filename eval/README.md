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
`author` field currently says `agent` for every row. The maintainer has not
reviewed them yet: review status is **pending** until the maintainer says
otherwise.

## Workflow

1. `eval/queries.draft.jsonl` holds the complete drafted set; `eval/queries.jsonl`
   is the frozen file the harness reads. Both have the same 50 labelled rows.
2. A maintainer review is still pending. The empty authoring template in this
   directory is kept for reference; it is not part of the dataset.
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
- All 50 rows are LLM-drafted with `author:"agent"`; maintainer review is
  still pending. Do not claim human review until it is recorded here.

## Honesty notes

- No number here comes from the retriever; labels come from the pinned source.
- Every expected path is checked to exist at the locked commit.
- Candidate scope is the first path component of the expected files; a query
  with fewer than 10 files there is reported because it cannot measure much.
- Do not tune on the test split. The split and labels are frozen once
  `queries.jsonl` is committed.
