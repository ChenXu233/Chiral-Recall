package promptview

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// View is the prompt-visible part of a request: everything the provider uses
// to assemble the prompt, and nothing that only affects transport or sampling.
type View struct {
	Provider     string
	Model        string
	System       string
	Messages     []types.Message
	Tools        []types.Tool
	ToolChoice   json.RawMessage
	CacheControl json.RawMessage
}

// FromRequest builds a prompt view from the internal request.
func FromRequest(req *types.Request) *View {
	v := &View{
		Provider:   req.Provider,
		Model:      req.Model,
		System:     req.System,
		Messages:   req.Messages,
		Tools:      req.Tools,
		ToolChoice: req.ToolChoice,
	}
	for _, param := range req.Params {
		if param.Key == "cache_control" {
			v.CacheControl = param.Value
			break
		}
	}
	return v
}

type canonicalMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
	Raw     interface{} `json:"raw,omitempty"`
}

type canonicalTool struct {
	Name       string      `json:"name"`
	Definition interface{} `json:"definition"`
}

type canonicalView struct {
	Provider     string             `json:"provider"`
	Model        string             `json:"model"`
	System       string             `json:"system"`
	Messages     []canonicalMessage `json:"messages"`
	Tools        []canonicalTool    `json:"tools"`
	ToolChoice   interface{}        `json:"tool_choice,omitempty"`
	CacheControl interface{}        `json:"cache_control,omitempty"`
}

// Canonical returns a deterministic, prompt-visible byte representation.
// Object key order and insignificant JSON formatting are normalized; message
// order, tool order, and string content are preserved.
func (v *View) Canonical() []byte {
	cv := canonicalView{
		Provider:     v.Provider,
		Model:        v.Model,
		System:       v.System,
		Messages:     make([]canonicalMessage, 0, len(v.Messages)),
		Tools:        make([]canonicalTool, 0, len(v.Tools)),
		ToolChoice:   canonicalValue(v.ToolChoice),
		CacheControl: canonicalValue(v.CacheControl),
	}
	for _, message := range v.Messages {
		cv.Messages = append(cv.Messages, canonicalMessageValue(message))
	}
	for _, tool := range v.Tools {
		definition := canonicalValue(tool.Raw)
		if definition == nil {
			definition = map[string]interface{}{
				"name":   tool.Name,
				"schema": canonicalValue(tool.Schema),
			}
		}
		cv.Tools = append(cv.Tools, canonicalTool{Name: tool.Name, Definition: definition})
	}
	data, _ := json.Marshal(cv)
	return data
}

// PromptText renders the prompt-visible content in cache order: provider/model,
// system, tools, then messages. Unlike Canonical JSON, it is append-friendly:
// if a later request only adds messages, the earlier request's text is a prefix.
// This is the byte sequence used by the cache-unit model.
func (v *View) PromptText() []byte {
	return v.renderPrompt(-1)
}

// PromptThroughMessage returns PromptText truncated after the message at index
// (inclusive). It returns nil when the index is out of range. The result is
// always a byte prefix of PromptText, which is what cache-unit matching needs.
func (v *View) PromptThroughMessage(index int) []byte {
	if index < 0 || index >= len(v.Messages) {
		return nil
	}
	return v.renderPrompt(index)
}

// LastRoleIndex returns the index of the last message with the given role, or
// -1 when there is none.
func (v *View) LastRoleIndex(role string) int {
	for i := len(v.Messages) - 1; i >= 0; i-- {
		if v.Messages[i].Role == role {
			return i
		}
	}
	return -1
}

