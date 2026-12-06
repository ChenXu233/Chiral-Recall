package types

import "time"

// RequestNode is one prompt occurrence in the request-prefix DAG.
type RequestNode struct {
	RequestID      string    `json:"request_id"`
	SessionID      string    `json:"session_id"`
	ParentID       string    `json:"parent_id,omitempty"`
	BranchID       string    `json:"branch_id"`
	TurnNumber     int       `json:"turn_number"`
	PromptHash     string    `json:"prompt_hash"`
	PromptTokens   int       `json:"prompt_tokens,omitempty"`
	CacheHitTokens int       `json:"cache_hit_tokens,omitempty"`
	OutputTokens   int       `json:"output_tokens,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}
