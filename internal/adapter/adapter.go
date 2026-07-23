package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/chiral-recall/chiral-recall/internal/types"
)

// Decode parses raw provider-specific JSON into the internal Request format.
func Decode(provider string, raw []byte) (*types.Request, error) {
	switch provider {
	case "openai":
		return decodeOpenai(raw)
	case "anthropic":
		return decodeAnthropic(raw)
	default:
		return nil, fmt.Errorf("unknown provider: %s", provider)
	}
}

// Encode serializes the internal Request back to provider-specific JSON.
func Encode(req *types.Request) ([]byte, error) {
	switch req.Provider {
	case "openai":
		return encodeOpenai(req)
	case "anthropic":
		return encodeAnthropic(req)
	default:
		return nil, fmt.Errorf("unknown provider: %s", req.Provider)
	}
}

// parseOrderedJSON reads a JSON object's top-level keys in document order.
func parseOrderedJSON(raw []byte) ([]string, map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	// Use raw numbers to preserve exact numeric representations
	dec.UseNumber()

	t, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if t != json.Delim('{') {
		return nil, nil, fmt.Errorf("expected JSON object")
	}

	orderedKeys := make([]string, 0)
	fieldMap := make(map[string]json.RawMessage)

	for dec.More() {
		keyToken, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := keyToken.(string)
		if !ok {
			return nil, nil, fmt.Errorf("expected string key, got %T", keyToken)
		}

		// Consume the value as raw JSON
		var rawVal json.RawMessage
		if err := dec.Decode(&rawVal); err != nil {
			return nil, nil, err
		}

		orderedKeys = append(orderedKeys, key)
		fieldMap[key] = rawVal
	}

	// Consume closing brace
	_, err = dec.Token()
	if err != nil && err != io.EOF {
		return nil, nil, err
	}

	return orderedKeys, fieldMap, nil
}

// writeJSONString writes `"key":"value"` (if value non-empty) or `"key":value` (if value empty).
// When leadingComma is false, no comma is prepended.
func writeJSONString(buf *bytes.Buffer, key, value string, leadingComma bool) {
	if leadingComma {
		buf.WriteByte(',')
	}
	buf.WriteByte('"')
	buf.WriteString(key)
	buf.WriteString("\":\"")
	buf.WriteString(escapeJSONString(value))
	buf.WriteByte('"')
}

// writeJSONKey writes `"key"` without trailing colon or value.
func writeJSONKey(buf *bytes.Buffer, key string) {
	buf.WriteByte('"')
	buf.WriteString(escapeJSONString(key))
	buf.WriteByte('"')
}

// escapeJSONString escapes a string for safe JSON embedding.
func escapeJSONString(s string) string {
	var buf strings.Builder
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString("\\\"")
		case '\\':
			buf.WriteString("\\\\")
		case '\n':
			buf.WriteString("\\n")
		case '\r':
			buf.WriteString("\\r")
		case '\t':
			buf.WriteString("\\t")
		default:
			buf.WriteRune(r)
		}
	}
	return buf.String()
}

// joinSystemParts joins multiple system message content parts with newlines.
func joinSystemParts(parts []string) string {
	return strings.Join(parts, "\n")
}
