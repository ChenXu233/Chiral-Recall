package clientid

import (
	"net/http"
	"strings"
	"testing"
)

func TestExtract(t *testing.T) {
	headers := http.Header{}
	if got := Extract(headers); got != "" {
		t.Fatalf("empty headers should give no alias, got %q", got)
	}
	headers.Set("X-Client-Session-Id", "  conv-1  ")
	if got := Extract(headers); got != "conv-1" {
		t.Fatalf("expected trimmed alias, got %q", got)
	}
	headers.Set("X-Chiral-Session-Id", "sess_echo")
	if got := Extract(headers); got != "sess_echo" {
		t.Fatalf("X-Chiral-Session-Id should take precedence, got %q", got)
	}
	headers.Set("X-Chiral-Session-Id", strings.Repeat("x", maxAliasLength+1))
	if got := Extract(headers); got != "conv-1" {
		t.Fatalf("oversized alias should be skipped, got %q", got)
	}
}

func TestHash(t *testing.T) {
	if Hash("") != "" {
		t.Fatal("empty alias must hash to empty")
	}
	a, b := Hash("conv-1"), Hash("conv-1")
	if a != b || len(a) != 32 {
		t.Fatalf("hash should be stable and 32 hex chars: %q %q", a, b)
	}
	if Hash("conv-1") == Hash("conv-2") {
		t.Fatal("different aliases must hash differently")
	}
	if strings.Contains(a, "conv-1") {
		t.Fatal("hash must not contain the raw alias")
	}
}

func TestDeriveQuality(t *testing.T) {
	cases := []struct {
		aliases, conflicts int
		want               string
	}{
		{0, 0, QualityAbsent},
		{1, 0, QualityValid},
		{2, 0, QualityUnstable},
		{1, 1, QualityConflict},
		{1, 2, QualityConflict},
		{1, 3, QualityFake},
		{2, 5, QualityFake},
	}
	for _, test := range cases {
		if got := DeriveQuality(test.aliases, test.conflicts); got != test.want {
			t.Errorf("DeriveQuality(%d, %d) = %q, want %q", test.aliases, test.conflicts, got, test.want)
		}
	}
}
