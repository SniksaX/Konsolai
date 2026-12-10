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
involved. Queries are written by the author shown in the row; `author` is
`agent` for drafted rows and `maintainer` for the maintainer's rows.

## Workflow

1. maintainer writes about 20 rows into `queries.maintainer.todo.md` (one line:
   `stratum | query | path[, path...]`).
2. An agent drafts about 30 rows into `queries.draft.jsonl` after reading the
   pinned corpus, with `"author":"agent"`.
3. maintainer reviews the draft; only after approval are rows moved into
   `queries.jsonl` (the frozen file that the harness reads).
4. `queries.jsonl` must contain 50 rows: about 12-13 per stratum and a 20
   percent held-out test split.

## Split

The split is deterministic and frozen once committed:

```text
sha256(id) mod 5 == 0 -> "test", else "train"
```

It is stratified so each stratum has at least 2 test queries in the final
50-row file. The split is not tuned on the test rows.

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

Without `queries.jsonl` it validates the draft file and prints a warning; the
final run requires both the maintainer rows and the review step.

## Honesty notes

- No number here comes from the retriever; labels come from the pinned source.
- Every expected path is checked to exist at the locked commit.
- Candidate scope is the first path component of the expected files; a query
  with fewer than 10 files there is reported because it cannot measure much.
- Do not tune on the test split. The split and labels are frozen once
  `queries.jsonl` is committed.
