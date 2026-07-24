package optimizer

import (
	"encoding/json"
	"testing"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Test 1: Structure mapping — field order matches baseline
func TestOptimizerStructureMapping(t *testing.T) {
	baseline := &types.Request{
		Model:  "gpt-4",
		System: "You are helpful",
		Messages: []types.Message{
			{Role: "user", Content: "Hello"},
		},
		Params: []types.Param{
			{Key: "temperature", Value: json.RawMessage(`0.7`)},
		},
	}

	current := &types.Request{
		Messages: []types.Message{
			{Role: "user", Content: "Write code"},
		},
		System: "You are helpful",
		Model:  "gpt-4",
		Params: []types.Param{
			{Key: "max_tokens", Value: json.RawMessage(`100`)},
			{Key: "temperature", Value: json.RawMessage(`0.7`)},
		},
	}

	opt := New()
	result := opt.Optimize(current, baseline)

	// Field order should match baseline (Model, System, Messages, Params)
	// but params content should preserve max_tokens (just moved in order)
	if result.Model != "gpt-4" {
		t.Fatal("model changed")
	}
	if len(result.Params) != 2 {
		t.Fatal("params count changed")
	}
	// temperature should be before max_tokens now (matching baseline order)
	if result.Params[0].Key != "temperature" {
		t.Fatalf("expected temperature first, got %s", result.Params[0].Key)
	}
}

// Test 2: Cold-start fallback — deterministic ordering
func TestColdStartOrdering(t *testing.T) {
	req := &types.Request{
		Model:    "gpt-4",
		Messages: []types.Message{{Role: "user", Content: "Hello"}},
		System:   "Be helpful",
		Params: []types.Param{
			{Key: "temperature", Value: json.RawMessage(`0.7`)},
		},
		Tools: []types.Tool{
			{Name: "write_file"},
			{Name: "read_file"},
		},
	}

	opt := New()
	result := opt.ColdStart(req)

	// Field order: Messages, Model, Params, System, Tools (lexicographic)
	// Tools should be sorted: read_file, write_file
	if result.Tools[0].Name != "read_file" {
		t.Fatalf("expected read_file first, got %s", result.Tools[0].Name)
	}
}

// Test 3: Dynamic content append — changed messages appended as new user messages
func TestDynamicContentAppend(t *testing.T) {
	baseline := &types.Request{
		Messages: []types.Message{
			{Role: "user", Content: "Today is 2026-07-23, help me"},
		},
	}

	current := &types.Request{
		Messages: []types.Message{
			{Role: "user", Content: "Today is 2026-07-24, help me"},
		},
	}

	opt := New()
	result := opt.Optimize(current, baseline)

	// Baseline prefix restored (upstream cache hit), current's changed content appended
	if len(result.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(result.Messages))
	}
	if result.Messages[0].Content != "Today is 2026-07-23, help me" {
		t.Fatalf("expected baseline content restored at [0], got %v", result.Messages[0].Content)
	}
	if result.Messages[1].Content != "Today is 2026-07-24, help me" {
		t.Fatalf("expected current content appended at [1], got %v", result.Messages[1].Content)
	}
}
