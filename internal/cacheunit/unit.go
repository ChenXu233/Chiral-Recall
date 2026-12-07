package cacheunit

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// Kind is the provider-side reason a cache prefix unit exists.
type Kind string

const (
	KindRequestEnd    Kind = "request_end"
	KindOutputEnd     Kind = "output_end"
	KindCommonPrefix  Kind = "common_prefix"
	KindFixedInterval Kind = "fixed_interval"
)

// Confidence describes how the unit's token length was obtained.
type Confidence string

const (
	Exact       Confidence = "exact"
	Anchored    Confidence = "anchored"
	Approximate Confidence = "approximate"
)

// Unit is a persisted cache prefix unit. Bytes is the canonical prompt prefix;
// TokenLen is the provider-reported or estimated token length.
type Unit struct {
	UnitID     string     `json:"unit_id"`
	SessionID  string     `json:"session_id,omitempty"`
	Provider   string     `json:"provider"`
	Model      string     `json:"model"`
	Kind       Kind       `json:"kind"`
	TokenLen   int        `json:"token_len"`
	Bytes      []byte     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	Confidence Confidence `json:"confidence"`
}

// Rule gates a prediction with what the provider will actually cache. Zero
// fields mean "no constraint": an unknown rule must not silently suppress a
// predicted hit.
type Rule struct {
	// BlockTokens quantizes estimated (not measured) hits to the provider's
	// block granularity.
	BlockTokens int
	// MinCacheTokens rejects hits shorter than the provider's minimum: it
	// cannot have cached a prefix that short.
	MinCacheTokens int
	// ExactHits says the provider reports exact cached lengths, so an estimate
	// must not be rounded down to a block it does not have.
	ExactHits bool
}

// Prediction is the local estimate for one request.
type Prediction struct {
	HitTokens  int        `json:"hit_tokens"`
	MissTokens int        `json:"miss_tokens"`
	UnitID     string     `json:"unit_id,omitempty"`
	Kind       Kind       `json:"kind,omitempty"`
	Confidence Confidence `json:"confidence,omitempty"`
}

// Store persists cache units. SQLiteStore implements it.
type Store interface {
	SaveUnit(unit *Unit) error
	ListUnits(provider, model string, now time.Time) ([]*Unit, error)
}

// Model is the local predictor for DeepSeek-style unit-based prefix caching.
type Model struct {
	store          Store
	ttl            time.Duration
	minCommonBytes int
	interval       int // fixed-interval token step; 0 disables fixed-interval units
	maxInterval    int // cap on fixed-interval units contributed by one request
}

// New creates a unit model. ttl <= 0 defaults to 6 hours.
func New(store Store, ttl time.Duration) *Model {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &Model{store: store, ttl: ttl, minCommonBytes: 256, maxInterval: 8}
}

// SetMinCommonBytes changes the minimum byte length for a common-prefix unit.
func (m *Model) SetMinCommonBytes(n int) {
	if n > 0 {
		m.minCommonBytes = n
	}
}

// SetInterval enables fixed-interval cache units at multiples of the given
// token step. n <= 0 disables them, which is the default because providers do
// not publish their block size. Calibration can suggest a value.
func (m *Model) SetInterval(n int) {
	if n > 0 {
		m.interval = n
	} else {
		m.interval = 0
	}
}

// SetMaxIntervalUnits caps how many fixed-interval units one request records.
// Boundaries are taken from the start of the prompt: later boundaries are
// already covered by the exact request_end unit and by longer units.
func (m *Model) SetMaxIntervalUnits(n int) {
	if n > 0 {
		m.maxInterval = n
	}
}

// Predict returns the longest active unit that is a prefix of prompt.
func (m *Model) Predict(provider, model string, prompt []byte, promptTokens int, now time.Time) Prediction {
	return m.PredictWith(provider, model, prompt, promptTokens, Rule{}, now)
}

