package usage

import (
	"testing"
)

func TestParseOpenAIJSON(t *testing.T) {
	body := []byte(`{"id":"chatcmpl-1","usage":{"prompt_tokens":100,"completion_tokens":50,"prompt_tokens_details":{"cached_tokens":60}}}`)
	res := Parse("openai", body, false)
	if !res.HasUsage || res.Usage == nil {
		t.Fatal("expected usage")
	}
	if res.Usage.InputTokens != 100 || res.Usage.OutputTokens != 50 || res.Usage.CachedInputTokens != 60 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	if res.MessageID != "chatcmpl-1" {
		t.Fatalf("unexpected message id: %q", res.MessageID)
	}
	if hit := res.CacheHit(); hit == nil || !*hit {
		t.Fatalf("expected cache hit, got %v", hit)
	}
}

func TestParseDeepSeekJSON(t *testing.T) {
	body := []byte(`{"id":"ds-1","usage":{"prompt_tokens":1000,"completion_tokens":100,"prompt_cache_hit_tokens":768,"prompt_cache_miss_tokens":232}}`)
	res := Parse("openai", body, false)
	if !res.HasUsage || res.Usage == nil {
		t.Fatal("expected usage")
	}
	if res.Usage.InputTokens != 1000 || res.Usage.OutputTokens != 100 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	if res.Usage.CachedInputTokens != 768 {
		t.Fatalf("expected deepseek hit tokens 768, got %d", res.Usage.CachedInputTokens)
	}
	if hit := res.CacheHit(); hit == nil || !*hit {
		t.Fatalf("expected cache hit, got %v", hit)
	}
}

func TestParseDeepSeekPartialCache(t *testing.T) {
	body := []byte(`{"usage":{"prompt_tokens":1000,"completion_tokens":100,"prompt_cache_hit_tokens":0,"prompt_cache_miss_tokens":1000}}`)
	res := Parse("openai", body, false)
	if res.Usage == nil || res.Usage.CachedInputTokens != 0 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	if hit := res.CacheHit(); hit == nil || *hit {
		t.Fatalf("expected cache miss, got %v", hit)
	}
}

func TestParseAnthropicJSON(t *testing.T) {
	body := []byte(`{"id":"msg_1","usage":{"input_tokens":200,"output_tokens":80,"cache_read_input_tokens":50,"cache_creation_input_tokens":100}}`)
	res := Parse("anthropic", body, false)
	if res.Usage == nil {
		t.Fatal("expected usage")
	}
	if res.Usage.InputTokens != 350 {
		t.Fatalf("expected total prompt tokens 350, got %d", res.Usage.InputTokens)
	}
	if res.Usage.CachedInputTokens != 50 || res.Usage.CacheCreationInputTokens != 100 {
		t.Fatalf("unexpected cache usage: %+v", res.Usage)
	}
}

func TestParseOpenAIStream(t *testing.T) {
	body := []byte("data: {\"id\":\"chatcmpl-2\",\"choices\":[{\"delta\":{\"content\":\"Hi\"}}]}\n\n" +
		"data: {\"id\":\"chatcmpl-2\",\"choices\":[],\"usage\":{\"prompt_tokens\":120,\"completion_tokens\":10,\"prompt_tokens_details\":{\"cached_tokens\":90}}}\n\n" +
		"data: [DONE]\n\n")
	res := Parse("openai", body, true)
	if !res.HasUsage || res.Usage == nil {
		t.Fatal("expected stream usage")
	}
	if res.Usage.InputTokens != 120 || res.Usage.OutputTokens != 10 || res.Usage.CachedInputTokens != 90 {
		t.Fatalf("unexpected stream usage: %+v", res.Usage)
	}
	if res.MessageID != "chatcmpl-2" {
		t.Fatalf("unexpected message id: %q", res.MessageID)
	}
}

func TestParseAnthropicStream(t *testing.T) {
	body := []byte("event: message_start\n" +
		"data: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_2\",\"usage\":{\"input_tokens\":200,\"cache_read_input_tokens\":50,\"cache_creation_input_tokens\":0}}}\n\n" +
		"event: message_delta\n" +
		"data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":80}}\n\n" +
		"event: message_stop\n" +
		"data: {\"type\":\"message_stop\"}\n\n")
	res := Parse("anthropic", body, true)
	if !res.HasUsage || res.Usage == nil {
		t.Fatal("expected stream usage")
	}
	if res.Usage.InputTokens != 250 {
		t.Fatalf("expected total prompt tokens 250, got %d", res.Usage.InputTokens)
	}
	if res.Usage.OutputTokens != 80 || res.Usage.CachedInputTokens != 50 {
		t.Fatalf("unexpected stream usage: %+v", res.Usage)
	}
	if res.MessageID != "msg_2" {
		t.Fatalf("unexpected message id: %q", res.MessageID)
	}
}

func TestParseNoUsage(t *testing.T) {
	res := Parse("openai", []byte(`{"id":"x","choices":[]}`), false)
	if res.HasUsage {
		t.Fatal("expected no usage")
	}
	if hit := res.CacheHit(); hit != nil {
		t.Fatalf("expected unknown cache state, got %v", *hit)
	}
}

func TestParseInvalid(t *testing.T) {
	res := Parse("openai", []byte("not json"), false)
	if res.HasUsage || res.Usage != nil {
		t.Fatalf("expected empty result, got %+v", res)
	}
}

func TestParseZeroCacheIsMiss(t *testing.T) {
	res := Parse("openai", []byte(`{"usage":{"prompt_tokens":10,"completion_tokens":1,"prompt_cache_hit_tokens":0,"prompt_cache_miss_tokens":10}}`), false)
	if res.Usage == nil {
		t.Fatal("expected usage")
	}
	if hit := res.CacheHit(); hit == nil || *hit {
		t.Fatalf("expected false hit, got %v", hit)
	}
}
