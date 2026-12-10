# maintainer's query authoring sheet

Write about 20 hand-labelled queries, one per line as plain text:

    stratum | query | expected paths

- stratum is one of: identifier, behaviour, rare-term, cross-file
- expected paths are repo-relative paths (comma separated), for example
  prometheus/registry.go, prometheus/label.go
- read the corpus at the commit in corpus.lock; do not run the retriever
- keep both train and test rows in mind; the split is assigned later by
  sha256(id) mod 5 == 0 -> test and is frozen on commit

Replace each placeholder row below. Use 12-13 rows per stratum total across
this sheet and the agent draft.
