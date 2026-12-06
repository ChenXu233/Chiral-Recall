package cacheunit

import (
	"testing"
	"time"
)

type memoryStore struct {
	units []*Unit
}

func (m *memoryStore) SaveUnit(unit *Unit) error {
	for i, existing := range m.units {
		if existing.UnitID == unit.UnitID {
			m.units[i] = unit
			return nil
		}
	}
	m.units = append(m.units, unit)
	return nil
}

func (m *memoryStore) ListUnits(provider, model string, now time.Time) ([]*Unit, error) {
	var result []*Unit
	for _, unit := range m.units {
		if unit.Provider == provider && unit.Model == model && unit.ExpiresAt.After(now) {
			result = append(result, unit)
		}
	}
	return result, nil
}

func TestPredictLongestUnit(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	promptA := []byte("prefix-A")
	promptAB := []byte("prefix-A+B")

	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", promptA, 100, now); err != nil {
		t.Fatal(err)
	}
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", promptAB, 150, now); err != nil {
		t.Fatal(err)
	}

	pred := model.Predict("openai", "deepseek-chat", []byte("prefix-A+B+C"), 200, now)
	if pred.HitTokens != 150 {
		t.Fatalf("expected longest unit 150, got %+v", pred)
	}
	if pred.MissTokens != 50 {
		t.Fatalf("expected miss 50, got %+v", pred)
	}
}

func TestPredictExpired(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 100, now); err != nil {
		t.Fatal(err)
	}
	pred := model.Predict("openai", "deepseek-chat", []byte("prefix-more"), 120, now.Add(2*time.Hour))
	if pred.HitTokens != 0 {
		t.Fatalf("expired unit must not match: %+v", pred)
	}
}

func TestPredictProviderModelIsolation(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	now := time.Now()
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 100, now); err != nil {
		t.Fatal(err)
	}
	if pred := model.Predict("openai", "other-model", []byte("prefix-more"), 120, now); pred.HitTokens != 0 {
		t.Fatalf("model isolation failed: %+v", pred)
	}
	if pred := model.Predict("anthropic", "deepseek-chat", []byte("prefix-more"), 120, now); pred.HitTokens != 0 {
		t.Fatalf("provider isolation failed: %+v", pred)
	}
}

func TestCommonPrefixUnit(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	model.SetMinCommonBytes(8)
	now := time.Now()

	a := []byte("common-prefix-A+B")
	b := []byte("common-prefix-A+C")
	if _, err := model.ObserveRequest("openai", "deepseek-chat", "s1", a, 100, now); err != nil {
		t.Fatal(err)
	}
	if _, err := model.ObserveCommonPrefix("openai", "deepseek-chat", "s1", a, b, 100, 100, now); err != nil {
		t.Fatal(err)
	}
	pred := model.Predict("openai", "deepseek-chat", []byte("common-prefix-A+D"), 100, now)
	if pred.HitTokens == 0 {
		t.Fatalf("expected common-prefix hit, got %+v", pred)
	}
	if pred.Kind != KindCommonPrefix {
		t.Fatalf("expected common prefix kind, got %+v", pred)
	}
}

func TestObserveWithoutUsageIsNoop(t *testing.T) {
	store := &memoryStore{}
	model := New(store, time.Hour)
	unit, err := model.ObserveRequest("openai", "deepseek-chat", "s1", []byte("prefix"), 0, time.Now())
	if err != nil || unit != nil {
		t.Fatalf("expected no unit without prompt tokens, got %+v %v", unit, err)
	}
}
