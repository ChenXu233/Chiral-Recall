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
	"github.com/ChenXu233/Chiral-Recall/internal/cacherule"
	"github.com/ChenXu233/Chiral-Recall/internal/cacheunit"
	"github.com/ChenXu233/Chiral-Recall/internal/cause"
	"github.com/ChenXu233/Chiral-Recall/internal/clientid"
	"github.com/ChenXu233/Chiral-Recall/internal/dataset"
	"github.com/ChenXu233/Chiral-Recall/internal/diff"
	"github.com/ChenXu233/Chiral-Recall/internal/identity"
	"github.com/ChenXu233/Chiral-Recall/internal/optimizer"
	"github.com/ChenXu233/Chiral-Recall/internal/promptdiff"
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
	attributor       *attrib.Attributor
	tree             *cache.RadixTree
	blobs            *storage.BlobStore
	sqlite           *storage.SQLiteStore
	optimizer        *optimizer.Optimizer
	units            *cacheunit.Model
	rules            *ruleCache
	recorder         *dataset.Recorder
	events           *EventHub
	identityProvider identity.Provider
	config           ProxyConfig
	client           *http.Client
	backfill         sync.WaitGroup
}

// SetRecorder installs the local training-data recorder. A nil recorder (the
// default) keeps recording off: no file is opened and no check runs.
func (p *Proxy) SetRecorder(recorder *dataset.Recorder) {
	p.recorder = recorder
}

