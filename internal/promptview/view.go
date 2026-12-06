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
		cv.Messages = append(cv.Messages, canonicalMessage{
			Role:    message.Role,
			Content: canonicalValue(message.Content),
		})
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

func messagesEqual(a, b types.Message) bool {
	if a.Role != b.Role {
		return false
	}
	return reflect.DeepEqual(canonicalValue(a.Content), canonicalValue(b.Content))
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
