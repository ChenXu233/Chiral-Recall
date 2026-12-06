package usage

import (
	"bytes"
	"encoding/json"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Result is the normalized token/cache information extracted from an upstream
// response. Usage is nil when the provider did not report usage at all.
type Result struct {
	Usage           *types.Usage
	HasUsage        bool
	MessageID       string
	CacheMissReason string
}

// Parse extracts usage from a JSON response or an SSE stream.
func Parse(provider string, body []byte, streaming bool) Result {
	if len(body) == 0 {
		return Result{}
	}
	if streaming {
		return parseSSE(provider, body)
	}
	return parseJSON(provider, body)
}

// CacheHit returns nil when usage is unknown, true when at least one prompt
// token came from cache, and false when usage was reported with no cache read.
func (r Result) CacheHit() *bool {
	if !r.HasUsage {
		return nil
	}
	hit := r.Usage.CachedInputTokens > 0
	return &hit
}

func parseJSON(provider string, body []byte) Result {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return Result{}
	}

	res := Result{}
	if raw, ok := root["id"]; ok {
		_ = json.Unmarshal(raw, &res.MessageID)
	}
	if raw, ok := root["diagnostics"]; ok {
		res.CacheMissReason = cacheMissReason(raw)
	}
	if raw, ok := root["response"]; ok {
		// Responses API shape: { response: { id, usage, ... } }
		var nested map[string]json.RawMessage
		if json.Unmarshal(raw, &nested) == nil {
			if rawID, ok := nested["id"]; ok {
				_ = json.Unmarshal(rawID, &res.MessageID)
			}
			if rawUsage, ok := nested["usage"]; ok {
				res.Usage, res.HasUsage = parseUsageObject(provider, rawUsage)
			}
		}
	}

	rawUsage, ok := root["usage"]
	if !ok {
		return res
	}
	u, has := parseUsageObject(provider, rawUsage)
	if has {
		res.Usage, res.HasUsage = u, true
	}
	return res
}

func parseSSE(provider string, body []byte) Result {
	res := Result{}
	body = bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))

	for _, block := range bytes.Split(body, []byte("\n\n")) {
		data := sseData(block)
		if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
			continue
		}
		var root map[string]json.RawMessage
		if err := json.Unmarshal(data, &root); err != nil {
			// Some compatible servers emit a non-JSON keep-alive payload.
			continue
		}

		if raw, ok := root["id"]; ok && res.MessageID == "" {
			_ = json.Unmarshal(raw, &res.MessageID)
		}
		if raw, ok := root["diagnostics"]; ok {
			if reason := cacheMissReason(raw); reason != "" {
				res.CacheMissReason = reason
			}
		}

		// Anthropic: {"type":"message_start","message":{"id":...,"usage":{...}}}
		if raw, ok := root["message"]; ok {
			var msg map[string]json.RawMessage
			if json.Unmarshal(raw, &msg) == nil {
				if rawID, ok := msg["id"]; ok && res.MessageID == "" {
					_ = json.Unmarshal(rawID, &res.MessageID)
				}
				if rawUsage, ok := msg["usage"]; ok {
					if u, has := parseUsageObject(provider, rawUsage); has {
						res.Usage = mergeUsage(res.Usage, u)
						res.HasUsage = true
					}
				}
			}
		}

		// OpenAI: usage appears on the final chunk; Anthropic message_delta:
		// usage contains output_tokens (and sometimes cache fields).
		if rawUsage, ok := root["usage"]; ok {
			if u, has := parseUsageObject(provider, rawUsage); has {
				res.Usage = mergeUsage(res.Usage, u)
				res.HasUsage = true
			}
		}
	}
	return res
}

func sseData(block []byte) []byte {
	var data []byte
	for _, line := range bytes.Split(block, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		val := bytes.TrimSpace(line[len("data:"):])
		if len(data) > 0 {
			data = append(data, '\n')
		}
		data = append(data, val...)
	}
	return data
}

func cacheMissReason(raw json.RawMessage) string {
	var d struct {
		CacheMissReason string `json:"cache_miss_reason"`
	}
	if json.Unmarshal(raw, &d) == nil {
		return d.CacheMissReason
	}
	return ""
}

func mergeUsage(dst, src *types.Usage) *types.Usage {
	if src == nil {
		return dst
	}
	if dst == nil {
		return src
	}
	if src.InputTokens > 0 {
		dst.InputTokens = src.InputTokens
	}
	if src.OutputTokens > 0 {
		dst.OutputTokens = src.OutputTokens
	}
	if src.CachedInputTokens > 0 {
		dst.CachedInputTokens = src.CachedInputTokens
	}
	if src.CacheCreationInputTokens > 0 {
		dst.CacheCreationInputTokens = src.CacheCreationInputTokens
	}
	return dst
}

func parseUsageObject(provider string, raw json.RawMessage) (*types.Usage, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, false
	}

	u := &types.Usage{}
	present := false

	prompt, hasPrompt := readInt(m, "prompt_tokens")
	input, hasInput := readInt(m, "input_tokens")
	completion, hasCompletion := readInt(m, "completion_tokens")
	output, hasOutput := readInt(m, "output_tokens")
	cacheRead, hasCacheRead := readInt(m, "cache_read_input_tokens")
	cacheCreation, hasCacheCreation := readInt(m, "cache_creation_input_tokens")
	legacyCached, hasLegacyCached := readInt(m, "cached_tokens")
	deepseekHit, hasDeepSeekHit := readInt(m, "prompt_cache_hit_tokens")
	deepseekMiss, hasDeepSeekMiss := readInt(m, "prompt_cache_miss_tokens")

	cached := 0
	hasCached := false
	if hasDeepSeekHit {
		cached, hasCached = deepseekHit, true
	}
	if !hasCached && hasLegacyCached {
		cached, hasCached = legacyCached, true
	}
	if details, ok := m["prompt_tokens_details"]; ok {
		if v, ok := readIntFromRaw(details, "cached_tokens"); ok {
			cached, hasCached = v, true
		}
	}
	if details, ok := m["input_tokens_details"]; ok {
		if v, ok := readIntFromRaw(details, "cached_tokens"); ok {
			cached, hasCached = v, true
		}
	}
	if hasCacheRead {
		cached, hasCached = cacheRead, true
	}

	if hasPrompt {
		u.InputTokens = prompt
		present = true
	} else if hasInput {
		u.InputTokens = input
		if provider == "anthropic" {
			// Anthropic's input_tokens excludes cache read/write tokens.
			u.InputTokens += cacheRead + cacheCreation
		}
		present = true
	} else if hasDeepSeekHit || hasDeepSeekMiss {
		u.InputTokens = deepseekHit + deepseekMiss
		present = true
	}

	if hasCompletion {
		u.OutputTokens = completion
		present = true
	} else if hasOutput {
		u.OutputTokens = output
		present = true
	}

	if hasCached {
		u.CachedInputTokens = cached
		present = true
	}
	if hasCacheCreation {
		u.CacheCreationInputTokens = cacheCreation
		present = true
	}

	if !present {
		return nil, false
	}
	return u, true
}

func readInt(m map[string]json.RawMessage, key string) (int, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, false
	}
	return readIntFromRaw(raw, "")
}

func readIntFromRaw(raw json.RawMessage, key string) (int, bool) {
	if key != "" {
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(raw, &nested); err != nil {
			return 0, false
		}
		raw, ok := nested[key]
		if !ok {
			return 0, false
		}
		return readIntFromRaw(raw, "")
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		var f float64
		if err := json.Unmarshal(raw, &f); err != nil {
			return 0, false
		}
		return int(f), true
	}
	return int(n), true
}
