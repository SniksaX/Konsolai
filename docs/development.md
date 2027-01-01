# Development

Leaves do not import `konsolai/internal`. The TTY side is `ui`, `banner`, `repl`, `shellmode`, `commands`, and `cmd/konsolai`; a turn is `intent`, `turn`, `agent`, and `tools`; persistence is `store`, `memory`, `rag`, and `welcome`. Tests that need Postgres read `KONSOLAI_TEST_DATABASE_URL`; `scripts/test-db.sh up` starts a throwaway database.

The core packages import no terminal code; they emit typed events and ask questions through one interaction port, and the terminal renders both. [docs/architecture.md](architecture.md) lists the ports and the rules.

A fine-tuned version of the Konsolai intent router, measured against keyword rules and the base model before shipping, is documented in [docs/router-eval.md](router-eval.md).

The contributor workflow is: branch from `dev`; make one commit per file with a `[TYPE|SIZE] Title` line, where TYPE is one of ADD, UPDATE, FIX, REMOVE, DELETE, MOVE, REFACTOR or DOC and SIZE is MINOR, MEDIUM or MAJOR; then open a pull request into `dev`. The required checks are `go`, `web`, `hygiene`, `eval` and `docker`; the `race` check is informational. `release-files` builds the files of a release with `scripts/release-files.sh` and runs them with `scripts/smoke.py` on macOS and on ARM Linux: the version, `/doctor`, the page, and one job with a scripted model. It is no full test run. A tag leaves macOS out, because the same commit had it on the push to `dev`. Validate before pushing with `scripts/check-commit-msg.sh --range dev..HEAD` and `scripts/check-v051-freeze.py`. Release by pull request from `dev` to `prod`, then a `v*` tag. Dependabot is enabled for Go modules, the web npm package and GitHub Actions.

## See what happened in a session

`scripts/session-trace.py` prints one session from the database: each message with its steps, the errors, the questions, the workers and the model calls. It only reads. It takes the database from `KONSOLAI_DATABASE_URL`, or from a container with `--container` and `--database`. `--list` shows the last sessions, `--session` takes the start of an id, `--turn 2` shows one message, and `--full` prints whole arguments and outputs. When Konsolai ran with `--trace-full`, model calls that failed or were cut off are shown too, `--calls` shows all of them, and `--who writer --full` shows what one member was sent and answered, whole. `--state` is the state folder, when it is not the usual one. The output holds your messages and the content of files, so read it before you share it.

## Evaluation of the search

Konsolai measures the retrieval quality of its RAG path on a pinned public Go corpus (`eval/corpus.lock`) with 50 labelled queries and a frozen 80/20 train/test split. The queries were drafted by an LLM from the pinned source and reviewed by the maintainer; labels were assigned by reading the source, never by running the retriever.

- `make eval` runs the available modes.
- `go run ./cmd/eval --mode lexical` runs the eval-only lexical baseline. It needs no database.
- `go run ./cmd/eval --mode ci` runs the real product pipeline with a deterministic hash embedder for CI.
- `go run ./cmd/eval --mode default` uses the configured embedding and reranking services.
- `go run ./cmd/eval -check eval/baseline.json` is the quality gate, `-compare a.json b.json` reports paired deltas, and `-render results.json` prints Markdown tables.

The CI eval job runs a reproducible mode with `-check`: it fails when the overall MRR@10, hit@5 or recall@5 drops by more than 0.02 absolute versus `eval/baseline.json`, or when the corpus SHA or the queries file hash changes. Latency is measured but never gated. The test split is for the final reported number only, never for tuning. See [eval/README.md](../eval/README.md) for modes, baseline updates and the dataset freeze.
