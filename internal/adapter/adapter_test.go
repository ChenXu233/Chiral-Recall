package adapter

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func TestOpenAIDecodeRoundTrip(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4o",
		"messages": [
			{"role": "system", "content": "You are helpful"},
			{"role": "user", "content": "Hello"},
			{"role": "assistant", "content": "Hi!"},
			{"role": "user", "content": "Write code"}
		],
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "write_file",
					"description": "Write to a file",
					"parameters": {
						"type": "object",
						"properties": {
							"path": { "type": "string" }
						},
						"required": ["path"]
					}
				}
			}
		],
		"tool_choice": "auto",
		"temperature": 0.7,
		"max_tokens": 1000
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	// Verify model
	if req.Model != "gpt-4o" {
		t.Errorf("Model = %q, want %q", req.Model, "gpt-4o")
	}

	// Verify system extracted
	if req.System != "You are helpful" {
		t.Errorf("System = %q, want %q", req.System, "You are helpful")
	}

	// Verify messages
	if len(req.Messages) != 4 {
		t.Fatalf("Messages count = %d, want 4", len(req.Messages))
	}
	if req.Messages[0].Role != "system" || req.Messages[0].Content != "You are helpful" {
		t.Errorf("Message[0] = %+v", req.Messages[0])
	}
	if req.Messages[1].Role != "user" || req.Messages[1].Content != "Hello" {
		t.Errorf("Message[1] = %+v", req.Messages[1])
	}
	if req.Messages[2].Role != "assistant" || req.Messages[2].Content != "Hi!" {
		t.Errorf("Message[2] = %+v", req.Messages[2])
	}
	if req.Messages[3].Role != "user" || req.Messages[3].Content != "Write code" {
		t.Errorf("Message[3] = %+v", req.Messages[3])
	}

	// Verify tools
	if len(req.Tools) != 1 {
		t.Fatalf("Tools count = %d, want 1", len(req.Tools))
	}
	if req.Tools[0].Name != "write_file" {
		t.Errorf("Tool[0].Name = %q, want %q", req.Tools[0].Name, "write_file")
	}
	// Schema should be the parameters object
	var schema map[string]interface{}
	if err := json.Unmarshal(req.Tools[0].Schema, &schema); err != nil {
		t.Fatalf("Tool.Schema invalid JSON: %v", err)
	}
	if schema["type"] != "object" {
		t.Errorf("Schema type = %v, want object", schema["type"])
	}
	// Raw should preserve full tool def
	if len(req.Tools[0].Raw) == 0 {
		t.Errorf("Tool.Raw is empty")
	}

	// Verify tool_choice
	if string(req.ToolChoice) != `"auto"` {
		t.Errorf("ToolChoice = %s, want %q", string(req.ToolChoice), `"auto"`)
	}

	// Verify params
	paramMap := make(map[string]json.RawMessage)
	for _, p := range req.Params {
		paramMap[p.Key] = p.Value
	}
	if string(paramMap["temperature"]) != "0.7" {
		t.Errorf("Params[temperature] = %s, want 0.7", string(paramMap["temperature"]))
	}
	if string(paramMap["max_tokens"]) != "1000" {
		t.Errorf("Params[max_tokens] = %s, want 1000", string(paramMap["max_tokens"]))
	}

	// Verify Raw preserved
	if len(req.Raw) == 0 {
		t.Errorf("Raw is empty")
	}

	// --- Encode round trip ---
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	// Decode again from encoded
	req2, err := Decode("openai", encoded)
	if err != nil {
		t.Fatalf("Second Decode failed: %v", err)
	}

	// Verify key fields
	if req2.Model != "gpt-4o" {
		t.Errorf("Round-trip Model = %q, want %q", req2.Model, "gpt-4o")
	}
	if req2.System != "You are helpful" {
		t.Errorf("Round-trip System = %q, want %q", req2.System, "You are helpful")
	}
	if len(req2.Messages) != 4 {
		t.Errorf("Round-trip Messages count = %d, want 4", len(req2.Messages))
	}
	if len(req2.Tools) != 1 {
		t.Errorf("Round-trip Tools count = %d, want 1", len(req2.Tools))
	}
	if req2.Tools[0].Name != "write_file" {
		t.Errorf("Round-trip Tool[0].Name = %q", req2.Tools[0].Name)
	}

	// Verify encoded JSON is valid
	var js map[string]interface{}
	if err := json.Unmarshal(encoded, &js); err != nil {
		t.Fatalf("Encoded output invalid JSON: %v", err)
	}
}

