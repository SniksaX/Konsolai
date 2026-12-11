package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/SniksaX/Konsolai/internal/config"
	"github.com/SniksaX/Konsolai/internal/rag"
)

// hashEmbeddingDim is the product's embedding dimension (store.EmbeddingDim).
const hashEmbeddingDim = 1024

// hashEmbedder serves the same /embed API as the product embed service with a
// deterministic integer token-hash embedding: every token maps to one dimension
// (sign from the hash), so vectors are exact integer counts and no map iteration
// or float sampling can make two runs differ.
type hashEmbedder struct {
	server *httptest.Server
	url    string
}

// startHashEmbedder starts the local deterministic embed service.
func startHashEmbedder() *hashEmbedder {
	h := &hashEmbedder{}
	h.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/embed") || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Inputs    []string `json:"inputs"`
			Normalize bool     `json:"normalize"`
			Truncate  bool     `json:"truncate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		out := make([][]float32, len(req.Inputs))
		for i, text := range req.Inputs {
			out[i] = hashEmbedding(text)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}))
	h.url = h.server.URL
	return h
}

func (h *hashEmbedder) Close() {
	if h != nil && h.server != nil {
		h.server.Close()
	}
}

// hashEmbedding builds one 1024-dim integer-vector: each token adds +1 or -1
// to the dimension its sha256 selects. The result depends only on the text.
func hashEmbedding(text string) []float32 {
	vec := make([]float32, hashEmbeddingDim)
	tokens := tokenize(text)
	if len(tokens) > 1 {
		tokens = tokens[:1] // GATE DEMONSTRATION: drop all but the first token.
	}
	for _, token := range tokens {
		if token == "" {
			continue
		}
		sum := sha256.Sum256([]byte(token))
		idx := binary.BigEndian.Uint32(sum[0:4]) % hashEmbeddingDim
		if sum[4]&1 == 0 {
			vec[idx]++
		} else {
			vec[idx]--
		}
	}
	return vec
}

// ciRagTune is the deterministic ci-mode tune: the builtin tune with all
// candidate pools at least the requested depth (the product defaults would cap
// the pool below the measured chunk depth).
func ciRagTune(depth int) rag.Tune {
	tune := rag.TuneFrom(config.Builtin())
	if tune.Search.VectorTop < depth {
		tune.Search.VectorTop = depth
	}
	if tune.Search.TextTop < depth {
		tune.Search.TextTop = depth
	}
	if tune.Search.RerankTop < depth {
		tune.Search.RerankTop = depth
	}
	return tune
}

// ciHashLabel is the report label of the local embedder.
const ciHashLabel = "hash-embedder:local:1024"

// ciHashInfo is the report embed info for the ci mode.
func ciHashInfo() EmbedInfo {
	return EmbedInfo{URL: ciHashLabel, Rerank: false, HealthGET: "local", HealthCode: http.StatusOK}
}

func hashServerError(closeErr error) error {
	if closeErr == nil {
		return nil
	}
	return fmt.Errorf("eval: local embedder: %w", closeErr)
}
