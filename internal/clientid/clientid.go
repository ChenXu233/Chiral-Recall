// Package clientid extracts an optional client-provided conversation alias and
// tracks how reliable it is. The raw value is never persisted or sent upstream;
// only a domain-separated SHA-256 is stored locally.
package clientid

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
)

// HeaderNames are checked in order. X-Chiral-Session-Id lets clients echo the
// session id returned by this proxy; the others are common client conventions.
var HeaderNames = []string{
	"X-Chiral-Session-Id",
	"X-Chiral-Client-Session",
	"X-Client-Session-Id",
	"X-Conversation-Id",
}

const maxAliasLength = 256

// Quality describes how much the client alias can be trusted.
const (
	QualityAbsent   = "absent"
	QualityValid    = "valid"
	QualityUnstable = "unstable"
	QualityConflict = "conflict"
	QualityFake     = "fake"
)

// Extract returns the first non-empty, bounded alias header value.
func Extract(headers http.Header) string {
	if headers == nil {
		return ""
	}
	for _, name := range HeaderNames {
		value := strings.TrimSpace(headers.Get(name))
		if value == "" {
			continue
		}
		if len(value) > maxAliasLength {
			continue
		}
		return value
	}
	return ""
}

// Hash returns the stored form of an alias. It is not reversible in practice
// for UUID-like values and never contains the raw client id.
func Hash(value string) string {
	if value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("chiral-client-session:v1\x00" + value))
	return hex.EncodeToString(sum[:])[:32]
}

// DeriveQuality ranks the evidence. A reused alias with repeated conflicts is
// treated as fake rather than merely unstable.
func DeriveQuality(aliases, conflicts int) string {
	switch {
	case conflicts >= 3:
		return QualityFake
	case conflicts > 0:
		return QualityConflict
	case aliases > 1:
		return QualityUnstable
	case aliases == 1:
		return QualityValid
	default:
		return QualityAbsent
	}
}
