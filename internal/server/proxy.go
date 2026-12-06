package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/attrib"
	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/cacheunit"
	"github.com/ChenXu233/Chiral-Recall/internal/diff"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
	"github.com/ChenXu233/Chiral-Recall/internal/usage"
)

const maxDiagnosticBody = 64 << 20 // 64 MiB

// Proxy is the core request pipeline orchestrator. It decodes incoming requests,
// attributes them to sessions, optionally optimizes them, forwards to the upstream
// provider, and captures cache diagnostics.
type Proxy struct {
	attributor *attrib.Attributor
	tree       *cache.RadixTree
	blobs      *storage.BlobStore
	sqlite     *storage.SQLiteStore
	optimizer  *optimizer.Optimizer
	units      *cacheunit.Model
	config     ProxyConfig
	client     *http.Client
	backfill   sync.WaitGroup
}

// ProxyConfig holds the configuration for the proxy.
type ProxyConfig struct {
	UpstreamURL     string
	TTL             time.Duration
	UnitTTL         time.Duration
	OptimizerMode   optimizer.Mode
	EnableOptimizer bool // legacy flag: true maps to S2 when OptimizerMode is empty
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
	proxy := &Proxy{
		attributor: attributor,
		tree:       tree,
		blobs:      blobs,
		sqlite:     sqlite,
		optimizer:  optimizer,
		units:      cacheunit.New(sqlite, config.UnitTTL),
		config:     config,
		client: &http.Client{
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				ForceAttemptHTTP2:     true,
				MaxIdleConns:          100,
				IdleConnTimeout:       90 * time.Second,
				TLSHandshakeTimeout:   10 * time.Second,
				ExpectContinueTimeout: time.Second,
			},
		},
	}
	if attributor != nil && sqlite != nil {
		attributor.SetNodeStore(sqlite)
		attributor.SetNextTurn(func(sessionID string, proposed int) int {
			turns, err := sqlite.GetSessionTurns(sessionID)
			if err != nil {
				return proposed
			}
			max := 0
			for _, turn := range turns {
				if turn.TurnNumber > max {
					max = turn.TurnNumber
				}
			}
			if proposed <= max {
				return max + 1
			}
			return proposed
		})
	}
	return proxy
}

// HandleRequest implements the diagnostic pipeline for the two supported
// chat endpoints. Everything else is forwarded untouched by HandlePassthrough.
func (p *Proxy) HandleRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		p.HandlePassthrough(w, r)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxDiagnosticBody+1))
	_ = r.Body.Close()
	if err != nil {
		writeProxyError(w, http.StatusBadRequest, "read request body: "+err.Error())
		return
	}
	if len(body) > maxDiagnosticBody {
		writeProxyError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}

	provider, ok := detectProvider(r.URL.Path)
	if !ok {
		// Should be unreachable because only diagnostic paths are registered,
		// but keep a safe fallback for direct unit-test calls.
		p.forwardBuffered(w, r, body)
		return
	}

	req, err := adapter.Decode(provider, body)
	if err != nil {
		// OpenAI-compatible clients occasionally send fields this decoder does
		// not understand, or non-JSON bodies. Do not break them: forward raw.
		log.Printf("diagnostic decode failed (%s): %v; forwarding raw", r.URL.Path, err)
		p.forwardBuffered(w, r, body)
		return
	}

	promptBytes := promptview.FromRequest(req).PromptText()
	predictedHitTokens := 0
	simulatedHit := false
	if p.units != nil {
		prediction := p.units.Predict(provider, req.Model, promptBytes, 0, time.Now())
		predictedHitTokens = prediction.HitTokens
		simulatedHit = prediction.HitTokens > 0
	} else {
		// Fallback for tests / legacy wiring: LCP prediction before insertion.
		simKey := attrib.SerializeRequestCanonical(req)
		_, simMatchLen := p.tree.LCP(simKey)
		simulatedHit = simMatchLen >= attrib.DefaultThreshold
	}

	node, isNew, diffType, err := p.attributor.AttributeNode(req)
	if err != nil {
		writeProxyError(w, http.StatusInternalServerError, "attribution failed: "+err.Error())
		return
	}
	sessionID, turnNumber, requestID := node.SessionID, node.TurnNumber, node.RequestID

	if isNew {
		session := &types.Session{
			ID:        sessionID,
			Provider:  req.Provider,
			Model:     req.Model,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := p.sqlite.CreateSession(session); err != nil {
			log.Printf("create session %s: %v", sessionID, err)
		}
	}

	var optimizedReq *types.Request
	optimizerMode := ""
	optimizerReason := ""
	if mode := p.optimizerMode(); mode != optimizer.ModeOff {
		var baseline *types.Request
		if mode != optimizer.ModeS0 {
			turns, _ := p.sqlite.GetSessionTurns(sessionID)
			for i := len(turns) - 1; i >= 0; i-- {
				if turns[i].CacheHit == nil || !*turns[i].CacheHit {
					continue
				}
				blobData, err := p.blobs.Load(sessionID, turns[i].TurnNumber, "raw")
				if err != nil {
					continue
				}
				decoded, err := adapter.Decode(provider, blobData)
				if err == nil {
					baseline = decoded
				}
				break
			}
		}
		var preview optimizer.Preview
		optimizedReq, preview = p.optimizer.Apply(req, baseline, mode)
		optimizerReason = preview.Reason
		if preview.Applied {
			optimizerMode = string(mode)
			optimizerReason = preview.Risk
			log.Printf("optimizer mode=%s applied tools=%d messages=%d risk=%s", mode, preview.ReorderedTools, preview.AppendedMessages, preview.Risk)
		} else {
			log.Printf("optimizer mode=%s skipped: %s", mode, preview.Reason)
		}
	}

	forwardBody := body
	if optimizedReq != nil {
		encoded, err := adapter.Encode(optimizedReq)
		if err != nil {
			log.Printf("optimizer encode failed: %v; forwarding raw", err)
		} else {
			forwardBody = encoded
		}
	}

	resp, err := p.forwardUpstream(r.Context(), r.URL.Path, r.URL.RawQuery, forwardBody, r.Header)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "upstream error: "+err.Error())
		return
	}
	defer resp.Body.Close()

	streaming := req.Stream || acceptsEventStream(r.Header)
	var fullResponse []byte
	if streaming {
		fullResponse = RelayStream(w, resp)
	} else {
		fullResponse, err = io.ReadAll(resp.Body)
		if err != nil {
			writeProxyError(w, http.StatusBadGateway, "read upstream response: "+err.Error())
			return
		}
		copyResponseHeaders(w.Header(), resp.Header, resp.Uncompressed)
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write(fullResponse)
	}

	p.backfill.Add(1)
	go func() {
		defer p.backfill.Done()
		p.backfillTurn(sessionID, turnNumber, requestID, node.ParentID, provider, req.Model, rawBodyOrNil(body), forwardBody, fullResponse, promptBytes, simulatedHit, predictedHitTokens, optimizerMode, optimizerReason, diffType, streaming)
	}()
}

