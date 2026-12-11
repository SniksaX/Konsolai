# Konsolai developer tasks.
.PHONY: eval eval-lexical eval-default

# Run the K2 eval harness: the deterministic lexical baseline always, and the
# product-retriever default mode only when the configured embed service answers
# its health probe.
eval: eval-lexical eval-default

eval-lexical:
	go run ./cmd/eval --mode lexical

eval-default:
	@if go run ./cmd/eval --check-embed >/dev/null 2>&1; then \
		go run ./cmd/eval --mode default; \
	else \
		echo "eval: default mode skipped: the product embed service (roles.embed) is not configured or GET /health is not reachable"; \
	fi