// PredictWith is Predict gated by the provider's cache rule. Measured units
// (confidence exact) are trusted as reported; estimated units are quantized to
// the block size, because an estimate cannot claim a granularity the provider
// does not have.
func (m *Model) PredictWith(provider, model string, prompt []byte, promptTokens int, rule Rule, now time.Time) Prediction {
	if m == nil || m.store == nil || len(prompt) == 0 {
		return Prediction{}
	}
	units, err := m.store.ListUnits(provider, model, now)
	if err != nil {
		return Prediction{}
	}
	best := Prediction{}
	for _, unit := range units {
		if unit.TokenLen <= 0 || len(unit.Bytes) == 0 || len(unit.Bytes) > len(prompt) {
			continue
		}
		if !bytes.HasPrefix(prompt, unit.Bytes) {
			continue
		}
		if unit.TokenLen > best.HitTokens {
			best.HitTokens = unit.TokenLen
			best.UnitID = unit.UnitID
			best.Kind = unit.Kind
			best.Confidence = unit.Confidence
		}
	}
	if best.HitTokens > 0 && rule.BlockTokens > 0 && !rule.ExactHits && best.Confidence != Exact {
		best.HitTokens = quantize(best.HitTokens, rule.BlockTokens, rule.MinCacheTokens)
		if best.HitTokens == 0 {
			return Prediction{}
		}
	}
	// A prefix shorter than the provider's minimum is never cached, so a
	// matching unit that short proves nothing.
	if best.HitTokens > 0 && rule.MinCacheTokens > 0 && best.HitTokens < rule.MinCacheTokens {
		return Prediction{}
	}
	if promptTokens > 0 {
		if best.HitTokens > promptTokens {
			best.HitTokens = promptTokens
		}
		best.MissTokens = promptTokens - best.HitTokens
		if best.MissTokens < 0 {
			best.MissTokens = 0
		}
	}
	return best
}

// quantize rounds an estimated hit down to the provider's block granularity.
// OpenAI only rounds the part above the minimum: "cache hits after the first
// 1024 tokens occur in 128-token increments", so a 1150-token prefix hits 1024
// and only multiples of 128 after that count. Rounding the whole value to a
// block instead would report 1024 for 1150 and 1152 for 1151, inventing
// granularity below the minimum that the provider does not have.
func quantize(tokens, block, minimum int) int {
	if block <= 0 {
		return tokens
	}
	if minimum > 0 && tokens < minimum {
		return 0
	}
	base := 0
	if minimum > 0 {
		base = minimum
	}
	rest := tokens - base
	if rest <= 0 {
		return tokens
	}
	return base + rest/block*block
}

// ObserveRequest records the full prompt as a request-boundary unit. TokenLen
// comes from the provider's prompt_tokens, so this unit is exact.
func (m *Model) ObserveRequest(provider, model, sessionID string, prompt []byte, promptTokens int, now time.Time) (*Unit, error) {
	if m == nil || m.store == nil || len(prompt) == 0 || promptTokens <= 0 {
		return nil, nil
	}
	unit := &Unit{
		UnitID:     makeUnitID(KindRequestEnd, provider, model, prompt),
		SessionID:  sessionID,
		Provider:   provider,
		Model:      model,
		Kind:       KindRequestEnd,
		TokenLen:   promptTokens,
		Bytes:      append([]byte(nil), prompt...),
		CreatedAt:  now,
		ExpiresAt:  now.Add(m.ttl),
		Confidence: Exact,
	}
	if err := m.store.SaveUnit(unit); err != nil {
		return nil, err
	}
	return unit, nil
}

// ObserveCommonPrefix records a common prefix unit when two prompts share a
// long prefix. This models provider-side common-prefix detection (the
// A+B / A+C => A case).
func (m *Model) ObserveCommonPrefix(provider, model, sessionID string, a, b []byte, aTokens, bTokens int, now time.Time) (*Unit, error) {
	if m == nil || m.store == nil || len(a) == 0 || len(b) == 0 {
		return nil, nil
	}
	common := commonPrefix(a, b)
	if len(common) < m.minCommonBytes {
		return nil, nil
	}
	tokens := estimateTokens(common, a, aTokens)
	if tokens <= 0 {
		tokens = estimateTokens(common, b, bTokens)
	}
	if tokens <= 0 {
		return nil, nil
	}
	unit := &Unit{
		UnitID:     makeUnitID(KindCommonPrefix, provider, model, common),
		SessionID:  sessionID,
		Provider:   provider,
		Model:      model,
		Kind:       KindCommonPrefix,
		TokenLen:   tokens,
		Bytes:      append([]byte(nil), common...),
		CreatedAt:  now,
		ExpiresAt:  now.Add(m.ttl),
		Confidence: Anchored,
	}
	if err := m.store.SaveUnit(unit); err != nil {
		return nil, err
	}
	return unit, nil
}