func TestAnthropicRoundTrip(t *testing.T) {
	raw := []byte(`{
		"model": "claude-3-opus-20240229",
		"system": "You are helpful",
		"messages": [
			{"role": "user", "content": "Hello"}
		],
		"tools": [
			{
				"name": "write_file",
				"input_schema": {
					"type": "object",
					"properties": {
						"path": { "type": "string" }
					},
					"required": ["path"]
				}
			}
		],
		"max_tokens": 1000,
		"temperature": 0.7
	}`)

	req, err := Decode("anthropic", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	// Verify model
	if req.Model != "claude-3-opus-20240229" {
		t.Errorf("Model = %q, want %q", req.Model, "claude-3-opus-20240229")
	}

	// Verify system
	if req.System != "You are helpful" {
		t.Errorf("System = %q, want %q", req.System, "You are helpful")
	}

	// Verify messages
	if len(req.Messages) != 1 {
		t.Fatalf("Messages count = %d, want 1", len(req.Messages))
	}
	if req.Messages[0].Role != "user" || req.Messages[0].Content != "Hello" {
		t.Errorf("Message[0] = %+v", req.Messages[0])
	}

	// Verify tools
	if len(req.Tools) != 1 {
		t.Fatalf("Tools count = %d, want 1", len(req.Tools))
	}
	if req.Tools[0].Name != "write_file" {
		t.Errorf("Tool[0].Name = %q, want %q", req.Tools[0].Name, "write_file")
	}
	var schema map[string]interface{}
	if err := json.Unmarshal(req.Tools[0].Schema, &schema); err != nil {
		t.Fatalf("Tool.Schema invalid JSON: %v", err)
	}
	if schema["type"] != "object" {
		t.Errorf("Schema type = %v, want object", schema["type"])
	}
	if len(req.Tools[0].Raw) == 0 {
		t.Errorf("Tool.Raw is empty")
	}

	// Verify params
	paramMap := make(map[string]json.RawMessage)
	for _, p := range req.Params {
		paramMap[p.Key] = p.Value
	}
	if string(paramMap["max_tokens"]) != "1000" {
		t.Errorf("Params[max_tokens] = %s, want 1000", string(paramMap["max_tokens"]))
	}
	if string(paramMap["temperature"]) != "0.7" {
		t.Errorf("Params[temperature] = %s, want 0.7", string(paramMap["temperature"]))
	}

	// --- Encode round trip ---
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	req2, err := Decode("anthropic", encoded)
	if err != nil {
		t.Fatalf("Second Decode failed: %v", err)
	}

	if req2.Model != "claude-3-opus-20240229" {
		t.Errorf("Round-trip Model = %q", req2.Model)
	}
	if req2.System != "You are helpful" {
		t.Errorf("Round-trip System = %q", req2.System)
	}
	if len(req2.Tools) != 1 {
		t.Errorf("Round-trip Tools = %d", len(req2.Tools))
	}

	// Verify encoded JSON is valid
	var js map[string]interface{}
	if err := json.Unmarshal(encoded, &js); err != nil {
		t.Fatalf("Encoded output invalid JSON: %v", err)
	}
}

func TestOpenAISystemMessageExtraction(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [
			{"role": "system", "content": "Be concise."},
			{"role": "user", "content": "Explain gravity"}
		]
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if req.System != "Be concise." {
		t.Errorf("System = %q, want %q", req.System, "Be concise.")
	}
}

func TestMultipleSystemMessages(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [
			{"role": "system", "content": "First system."},
			{"role": "system", "content": "Second system."},
			{"role": "user", "content": "Hi"}
		]
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if req.System != "First system.\nSecond system." {
		t.Errorf("System = %q, want joined with newline", req.System)
	}
}

func TestToolDefinitionsPreserved(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [{"role": "user", "content": "Hi"}],
		"tools": [
			{
				"type": "function",
				"function": {
					"name": "read_file",
					"description": "Read a file",
					"parameters": {
						"type": "object",
						"properties": {
							"path": { "type": "string" }
						},
						"required": ["path"]
					}
				}
			},
			{
				"type": "function",
				"function": {
					"name": "list_dir",
					"description": "List directory",
					"parameters": {
						"type": "object",
						"properties": {
							"dir": { "type": "string" }
						},
						"required": ["dir"]
					}
				}
			}
		]
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if len(req.Tools) != 2 {
		t.Fatalf("Tools = %d, want 2", len(req.Tools))
	}

	if req.Tools[0].Name != "read_file" {
		t.Errorf("Tool[0].Name = %q", req.Tools[0].Name)
	}
	if req.Tools[1].Name != "list_dir" {
		t.Errorf("Tool[1].Name = %q", req.Tools[1].Name)
	}

	// Check Raw populated for both
	if len(req.Tools[0].Raw) == 0 {
		t.Errorf("Tool[0].Raw is empty")
	}
	if len(req.Tools[1].Raw) == 0 {
		t.Errorf("Tool[1].Raw is empty")
	}

	// Check Schema for both has "type": "object"
	var s0, s1 map[string]interface{}
	if err := json.Unmarshal(req.Tools[0].Schema, &s0); err != nil {
		t.Errorf("Tool[0].Schema invalid: %v", err)
	}
	if err := json.Unmarshal(req.Tools[1].Schema, &s1); err != nil {
		t.Errorf("Tool[1].Schema invalid: %v", err)
	}
	if s0["type"] != "object" {
		t.Errorf("Tool[0].Schema.type = %v", s0["type"])
	}
	if s1["type"] != "object" {
		t.Errorf("Tool[1].Schema.type = %v", s1["type"])
	}
}

func TestAnthropicToolDefinitionsPreserved(t *testing.T) {
	raw := []byte(`{
		"model": "claude-3",
		"messages": [{"role": "user", "content": "Hi"}],
		"tools": [
			{
				"name": "search",
				"description": "Search the web",
				"input_schema": {
					"type": "object",
					"properties": {
						"query": { "type": "string" }
					},
					"required": ["query"]
				}
			}
		]
	}`)

	req, err := Decode("anthropic", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if len(req.Tools) != 1 {
		t.Fatalf("Tools = %d, want 1", len(req.Tools))
	}

	if req.Tools[0].Name != "search" {
		t.Errorf("Tool.Name = %q", req.Tools[0].Name)
	}

	var schema map[string]interface{}
	if err := json.Unmarshal(req.Tools[0].Schema, &schema); err != nil {
		t.Fatalf("Schema invalid: %v", err)
	}
	if schema["type"] != "object" {
		t.Errorf("Schema.type = %v", schema["type"])
	}
	if len(req.Tools[0].Raw) == 0 {
		t.Errorf("Tool.Raw is empty")
	}
}

func TestParamsOrderPreserved(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [{"role": "user", "content": "Hi"}],
		"temperature": 0.5,
		"max_tokens": 500,
		"top_p": 0.9,
		"frequency_penalty": 0.0
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	// Check that params are in input order
	expectedKeys := []string{"temperature", "max_tokens", "top_p", "frequency_penalty"}
	if len(req.Params) != len(expectedKeys) {
		t.Fatalf("Params count = %d, want %d", len(req.Params), len(expectedKeys))
	}
	for i, p := range req.Params {
		if p.Key != expectedKeys[i] {
			t.Errorf("Params[%d].Key = %q, want %q", i, p.Key, expectedKeys[i])
		}
	}
}

func TestMissingOptionalFields(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [{"role": "user", "content": "Hi"}]
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if req.Model != "gpt-4" {
		t.Errorf("Model = %q", req.Model)
	}
	if req.System != "" {
		t.Errorf("System = %q, want empty", req.System)
	}
	if len(req.Tools) != 0 {
		t.Errorf("Tools = %d, want 0", len(req.Tools))
	}
	if req.ToolChoice != nil {
		t.Errorf("ToolChoice = %s, want nil", string(req.ToolChoice))
	}
	if len(req.Params) != 0 {
		t.Errorf("Params = %d, want 0", len(req.Params))
	}

	// Encode and decode again
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}

	var js map[string]interface{}
	if err := json.Unmarshal(encoded, &js); err != nil {
		t.Fatalf("Encoded JSON invalid: %v", err)
	}
}

func TestUnknownProvider(t *testing.T) {
	_, err := Decode("unknown", []byte(`{"model": "x"}`))
	if err == nil {
		t.Fatal("Expected error for unknown provider")
	}
}

func TestUnknownProviderEncode(t *testing.T) {
	req := &types.Request{Provider: "unknown", Raw: []byte(`{}`)}
	_, err := Encode(req)
	if err == nil {
		t.Fatal("Expected error for unknown provider")
	}
}

func TestExtraFieldsPreserved(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [{"role": "user", "content": "Hi"}],
		"temperature": 0.5,
		"seed": 42,
		"user": "abc-123"
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	// seed and user should be in Params (temperature, seed, user are all extra fields beyond model/messages)
	keys := make(map[string]bool)
	for _, p := range req.Params {
		keys[p.Key] = true
	}
	if !keys["seed"] {
		t.Errorf("seed not in params")
	}
	if !keys["user"] {
		t.Errorf("user not in params")
	}
}

func TestOpenAIMultiContentMessages(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": [
			{
				"role": "user",
				"content": [
					{"type": "text", "text": "What's in this image?"},
					{"type": "image_url", "image_url": {"url": "https://example.com/img.png"}}
				]
			}
		]
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if len(req.Messages) != 1 {
		t.Fatalf("Messages = %d", len(req.Messages))
	}

	// content should be preserved as-is (json.RawMessage)
	switch c := req.Messages[0].Content.(type) {
	case json.RawMessage:
		var items []interface{}
		if err := json.Unmarshal(c, &items); err != nil {
			t.Errorf("Content is not a JSON array: %v", err)
		}
		if len(items) != 2 {
			t.Errorf("Content blocks = %d, want 2", len(items))
		}
	default:
		t.Errorf("Content type = %T, want json.RawMessage", c)
	}
}

