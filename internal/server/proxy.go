package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/chiral-recall/chiral-recall/internal/adapter"
	"github.com/chiral-recall/chiral-recall/internal/attrib"
	"github.com/chiral-recall/chiral-recall/internal/cache"
	"github.com/chiral-recall/chiral-recall/internal/diff"
	"github.com/chiral-recall/chiral-recall/internal/optimizer"
	"github.com/chiral-recall/chiral-recall/internal/storage"
	"github.com/chiral-recall/chiral-recall/internal/types"
)

// Proxy is the core request pipeline orchestrator. It decodes incoming requests,
// attributes them to sessions, optionally optimizes them, forwards to the upstream
// provider, and captures cache diagnostics.
type Proxy struct {
	attributor *attrib.Attributor
	tree       *cache.RadixTree
	blobs      *storage.BlobStore
	sqlite     *storage.SQLiteStore
	optimizer  *optimizer.Optimizer
	config     ProxyConfig
	client     *http.Client
}

// ProxyConfig holds the configuration for the proxy.
type ProxyConfig struct {
	Provider        string
	UpstreamURL     string
	APIKey          string
	TTL             time.Duration
	EnableOptimizer bool
}

// NewProxy creates a fully initialized Proxy with the given dependencies.
func NewProxy(
	attributor *attrib.Attributor,
	tree *cache.RadixTree,
	blobs *storage.BlobStore,
	sqlite *storage.SQLiteStore,
	optimizer *optimizer.Optimizer,
	config ProxyConfig,
) *Proxy {
	return &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobs,
		sqlite:     sqlite,
		optimizer:  optimizer,
		config:     config,
		client:     &http.Client{},
	}
}

