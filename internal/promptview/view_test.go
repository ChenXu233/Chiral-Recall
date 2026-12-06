package promptview

import (
	"bytes"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func decode(t *testing.T, body string) *types.Request {
	t.Helper()
	req, err := adapter.Decode("openai", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestHashIgnoresNonPromptParams(t *testing.T) {
	a := decode(t, `{"model":"deepseek-chat","temperature":0.1,"messages":[{"role":"user","content":"hi"}]}`)
	b := decode(t, `{"messages":[{"role":"user","content":"hi"}],"model":"deepseek-chat","temperature":0.9}`)
	if FromRequest(a).Hash() != FromRequest(b).Hash() {
		t.Fatal("sampling params / top-level key order must not change prompt hash")
	}
}

func TestHashNormalizesContentObjectOrder(t *testing.T) {
	a := decode(t, `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]}`)
	b := decode(t, `{"model":"m","messages":[{"role":"user","content":[{"cache_control":{"type":"ephemeral"},"text":"hi","type":"text"}]}]}`)
	if FromRequest(a).Hash() != FromRequest(b).Hash() {
		t.Fatal("object key order inside content must not change prompt hash")
	}
}

func TestHashChangesForPromptChanges(t *testing.T) {
	base := decode(t, `{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}},{"type":"function","function":{"name":"b","parameters":{}}}]}`)
	system := decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}},{"type":"function","function":{"name":"b","parameters":{}}}]}`)
	toolOrder := decode(t, `{"model":"m","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"function","function":{"name":"b","parameters":{}}},{"type":"function","function":{"name":"a","parameters":{}}}]}`)
	message := decode(t, `{"model":"m","messages":[{"role":"user","content":"hello"}]}`)
	baseHash := FromRequest(base).Hash()
	for name, req := range map[string]*types.Request{"system": system, "toolOrder": toolOrder, "message": message} {
		if FromRequest(req).Hash() == baseHash {
			t.Fatalf("%s change must change prompt hash", name)
		}
	}
}

func TestAppendOnly(t *testing.T) {
	prev := FromRequest(decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"}]}`))
	next := FromRequest(decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`))
	if !next.AppendOnly(prev) {
		t.Fatal("expected append-only continuation")
	}
	changed := FromRequest(decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"edited"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`))
	if changed.AppendOnly(prev) {
		t.Fatal("edited history must not be append-only")
	}
}

func TestCommonPrefixLen(t *testing.T) {
	a := FromRequest(decode(t, `{"model":"m","messages":[{"role":"user","content":"abcdef"}]}`))
	b := FromRequest(decode(t, `{"model":"m","messages":[{"role":"user","content":"abcxyz"}]}`))
	if a.CommonPrefixLen(b) <= 0 {
		t.Fatal("expected a positive common prefix")
	}
}

func TestPromptTextAppendPrefix(t *testing.T) {
	prev := FromRequest(decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"}]}`))
	next := FromRequest(decode(t, `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`))
	if !bytes.HasPrefix(next.PromptText(), prev.PromptText()) {
		t.Fatal("append-only prompt text must keep the previous prompt as a prefix")
	}
}