func TestEmptyMessages(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-4",
		"messages": []
	}`)

	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if len(req.Messages) != 0 {
		t.Errorf("Messages = %d, want 0", len(req.Messages))
	}
	if req.System != "" {
		t.Errorf("System = %q, want empty", req.System)
	}
}

func TestOpenAIToolCallRoundTrip(t *testing.T) {
	raw := []byte(`{"model":"gpt-4","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"lookup","arguments":"{\\\"q\\\":\\\"x\\\"}"}}]},{"role":"tool","tool_call_id":"call_1","content":"result"}]}`)
	req, err := Decode("openai", raw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d: %s", len(decoded.Messages), encoded)
	}
	if _, ok := decoded.Messages[0]["tool_calls"]; !ok {
		t.Fatalf("tool_calls lost: %s", encoded)
	}
	if _, ok := decoded.Messages[1]["tool_call_id"]; !ok {
		t.Fatalf("tool_call_id lost: %s", encoded)
	}
}

func TestAnthropicToolBlockRoundTrip(t *testing.T) {
	raw := []byte(`{"model":"claude","max_tokens":10,"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"q":"x"}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"result"}]}]}`)
	req, err := Decode("anthropic", raw)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Messages []struct {
			Content []map[string]json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Messages) != 2 || len(decoded.Messages[0].Content) != 1 {
		t.Fatalf("tool blocks lost: %s", encoded)
	}
	if _, ok := decoded.Messages[0].Content[0]["tool_use"]; !ok {
		// The block type is under "type"; verify it is tool_use.
		var typeValue string
		_ = json.Unmarshal(decoded.Messages[0].Content[0]["type"], &typeValue)
		if typeValue != "tool_use" {
			t.Fatalf("tool_use block lost: %s", encoded)
		}
	}
}

