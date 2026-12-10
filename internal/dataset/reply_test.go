package dataset

import (
	"strings"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func TestExtractOpenAIJSONWithToolCalls(t *testing.T) {
	body := []byte(`{"id":"x","choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","reasoning_content":"先查天气","content":"我来查","tool_calls":[{"id":"call_1","type":"function","function":{"name":"get_weather","arguments":"{\"city\":\"北京\"}"}}]}}]}`)
	reply, err := ExtractReply("openai", body, false)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Content != "我来查" || reply.Reasoning != "先查天气" || reply.FinishReason != "tool_calls" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Name != "get_weather" || reply.ToolCalls[0].ID != "call_1" {
		t.Fatalf("unexpected tool calls: %+v", reply.ToolCalls)
	}
}

func TestExtractOpenAIStreamAssemblesContentReasoningAndTools(t *testing.T) {
	body := []byte(
		`data: {"choices":[{"delta":{"role":"assistant","reasoning_content":"想"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{"reasoning_content":"一下"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{"content":"Hel"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{"content":"lo"}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_9","function":{"name":"search","arguments":"{\"q\":"}}]}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]}}]}` + "\n\n" +
			`data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}` + "\n\n" +
			"data: [DONE]\n\n")
	reply, err := ExtractReply("openai", body, true)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Content != "Hello" || reply.Reasoning != "想一下" || reply.FinishReason != "tool_calls" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Arguments != `{"q":"x"}` {
		t.Fatalf("tool arguments were not reassembled: %+v", reply.ToolCalls)
	}
}

func TestExtractAnthropicJSONThinkingAndToolUse(t *testing.T) {
	body := []byte(`{"id":"msg_1","stop_reason":"tool_use","content":[{"type":"thinking","thinking":"需要工具"},{"type":"text","text":"我查一下"},{"type":"tool_use","id":"tu_1","name":"lookup","input":{"k":"v"}}]}`)
	reply, err := ExtractReply("anthropic", body, false)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Content != "我查一下" || reply.Reasoning != "需要工具" || reply.FinishReason != "tool_use" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Arguments != `{"k":"v"}` {
		t.Fatalf("unexpected tool calls: %+v", reply.ToolCalls)
	}
}

func TestExtractAnthropicStreamBlocks(t *testing.T) {
	body := []byte(
		"event: message_start\n" +
			`data: {"type":"message_start","message":{"id":"msg_2","usage":{"input_tokens":10,"output_tokens":0}}}` + "\n\n" +
			"event: content_block_start\n" +
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}` + "\n\n" +
			"event: content_block_delta\n" +
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"先分析"}}` + "\n\n" +
			"event: content_block_start\n" +
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}` + "\n\n" +
			"event: content_block_delta\n" +
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"答案"}}` + "\n\n" +
			"event: content_block_start\n" +
			`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"tu_2","name":"calc"}}` + "\n\n" +
			"event: content_block_delta\n" +
			`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"a\":1}"}}` + "\n\n" +
			"event: message_delta\n" +
			`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}` + "\n\n" +
			"event: message_stop\n" +
			`data: {"type":"message_stop"}` + "\n\n")
	reply, err := ExtractReply("anthropic", body, true)
	if err != nil {
		t.Fatal(err)
	}
	if reply.Content != "答案" || reply.Reasoning != "先分析" || reply.FinishReason != "tool_use" {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Name != "calc" || reply.ToolCalls[0].Arguments != `{"a":1}` {
		t.Fatalf("unexpected tool calls: %+v", reply.ToolCalls)
	}
}

func TestExtractReplyIgnoresErrorsAndEmptyStreams(t *testing.T) {
	errorBody := []byte(`{"error":{"message":"rate limited","type":"rate_limit"}}`)
	reply, err := ExtractReply("openai", errorBody, false)
	if err != nil {
		t.Fatalf("an error payload must not fail the recorder: %v", err)
	}
	if !reply.Empty() {
		t.Fatalf("expected empty reply, got %+v", reply)
	}

	stream := []byte(": keep-alive\n\ndata: [DONE]\n\n")
	reply = ExtractReplyOrEmpty("openai", stream, true)
	if !reply.Empty() {
		t.Fatalf("expected empty reply for a heartbeat-only stream, got %+v", reply)
	}
}

func TestThinkingModeFromRequestKnobs(t *testing.T) {
	cases := []struct {
		name  string
		param types.Param
		want  bool
	}{
		{"effort high", types.Param{Key: "reasoning_effort", Value: []byte(`"high"`)}, true},
		{"effort none", types.Param{Key: "reasoning_effort", Value: []byte(`"none"`)}, false},
		{"anthropic thinking", types.Param{Key: "thinking", Value: []byte(`{"type":"enabled","budget_tokens":1024}`)}, true},
		{"anthropic thinking off", types.Param{Key: "thinking", Value: []byte(`{"type":"disabled"}`)}, false},
	}
	for _, tc := range cases {
		req := &types.Request{Params: []types.Param{tc.param}}
		if got := thinkingMode(req, Reply{}); got != tc.want {
			t.Fatalf("%s: expected %v, got %v", tc.name, tc.want, got)
		}
	}
}

func TestAssistantMessageShapePerProvider(t *testing.T) {
	openai := string(assistantMessage("openai", Reply{Content: "hi", Reasoning: "hm", ToolCalls: []ToolCall{{ID: "c1", Name: "f", Arguments: `{"a":1}`}}}))
	for _, want := range []string{`"role":"assistant"`, `"content":"hi"`, `"reasoning_content":"hm"`, `"tool_calls"`, `"arguments":"{\"a\":1}"`} {
		if !strings.Contains(openai, want) {
			t.Fatalf("openai message missing %s: %s", want, openai)
		}
	}

	anthropic := string(assistantMessage("anthropic", Reply{Content: "hi", Reasoning: "hm", ToolCalls: []ToolCall{{ID: "t1", Name: "f", Arguments: `{"a":1}`}}}))
	for _, want := range []string{`"type":"thinking"`, `"type":"text"`, `"type":"tool_use"`, `"input":{"a":1}`} {
		if !strings.Contains(anthropic, want) {
			t.Fatalf("anthropic message missing %s: %s", want, anthropic)
		}
	}
}