// ObserveOutputEnd records the prefix that ends at the assistant-output
// boundary of a conversation (prompt + model output). The caller supplies the
// byte boundary inside prompt and the anchored token length (parent prompt
// tokens + parent completion tokens), so the unit is anchored rather than
// exact: client-side re-rendering of the assistant message can retokenize.
func (m *Model) ObserveOutputEnd(provider, model, sessionID string, prompt []byte, boundaryBytes, tokenLen int, now time.Time) (*Unit, error) {
	if m == nil || m.store == nil {
		return nil, nil
	}
	if boundaryBytes <= 0 || boundaryBytes > len(prompt) || tokenLen <= 0 {
		return nil, nil
	}
	prefix := append([]byte(nil), prompt[:boundaryBytes]...)
	unit := &Unit{
		UnitID:     makeUnitID(KindOutputEnd, provider, model, prefix),
		SessionID:  sessionID,
		Provider:   provider,
		Model:      model,
		Kind:       KindOutputEnd,
		TokenLen:   tokenLen,
		Bytes:      prefix,
		CreatedAt:  now,
		ExpiresAt:  now.Add(m.ttl),
		Confidence: Anchored,
	}
	if err := m.store.SaveUnit(unit); err != nil {
		return nil, err
	}
	return unit, nil
}

// ObserveFixedIntervals records cache units at fixed token intervals of an
// observed prompt. Providers that segment their cache into fixed-size blocks
// persist such units even when no request boundary falls there; because the
// block size is not published, these units are approximate. Boundaries are
// taken from the start of the prompt and capped at maxInterval units: later
// boundaries are already represented by the exact request_end unit.
func (m *Model) ObserveFixedIntervals(provider, model, sessionID string, prompt []byte, promptTokens int, now time.Time) ([]*Unit, error) {
	if m == nil || m.store == nil || m.interval <= 0 || len(prompt) == 0 || promptTokens <= 0 {
		return nil, nil
	}
	var units []*Unit
	for step := 1; step*m.interval <= promptTokens && len(units) < m.maxInterval; step++ {
		tokens := step * m.interval
		offset := len(prompt) * tokens / promptTokens
		if offset <= 0 || offset >= len(prompt) {
			continue
		}
		prefix := append([]byte(nil), prompt[:offset]...)
		units = append(units, &Unit{
			UnitID:     makeUnitID(KindFixedInterval, provider, model, prefix),
			SessionID:  sessionID,
			Provider:   provider,
			Model:      model,
			Kind:       KindFixedInterval,
			TokenLen:   tokens,
			Bytes:      prefix,
			CreatedAt:  now,
			ExpiresAt:  now.Add(m.ttl),
			Confidence: Approximate,
		})
	}
	for _, unit := range units {
		if err := m.store.SaveUnit(unit); err != nil {
			return units, err
		}
	}
	return units, nil
}

func estimateTokens(common, source []byte, sourceTokens int) int {
	if sourceTokens <= 0 || len(source) == 0 {
		return 0
	}
	tokens := sourceTokens * len(common) / len(source)
	if tokens <= 0 {
		return 1
	}
	return tokens
}

func commonPrefix(a, b []byte) []byte {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	i := 0
	for i < max && a[i] == b[i] {
		i++
	}
	return a[:i]
}

func makeUnitID(kind Kind, provider, model string, bytes []byte) string {
	h := sha256.New()
	h.Write([]byte(string(kind)))
	h.Write([]byte{0})
	h.Write([]byte(provider))
	h.Write([]byte{0})
	h.Write([]byte(model))
	h.Write([]byte{0})
	h.Write(bytes)
	return "unit_" + hex.EncodeToString(h.Sum(nil))[:24]
}
