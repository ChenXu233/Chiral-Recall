package dataset

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Reply is the assistant output extracted from one upstream response, in the
// shape a training pipeline wants: what the model generated, not how it was
// transported.
type Reply struct {
	Content      string     `json:"content,omitempty"`
	Reasoning    string     `json:"reasoning_content,omitempty"`
	ToolCalls    []ToolCall `json:"tool_calls,omitempty"`
	FinishReason string     `json:"finish_reason,omitempty"`
}

// ToolCall is one function call the assistant emitted.
type ToolCall struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Empty reports whether the reply carries nothing worth training on. Error
// responses and aborted streams land here.
func (r Reply) Empty() bool {
	return r.Content == "" && r.Reasoning == "" && len(r.ToolCalls) == 0
}

// ExtractReplyOrEmpty is ExtractReply for callers inside the request path: a
// body it cannot parse is treated as "nothing to record" instead of an error.
func ExtractReplyOrEmpty(provider string, body []byte, streaming bool) Reply {
	reply, err := ExtractReply(provider, body, streaming)
	if err != nil {
		return Reply{}
	}
	return reply
}

// ExtractReply pulls the assistant message out of a JSON response or an SSE
// stream. An unusable body (an error payload, an empty stream) yields an empty
// reply rather than an error: the recorder skips it, the proxy keeps running.
func ExtractReply(provider string, body []byte, streaming bool) (Reply, error) {
	switch {
	case len(body) == 0:
		return Reply{}, nil
	case provider == "anthropic" && streaming:
		return extractAnthropicStream(body)
	case provider == "anthropic":
		return extractAnthropicJSON(body)
	case streaming:
		return extractOpenAIStream(body)
	default:
		return extractOpenAIJSON(body)
	}
}

