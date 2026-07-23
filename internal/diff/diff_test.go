package diff

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestIdenticalContent(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[]}`
	curr := `{"model":"gpt-4","messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeIdentical {
		t.Fatalf("expected %s, got %s", TypeIdentical, result.DiffType)
	}
	if len(result.Hunks) != 0 {
		t.Fatal("expected no hunks for identical content")
	}
}

func TestToolsOrderChanged(t *testing.T) {
	prev := `{"model":"gpt-4","tools":[{"name":"write_file","parameters":{}},{"name":"read_file","parameters":{}}],"messages":[]}`
	curr := `{"model":"gpt-4","tools":[{"name":"read_file","parameters":{}},{"name":"write_file","parameters":{}}],"messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeToolsOrderChanged {
		t.Fatalf("expected %s, got %s", TypeToolsOrderChanged, result.DiffType)
	}
	if result.Stats.Lines == 0 {
		t.Fatal("expected diff lines")
	}
}

func TestStructureOrderChanged(t *testing.T) {
	prev := `{"b":2,"a":1}`
	curr := `{"a":1,"b":2}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeStructureOrderChanged {
		t.Fatalf("expected %s, got %s", TypeStructureOrderChanged, result.DiffType)
	}
}

func TestMessageContentChanged(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	curr := `{"model":"gpt-4","messages":[{"role":"user","content":"Hi there"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeMessageContentChanged {
		t.Fatalf("expected %s, got %s", TypeMessageContentChanged, result.DiffType)
	}
}

func TestSystemPromptChanged(t *testing.T) {
	prev := `{"model":"gpt-4","system":"Be concise.","messages":[]}`
	curr := `{"model":"gpt-4","system":"Be detailed and thorough.","messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeSystemPromptChanged {
		t.Fatalf("expected %s, got %s", TypeSystemPromptChanged, result.DiffType)
	}
}

func TestModelChanged(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[]}`
	curr := `{"model":"gpt-4-turbo","messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeModelChanged {
		t.Fatalf("expected %s, got %s", TypeModelChanged, result.DiffType)
	}
}

func TestParameterChanged(t *testing.T) {
	prev := `{"model":"gpt-4","temperature":0.7,"messages":[]}`
	curr := `{"model":"gpt-4","temperature":0.9,"messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeParameterChanged {
		t.Fatalf("expected %s, got %s", TypeParameterChanged, result.DiffType)
	}
}

func TestWhitespaceOnly(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[]}`
	curr := `{"model":"gpt-4",  "messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeWhitespaceOnly {
		t.Fatalf("expected %s, got %s", TypeWhitespaceOnly, result.DiffType)
	}
}

func TestToolsDefinitionChanged(t *testing.T) {
	prev := `{"model":"gpt-4","tools":[{"name":"write_file","parameters":{"type":"object"}}],"messages":[]}`
	curr := `{"model":"gpt-4","tools":[{"name":"write_file","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}],"messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeToolsDefinitionChanged {
		t.Fatalf("expected %s, got %s", TypeToolsDefinitionChanged, result.DiffType)
	}
}

func TestMessagesOrderChanged(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[{"role":"user","content":"A"},{"role":"assistant","content":"B"}]}`
	curr := `{"model":"gpt-4","messages":[{"role":"assistant","content":"B"},{"role":"user","content":"A"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeMessagesOrderChanged {
		t.Fatalf("expected %s, got %s", TypeMessagesOrderChanged, result.DiffType)
	}
}

func TestDynamicContentTimestampOnly(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[{"role":"user","content":"Current time: 2024-01-15T10:00:00Z"}]}`
	curr := `{"model":"gpt-4","messages":[{"role":"user","content":"Current time: 2024-01-16T14:30:00Z"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeDynamicContent {
		t.Fatalf("expected %s, got %s", TypeDynamicContent, result.DiffType)
	}
}

func TestDynamicContentUUID(t *testing.T) {
	prev := `{"model":"gpt-4","session_id":"550e8400-e29b-41d4-a716-446655440000","messages":[]}`
	curr := `{"model":"gpt-4","session_id":"550e8400-e29b-41d4-a716-446655440001","messages":[]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeDynamicContent {
		t.Fatalf("expected %s, got %s", TypeDynamicContent, result.DiffType)
	}
}

func TestToolsOrderChangedNested(t *testing.T) {
	prev := `{"model":"gpt-4","tools":[{"name":"z_tool","description":"Last"},{"name":"a_tool","description":"First"}]}`
	curr := `{"model":"gpt-4","tools":[{"name":"a_tool","description":"First"},{"name":"z_tool","description":"Last"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType != TypeToolsOrderChanged {
		t.Fatalf("expected %s, got %s", TypeToolsOrderChanged, result.DiffType)
	}
	if result.Stats.Lines == 0 {
		t.Fatal("expected diff lines")
	}
}

func TestUnknownDiff(t *testing.T) {
	prev := `[1,2,3]`
	curr := `[1,2,4]`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType == "" {
		t.Fatal("expected non-empty DiffType")
	}
}

func TestLargePayloadResilience(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[{"role":"user","content":"` + strings.Repeat("A", 10000) + `"}]}`
	curr := `{"model":"gpt-4","messages":[{"role":"user","content":"` + strings.Repeat("B", 10000) + `"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if result.DiffType == "" {
		t.Fatal("expected non-empty DiffType")
	}
	if result.Stats.Lines == 0 {
		t.Fatal("expected diff lines")
	}
}

func TestHunksArePopulated(t *testing.T) {
	prev := `{"model":"gpt-4","messages":[{"role":"user","content":"Hello"}]}`
	curr := `{"model":"gpt-4","messages":[{"role":"user","content":"Hi there"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))
	if len(result.Hunks) == 0 {
		t.Fatal("expected hunks for content change")
	}
	if result.Raw == "" {
		t.Fatal("expected raw diff output")
	}
}

func TestStatsAccuracy(t *testing.T) {
	prev := `{"model":"gpt-4","temperature":0.7,"messages":[]}`
	curr := `{"model":"gpt-4","temperature":0.9,"messages":[{"role":"user","content":"test"}]}`

	result := GenerateDiff([]byte(prev), []byte(curr))

	if result.DiffType == "" {
		t.Fatal("expected non-empty DiffType")
	}
	if result.Stats.Insertions <= 0 && result.Stats.Deletions <= 0 {
		t.Fatal("expected non-zero stats for actual changes")
	}
}

// Helper to verify the result serializes to JSON without error
func TestDiffResultJSONMarshal(t *testing.T) {
	result := GenerateDiff(
		[]byte(`{"model":"gpt-4","messages":[]}`),
		[]byte(`{"model":"gpt-4","messages":[{"role":"user","content":"Hi"}]}`),
	)

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("failed to marshal DiffResult: %v", err)
	}
	if !strings.Contains(string(data), result.DiffType) {
		t.Fatal("marshalled JSON should contain the DiffType")
	}
}
