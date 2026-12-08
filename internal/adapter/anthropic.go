package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func decodeAnthropic(raw []byte) (*types.Request, error) {
	req := &types.Request{Raw: raw, Provider: "anthropic"}

	orderedKeys, fieldMap, err := parseOrderedJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("anthropic decode: %w", err)
	}

	// Model
	if rawModel, ok := fieldMap["model"]; ok {
		var s string
		if err := json.Unmarshal(rawModel, &s); err != nil {
			return nil, fmt.Errorf("anthropic decode model: %w", err)
		}
		req.Model = s
	}

	// System — top-level field
	if rawSystem, ok := fieldMap["system"]; ok {
		var s string
		if err := json.Unmarshal(rawSystem, &s); err != nil {
			return nil, fmt.Errorf("anthropic decode system: %w", err)
		}
		req.System = s
	}

	// Messages
	if rawMsgs, ok := fieldMap["messages"]; ok {
		msgs, err := decodeAnthropicMessages(rawMsgs)
		if err != nil {
			return nil, fmt.Errorf("anthropic decode messages: %w", err)
		}
		req.Messages = msgs
	}

	// Tools
	if rawTools, ok := fieldMap["tools"]; ok {
		tools, err := decodeAnthropicTools(rawTools)
		if err != nil {
			return nil, fmt.Errorf("anthropic decode tools: %w", err)
		}
		req.Tools = tools
	}

	// Streaming flag. Keep "stream" in Params so re-encoding stays byte-faithful.
	if rawStream, ok := fieldMap["stream"]; ok {
		var stream bool
		if err := json.Unmarshal(rawStream, &stream); err == nil {
			req.Stream = stream
		}
	}

	// Params: everything NOT in the known set, in order
	knownKeys := map[string]bool{
		"model": true, "system": true, "messages": true, "tools": true,
	}
	for _, k := range orderedKeys {
		if knownKeys[k] {
			continue
		}
		req.Params = append(req.Params, types.Param{Key: k, Value: json.RawMessage(fieldMap[k])})
	}

	return req, nil
}

func decodeAnthropicMessages(raw []byte) ([]types.Message, error) {
	var rawMsgs []json.RawMessage
	if err := json.Unmarshal(raw, &rawMsgs); err != nil {
		return nil, err
	}

	messages := make([]types.Message, 0, len(rawMsgs))
	for _, rawMsg := range rawMsgs {
		var f map[string]json.RawMessage
		if err := json.Unmarshal(rawMsg, &f); err != nil {
			return nil, err
		}

		var role string
		if err := json.Unmarshal(f["role"], &role); err != nil {
			return nil, err
		}

		msg := types.Message{Role: role, Raw: append(json.RawMessage(nil), rawMsg...)}
		if rawContent, ok := f["content"]; ok {
			var s string
			if err := json.Unmarshal(rawContent, &s); err == nil {
				msg.Content = s
			} else {
				msg.Content = json.RawMessage(rawContent)
			}
		}

		messages = append(messages, msg)
	}

	return messages, nil
}

func decodeAnthropicTools(raw []byte) ([]types.Tool, error) {
	var rawTools []json.RawMessage
	if err := json.Unmarshal(raw, &rawTools); err != nil {
		return nil, err
	}

	tools := make([]types.Tool, 0, len(rawTools))
	for _, rawTool := range rawTools {
		var f struct {
			Name        string          `json:"name"`
			InputSchema json.RawMessage `json:"input_schema"`
		}
		if err := json.Unmarshal(rawTool, &f); err != nil {
			return nil, err
		}

		t := types.Tool{
			Name:   f.Name,
			Schema: f.InputSchema,
			Raw:    rawTool,
		}
		tools = append(tools, t)
	}

	return tools, nil
}

func encodeAnthropic(req *types.Request) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')

	// model
	writeJSONString(&buf, "model", req.Model, false)

	// system — top-level field
	if req.System != "" {
		buf.WriteByte(',')
		writeJSONKey(&buf, "system")
		buf.WriteByte(':')
		buf.WriteByte('"')
		buf.WriteString(escapeJSONString(req.System))
		buf.WriteByte('"')
	}

	// messages
	msgs := make([]interface{}, 0, len(req.Messages))
	for _, m := range req.Messages {
		if len(m.Raw) > 0 {
			msgs = append(msgs, json.RawMessage(m.Raw))
			continue
		}
		msgs = append(msgs, map[string]interface{}{
			"role":    m.Role,
			"content": m.Content,
		})
	}
	buf.WriteString(",\"messages\":")
	msgsRaw, err := marshalJSON(msgs)
	if err != nil {
		return nil, err
	}
	buf.Write(msgsRaw)

	// tools
	if len(req.Tools) > 0 {
		toolsRaw, err := encodeAnthropicTools(req.Tools)
		if err != nil {
			return nil, err
		}
		buf.WriteString(",\"tools\":")
		buf.Write(toolsRaw)
	}

	// params
	for _, p := range req.Params {
		buf.WriteByte(',')
		writeJSONKey(&buf, p.Key)
		buf.WriteByte(':')
		buf.Write(p.Value)
	}

	buf.WriteByte('}')
	return reindent(buf.Bytes(), req.Raw), nil
}

// encodeAnthropicTools writes the tools array, reusing the bytes each tool
// arrived with so a reorder stays an order-only change.
func encodeAnthropicTools(tools []types.Tool) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, t := range tools {
		if i > 0 {
			buf.WriteByte(',')
		}
		if raw := anthropicToolRawIfUnchanged(t); raw != nil {
			buf.Write(raw)
			continue
		}
		encoded, err := marshalJSON(map[string]interface{}{
			"name":         t.Name,
			"input_schema": json.RawMessage(t.Schema),
		})
		if err != nil {
			return nil, err
		}
		buf.Write(encoded)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// anthropicToolRawIfUnchanged returns the tool object exactly as received when
// the decoded tool still describes it.
func anthropicToolRawIfUnchanged(t types.Tool) []byte {
	if len(t.Raw) == 0 {
		return nil
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(t.Raw, &wrapper); err != nil {
		return nil
	}
	if !toolUnchanged(t, wrapper, "input_schema") {
		return nil
	}
	return t.Raw
}
