package types

import (
	"encoding/json"
)

// Request is the internal standard format for both OpenAI and Anthropic.
type Request struct {
	Provider   string // "openai" | "anthropic"
	Model      string
	System     string
	Messages   []Message
	Tools      []Tool
	ToolChoice json.RawMessage // preserved bytes
	Params     []Param         // ordered key-value pairs
	KeyOrder   []string        // top-level keys in the order they arrived
	Raw        json.RawMessage // original request bytes — truth for diff
	Stream     bool            // parsed from the top-level "stream" field
}

// Message represents a single message in the conversation.
type Message struct {
	Role    string          // system | user | assistant | tool
	Content interface{}     // string | []ContentBlock
	Raw     json.RawMessage `json:"raw,omitempty"` // original message object; preserves tool_calls/tool_result
}

// Tool represents a tool/function definition in the request.
type Tool struct {
	Name   string
	Schema json.RawMessage // parameters schema, as-is
	Raw    json.RawMessage // original tool definition bytes
}

// Param is an ordered key-value parameter.
type Param struct {
	Key   string
	Value json.RawMessage
}