// textOf decodes a content field that is either a string or an array of
// {type,text} parts (OpenAI-compatible servers use both).
func textOf(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var b bytes.Buffer
	for _, part := range parts {
		if part.Type == "" || part.Type == "text" || part.Type == "output_text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

type openaiToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func extractOpenAIJSON(body []byte) (Reply, error) {
	var root struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          json.RawMessage  `json:"content"`
				ReasoningContent string           `json:"reasoning_content"`
				Reasoning        string           `json:"reasoning"`
				ToolCalls        []openaiToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return Reply{}, fmt.Errorf("decode openai response: %w", err)
	}
	if len(root.Choices) == 0 {
		return Reply{}, nil
	}
	choice := root.Choices[0]
	reply := Reply{
		Content:      textOf(choice.Message.Content),
		Reasoning:    firstNonEmpty(choice.Message.ReasoningContent, choice.Message.Reasoning),
		FinishReason: choice.FinishReason,
	}
	for _, call := range choice.Message.ToolCalls {
		reply.ToolCalls = append(reply.ToolCalls, ToolCall{
			ID:        call.ID,
			Name:      call.Function.Name,
			Arguments: call.Function.Arguments,
		})
	}
	return reply, nil
}

func extractOpenAIStream(body []byte) (Reply, error) {
	reply := Reply{}
	var content, reasoning bytes.Buffer
	calls := map[int]*ToolCall{}
	order := []int{}

	for _, block := range sseBlocks(body) {
		var chunk struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					Content          json.RawMessage  `json:"content"`
					ReasoningContent string           `json:"reasoning_content"`
					Reasoning        string           `json:"reasoning"`
					ToolCalls        []openaiToolCall `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(block, &chunk); err != nil {
			// Keep-alive or vendor-specific payload; skip it.
			continue
		}
		for _, choice := range chunk.Choices {
			content.WriteString(textOf(choice.Delta.Content))
			reasoning.WriteString(firstNonEmpty(choice.Delta.ReasoningContent, choice.Delta.Reasoning))
			if choice.FinishReason != "" {
				reply.FinishReason = choice.FinishReason
			}
			for _, delta := range choice.Delta.ToolCalls {
				call, ok := calls[delta.Index]
				if !ok {
					call = &ToolCall{}
					calls[delta.Index] = call
					order = append(order, delta.Index)
				}
				if delta.ID != "" {
					call.ID = delta.ID
				}
				if delta.Function.Name != "" {
					call.Name = delta.Function.Name
				}
				call.Arguments += delta.Function.Arguments
			}
		}
	}

	reply.Content = content.String()
	reply.Reasoning = reasoning.String()
	for _, index := range order {
		reply.ToolCalls = append(reply.ToolCalls, *calls[index])
	}
	return reply, nil
}

type anthropicBlock struct {
	kind     string
	text     string
	thinking string
	id       string
	name     string
	args     string
}

func extractAnthropicJSON(body []byte) (Reply, error) {
	var root struct {
		Content []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return Reply{}, fmt.Errorf("decode anthropic response: %w", err)
	}
	reply := Reply{FinishReason: root.StopReason}
	var content, reasoning bytes.Buffer
	for _, block := range root.Content {
		switch block.Type {
		case "text":
			content.WriteString(block.Text)
		case "thinking":
			reasoning.WriteString(block.Thinking)
		case "tool_use":
			reply.ToolCalls = append(reply.ToolCalls, ToolCall{
				ID:        block.ID,
				Name:      block.Name,
				Arguments: string(block.Input),
			})
		}
	}
	reply.Content = content.String()
	reply.Reasoning = reasoning.String()
	return reply, nil
}

func extractAnthropicStream(body []byte) (Reply, error) {
	reply := Reply{}
	blocks := map[int]*anthropicBlock{}
	order := []int{}

	for _, block := range sseBlocks(body) {
		var event struct {
			Type         string `json:"type"`
			Index        int    `json:"index"`
			ContentBlock struct {
				Type     string `json:"type"`
				ID       string `json:"id"`
				Name     string `json:"name"`
				Thinking string `json:"thinking"`
				Text     string `json:"text"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
		}
		if err := json.Unmarshal(block, &event); err != nil {
			continue
		}
		switch event.Type {
		case "content_block_start":
			entry := &anthropicBlock{
				kind: event.ContentBlock.Type,
				id:   event.ContentBlock.ID,
				name: event.ContentBlock.Name,
			}
			entry.text += event.ContentBlock.Text
			entry.thinking += event.ContentBlock.Thinking
			blocks[event.Index] = entry
			order = append(order, event.Index)
		case "content_block_delta":
			entry, ok := blocks[event.Index]
			if !ok {
				entry = &anthropicBlock{}
				blocks[event.Index] = entry
				order = append(order, event.Index)
			}
			switch event.Delta.Type {
			case "text_delta":
				entry.text += event.Delta.Text
			case "thinking_delta":
				entry.thinking += event.Delta.Thinking
			case "input_json_delta":
				entry.args += event.Delta.PartialJSON
			}
		case "message_delta":
			if event.Delta.StopReason != "" {
				reply.FinishReason = event.Delta.StopReason
			}
		}
	}

	var content, reasoning bytes.Buffer
	for _, index := range order {
		entry := blocks[index]
		content.WriteString(entry.text)
		reasoning.WriteString(entry.thinking)
		if entry.kind == "tool_use" || entry.name != "" {
			args := entry.args
			if args == "" {
				args = "{}"
			}
			reply.ToolCalls = append(reply.ToolCalls, ToolCall{ID: entry.id, Name: entry.name, Arguments: args})
		}
	}
	reply.Content = content.String()
	reply.Reasoning = reasoning.String()
	return reply, nil
}

// sseBlocks splits an SSE body into data payloads, dropping comments, event
// names, and the [DONE] sentinel.
func sseBlocks(body []byte) [][]byte {
	body = bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
	var payloads [][]byte
	for _, block := range bytes.Split(body, []byte("\n\n")) {
		var data []byte
		for _, line := range bytes.Split(block, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if !bytes.HasPrefix(line, []byte("data:")) {
				continue
			}
			value := bytes.TrimSpace(line[len("data:"):])
			if len(data) > 0 {
				data = append(data, '\n')
			}
			data = append(data, value...)
		}
		if len(data) == 0 || bytes.Equal(data, []byte("[DONE]")) {
			continue
		}
		payloads = append(payloads, data)
	}
	return payloads
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