// renderPrompt renders the full prompt when lastMessage is negative, otherwise
// it stops after that message index.
func (v *View) renderPrompt(lastMessage int) []byte {
	var b bytes.Buffer
	b.WriteString("provider=")
	b.WriteString(v.Provider)
	b.WriteByte('\n')
	b.WriteString("model=")
	b.WriteString(v.Model)
	b.WriteByte('\n')
	b.WriteString("system=")
	b.WriteString(v.System)
	b.WriteByte('\n')
	for _, tool := range v.Tools {
		b.WriteString("tool=")
		b.WriteString(tool.Name)
		b.WriteByte('\n')
		if definition := canonicalJSON(tool.Raw); len(definition) > 0 {
			b.Write(definition)
		} else {
			b.WriteString(tool.Name)
		}
		b.WriteByte('\n')
	}
	b.WriteString("tool_choice=")
	b.Write(canonicalJSON(v.ToolChoice))
	b.WriteByte('\n')
	for i, message := range v.Messages {
		b.WriteString("message=")
		b.WriteString(message.Role)
		b.WriteByte('\n')
		if len(message.Raw) > 0 {
			b.Write(canonicalJSON(message.Raw))
		} else {
			b.Write(contentText(message.Content))
		}
		b.WriteByte('\n')
		if i == lastMessage {
			break
		}
	}
	return b.Bytes()
}

func contentText(value interface{}) []byte {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return []byte(v)
	default:
		return canonicalJSON(value)
	}
}

func canonicalJSON(value interface{}) []byte {
	value = canonicalValue(value)
	if value == nil {
		return nil
	}
	data, _ := json.Marshal(value)
	return data
}

// Hash returns the hex SHA-256 of the canonical prompt view.
func (v *View) Hash() string {
	sum := sha256.Sum256(v.Canonical())
	return hex.EncodeToString(sum[:])
}

// AppendOnly reports whether v extends prev without changing any previous
// message. Tool definitions may change; that is a cache miss, not a new
// conversation.
func (v *View) AppendOnly(prev *View) bool {
	if prev == nil {
		return false
	}
	if v.Provider != prev.Provider || v.Model != prev.Model || v.System != prev.System {
		return false
	}
	if len(v.Messages) <= len(prev.Messages) {
		return false
	}
	for i := range prev.Messages {
		if !messagesEqual(prev.Messages[i], v.Messages[i]) {
			return false
		}
	}
	return true
}

// CommonPrefixLen returns the byte length of the common canonical prefix.
func (v *View) CommonPrefixLen(other *View) int {
	if other == nil {
		return 0
	}
	a, b := v.Canonical(), other.Canonical()
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	i := 0
	for i < max && a[i] == b[i] {
		i++
	}
	return i
}

// CanonicalJSON returns deterministic JSON for a raw/interface value.
func CanonicalJSON(value interface{}) []byte {
	return canonicalJSON(value)
}

// MessageEqual reports whether two messages have the same prompt-visible role
// and content (object key order normalized).
func MessageEqual(a, b types.Message) bool {
	return messagesEqual(a, b)
}

// ContentText returns the prompt-visible text for a message content value.
func ContentText(value interface{}) string {
	return string(contentText(value))
}

// ToolDefinition returns the canonical JSON of a tool definition.
func ToolDefinition(tool types.Tool) []byte {
	if definition := canonicalJSON(tool.Raw); len(definition) > 0 {
		return definition
	}
	return canonicalJSON(map[string]interface{}{"name": tool.Name, "schema": tool.Schema})
}

// ToolDefinitionsEqual compares two tool definitions after canonicalization.
func ToolDefinitionsEqual(a, b types.Tool) bool {
	return bytes.Equal(ToolDefinition(a), ToolDefinition(b))
}

func messagesEqual(a, b types.Message) bool {
	return reflect.DeepEqual(canonicalMessageValue(a), canonicalMessageValue(b))
}

func canonicalMessageValue(m types.Message) canonicalMessage {
	cm := canonicalMessage{
		Role:    m.Role,
		Content: canonicalValue(m.Content),
	}
	if len(m.Raw) > 0 {
		cm.Raw = canonicalValue(m.Raw)
	}
	return cm
}

func canonicalValue(value interface{}) interface{} {
	switch v := value.(type) {
	case nil:
		return nil
	case string:
		return v
	case json.RawMessage:
		return decodeJSON(v)
	case []byte:
		return decodeJSON(v)
	default:
		data, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		return decodeJSON(data)
	}
}

func decodeJSON(raw []byte) interface{} {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value interface{}
	if err := dec.Decode(&value); err != nil {
		return string(raw)
	}
	return value
}
