package promptdiff

import (
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
)

func view(t *testing.T, body string) (*promptview.View, []byte) {
	t.Helper()
	req, err := adapter.Decode("openai", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return promptview.FromRequest(req), []byte(body)
}

func compare(t *testing.T, prevBody, currBody string) Result {
	t.Helper()
	prev, prevRaw := view(t, prevBody)
	curr, currRaw := view(t, currBody)
	return Compare(prev, curr, prevRaw, currRaw)
}

func TestAppendOnly(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"u1"}]}`,
		`{"model":"m","messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`)
	if res.Kind != KindAppendOnly || res.FirstDivergence != nil {
		t.Fatalf("unexpected append-only result: %+v", res)
	}
}

func TestSuffixChanged(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"old"}]}`,
		`{"model":"m","messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"new"}]}`)
	if res.Kind != KindSuffixChanged {
		t.Fatalf("expected suffix_changed, got %+v", res)
	}
	if res.FirstDivergence == nil || res.FirstDivergence.MessageIndex == nil || *res.FirstDivergence.MessageIndex != 2 {
		t.Fatalf("unexpected divergence: %+v", res.FirstDivergence)
	}
}

func TestMidHistoryChanged(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":"c"}]}`,
		`{"model":"m","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"CHANGED"},{"role":"user","content":"c"}]}`)
	if res.Kind != KindMidHistoryChanged {
		t.Fatalf("expected mid_history_changed, got %+v", res)
	}
	if res.FirstDivergence == nil || res.FirstDivergence.MessageIndex == nil || *res.FirstDivergence.MessageIndex != 1 {
		t.Fatalf("unexpected divergence: %+v", res.FirstDivergence)
	}
}

func TestSystemAndModel(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}]}`,
		`{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":"a"}]}`)
	if res.Kind != KindSystemChanged {
		t.Fatalf("expected system_changed, got %+v", res)
	}
	res = compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}]}`,
		`{"model":"m2","messages":[{"role":"user","content":"a"}]}`)
	if res.Kind != KindModelChanged {
		t.Fatalf("expected model_changed, got %+v", res)
	}
}

func TestToolsReorderAndDefinition(t *testing.T) {
	reorder := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}},{"type":"function","function":{"name":"b","parameters":{}}}]}`,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"b","parameters":{}}},{"type":"function","function":{"name":"a","parameters":{}}}]}`)
	if reorder.Kind != KindToolsOrderChanged {
		t.Fatalf("expected tools_order_changed, got %+v", reorder)
	}
	definition := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"a","parameters":{"type":"object"}}}]}`,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"a","parameters":{"type":"string"}}}]}`)
	if definition.Kind != KindToolsDefinitionChanged {
		t.Fatalf("expected tools_definition_changed, got %+v", definition)
	}
}

func TestHTTPOnlyAndIdentical(t *testing.T) {
	prev := `{"model":"m","messages":[{"role":"user","content":"a"}]}`
	curr := `{"messages":[{"role":"user","content":"a"}],"model":"m"}`
	res := compare(t, prev, curr)
	if res.Kind != KindHTTPOnly || !res.PromptEqual || res.RawEqual {
		t.Fatalf("expected http_only, got %+v", res)
	}
	res = compare(t, prev, prev)
	if res.Kind != KindIdentical || !res.PromptEqual || !res.RawEqual {
		t.Fatalf("expected identical, got %+v", res)
	}
}

func TestDynamicContent(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"Today is 2026-12-06"}]}`,
		`{"model":"m","messages":[{"role":"user","content":"Today is 2026-12-07"}]}`)
	if res.Kind != KindDynamicContent {
		t.Fatalf("expected dynamic_content, got %+v", res)
	}
}

func TestCacheControlChanged(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"cache_control":{"type":"ephemeral"}}`,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"cache_control":{"type":"ephemeral","ttl":"1h"}}`)
	if res.Kind != KindCacheControlChanged {
		t.Fatalf("expected cache_control_changed, got %+v", res)
	}
}

func TestToolsAddedRemoved(t *testing.T) {
	res := compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}]}`,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}}]}`)
	if res.Kind != KindToolsDefinitionChanged {
		t.Fatalf("expected tools_definition_changed, got %+v", res)
	}
	res = compare(t,
		`{"model":"m","messages":[{"role":"user","content":"a"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}}]}`,
		`{"model":"m","messages":[{"role":"user","content":"a"}]}`)
	if res.Kind != KindToolsDefinitionChanged {
		t.Fatalf("expected tools_definition_changed, got %+v", res)
	}
}