// WaitForBackfill blocks until all asynchronous turn backfills have finished.
// Useful for graceful shutdown and deterministic tests.
func (p *Proxy) WaitForBackfill() {
	p.backfill.Wait()
}

func (p *Proxy) optimizerMode() optimizer.Mode {
	if p.config.OptimizerMode != "" {
		return p.config.OptimizerMode
	}
	if p.config.EnableOptimizer {
		return optimizer.ModeS2
	}
	return optimizer.ModeOff
}

// ServeHTTP makes Proxy usable as the catch-all handler.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.HandlePassthrough(w, r)
}

// HandlePassthrough forwards any request untouched. This is what makes the
// proxy safe for OpenAI-compatible clients that also call /v1/models,
// /v1/responses, /v1/embeddings, /v1/files, count_tokens, or custom routes.
func (p *Proxy) HandlePassthrough(w http.ResponseWriter, r *http.Request) {
	if p.config.UpstreamURL == "" {
		writeProxyError(w, http.StatusBadGateway, "UPSTREAM_URL is not configured")
		return
	}
	target, err := p.upstreamURL(r.URL.Path, r.URL.RawQuery)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "invalid upstream URL: "+err.Error())
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, r.Body)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "build upstream request: "+err.Error())
		return
	}
	req.ContentLength = r.ContentLength
	req.Header = cloneHeaders(r.Header, false)

	resp, err := p.client.Do(req)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "upstream error: "+err.Error())
		return
	}
	defer resp.Body.Close()

	copyResponseHeaders(w.Header(), resp.Header, resp.Uncompressed)
	w.WriteHeader(resp.StatusCode)
	CopyStream(w, resp.Body)
}

// forwardBuffered re-sends an already-buffered request body through the
// passthrough path. Used when a diagnostic decode fails so clients still work.
func (p *Proxy) forwardBuffered(w http.ResponseWriter, r *http.Request, body []byte) {
	cloned := r.Clone(r.Context())
	cloned.Body = io.NopCloser(bytes.NewReader(body))
	cloned.ContentLength = int64(len(body))
	p.HandlePassthrough(w, cloned)
}

// forwardUpstream sends the prepared diagnostic request to the upstream.
func (p *Proxy) forwardUpstream(ctx context.Context, path, rawQuery string, body []byte, origHeaders http.Header) (*http.Response, error) {
	target, err := p.upstreamURL(path, rawQuery)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	// Drop Accept-Encoding so Go's transport can request gzip and transparently
	// decompress: usage parsing must see plain JSON/SSE, not compressed bytes.
	req.Header = cloneHeaders(origHeaders, true)
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = int64(len(body))
	return p.client.Do(req)
}

