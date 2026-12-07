// Package identity propagates the proxy's local session identity upstream when
// the provider has a real identity mechanism. Providers without one (DeepSeek)
// must not receive extra fields: prefix caching does not use them, and unknown
// fields can be rejected by strict gateways.
package identity

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// Provider is the upstream's identity mechanism family.
type Provider string

const (
	ProviderUnknown   Provider = "unknown"
	ProviderDeepSeek  Provider = "deepseek"
	ProviderOpenAI    Provider = "openai"
	ProviderXAI       Provider = "xai"
	ProviderAnthropic Provider = "anthropic"
)

// DetectProvider maps an upstream URL to an identity family.
func DetectProvider(upstreamURL string) Provider {
	parsed, err := url.Parse(upstreamURL)
	if err != nil {
		return ProviderUnknown
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "":
		return ProviderUnknown
	case strings.HasSuffix(host, "deepseek.com"):
		return ProviderDeepSeek
	case host == "api.x.ai" || strings.HasSuffix(host, ".x.ai"):
		return ProviderXAI
	case host == "api.anthropic.com" || strings.HasSuffix(host, ".anthropic.com"):
		return ProviderAnthropic
	case host == "api.openai.com", strings.HasSuffix(host, ".openai.com"),
		strings.HasSuffix(host, ".openai.azure.com"),
		strings.HasSuffix(host, "openrouter.ai"):
		return ProviderOpenAI
	default:
		return ProviderUnknown
	}
}

// ParseProvider normalizes an explicit configuration value. An empty or
// unrecognized value returns ProviderUnknown so the caller can fall back to
// host detection.
func ParseProvider(name string) Provider {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "deepseek":
		return ProviderDeepSeek
	case "openai", "openai-compatible", "compatible":
		return ProviderOpenAI
	case "xai", "x.ai", "grok":
		return ProviderXAI
	case "anthropic", "claude":
		return ProviderAnthropic
	default:
		return ProviderUnknown
	}
}

// Injection names the mechanism that was used for a request.
type Injection string

const (
	InjectionNone          Injection = ""
	InjectionCacheKey      Injection = "prompt_cache_key"
	InjectionGrokConvID    Injection = "x-grok-conv-id"
	InjectionPrevMessageID Injection = "diagnostics.previous_message_id"
)

// Apply propagates the local identity to the upstream request when the provider
// supports it. It returns the body and headers to send and which mechanism was
// used. A body that is not a JSON object is returned untouched.
//
//	sessionID is the local, content-derived session id (safe to send).
//	previousMessageID is the parent turn's assistant message id on the same
//	branch, or "" when unavailable.
func Apply(provider Provider, sessionID string, body []byte, headers http.Header, previousMessageID string) ([]byte, http.Header, Injection) {
	if sessionID == "" {
		return body, headers, InjectionNone
	}
	switch provider {
	case ProviderOpenAI:
		// prompt_cache_key routes cache partitions. Fill only when absent: a
		// client-provided stable value must win.
		if hasField(body, "prompt_cache_key") {
			return body, headers, InjectionNone
		}
		updated, ok := insertStringField(body, "prompt_cache_key", sessionID)
		if !ok {
			return body, headers, InjectionNone
		}
		return updated, headers, InjectionCacheKey
	case ProviderXAI:
		// xAI accepts either the prompt_cache_key body field or the
		// x-grok-conv-id header; body takes precedence. Use the header only
		// when neither is present so the body stays untouched.
		if headers.Get("x-grok-conv-id") != "" || hasField(body, "prompt_cache_key") {
			return body, headers, InjectionNone
		}
		cloned := headers.Clone()
		cloned.Set("x-grok-conv-id", sessionID)
		return body, cloned, InjectionGrokConvID
	case ProviderAnthropic:
		// diagnostics.previous_message_id lets Anthropic explain cache misses
		// for the same branch. Never send it across a regeneration branch.
		if previousMessageID == "" || hasNestedField(body, "diagnostics", "previous_message_id") {
			return body, headers, InjectionNone
		}
		updated, ok := insertDiagnosticsField(body, previousMessageID)
		if !ok {
			return body, headers, InjectionNone
		}
		return updated, headers, InjectionPrevMessageID
	default:
		return body, headers, InjectionNone
	}
}

func decodeObject(body []byte) (map[string]json.RawMessage, bool) {
	if len(body) == 0 {
		return nil, false
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil || object == nil {
		return nil, false
	}
	return object, true
}

func hasField(body []byte, key string) bool {
	object, ok := decodeObject(body)
	if !ok {
		return false
	}
	_, exists := object[key]
	return exists
}

func hasNestedField(body []byte, parent, key string) bool {
	object, ok := decodeObject(body)
	if !ok {
		return false
	}
	raw, exists := object[parent]
	if !exists {
		return false
	}
	var nested map[string]json.RawMessage
	if err := json.Unmarshal(raw, &nested); err != nil {
		return false
	}
	_, exists = nested[key]
	return exists
}

func insertStringField(body []byte, key, value string) ([]byte, bool) {
	object, ok := decodeObject(body)
	if !ok {
		return nil, false
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	object[key] = encoded
	return marshalObject(object)
}

func insertDiagnosticsField(body []byte, messageID string) ([]byte, bool) {
	object, ok := decodeObject(body)
	if !ok {
		return nil, false
	}
	diagnostics := map[string]json.RawMessage{}
	if raw, exists := object["diagnostics"]; exists {
		if err := json.Unmarshal(raw, &diagnostics); err != nil {
			// Preserve a diagnostics value we do not understand.
			return nil, false
		}
	}
	encoded, err := json.Marshal(messageID)
	if err != nil {
		return nil, false
	}
	diagnostics["previous_message_id"] = encoded
	diagnosticsRaw, err := json.Marshal(diagnostics)
	if err != nil {
		return nil, false
	}
	object["diagnostics"] = diagnosticsRaw
	return marshalObject(object)
}

func marshalObject(object map[string]json.RawMessage) ([]byte, bool) {
	data, err := json.Marshal(object)
	if err != nil {
		return nil, false
	}
	return data, true
}
