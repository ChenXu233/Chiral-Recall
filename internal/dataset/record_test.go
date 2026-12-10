package dataset

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func req(model string, messages ...types.Message) *types.Request {
	return &types.Request{Provider: "openai", Model: model, Messages: messages}
}

func userMessage(text string) types.Message {
	raw, _ := json.Marshal(map[string]interface{}{"role": "user", "content": text})
	return types.Message{Role: "user", Content: text, Raw: raw}
}

func assistantMessageOf(text string) types.Message {
	raw, _ := json.Marshal(map[string]interface{}{"role": "assistant", "content": text})
	return types.Message{Role: "assistant", Content: text, Raw: raw}
}

func readSamples(t *testing.T, dir, sessionID string) []Record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, sessionFile(sessionID)))
	if err != nil {
		t.Fatalf("read samples: %v", err)
	}
	var records []Record
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var record Record
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode sample: %v", err)
		}
		records = append(records, record)
	}
	return records
}

func TestRecordAppendsCleanChain(t *testing.T) {
	dir := t.TempDir()
	recorder := NewRecorder(dir)
	now := time.Now()

	first := req("deepseek-chat", userMessage("你好"))
	reason, err := recorder.Record(Turn{
		SessionID: "sess_a", TurnNumber: 1, Provider: "openai", Model: "deepseek-chat",
		Status: 200, Request: first, Reply: Reply{Content: "你好，有什么可以帮你？", FinishReason: "stop"}, At: now,
	})
	if err != nil || reason != "" {
		t.Fatalf("first turn: reason=%q err=%v", reason, err)
	}

	second := req("deepseek-chat", userMessage("你好"), assistantMessageOf("你好，有什么可以帮你？"), userMessage("继续"))
	reason, err = recorder.Record(Turn{
		SessionID: "sess_a", TurnNumber: 2, Provider: "openai", Model: "deepseek-chat",
		Status: 200, Request: second, Previous: first,
		Reply: Reply{Content: "没问题", FinishReason: "stop"}, At: now,
	})
	if err != nil || reason != "" {
		t.Fatalf("second turn: reason=%q err=%v", reason, err)
	}

	records := readSamples(t, dir, "sess_a")
	if len(records) != 2 {
		t.Fatalf("expected 2 samples, got %d", len(records))
	}
	// The sample must end with the assistant reply the model produced.
	last := records[1]
	if len(last.Messages) != 4 {
		t.Fatalf("expected 4 messages (3 prompt + 1 reply), got %d", len(last.Messages))
	}
	var reply struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(last.Messages[3], &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Role != "assistant" || reply.Content != "没问题" {
		t.Fatalf("unexpected assistant message: %+v", reply)
	}
	if recorder.Samples("sess_a") != 2 {
		t.Fatalf("expected 2 samples counted, got %d", recorder.Samples("sess_a"))
	}
}

func TestRecordSkipsModelSwitchAndPoisonsChain(t *testing.T) {
	dir := t.TempDir()
	recorder := NewRecorder(dir)

	base := req("deepseek-chat", userMessage("hi"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_b", TurnNumber: 1, Provider: "openai", Model: "deepseek-chat", Request: base, Reply: Reply{Content: "hello"}}); reason != "" {
		t.Fatalf("first turn should be recorded, got %q", reason)
	}

	switched := req("deepseek-reasoner", userMessage("hi"), assistantMessageOf("hello"), userMessage("again"))
	reason, _ := recorder.Record(Turn{SessionID: "sess_b", TurnNumber: 2, Provider: "openai", Model: "deepseek-reasoner", Request: switched, Previous: base, Reply: Reply{Content: "x"}})
	if reason != SkipModelChanged {
		t.Fatalf("expected %s, got %q", SkipModelChanged, reason)
	}

	// The chain stays poisoned: a later turn that switches back is still not a
	// clean sequence, so it must be skipped too.
	back := req("deepseek-chat", userMessage("hi"), assistantMessageOf("hello"), userMessage("again"), assistantMessageOf("x"), userMessage("third"))
	reason, _ = recorder.Record(Turn{SessionID: "sess_b", TurnNumber: 3, Provider: "openai", Model: "deepseek-chat", Request: back, Reply: Reply{Content: "y"}})
	if !strings.HasPrefix(reason, SkipChainBroken) {
		t.Fatalf("expected chain_broken, got %q", reason)
	}

	if got := len(readSamples(t, dir, "sess_b")); got != 1 {
		t.Fatalf("expected only the clean first turn, got %d samples", got)
	}
}

func TestRecordSkipsThinkingModeSwitch(t *testing.T) {
	recorder := NewRecorder(t.TempDir())

	first := req("deepseek-chat", userMessage("hi"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_c", TurnNumber: 1, Provider: "openai", Model: "deepseek-chat", Request: first, Reply: Reply{Content: "hello"}}); reason != "" {
		t.Fatalf("first turn should be recorded, got %q", reason)
	}

	second := req("deepseek-chat", userMessage("hi"), assistantMessageOf("hello"), userMessage("why"))
	reason, _ := recorder.Record(Turn{SessionID: "sess_c", TurnNumber: 2, Provider: "openai", Model: "deepseek-chat", Request: second, Previous: first, Reply: Reply{Reasoning: "先想一下", Content: "因为"}})
	if reason != SkipReasoningChanged {
		t.Fatalf("expected %s, got %q", SkipReasoningChanged, reason)
	}
}

func TestRecordSkipsNonAppendOnlyTurn(t *testing.T) {
	recorder := NewRecorder(t.TempDir())

	first := req("gpt-4o", userMessage("原始问题"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_d", TurnNumber: 1, Provider: "openai", Model: "gpt-4o", Request: first, Reply: Reply{Content: "答一"}}); reason != "" {
		t.Fatalf("first turn should be recorded, got %q", reason)
	}

	// The client edited its own earlier message: not an append-only chain.
	edited := req("gpt-4o", userMessage("改过的问题"))
	reason, _ := recorder.Record(Turn{SessionID: "sess_d", TurnNumber: 2, Provider: "openai", Model: "gpt-4o", Request: edited, Previous: first, Reply: Reply{Content: "答二"}})
	if reason != SkipNotAppendOnly {
		t.Fatalf("expected %s, got %q", SkipNotAppendOnly, reason)
	}
}

func TestRecordKeepsChainAfterRewrite(t *testing.T) {
	dir := t.TempDir()
	recorder := NewRecorder(dir)

	first := req("gpt-4o", userMessage("原始问题"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_e", TurnNumber: 1, Provider: "openai", Model: "gpt-4o", Request: first, Reply: Reply{Content: "答一"}}); reason != "" {
		t.Fatalf("first turn should be recorded, got %q", reason)
	}

	// Edited history: this turn is dropped, the chain stays usable.
	edited := req("gpt-4o", userMessage("改过的问题"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_e", TurnNumber: 2, Provider: "openai", Model: "gpt-4o", Request: edited, Previous: first, Reply: Reply{Content: "答二"}}); reason != SkipNotAppendOnly {
		t.Fatalf("expected %s, got %q", SkipNotAppendOnly, reason)
	}

	// Appending from the rewritten point is still a faithful sample: it carries
	// its own full conversation.
	next := req("gpt-4o", userMessage("改过的问题"), assistantMessageOf("答二"), userMessage("再问"))
	if reason, _ := recorder.Record(Turn{SessionID: "sess_e", TurnNumber: 3, Provider: "openai", Model: "gpt-4o", Request: next, Previous: edited, Reply: Reply{Content: "答三"}}); reason != "" {
		t.Fatalf("continuation after a rewrite should be recorded, got %q", reason)
	}

	if got := len(readSamples(t, dir, "sess_e")); got != 2 {
		t.Fatalf("expected 2 samples (turn 1 and 3), got %d", got)
	}
}

func TestRecordSkipsByRule(t *testing.T) {
	cases := []struct {
		name string
		turn Turn
		want string
	}{
		{"status", Turn{Status: 429, Model: "gpt-4o", Request: req("gpt-4o"), Reply: Reply{Content: "x"}}, SkipStatus},
		{"optimizer", Turn{Status: 200, OptimizerMode: "s2", Model: "gpt-4o", Request: req("gpt-4o"), Reply: Reply{Content: "x"}}, SkipOptimizer},
		{"no request", Turn{Status: 200, Model: "gpt-4o", Reply: Reply{Content: "x"}}, SkipNoRequest},
		{"empty reply", Turn{Status: 200, Model: "gpt-4o", Request: req("gpt-4o")}, SkipEmptyReply},
		{"truncated", Turn{Status: 200, Model: "gpt-4o", Request: req("gpt-4o"), Reply: Reply{Content: "x", FinishReason: "length"}}, SkipTruncated},
		{"no model", Turn{Status: 200, Request: req(""), Reply: Reply{Content: "x"}}, SkipNoModel},
	}
	for _, tc := range cases {
		recorder := NewRecorder(t.TempDir())
		tc.turn.SessionID = "sess_rule"
		tc.turn.TurnNumber = 1
		tc.turn.Provider = "openai"
		reason, err := recorder.Record(tc.turn)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if reason != tc.want {
			t.Fatalf("%s: expected %q, got %q", tc.name, tc.want, reason)
		}
	}
}

func TestNilRecorderIsNoop(t *testing.T) {
	var recorder *Recorder
	reason, err := recorder.Record(Turn{Model: "gpt-4o", Request: req("gpt-4o"), Reply: Reply{Content: "x"}})
	if reason != SkipDisabled || err != nil {
		t.Fatalf("expected disabled/no-op, got reason=%q err=%v", reason, err)
	}
	if recorder.Samples("sess") != 0 || recorder.Dir() != "" {
		t.Fatal("nil recorder must report nothing")
	}
}

func TestSessionFileStaysInsideDir(t *testing.T) {
	if got := sessionFile("../../etc/passwd"); strings.Contains(got, "/") || strings.Contains(got, "..") {
		t.Fatalf("path traversal leaked: %q", got)
	}
}