// HandleRequest implements the full proxy pipeline:
//  1. Read and decode request body
//  2. Attribute to session (three-stage)
//  3. Simulate cache via radix tree LCP
//  4. Optionally optimize request structure
//  5. Forward to upstream
//  6. Handle response (streaming or non-streaming)
//  7. Backfill turn data asynchronously
func (p *Proxy) HandleRequest(w http.ResponseWriter, r *http.Request) {
	// 1. Read request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	r.Body.Close()

	// 2. Determine provider from URL path
	var provider string
	if strings.Contains(r.URL.Path, "/v1/chat/completions") {
		provider = "openai"
	} else if strings.Contains(r.URL.Path, "/v1/messages") {
		provider = "anthropic"
	} else {
		http.Error(w, "unknown provider", http.StatusBadRequest)
		return
	}

	// 3. Decode to internal format
	req, err := adapter.Decode(provider, body)
	if err != nil {
		http.Error(w, "decode failed: "+err.Error(), http.StatusBadRequest)
		return
	}

	// 4. Attribute to session (three stages)
	sessionID, turnNumber, isNew, diffType, err := p.attributor.Attribute(req)
	if err != nil {
		http.Error(w, "attribution failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	// Create SQLite session if new
	if isNew {
		session := &types.Session{
			ID:        sessionID,
			Provider:  req.Provider,
			Model:     req.Model,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := p.sqlite.CreateSession(session); err != nil {
			// Log but don't fail the request — the tree/blob attribution already succeeded
			// TODO: structured logging
		}
	}

	// 5. Simulate cache (LCP match by exact key)
	key := serializeForCache(req)
	_, _, simulatedHit := p.tree.Lookup([]byte(key))

	// 6. If optimizer enabled: generate optimized request
	var optimizedReq *types.Request
	if p.config.EnableOptimizer {
		turns, _ := p.sqlite.GetSessionTurns(sessionID)
		var baseline *types.Request
		for _, turn := range turns {
			if turn.CacheHit != nil && *turn.CacheHit {
				blobData, err := p.blobs.Load(sessionID, turn.TurnNumber, "raw")
				if err == nil {
					if decoded, err := adapter.Decode(provider, blobData); err == nil {
						baseline = decoded
					}
				}
				break
			}
		}
		if baseline != nil {
			optimizedReq = p.optimizer.Optimize(req, baseline)
		} else {
			optimizedReq = p.optimizer.ColdStart(req)
		}
	}

	// 7. Forward upstream
	forwardBody := body
	if optimizedReq != nil {
		encoded, err := adapter.Encode(optimizedReq)
		if err == nil {
			forwardBody = encoded
		}
	}

	resp, err := p.forwardUpstream(r.Context(), r.URL.Path, forwardBody, r.Header)
	if err != nil {
		http.Error(w, "upstream error: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// 8. Handle response (streaming or non-streaming)
	isStreaming := strings.Contains(r.Header.Get("Accept"), "text/event-stream") ||
		strings.Contains(string(body), "stream: true")

	var fullResponse []byte
	if isStreaming {
		fullResponse = RelayStream(w, resp.Body)
	} else {
		fullResponse, err = io.ReadAll(resp.Body)
		if err != nil {
			http.Error(w, "read upstream response failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		// Copy headers and write response
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.WriteHeader(resp.StatusCode)
		w.Write(fullResponse)
	}

	// 9. Backfill turn data (goroutine — don't block client)
	go p.backfillTurn(sessionID, turnNumber, body, forwardBody, fullResponse, simulatedHit, diffType)
}

// forwardUpstream sends the prepared request to the upstream provider endpoint.
func (p *Proxy) forwardUpstream(ctx context.Context, path string, body []byte, origHeaders http.Header) (*http.Response, error) {
	upstreamURL := p.config.UpstreamURL + path
	req, err := http.NewRequestWithContext(ctx, "POST", upstreamURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")

	if strings.Contains(path, "/v1/messages") {
		// Anthropic: set both x-api-key and Authorization Bearer for gateway compatibility
		req.Header.Set("x-api-key", p.config.APIKey)
		req.Header.Set("Authorization", "Bearer "+p.config.APIKey)
		if v := origHeaders.Get("anthropic-version"); v != "" {
			req.Header.Set("anthropic-version", v)
		} else {
			req.Header.Set("anthropic-version", "2023-06-01")
		}
	} else {
		// OpenAI: use Authorization Bearer
		req.Header.Set("Authorization", "Bearer "+p.config.APIKey)
	}

	return p.client.Do(req)
}

// backfillTurn persists the turn metadata and blobs after the response is sent.
// Runs asynchronously to avoid blocking the client response.
func (p *Proxy) backfillTurn(sessionID string, turnNumber int, rawBody, forwardBody, fullResponse []byte, simulatedHit bool, diffType string) {
	// 1. Parse cache hit from response usage
	cacheHit := parseCacheHit(fullResponse)

	// 2. Save blobs
	p.blobs.Save(sessionID, turnNumber, "raw", rawBody)
	if !bytes.Equal(rawBody, forwardBody) {
		p.blobs.Save(sessionID, turnNumber, "optimized", forwardBody)
	}

	// 3. Generate diff (compare with previous turn's raw blob)
	var dt string
	if turnNumber > 1 {
		prevData, err := p.blobs.Load(sessionID, turnNumber-1, "raw")
		if err == nil {
			result := diff.GenerateDiff(prevData, rawBody)
			dt = result.DiffType
		}
	}
	if diffType != "" {
		dt = diffType // attribution found dynamic_content, keep that
	}

	// 4. Update SQLite
	usage := parseUsage(fullResponse)
	turn := &types.Turn{
		ID:           fmt.Sprintf("%s_%d", sessionID, turnNumber),
		SessionID:    sessionID,
		TurnNumber:   turnNumber,
		Timestamp:    time.Now(),
		CacheHit:     &cacheHit,
		SimulatedHit: simulatedHit,
		DiffType:     dt,
		TokenUsage:   usage,
	}
	p.sqlite.AppendTurn(turn)

	// 5. Update session cache stats
	sess, err := p.sqlite.GetSession(sessionID)
	if err == nil {
		sess.TurnCount = turnNumber
		if cacheHit {
			sess.CacheHits++
		} else {
			sess.CacheMisses++
		}
		sess.UpdatedAt = time.Now()
		// SQLite doesn't have an UpdateSession, but AppendTurn already
		// increments turn_count. We update the turn and cache stats separately.
	}
}

// serializeForCache produces a canonical string key for cache lookup.
// Format: "provider::model::system"
func serializeForCache(req *types.Request) string {
	return req.Provider + "::" + req.Model + "::" + req.System
}

// parseCacheHit determines whether the upstream response indicates a cache hit
// by checking provider-specific usage fields:
//   - OpenAI: usage.prompt_tokens_details.cached_tokens > 0
//   - Anthropic: usage.cache_read_input_tokens > 0
func parseCacheHit(response []byte) bool {
	if len(response) == 0 {
		return false
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(response, &raw); err != nil {
		return false
	}
	usageRaw, ok := raw["usage"]
	if !ok {
		return false
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(usageRaw, &usage); err != nil {
		return false
	}

	// Check OpenAI: usage.prompt_tokens_details.cached_tokens
	if detailsRaw, ok := usage["prompt_tokens_details"]; ok {
		var details map[string]json.RawMessage
		if err := json.Unmarshal(detailsRaw, &details); err == nil {
			if cachedRaw, ok := details["cached_tokens"]; ok {
				var cached float64
				if json.Unmarshal(cachedRaw, &cached) == nil && cached > 0 {
					return true
				}
			}
		}
	}

	// Check Anthropic: usage.cache_read_input_tokens
	if cachedRaw, ok := usage["cache_read_input_tokens"]; ok {
		var cached float64
		if json.Unmarshal(cachedRaw, &cached) == nil && cached > 0 {
			return true
		}
	}

	return false
}

// parseUsage extracts token usage from the upstream response.
// Supports both OpenAI and Anthropic usage formats.
func parseUsage(response []byte) *types.Usage {
	if len(response) == 0 {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(response, &raw); err != nil {
		return nil
	}
	usageRaw, ok := raw["usage"]
	if !ok {
		return nil
	}
	var usage map[string]json.RawMessage
	if err := json.Unmarshal(usageRaw, &usage); err != nil {
		return nil
	}

	u := &types.Usage{}

	// OpenAI: prompt_tokens, completion_tokens, cached_tokens
	if v, ok := usage["prompt_tokens"]; ok {
		json.Unmarshal(v, &u.InputTokens)
	}
	if v, ok := usage["completion_tokens"]; ok {
		json.Unmarshal(v, &u.OutputTokens)
	}
	if v, ok := usage["cached_tokens"]; ok {
		json.Unmarshal(v, &u.CachedInputTokens)
	}

	// Anthropic: input_tokens, output_tokens, cache_read_input_tokens
	// Only use as fallback if OpenAI fields were not set
	if u.InputTokens == 0 {
		if v, ok := usage["input_tokens"]; ok {
			json.Unmarshal(v, &u.InputTokens)
		}
	}
	if u.OutputTokens == 0 {
		if v, ok := usage["output_tokens"]; ok {
			json.Unmarshal(v, &u.OutputTokens)
		}
	}
	if u.CachedInputTokens == 0 {
		if v, ok := usage["cache_read_input_tokens"]; ok {
			json.Unmarshal(v, &u.CachedInputTokens)
		}
	}

	return u
}
