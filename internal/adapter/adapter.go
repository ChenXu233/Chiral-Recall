package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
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

// marshalJSON serializes v the way providers do: no HTML escaping. Go's
// encoding/json turns &, < and > into \u0026/\u003c/\u003e by default, which
// would turn an unchanged prefix into a byte-level diff.
func marshalJSON(v interface{}) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// jsonEqual reports whether two JSON documents are semantically equal,
// ignoring key order and whitespace.
func jsonEqual(a, b []byte) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	var av, bv interface{}
	da := json.NewDecoder(bytes.NewReader(a))
	db := json.NewDecoder(bytes.NewReader(b))
	da.UseNumber()
	db.UseNumber()
	if err := da.Decode(&av); err != nil {
		return false
	}
	if err := db.Decode(&bv); err != nil {
		return false
	}
	return reflect.DeepEqual(av, bv)
}

// toolUnchanged reports whether a decoded tool still matches the object it came
// from. Providers nest the schema under different keys, so the caller picks the
// container and passes the schema field name.
func toolUnchanged(t types.Tool, container map[string]json.RawMessage, schemaField string) bool {
	var name string
	if err := json.Unmarshal(container["name"], &name); err != nil || name != t.Name {
		return false
	}
	return jsonEqual(container[schemaField], t.Schema)
}

// reindent restores the whitespace layout of the original body. encode builds
// compact JSON, so a client that pretty-prints its request would get a body
// where every byte changed — which costs the cache prefix the optimizer is
// trying to save, and makes the byte diff unreadable.
func reindent(encoded, original []byte) []byte {
	unit := indentUnit(original)
	if unit == "" {
		return encoded
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, encoded, "", unit); err != nil {
		return encoded
	}
	return buf.Bytes()
}

// indentUnit returns the indentation used by a pretty-printed JSON body, or ""
// when the body is written on a single line.
func indentUnit(original []byte) string {
	for i := 0; i < len(original); i++ {
		if original[i] != '\n' {
			continue
		}
		j := i + 1
		for j < len(original) && (original[j] == ' ' || original[j] == '\t') {
			j++
		}
		if j == i+1 || j >= len(original) || original[j] == '\n' {
			continue
		}
		return string(original[i+1 : j])
	}
	return ""
}

// writeFields writes JSON object members in the order the request arrived with,
// then any known field the original body did not contain. Reordering top-level
// keys changes every byte after the first moved key, so the order is part of
// the body, not a cosmetic detail.
func writeFields(buf *bytes.Buffer, fields map[string][]byte, keyOrder []string, fallback []string) {
	written := make(map[string]bool, len(fields))
	first := true
	emit := func(key string) {
		value, ok := fields[key]
		if !ok || written[key] {
			return
		}
		if !first {
			buf.WriteByte(',')
		}
		first = false
		written[key] = true
		writeJSONKey(buf, key)
		buf.WriteByte(':')
		buf.Write(value)
	}
	for _, key := range keyOrder {
		emit(key)
	}
	for _, key := range fallback {
		emit(key)
	}
}

// joinSystemParts joins multiple system message content parts with newlines.
func joinSystemParts(parts []string) string {
	return strings.Join(parts, "\n")
}
