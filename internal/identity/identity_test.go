package identity

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestDetectProvider(t *testing.T) {
	cases := []struct {
		url  string
		want Provider
	}{
		{"https://api.deepseek.com/v1", ProviderDeepSeek},
		{"https://api.deepseek.com", ProviderDeepSeek},
		{"https://api.openai.com/v1", ProviderOpenAI},
		{"https://myres.openai.azure.com/openai/v1", ProviderOpenAI},
		{"https://openrouter.ai/api/v1", ProviderOpenAI},
		{"https://api.x.ai/v1", ProviderXAI},
		{"https://api.anthropic.com", ProviderAnthropic},
		{"http://127.0.0.1:8080/v1", ProviderUnknown},
		{"not a url", ProviderUnknown},
		{"", ProviderUnknown},
	}
	for _, test := range cases {
		if got := DetectProvider(test.url); got != test.want {
			t.Errorf("DetectProvider(%q) = %q, want %q", test.url, got, test.want)
		}
	}
	if got := ParseProvider("OpenAI-compatible"); got != ProviderOpenAI {
		t.Errorf("ParseProvider alias failed: %q", got)
	}
	if got := ParseProvider("nope"); got != ProviderUnknown {
		t.Errorf("unknown provider name should stay unknown: %q", got)
	}
}

func TestApplyPromptCacheKey(t *testing.T) {
	body := []byte(`{"model":"m","messages":[]}`)
	updated, _, injection := Apply(ProviderOpenAI, "sess_abc", body, http.Header{}, "")
	if injection != InjectionCacheKey {
		t.Fatalf("expected prompt_cache_key injection, got %q", injection)
	}
	var object map[string]any
	if err := json.Unmarshal(updated, &object); err != nil {
		t.Fatal(err)
	}
	if object["prompt_cache_key"] != "sess_abc" {
		t.Fatalf("prompt_cache_key not injected: %s", updated)
	}
	if object["model"] != "m" {
		t.Fatalf("existing fields must survive: %s", updated)
	}

	clientKey := []byte(`{"model":"m","prompt_cache_key":"client-key"}`)
	kept, _, injection := Apply(ProviderOpenAI, "sess_abc", clientKey, http.Header{}, "")
	if injection != InjectionNone || string(kept) != string(clientKey) {
		t.Fatalf("client-provided key must be preserved: %q %s", injection, kept)
	}

	bad := []byte(`not json`)
	untouched, _, injection := Apply(ProviderOpenAI, "sess_abc", bad, http.Header{}, "")
	if injection != InjectionNone || string(untouched) != string(bad) {
		t.Fatalf("invalid JSON must be forwarded untouched")
	}
}

func TestApplyGrokConversationID(t *testing.T) {
	headers := http.Header{}
	_, out, injection := Apply(ProviderXAI, "sess_x", []byte(`{"model":"grok"}`), headers, "")
	if injection != InjectionGrokConvID {
		t.Fatalf("expected x-grok-conv-id injection, got %q", injection)
	}
	if out.Get("x-grok-conv-id") != "sess_x" {
		t.Fatalf("header not set: %v", out)
	}
	if headers.Get("x-grok-conv-id") != "" {
		t.Fatal("input headers must not be mutated")
	}

	_, out, injection = Apply(ProviderXAI, "sess_x", []byte(`{"prompt_cache_key":"k"}`), http.Header{}, "")
	if injection != InjectionNone || out.Get("x-grok-conv-id") != "" {
		t.Fatalf("prompt_cache_key should take precedence over the header")
	}
}

func TestApplyAnthropicPreviousMessageID(t *testing.T) {
	body := []byte(`{"model":"claude","messages":[],"diagnostics":{"foo":"keep"}}`)
	updated, _, injection := Apply(ProviderAnthropic, "sess_a", body, http.Header{}, "msg_1")
	if injection != InjectionPrevMessageID {
		t.Fatalf("expected previous_message_id injection, got %q", injection)
	}
	var object struct {
		Diagnostics map[string]any `json:"diagnostics"`
	}
	if err := json.Unmarshal(updated, &object); err != nil {
		t.Fatal(err)
	}
	if object.Diagnostics["previous_message_id"] != "msg_1" {
		t.Fatalf("previous_message_id not injected: %s", updated)
	}
	if object.Diagnostics["foo"] != "keep" {
		t.Fatalf("existing diagnostics fields must survive: %s", updated)
	}

	existing := []byte(`{"diagnostics":{"previous_message_id":"msg_old"}}`)
	kept, _, injection := Apply(ProviderAnthropic, "sess_a", existing, http.Header{}, "msg_1")
	if injection != InjectionNone || string(kept) != string(existing) {
		t.Fatalf("existing previous_message_id must be preserved")
	}

	noParent, _, injection := Apply(ProviderAnthropic, "sess_a", body, http.Header{}, "")
	if injection != InjectionNone || string(noParent) != string(body) {
		t.Fatalf("without a parent message id nothing should change")
	}
}

func TestDeepSeekAndUnknownAreUntouched(t *testing.T) {
	body := []byte(`{"model":"deepseek-chat","messages":[]}`)
	for _, provider := range []Provider{ProviderDeepSeek, ProviderUnknown} {
		updated, headers, injection := Apply(provider, "sess_d", body, http.Header{}, "msg_1")
		if injection != InjectionNone || string(updated) != string(body) || len(headers) != 0 {
			t.Fatalf("%s must not receive identity fields", provider)
		}
	}
}
