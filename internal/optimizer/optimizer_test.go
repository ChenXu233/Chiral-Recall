package optimizer

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/adapter"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func decodeOptimizer(t *testing.T, body string) *types.Request {
	t.Helper()
	req, err := adapter.Decode("openai", []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func toolNames(tools []types.Tool) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestParseMode(t *testing.T) {
	for _, value := range []string{"off", "s0", "s1", "s2"} {
		if _, err := ParseMode(value); err != nil {
			t.Fatalf("%s should parse: %v", value, err)
		}
	}
	if _, err := ParseMode("s3"); err == nil {
		t.Fatal("s3 must be rejected")
	}
}

func TestS0Noop(t *testing.T) {
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"u"}]}`)
	result, preview := New().Apply(current, nil, ModeS0)
	if result != current || preview.Applied || preview.Changed {
		t.Fatalf("S0 must be a no-op: %+v", preview)
	}
}

func TestS1ReorderTools(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"u"}],"tools":[{"type":"function","function":{"name":"b","parameters":{}}},{"type":"function","function":{"name":"a","parameters":{}}}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"u"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}},{"type":"function","function":{"name":"b","parameters":{}}},{"type":"function","function":{"name":"c","parameters":{}}}]}`)
	result, preview := New().Apply(current, baseline, ModeS1)
	if !preview.Applied || preview.ReorderedTools == 0 {
		t.Fatalf("expected tool reorder: %+v", preview)
	}
	got := strings.Join(toolNames(result.Tools), ",")
	if got != "b,a,c" {
		t.Fatalf("expected b,a,c, got %s", got)
	}
}

func TestS2AppendsChangedTail(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"old"}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"system","content":"s"},{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"new"}]}`)
	result, preview := New().Apply(current, baseline, ModeS2)
	if !preview.Applied || preview.AppendedMessages != 1 {
		t.Fatalf("expected appended tail: %+v", preview)
	}
	if len(result.Messages) != len(baseline.Messages)+1 {
		t.Fatalf("unexpected message count: %d", len(result.Messages))
	}
	last := result.Messages[len(result.Messages)-1]
	if last.Content != "new" {
		t.Fatalf("unexpected last message: %+v", last)
	}
}

func TestS2AppendOnlyNoop(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"u1"}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"a1"},{"role":"user","content":"u2"}]}`)
	result, preview := New().Apply(current, baseline, ModeS2)
	if preview.Applied || result != current {
		t.Fatalf("append-only should not be rewritten: %+v", preview)
	}
}

func TestS2RefusesEarlierDivergence(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":"old"}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"CHANGED"},{"role":"assistant","content":"b"},{"role":"user","content":"new"}]}`)
	_, preview := New().Apply(current, baseline, ModeS2)
	if preview.Applied {
		t.Fatalf("must refuse earlier divergence: %+v", preview)
	}
}

func TestS2RefusesToolSetChange(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"old"}],"tools":[{"type":"function","function":{"name":"a","parameters":{}}}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"new"}],"tools":[{"type":"function","function":{"name":"b","parameters":{}}}]}`)
	_, preview := New().Apply(current, baseline, ModeS2)
	if preview.Applied {
		t.Fatalf("must refuse tool set change: %+v", preview)
	}
}

func TestS2RefusesBrokenToolPair(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"f","arguments":"{}"}}]},{"role":"user","content":"old"}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"f","arguments":"{}"}}]},{"role":"user","content":"new"}]}`)
	_, preview := New().Apply(current, baseline, ModeS2)
	if preview.Applied {
		t.Fatalf("must refuse dangling tool_call: %+v", preview)
	}
}

func TestS2PreservesToolCalls(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"f","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_1","content":"result"},{"role":"user","content":"old"}]}`)
	current := decodeOptimizer(t, `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"f","arguments":"{}"}}]},{"role":"tool","tool_call_id":"call_1","content":"result"},{"role":"user","content":"new"}]}`)
	result, preview := New().Apply(current, baseline, ModeS2)
	if !preview.Applied {
		t.Fatalf("expected apply: %+v", preview)
	}
	encoded, err := adapter.Encode(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := decoded.Messages[0]["tool_calls"]; !ok {
		t.Fatalf("tool_calls lost: %s", encoded)
	}
	if _, ok := decoded.Messages[1]["tool_call_id"]; !ok {
		t.Fatalf("tool_call_id lost: %s", encoded)
	}
}

func TestS2RefusesModelChange(t *testing.T) {
	baseline := decodeOptimizer(t, `{"model":"m","messages":[{"role":"user","content":"old"}]}`)
	current := decodeOptimizer(t, `{"model":"m2","messages":[{"role":"user","content":"new"}]}`)
	_, preview := New().Apply(current, baseline, ModeS2)
	if preview.Applied {
		t.Fatalf("must refuse model change: %+v", preview)
	}
}
