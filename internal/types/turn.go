package types

import (
	"time"
)

// Session represents a recorded proxy session with cache diagnostics.
type Session struct {
	ID           string `json:"id"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	TurnCount    int    `json:"turn_count"`
	CacheHits    int    `json:"cache_hits"`
	CacheMisses  int    `json:"cache_misses"`
	CacheUnknown int    `json:"cache_unknown"`
	// ClientQuality describes how reliable the client-provided conversation
	// alias is: absent | valid | unstable | conflict | fake.
	ClientQuality            string    `json:"client_quality,omitempty"`
	ClientAliases            int       `json:"client_aliases,omitempty"`
	ClientConflicts          int       `json:"client_conflicts,omitempty"`
	InputTokens              int       `json:"input_tokens"`
	OutputTokens             int       `json:"output_tokens"`
	CachedInputTokens        int       `json:"cached_input_tokens"`
	CacheCreationInputTokens int       `json:"cache_creation_input_tokens"`
	CreatedAt                time.Time `json:"created_at"`
	UpdatedAt                time.Time `json:"updated_at"`
}

// Turn represents a single request-response turn within a session.
type Turn struct {
	ID                 string    `json:"id"`
	SessionID          string    `json:"session_id"`
	TurnNumber         int       `json:"turn_number"`
	Timestamp          time.Time `json:"timestamp"`
	CacheHit           *bool     `json:"cache_hit"` // nil until response backfilled
	SimulatedHit       bool      `json:"simulated_hit"`
	PredictedHitTokens int       `json:"predicted_hit_tokens"`
	PredictedUnitID    string    `json:"predicted_unit_id,omitempty"`
	PredictedUnitKind  string    `json:"predicted_unit_kind,omitempty"`
	OptimizerMode      string    `json:"optimizer_mode,omitempty"`
	OptimizerReason    string    `json:"optimizer_reason,omitempty"`
	DiffType           string    `json:"diff_type,omitempty"`
	// PromptDiffKind is the prompt-visible change against the DAG parent.
	PromptDiffKind string `json:"prompt_diff_kind,omitempty"`
	// CacheReason explains this turn's cache outcome; see internal/cause.
	CacheReason string `json:"cache_reason,omitempty"`
	// ProviderCacheMissReason is the upstream's own diagnostics text, when present.
	ProviderCacheMissReason string `json:"provider_cache_miss_reason,omitempty"`
	// IdentityInjection records which provider identity mechanism was filled.
	IdentityInjection string `json:"identity_injection,omitempty"`
	// ResponseID is the upstream message/response ID (msg_..., chatcmpl-...).
	ResponseID string `json:"response_id,omitempty"`
	TokenUsage *Usage `json:"token_usage,omitempty"`
}

// Usage holds token consumption for a turn.
type Usage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CachedInputTokens        int `json:"cached_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
}