// ProxyConfig holds the configuration for the proxy.
type ProxyConfig struct {
	UpstreamURL      string
	TTL              time.Duration
	UnitTTL          time.Duration
	UnitInterval     int    // fixed-interval unit step in tokens; 0 disables
	UpstreamProvider string // auto|deepseek|openai|xai|anthropic; empty = detect from URL
	OptimizerMode    optimizer.Mode
	EnableOptimizer  bool // legacy flag: true maps to S2 when OptimizerMode is empty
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
		rules:      newRuleCache(5 * time.Minute),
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
	proxy.units.SetInterval(config.UnitInterval)
	provider := identity.ParseProvider(config.UpstreamProvider)
	if provider == identity.ProviderUnknown {
		provider = identity.DetectProvider(config.UpstreamURL)
	}
	proxy.identityProvider = provider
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

	view := promptview.FromRequest(req)
	promptBytes := view.PromptText()
	// assistantBoundary is the byte offset where the last assistant message
	// ends. That is the provider's output boundary: prompt + generated output.
	assistantBoundary := 0
	if index := view.LastRoleIndex("assistant"); index >= 0 {
		assistantBoundary = len(view.PromptThroughMessage(index))
	}
	predictedHitTokens := 0
	predictedUnitID := ""
	predictedUnitKind := ""
	simulatedHit := false
	if p.units != nil {
		// Gate the prediction with the cache rule this deployment actually
		// observed: predicting a hit below the provider's minimum, or at a
		// granularity it does not have, would make calibration lie.
		rule := p.rules.effective(p.sqlite, p.blobs, provider, req.Model, time.Now())
		prediction := p.units.PredictWith(provider, req.Model, promptBytes, 0, cacheunit.Rule{
			BlockTokens:    rule.BlockTokens,
			MinCacheTokens: rule.MinCacheTokens,
			ExactHits:      rule.ExactHits,
		}, time.Now())
		predictedHitTokens = prediction.HitTokens
		predictedUnitID = prediction.UnitID
		predictedUnitKind = string(prediction.Kind)
		simulatedHit = prediction.HitTokens > 0
		if rule.MinSource == cacherule.SourceInferred || rule.BlockSource == cacherule.SourceInferred {
			// Record where the gate came from so a surprising prediction can be
			// traced to an inferred rule instead of a documented one.
			log.Printf("prediction gated by inferred rule: provider=%s model=%s min=%d block=%d",
				rule.Provider, req.Model, rule.MinCacheTokens, rule.BlockTokens)
		}
	} else {
		// Fallback for tests / legacy wiring: LCP prediction before insertion.
		simKey := attrib.SerializeRequestCanonical(req)
		_, simMatchLen := p.tree.LCP(simKey)
		simulatedHit = simMatchLen >= attrib.DefaultThreshold
	}

	// A client-provided conversation alias can reattach a request after the
	// radix TTL evicted its session. It is only trusted for append-only
	// continuations of that session; otherwise normal attribution wins.
	aliasHash := clientid.Hash(clientid.Extract(r.Header))
	var node *types.RequestNode
	var isNew bool
	var diffType string
	if aliasHash != "" && p.sqlite != nil {
		if aliasSessionID, _, err := p.sqlite.GetAlias(aliasHash); err == nil && aliasSessionID != "" {
			if attached, ok, err := p.attributor.AttributeToSession(req, aliasSessionID); err == nil && ok {
				node = attached
			}
		}
	}
	if node == nil {
		node, isNew, diffType, err = p.attributor.AttributeNode(req)
		if err != nil {
			writeProxyError(w, http.StatusInternalServerError, "attribution failed: "+err.Error())
			return
		}
	}
	sessionID, turnNumber, requestID := node.SessionID, node.TurnNumber, node.RequestID
	// The local session id is a content hash, so it is safe to echo to the
	// client and to use as the upstream routing key.
	w.Header().Set("X-Chiral-Session-Id", sessionID)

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
	if aliasHash != "" && p.sqlite != nil {
		if err := p.sqlite.ObserveAlias(aliasHash, node.SessionID, time.Now()); err != nil {
			log.Printf("observe client alias: %v", err)
		}
	}

	var optimizedReq *types.Request
	optimizerMode := ""
	optimizerReason := ""
	if mode := p.optimizerMode(); mode != optimizer.ModeOff {
		var baseline *types.Request
		if mode != optimizer.ModeS0 {
			selection := findBaseline(p.sqlite, p.blobs, sessionID, provider, time.Now(), p.unitTTL(), turnNumber)
			baseline = selection.Request
			if baseline == nil {
				log.Printf("optimizer baseline unavailable: %s", selection.Reason)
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

	sentBody, sentHeaders, injection := p.applyIdentity(sessionID, node, forwardBody, r.Header)

	resp, err := p.forwardUpstream(r.Context(), r.URL.Path, r.URL.RawQuery, sentBody, sentHeaders)
	if err != nil {
		writeProxyError(w, http.StatusBadGateway, "upstream error: "+err.Error())
		return
	}
	defer resp.Body.Close()

	streaming := req.Stream || acceptsEventStream(r.Header)
	status := resp.StatusCode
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

	in := turnBackfill{
		sessionID:         sessionID,
		turnNumber:        turnNumber,
		requestID:         requestID,
		parentID:          node.ParentID,
		provider:          provider,
		model:             req.Model,
		rawBody:           rawBodyOrNil(body),
		request:           req,
		forwardBody:       forwardBody,
		sentBody:          sentBody,
		identityInjection: injection,
		response:          fullResponse,
		prompt:            promptBytes,
		view:              view,
		assistantBoundary: assistantBoundary,
		predictedHits:     predictedHitTokens,
		predictedUnitID:   predictedUnitID,
		predictedUnitKind: predictedUnitKind,
		optimizerMode:     optimizerMode,
		optimizerReason:   optimizerReason,
		diffType:          diffType,
		status:            status,
		streaming:         streaming,
		simulatedHit:      simulatedHit,
	}
	p.backfill.Add(1)
	go func() {
		defer p.backfill.Done()
		p.backfillTurn(in)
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

// SetEventHub publishes completed turns to SSE subscribers.
func (p *Proxy) SetEventHub(hub *EventHub) {
	p.events = hub
}

// IdentityProvider reports the active upstream identity mechanism, for startup
// logging and the dashboard.
func (p *Proxy) IdentityProvider() string {
	return string(p.identityProvider)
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

// applyIdentity propagates the local session identity upstream when the
// provider has a real mechanism. Anthropic also receives the previous
// assistant message id, but only when this request continues the same branch:
// a regeneration must not claim to extend the reply it replaced.
func (p *Proxy) applyIdentity(sessionID string, node *types.RequestNode, body []byte, headers http.Header) ([]byte, http.Header, identity.Injection) {
	if p.identityProvider == identity.ProviderUnknown || p.identityProvider == identity.ProviderDeepSeek {
		return body, headers, identity.InjectionNone
	}
	previousMessageID := ""
	if p.identityProvider == identity.ProviderAnthropic && node != nil && node.ParentID != "" && p.sqlite != nil {
		parent, err := p.sqlite.GetNode(node.ParentID)
		if err == nil && parent.BranchID == node.BranchID {
			if parentTurn, err := p.sqlite.GetTurn(fmt.Sprintf("%s_%d", sessionID, parent.TurnNumber)); err == nil {
				previousMessageID = parentTurn.ResponseID
			}
		}
	}
	return identity.Apply(p.identityProvider, sessionID, body, headers, previousMessageID)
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

// turnBackfill carries the request/response facts recorded after the response
// has been relayed to the client.
type turnBackfill struct {
	sessionID         string
	turnNumber        int
	requestID         string
	parentID          string
	provider          string
	model             string
	rawBody           []byte
	request           *types.Request
	forwardBody       []byte
	sentBody          []byte
	response          []byte
	prompt            []byte
	view              *promptview.View
	assistantBoundary int
	predictedHits     int
	predictedUnitID   string
	predictedUnitKind string
	optimizerMode     string
	optimizerReason   string
	diffType          string
	status            int
	streaming         bool
	simulatedHit      bool
	identityInjection identity.Injection
}

func (p *Proxy) backfillTurn(in turnBackfill) {
	res := usage.Parse(in.provider, in.response, in.streaming)
	parent := p.loadParentRequest(in)
	if res.Usage != nil && in.requestID != "" {
		if err := p.sqlite.UpdateNodeUsage(in.requestID, res.Usage.InputTokens, res.Usage.CachedInputTokens, res.Usage.OutputTokens); err != nil {
			log.Printf("update node usage %s: %v", in.requestID, err)
		}
	}
	if p.units != nil && res.Usage != nil && res.Usage.InputTokens > 0 && len(in.prompt) > 0 {
		p.observeUnits(in, res.Usage, parent, time.Now())
	}

	if _, err := p.blobs.Save(in.sessionID, in.turnNumber, "raw", in.rawBody); err != nil {
		log.Printf("save raw blob %s/%d: %v", in.sessionID, in.turnNumber, err)
	}
	if !bytes.Equal(in.rawBody, in.forwardBody) {
		if _, err := p.blobs.Save(in.sessionID, in.turnNumber, "optimized", in.forwardBody); err != nil {
			log.Printf("save optimized blob %s/%d: %v", in.sessionID, in.turnNumber, err)
		}
	}
	if len(in.sentBody) > 0 && !bytes.Equal(in.sentBody, in.forwardBody) {
		if _, err := p.blobs.Save(in.sessionID, in.turnNumber, "upstream", in.sentBody); err != nil {
			log.Printf("save upstream blob %s/%d: %v", in.sessionID, in.turnNumber, err)
		}
	}

	dt := in.diffType
	if in.turnNumber > 1 {
		prevData, err := p.blobs.Load(in.sessionID, in.turnNumber-1, "raw")
		if err == nil {
			result := diff.GenerateDiff(prevData, in.rawBody)
			if dt == "" {
				dt = result.DiffType
			}
		}
	}

	previous := p.loadPreviousRequest(in, parent)
	promptKind := ""
	if previous != nil && in.view != nil {
		// The prompt-visible change against the previous turn. http_only
		// (top-level JSON order/whitespace) is recorded but never treated as a
		// miss cause.
		result := promptdiff.Compare(promptview.FromRequest(previous.req), in.view, previous.raw, in.rawBody)
		promptKind = string(result.Kind)
	}
	promptTokens, cachedTokens := 0, 0
	if res.Usage != nil {
		promptTokens = res.Usage.InputTokens
		cachedTokens = res.Usage.CachedInputTokens
	}
	reason := cause.Classify(cause.Input{
		HasPrevious:        parent != nil,
		PromptKind:         promptdiff.Kind(promptKind),
		PromptTokens:       promptTokens,
		CachedTokens:       cachedTokens,
		CacheKnown:         res.HasUsage,
		ProviderMissReason: res.CacheMissReason,
	})

	turn := &types.Turn{
		ID:                      fmt.Sprintf("%s_%d", in.sessionID, in.turnNumber),
		SessionID:               in.sessionID,
		TurnNumber:              in.turnNumber,
		Timestamp:               time.Now(),
		CacheHit:                res.CacheHit(),
		SimulatedHit:            in.simulatedHit,
		PredictedHitTokens:      in.predictedHits,
		PredictedUnitID:         in.predictedUnitID,
		PredictedUnitKind:       in.predictedUnitKind,
		OptimizerMode:           in.optimizerMode,
		OptimizerReason:         in.optimizerReason,
		DiffType:                dt,
		PromptDiffKind:          promptKind,
		CacheReason:             string(reason),
		ProviderCacheMissReason: res.CacheMissReason,
		IdentityInjection:       string(in.identityInjection),
		ResponseID:              res.MessageID,
		TokenUsage:              res.Usage,
	}
	if err := p.sqlite.AppendTurn(turn); err != nil {
		log.Printf("append turn %s: %v", turn.ID, err)
	} else if p.events != nil {
		p.events.Publish(Event{SessionID: turn.SessionID, Turn: turn})
	}

	p.recordDataset(in, res.Usage, previous)
}

// recordDataset offers the completed turn to the training-data recorder. The
// request here is what the model actually saw: an optimizer rewrite is a
// separate field and makes the turn ineligible inside the recorder, so the
// decoded client body is the right source.
func (p *Proxy) recordDataset(in turnBackfill, u *types.Usage, previous *parentRequest) {
	if p.recorder == nil {
		return
	}
	turn := dataset.Turn{
		SessionID:     in.sessionID,
		TurnNumber:    in.turnNumber,
		Provider:      in.provider,
		Model:         in.model,
		Status:        in.status,
		Request:       in.request,
		Reply:         dataset.ExtractReplyOrEmpty(in.provider, in.response, in.streaming),
		Usage:         u,
		OptimizerMode: in.optimizerMode,
		Prompt:        in.prompt,
	}
	if previous != nil {
		turn.Previous = previous.req
		turn.PreviousPrompt = previous.prompt
	}
	reason, err := p.recorder.Record(turn)
	if err != nil {
		log.Printf("dataset record %s/%d: %v", in.sessionID, in.turnNumber, err)
		return
	}
	if reason != "" && reason != dataset.SkipDisabled {
		log.Printf("dataset skip %s/%d: %s", in.sessionID, in.turnNumber, reason)
	}
}

// parentRequest is the decoded DAG parent of a turn: its node (with usage), its
// raw request bytes, and its append-friendly prompt text.
type parentRequest struct {
	node   *types.RequestNode
	req    *types.Request
	raw    []byte
	prompt []byte
}

// loadParentRequest decodes the DAG parent. It returns nil when the parent
// node, blob, or request cannot be read; cause classification then reports a
// first turn instead of inventing evidence.
func (p *Proxy) loadParentRequest(in turnBackfill) *parentRequest {
	if in.parentID == "" {
		return nil
	}
	node, err := p.sqlite.GetNode(in.parentID)
	if err != nil {
		return nil
	}
	raw, err := p.blobs.Load(in.sessionID, node.TurnNumber, "raw")
	if err != nil {
		return nil
	}
	req, err := adapter.Decode(in.provider, raw)
	if err != nil {
		return nil
	}
	return &parentRequest{
		node:   node,
		req:    req,
		raw:    raw,
		prompt: promptview.FromRequest(req).PromptText(),
	}
}

// loadPreviousRequest returns the request one turn earlier in the session: it
// is what the client most likely saw last, so comparing against it explains
// suffix edits and branch rewrites. The DAG parent is only a fallback (and the
// source of cache units) because it is, by definition, a strict prefix and
// would always make the prompt diff look append-only.
func (p *Proxy) loadPreviousRequest(in turnBackfill, fallback *parentRequest) *parentRequest {
	if in.turnNumber <= 1 {
		return fallback
	}
	raw, err := p.blobs.Load(in.sessionID, in.turnNumber-1, "raw")
	if err != nil {
		return fallback
	}
	req, err := adapter.Decode(in.provider, raw)
	if err != nil {
		return fallback
	}
	return &parentRequest{req: req, raw: raw, prompt: promptview.FromRequest(req).PromptText()}
}

// observeUnits records cache prefix units for a completed request: the exact
// request boundary, optional fixed-interval units, the common prefix with the
// DAG parent, and the assistant-output boundary (prompt + generated output).
// Units are best-effort; a failure must never affect the client response.
func (p *Proxy) observeUnits(in turnBackfill, u *types.Usage, parent *parentRequest, now time.Time) {
	if _, err := p.units.ObserveRequest(in.provider, in.model, in.sessionID, in.prompt, u.InputTokens, now); err != nil {
		log.Printf("observe request unit %s: %v", in.requestID, err)
	}
	if _, err := p.units.ObserveFixedIntervals(in.provider, in.model, in.sessionID, in.prompt, u.InputTokens, now); err != nil {
		log.Printf("observe fixed intervals %s: %v", in.requestID, err)
	}
	if parent == nil {
		return
	}
	if _, err := p.units.ObserveCommonPrefix(in.provider, in.model, in.sessionID, parent.prompt, in.prompt, parent.node.PromptTokens, u.InputTokens, now); err != nil {
		log.Printf("observe common prefix %s: %v", in.requestID, err)
	}
	if in.assistantBoundary <= 0 || in.assistantBoundary <= len(parent.prompt) || in.assistantBoundary > len(in.prompt) {
		return
	}
	// The output-boundary token length is anchored to the parent request's
	// prompt tokens plus the parent completion tokens. It is trustworthy only
	// when this request appends to the parent prompt without rewriting it.
	if !bytes.HasPrefix(in.prompt, parent.prompt) || parent.node.PromptTokens <= 0 {
		return
	}
	parentTurn, err := p.sqlite.GetTurn(fmt.Sprintf("%s_%d", in.sessionID, parent.node.TurnNumber))
	if err != nil || parentTurn.TokenUsage == nil || parentTurn.TokenUsage.OutputTokens <= 0 {
		return
	}
	tokenLen := parent.node.PromptTokens + parentTurn.TokenUsage.OutputTokens
	if _, err := p.units.ObserveOutputEnd(in.provider, in.model, in.sessionID, in.prompt, in.assistantBoundary, tokenLen, now); err != nil {
		log.Printf("observe output end %s: %v", in.requestID, err)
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
