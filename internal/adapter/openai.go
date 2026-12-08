package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

func decodeOpenai(raw []byte) (*types.Request, error) {
	req := &types.Request{Raw: raw, Provider: "openai"}

	orderedKeys, fieldMap, err := parseOrderedJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("openai decode: %w", err)
	}

	// Model
	if rawModel, ok := fieldMap["model"]; ok {
		var s string
		if err := json.Unmarshal(rawModel, &s); err != nil {
			return nil, fmt.Errorf("openai decode model: %w", err)
		}
		req.Model = s
	}

	// Messages
	if rawMsgs, ok := fieldMap["messages"]; ok {
		msgs, systemText, err := decodeOpenaiMessages(rawMsgs)
		if err != nil {
			return nil, fmt.Errorf("openai decode messages: %w", err)
		}
		req.Messages = msgs
		req.System = systemText
	}

	// Tools
	if rawTools, ok := fieldMap["tools"]; ok {
		tools, err := decodeOpenaiTools(rawTools)
		if err != nil {
			return nil, fmt.Errorf("openai decode tools: %w", err)
		}
		req.Tools = tools
	}

	// Tool choice
	if rawChoice, ok := fieldMap["tool_choice"]; ok {
		req.ToolChoice = json.RawMessage(rawChoice)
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
		"model": true, "messages": true, "tools": true, "tool_choice": true,
	}
	for _, k := range orderedKeys {
		if knownKeys[k] {
			continue
		}
		req.Params = append(req.Params, types.Param{Key: k, Value: json.RawMessage(fieldMap[k])})
	}

	return req, nil
}

func decodeOpenaiMessages(raw []byte) ([]types.Message, string, error) {
	var rawMsgs []json.RawMessage
	if err := json.Unmarshal(raw, &rawMsgs); err != nil {
		return nil, "", err
	}

	messages := make([]types.Message, 0, len(rawMsgs))
	var systemParts []string

	for _, rawMsg := range rawMsgs {
		var f map[string]json.RawMessage
		if err := json.Unmarshal(rawMsg, &f); err != nil {
			return nil, "", err
		}

		var role string
		if err := json.Unmarshal(f["role"], &role); err != nil {
			return nil, "", err
		}

		msg := types.Message{Role: role, Raw: append(json.RawMessage(nil), rawMsg...)}
		if rawContent, ok := f["content"]; ok {
			// Try to decode as string first
			var s string
			if err := json.Unmarshal(rawContent, &s); err == nil {
				msg.Content = s
				if role == "system" {
					systemParts = append(systemParts, s)
				}
			} else {
				// Array or object content — store as RawMessage
				msg.Content = json.RawMessage(rawContent)
			}
		}

		messages = append(messages, msg)
	}

	systemText := joinSystemParts(systemParts)
	return messages, systemText, nil
}

func decodeOpenaiTools(raw []byte) ([]types.Tool, error) {
	var rawTools []json.RawMessage
	if err := json.Unmarshal(raw, &rawTools); err != nil {
		return nil, err
	}

	tools := make([]types.Tool, 0, len(rawTools))
	for _, rawTool := range rawTools {
		var wrapper struct {
			Type     string          `json:"type"`
			Function json.RawMessage `json:"function"`
		}
		if err := json.Unmarshal(rawTool, &wrapper); err != nil {
			return nil, err
		}
		if wrapper.Type != "function" {
			continue
		}

		var fn struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
		}
		if err := json.Unmarshal(wrapper.Function, &fn); err != nil {
			return nil, err
		}

		t := types.Tool{
			Name:   fn.Name,
			Schema: fn.Parameters,
			Raw:    rawTool,
		}
		tools = append(tools, t)
	}

	return tools, nil
}

func encodeOpenai(req *types.Request) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')

	// model
	writeJSONString(&buf, "model", req.Model, false)

	// messages
	msgs := encodeOpenaiMessages(req)
	buf.WriteString(",\"messages\":")
	msgsRaw, err := marshalJSON(msgs)
	if err != nil {
		return nil, err
	}
	buf.Write(msgsRaw)

	// tools
	if len(req.Tools) > 0 {
		toolsRaw, err := encodeOpenaiTools(req.Tools)
		if err != nil {
			return nil, err
		}
		buf.WriteString(",\"tools\":")
		buf.Write(toolsRaw)
	}

	// tool_choice
	if req.ToolChoice != nil {
		buf.WriteString(",\"tool_choice\":")
		buf.Write(req.ToolChoice)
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

func encodeOpenaiMessages(req *types.Request) []interface{} {
	result := make([]interface{}, 0, len(req.Messages)+1)

	hasSystemMessage := false
	for _, m := range req.Messages {
		if m.Role == "system" {
			hasSystemMessage = true
			break
		}
	}
	// Only synthesize a system message when the parsed messages do not already
	// contain one. This preserves the original message object when possible.
	if req.System != "" && !hasSystemMessage {
		result = append(result, map[string]interface{}{
			"role":    "system",
			"content": req.System,
		})
	}

	for _, m := range req.Messages {
		if len(m.Raw) > 0 {
			result = append(result, json.RawMessage(m.Raw))
			continue
		}
		result = append(result, map[string]interface{}{
			"role":    m.Role,
			"content": m.Content,
		})
	}
	return result
}

// encodeOpenaiTools writes the tools array. A tool whose definition still
// matches the bytes it was decoded from is emitted verbatim: rebuilding it
// through a map reorders keys and escapes HTML characters, which shows up as a
// definition change in the byte diff even when only the order moved.
func encodeOpenaiTools(tools []types.Tool) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('[')
	for i, t := range tools {
		if i > 0 {
			buf.WriteByte(',')
		}
		if raw := openaiToolRawIfUnchanged(t); raw != nil {
			buf.Write(raw)
			continue
		}
		wrapper := map[string]interface{}{
			"type": "function",
			"function": map[string]interface{}{
				"name":       t.Name,
				"parameters": json.RawMessage(t.Schema),
			},
		}
		encoded, err := marshalJSON(wrapper)
		if err != nil {
			return nil, err
		}
		buf.Write(encoded)
	}
	buf.WriteByte(']')
	return buf.Bytes(), nil
}

// openaiToolRawIfUnchanged returns the tool object exactly as received when the
// decoded tool still describes it. Rebuilding an unchanged definition through a
// map reorders keys and escapes HTML characters, which turns an order-only
// change into a definition change in the byte diff.
func openaiToolRawIfUnchanged(t types.Tool) []byte {
	if len(t.Raw) == 0 {
		return nil
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(t.Raw, &wrapper); err != nil {
		return nil
	}
	fn, ok := wrapper["function"]
	if !ok {
		return nil
	}
	var container map[string]json.RawMessage
	if err := json.Unmarshal(fn, &container); err != nil {
		return nil
	}
	if !toolUnchanged(t, container, "parameters") {
		return nil
	}
	return t.Raw
}