// A reorder-only change must stay reorder-only on the way out: rebuilding tool
// definitions through a map reorders keys and escapes HTML characters, which
// showed up as "tools_definition_changed" in the optimizer preview.
func TestEncodeKeepsToolBytesForReorder(t *testing.T) {
	raw := `{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[` +
		`{"type":"function","function":{"description":"a & b < c","name":"grep","parameters":{"type":"object","properties":{"pattern":{"type":"string"}},"required":["pattern"]}}},` +
		`{"type":"function","function":{"name":"read_file","parameters":{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}}}]}`

	req, err := Decode("openai", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	req.Tools[0], req.Tools[1] = req.Tools[1], req.Tools[0]

	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if strings.Contains(string(encoded), `\u0026`) || strings.Contains(string(encoded), `\u003c`) {
		t.Fatalf("HTML-escaped tool bytes: %s", encoded)
	}
	if !strings.Contains(string(encoded), `"description":"a & b < c"`) {
		t.Fatalf("tool description not preserved verbatim: %s", encoded)
	}
}

// An edited schema must go through the rebuild path and carry the new schema.
func TestEncodeRebuildsChangedTool(t *testing.T) {
	raw := `{"model":"m","messages":[],"tools":[{"type":"function","function":{"name":"grep","parameters":{"type":"object","properties":{}}}}]}`
	req, err := Decode("openai", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	req.Tools[0].Schema = json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"}}}`)

	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	var out struct {
		Tools []struct {
			Function struct {
				Name       string          `json:"name"`
				Parameters json.RawMessage `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("encoded output invalid JSON: %v", err)
	}
	if len(out.Tools) != 1 || out.Tools[0].Function.Name != "grep" {
		t.Fatalf("tool lost: %s", encoded)
	}
	if !strings.Contains(string(out.Tools[0].Function.Parameters), `"pattern"`) {
		t.Fatalf("new schema not written: %s", encoded)
	}
}

// Anthropic tools take the same verbatim route; input_schema is the schema field.
func TestEncodeKeepsAnthropicToolBytes(t *testing.T) {
	raw := `{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[` +
		`{"description":"a & b","input_schema":{"type":"object","properties":{}},"name":"grep"},` +
		`{"name":"read_file","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}]}`
	req, err := Decode("anthropic", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	req.Tools[0], req.Tools[1] = req.Tools[1], req.Tools[0]
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if strings.Contains(string(encoded), `\u0026`) {
		t.Fatalf("HTML-escaped tool bytes: %s", encoded)
	}
	if !strings.Contains(string(encoded), `"description":"a & b"`) {
		t.Fatalf("tool description not preserved: %s", encoded)
	}
}

// A pretty-printed body must stay pretty-printed; compacting it rewrites every
// byte and throws away the cache prefix the reorder was meant to recover.
func TestEncodeKeepsLayout(t *testing.T) {
	raw := `{
  "model": "m",
  "messages": [
    {
      "role": "user",
      "content": "hi"
    }
  ],
  "tools": [
    {
      "type": "function",
      "function": {
        "name": "grep",
        "parameters": {
          "type": "object"
        }
      }
    }
  ]
}`
	req, err := Decode("openai", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if string(encoded) != raw {
		t.Fatalf("layout not preserved:\nwant %s\ngot  %s", raw, encoded)
	}
}

// A compact body must stay compact — no gratuitous pretty-printing.
func TestEncodeKeepsCompactLayout(t *testing.T) {
	raw := `{"model":"m","messages":[{"role":"user","content":"hi"}]}`
	req, err := Decode("openai", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if string(encoded) != raw {
		t.Fatalf("compact layout not preserved: %s", encoded)
	}
}

// Top-level key order is part of the body: reordering it truncates the cache
// prefix at the first moved key, so encode must follow the order it decoded.
func TestEncodeKeepsKeyOrder(t *testing.T) {
	raw := `{"stream":false,"system":"s","messages":[{"role":"user","content":"hi"}],"model":"m"}`
	req, err := Decode("openai", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if string(encoded) != raw {
		t.Fatalf("key order not preserved:\nwant %s\ngot  %s", raw, encoded)
	}
}

// Namespaced tools are the shape Anthropic actually receives; make sure they
// round-trip too.
func TestAnthropicEncodeKeepsLayoutAndOrder(t *testing.T) {
	raw := `{"system":"s","tools":[{"name":"grep","description":"a & b","input_schema":{"type":"object"}}],"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":16}`
	req, err := Decode("anthropic", []byte(raw))
	if err != nil {
		t.Fatalf("Decode failed: %v", err)
	}
	encoded, err := Encode(req)
	if err != nil {
		t.Fatalf("Encode failed: %v", err)
	}
	if string(encoded) != raw {
		t.Fatalf("anthropic round trip changed bytes:\nwant %s\ngot  %s", raw, encoded)
	}
}