// upstreamURL joins the configured upstream base (which may already contain
// a base path such as /v1 or /openai/v1) with the incoming path.
func (p *Proxy) upstreamURL(path, rawQuery string) (string, error) {
	base, err := url.Parse(p.config.UpstreamURL)
	if err != nil {
		return "", err
	}
	if base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("UPSTREAM_URL must include scheme and host")
	}

	basePath := strings.TrimRight(base.Path, "/")
	reqPath := path
	if basePath != "" {
		// Avoid /v1/v1/chat/completions when the user configures
		// UPSTREAM_URL=https://api.deepseek.com/v1.
		if strings.HasSuffix(basePath, "/v1") && strings.HasPrefix(reqPath, "/v1/") {
			reqPath = strings.TrimPrefix(reqPath, "/v1")
		}
		base.Path = basePath + reqPath
	} else {
		base.Path = reqPath
	}
	// Preserve a base query (for example Azure's api-version) and append the
	// incoming query when both exist.
	switch {
	case base.RawQuery == "":
		base.RawQuery = rawQuery
	case rawQuery != "":
		base.RawQuery = base.RawQuery + "&" + rawQuery
	}
	base.Fragment = ""
	return base.String(), nil
}

func (p *Proxy) backfillTurn(sessionID string, turnNumber int, requestID, parentID, provider, model string, rawBody, forwardBody, fullResponse, promptBytes []byte, simulatedHit bool, predictedHitTokens int, optimizerMode, optimizerReason, diffType string, streaming bool) {
	res := usage.Parse(provider, fullResponse, streaming)
	if res.Usage != nil && requestID != "" {
		if err := p.sqlite.UpdateNodeUsage(requestID, res.Usage.InputTokens, res.Usage.CachedInputTokens, res.Usage.OutputTokens); err != nil {
			log.Printf("update node usage %s: %v", requestID, err)
		}
	}
	if p.units != nil && res.Usage != nil && res.Usage.InputTokens > 0 && len(promptBytes) > 0 {
		now := time.Now()
		if _, err := p.units.ObserveRequest(provider, model, sessionID, promptBytes, res.Usage.InputTokens, now); err != nil {
			log.Printf("observe request unit %s: %v", requestID, err)
		}
		if parentID != "" {
			if parent, err := p.sqlite.GetNode(parentID); err == nil {
				if parentBlob, err := p.blobs.Load(sessionID, parent.TurnNumber, "raw"); err == nil {
					if parentReq, err := adapter.Decode(provider, parentBlob); err == nil {
						parentPrompt := promptview.FromRequest(parentReq).PromptText()
						if _, err := p.units.ObserveCommonPrefix(provider, model, sessionID, parentPrompt, promptBytes, parent.PromptTokens, res.Usage.InputTokens, now); err != nil {
							log.Printf("observe common prefix %s: %v", requestID, err)
						}
					}
				}
			}
		}
	}

	if _, err := p.blobs.Save(sessionID, turnNumber, "raw", rawBody); err != nil {
		log.Printf("save raw blob %s/%d: %v", sessionID, turnNumber, err)
	}
	if !bytes.Equal(rawBody, forwardBody) {
		if _, err := p.blobs.Save(sessionID, turnNumber, "optimized", forwardBody); err != nil {
			log.Printf("save optimized blob %s/%d: %v", sessionID, turnNumber, err)
		}
	}

	dt := diffType
	if turnNumber > 1 {
		prevData, err := p.blobs.Load(sessionID, turnNumber-1, "raw")
		if err == nil {
			result := diff.GenerateDiff(prevData, rawBody)
			if dt == "" {
				dt = result.DiffType
			}
		}
	}

	turn := &types.Turn{
		ID:                 fmt.Sprintf("%s_%d", sessionID, turnNumber),
		SessionID:          sessionID,
		TurnNumber:         turnNumber,
		Timestamp:          time.Now(),
		CacheHit:           res.CacheHit(),
		SimulatedHit:       simulatedHit,
		PredictedHitTokens: predictedHitTokens,
		OptimizerMode:      optimizerMode,
		OptimizerReason:    optimizerReason,
		DiffType:           dt,
		TokenUsage:         res.Usage,
	}
	if err := p.sqlite.AppendTurn(turn); err != nil {
		log.Printf("append turn %s: %v", turn.ID, err)
	}
}

func detectProvider(path string) (string, bool) {
	switch path {
	case "/v1/chat/completions":
		return "openai", true
	case "/v1/messages":
		return "anthropic", true
	default:
		return "", false
	}
}

func acceptsEventStream(header http.Header) bool {
	return strings.Contains(header.Get("Accept"), "text/event-stream") ||
		strings.Contains(header.Get("Content-Type"), "text/event-stream")
}

func writeProxyError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	payload, _ := json.Marshal(map[string]interface{}{
		"error": map[string]string{
			"message": message,
		},
	})
	_, _ = w.Write(payload)
}

func rawBodyOrNil(body []byte) []byte {
	if len(body) == 0 {
		return nil
	}
	return body
}
