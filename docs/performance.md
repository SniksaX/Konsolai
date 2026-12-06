# Performance

Date: 2026-12-06. Version: v0.7.4 (release `konsolai --version` prints `v0.7.4`).

This page lists only values that were measured. None of the five measurements below could be run on the machine used for the v0.7 hardening audit, so every row reads "not measured". No number from an earlier version is reused here.

## Why nothing was measured

The audit machine has no model server. These commands were run on 2026-12-06:

```sh
for p in 8000 8001 8080 11434 1234; do curl -s -m 2 -o /dev/null -w "%{http_code}\n" http://127.0.0.1:$p/v1/models; done
curl -s -m 2 http://127.0.0.1:8000/metrics
which vllm nvidia-smi
docker ps --format '{{.Names}} {{.Image}}'
```

Result: all five ports returned `000` (no connection), `/metrics` returned nothing, `vllm` and `nvidia-smi` are not installed, and the only containers running were two PostgreSQL containers.

## Results

| Measurement | Runs | Median | Status |
|---|---|---|---|
| Scaffold task (small backend), end to end | 0 | not measured | needs a model server |
| "hi" latency | 0 | not measured | needs a model server |
| Architecture PDF export | 0 | not measured | needs a model server and Chromium |
| Full-codebase overview | 0 | not measured | needs a model server |
| vLLM prefix-cache hit rate over one session | 0 | not measured | needs a vLLM server with `/metrics` |

## Method to use when a model server is available

Same hardware and the same models for every row, fixed prompts, three runs each, report the median and all three runs. Record the date, the `konsolai --version` output and the exact command next to each result. Where a value cannot be reproduced, write "not reproduced" and the measured value.
