// Package dataset turns proxy traffic into local training data. It is off by
// default and, when on, keeps only clean sequences: one model per chain, one
// thinking mode per chain, append-only history, no optimizer rewrite, a
// complete assistant reply.
//
// Two kinds of rejection, because they age differently. Switching model or
// thinking mode breaks everything after it — those settings are not in the
// recorded messages, so a chain that changed them no longer describes one
// model's behaviour and the session is poisoned from that point on. A rewritten
// history or a dropped turn does not: every sample carries its own full
// conversation, so the next turn that appends cleanly is still readable.
package dataset

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// Skip reasons. They are stable identifiers so a log line can be traced back
// to a rule instead of a sentence.
const (
	SkipDisabled         = "disabled"
	SkipStatus           = "upstream_status"
	SkipOptimizer        = "optimizer_rewrite"
	SkipNoRequest        = "no_request"
	SkipEmptyReply       = "empty_reply"
	SkipTruncated        = "truncated_reply"
	SkipNoModel          = "no_model"
	SkipChainBroken      = "chain_broken"
	SkipModelChanged     = "model_changed"
	SkipReasoningChanged = "reasoning_mode_changed"
	SkipNotAppendOnly    = "not_append_only"
)

// chainTTL is how long a session's chain state is remembered without new turns.
const chainTTL = 12 * time.Hour

// Record is one training sample: the full conversation the model saw, ending
// with the assistant reply it produced.
type Record struct {
	SessionID    string            `json:"session_id"`
	Turn         int               `json:"turn"`
	Provider     string            `json:"provider"`
	Model        string            `json:"model"`
	CreatedAt    time.Time         `json:"created_at"`
	Messages     []json.RawMessage `json:"messages"`
	Tools        []json.RawMessage `json:"tools,omitempty"`
	FinishReason string            `json:"finish_reason,omitempty"`
	Usage        *types.Usage      `json:"usage,omitempty"`
}

// Turn is what one completed request contributes to a chain.
type Turn struct {
	SessionID  string
	TurnNumber int
	Provider   string
	Model      string
	Status     int
	Request    *types.Request // the request as the model saw it
	Previous   *types.Request // previous turn of the same session, nil for the first
	// Prompt and PreviousPrompt are the append-friendly renderings the caller
	// already computed for its own cache work. When set they replace rendering
	// the request again.
	Prompt         []byte
	PreviousPrompt []byte
	Reply          Reply
	Usage          *types.Usage
	OptimizerMode  string
	At             time.Time
}

// chain is the per-session state that decides whether a sequence is still
// clean. It is deliberately small: model, thinking mode, broken flag.
type chain struct {
	model     string
	reasoning bool
	broken    string
	lastSeen  time.Time
	samples   int
}

// Recorder appends clean turns to one JSONL file per session under Dir.
type Recorder struct {
	mu     sync.Mutex
	dir    string
	chains map[string]*chain
	now    func() time.Time
}

// NewRecorder creates a recorder writing under dir. The directory is created on
// the first write, so an enabled-but-unused recorder leaves no empty folders.
func NewRecorder(dir string) *Recorder {
	return &Recorder{dir: dir, chains: make(map[string]*chain), now: time.Now}
}

// Dir reports where samples are written.
func (r *Recorder) Dir() string {
	if r == nil {
		return ""
	}
	return r.dir
}

// Record checks turn against the chain rules and appends it to the session's
// JSONL file when it passes. The returned reason is "" when a sample was
// written, otherwise the rule that rejected it. An IO failure is returned as
// err and never breaks the proxy.
func (r *Recorder) Record(turn Turn) (string, error) {
	if r == nil {
		return SkipDisabled, nil
	}
	if turn.Status != 0 && turn.Status != 200 {
		return SkipStatus, nil
	}
	if turn.OptimizerMode != "" {
		// The optimizer rewrote the prompt; the recorded history would not be
		// what the client sent, so it is not a faithful sample.
		return SkipOptimizer, nil
	}
	if turn.Request == nil {
		return SkipNoRequest, nil
	}
	if turn.Model == "" {
		return SkipNoModel, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := turn.At
	if now.IsZero() {
		now = r.now()
	}
	state := r.chainFor(turn.SessionID, now)
	if state.broken != "" {
		return SkipChainBroken + ":" + state.broken, nil
	}

	// Model and thinking mode are observed on every turn, including the ones
	// dropped further down: switching either one breaks the chain even if that
	// particular turn never becomes a sample, because its reply lands in the
	// history of every later turn.
	reasoning := thinkingMode(turn.Request, turn.Reply)
	if state.model != "" && state.model != turn.Model {
		state.broken = SkipModelChanged
		return SkipModelChanged, nil
	}
	if state.model != "" && state.reasoning != reasoning {
		state.broken = SkipReasoningChanged
		return SkipReasoningChanged, nil
	}
	state.model = turn.Model
	state.reasoning = reasoning

	if turn.Reply.Empty() {
		return SkipEmptyReply, nil
	}
	if truncated(turn.Reply.FinishReason) {
		return SkipTruncated, nil
	}
	// A rewrite is not fatal: each sample carries its own full conversation, so
	// the turns that continue from the rewritten point are still readable. Only
	// this turn is dropped.
	if turn.Previous != nil && !appendOnly(turn) {
		return SkipNotAppendOnly, nil
	}

	if err := r.append(buildRecord(turn, now)); err != nil {
		return "", err
	}
	state.samples++
	return "", nil
}

// Samples reports how many clean turns a session has written this run.
func (r *Recorder) Samples(sessionID string) int {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if state, ok := r.chains[sessionID]; ok {
		return state.samples
	}
	return 0
}

func (r *Recorder) chainFor(sessionID string, now time.Time) *chain {
	state, ok := r.chains[sessionID]
	if !ok {
		state = &chain{lastSeen: now}
		r.chains[sessionID] = state
		r.prune(now)
	}
	state.lastSeen = now
	return state
}

// prune drops chain state that has been idle past the TTL. It only runs on new
// session keys, so the cost stays amortized.
func (r *Recorder) prune(now time.Time) {
	for id, state := range r.chains {
		if now.Sub(state.lastSeen) > chainTTL {
			delete(r.chains, id)
		}
	}
}

func (r *Recorder) append(record Record) error {
	if err := os.MkdirAll(r.dir, 0755); err != nil {
		return fmt.Errorf("create dataset dir: %w", err)
	}
	line, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode sample: %w", err)
	}
	line = append(line, '\n')
	path := filepath.Join(r.dir, sessionFile(record.SessionID))
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open sample file: %w", err)
	}
	if _, err := file.Write(line); err != nil {
		file.Close()
		return fmt.Errorf("write sample: %w", err)
	}
	return file.Close()
}

// sessionFile keeps a session id from escaping the dataset directory.
func sessionFile(sessionID string) string {
	cleaned := filepath.Base(strings.TrimSpace(sessionID))
	if cleaned == "" || cleaned == "." || cleaned == string(filepath.Separator) {
		cleaned = "unknown"
	}
	return cleaned + ".jsonl"
}

func buildRecord(turn Turn, now time.Time) Record {
	record := Record{
		SessionID:    turn.SessionID,
		Turn:         turn.TurnNumber,
		Provider:     turn.Provider,
		Model:        turn.Model,
		CreatedAt:    now,
		FinishReason: turn.Reply.FinishReason,
		Usage:        turn.Usage,
	}
	record.Messages = messages(turn.Request)
	record.Messages = append(record.Messages, assistantMessage(turn.Provider, turn.Reply))
	for _, tool := range turn.Request.Tools {
		if len(tool.Raw) > 0 {
			record.Tools = append(record.Tools, append(json.RawMessage(nil), tool.Raw...))
		}
	}
	return record
}

// messages returns the request's messages in wire shape. Anthropic carries the
// system prompt at the top level, so it becomes a leading system message and
// every record has the same layout.
func messages(req *types.Request) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(req.Messages)+1)
	if req.Provider == "anthropic" && req.System != "" {
		if encoded, err := json.Marshal(map[string]interface{}{"role": "system", "content": req.System}); err == nil {
			out = append(out, encoded)
		}
	}
	for _, message := range req.Messages {
		if len(message.Raw) > 0 {
			out = append(out, append(json.RawMessage(nil), message.Raw...))
			continue
		}
		encoded, err := json.Marshal(map[string]interface{}{"role": message.Role, "content": message.Content})
		if err != nil {
			continue
		}
		out = append(out, encoded)
	}
	return out
}

// assistantMessage renders the reply in the provider's own message shape: an
// OpenAI-compatible record stays loadable by the OpenAI SDK, an Anthropic
// record stays loadable by the Anthropic SDK. Mixing shapes inside one file
// would make the sample unreadable by either.
func assistantMessage(provider string, reply Reply) json.RawMessage {
	if provider == "anthropic" {
		blocks := make([]map[string]interface{}, 0, len(reply.ToolCalls)+2)
		if reply.Reasoning != "" {
			blocks = append(blocks, map[string]interface{}{"type": "thinking", "thinking": reply.Reasoning})
		}
		if reply.Content != "" {
			blocks = append(blocks, map[string]interface{}{"type": "text", "text": reply.Content})
		}
		for _, call := range reply.ToolCalls {
			blocks = append(blocks, map[string]interface{}{
				"type":  "tool_use",
				"id":    call.ID,
				"name":  call.Name,
				"input": json.RawMessage(arguments(call.Arguments)),
			})
		}
		encoded, _ := json.Marshal(map[string]interface{}{"role": "assistant", "content": blocks})
		return encoded
	}

	message := map[string]interface{}{"role": "assistant", "content": reply.Content}
	if reply.Reasoning != "" {
		message["reasoning_content"] = reply.Reasoning
	}
	if len(reply.ToolCalls) > 0 {
		calls := make([]map[string]interface{}, 0, len(reply.ToolCalls))
		for _, call := range reply.ToolCalls {
			calls = append(calls, map[string]interface{}{
				"id":   call.ID,
				"type": "function",
				"function": map[string]interface{}{
					"name":      call.Name,
					"arguments": call.Arguments,
				},
			})
		}
		message["tool_calls"] = calls
	}
	encoded, _ := json.Marshal(message)
	return encoded
}

func arguments(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return "{}"
	}
	return raw
}

// appendOnly reports whether the turn extends the previous one without
// rewriting it: the previous prompt text must still be a prefix.
func appendOnly(turn Turn) bool {
	next, prev := turn.Prompt, turn.PreviousPrompt
	if len(next) == 0 {
		next = promptText(turn.Request)
	}
	if len(prev) == 0 {
		prev = promptText(turn.Previous)
	}
	if len(prev) == 0 || len(next) <= len(prev) {
		return false
	}
	return bytes.HasPrefix(next, prev)
}

// promptText is the append-friendly rendering used by the cache-unit model, so
// "append only" means the same thing here as it does for prefix caching.
func promptText(req *types.Request) []byte {
	if req == nil {
		return nil
	}
	return promptview.FromRequest(req).PromptText()
}

func truncated(finishReason string) bool {
	return finishReason == "length" || finishReason == "max_tokens"
}

// thinkingMode reports whether this turn ran with thinking enabled. It reads
// the request knobs first (a user can switch thinking off mid-conversation)
// and falls back to whether the reply actually carried reasoning text.
func thinkingMode(req *types.Request, reply Reply) bool {
	if reply.Reasoning != "" {
		return true
	}
	if req != nil {
		for _, param := range req.Params {
			value := strings.Trim(strings.TrimSpace(string(param.Value)), `"`)
			switch param.Key {
			case "reasoning_effort", "reasoning":
				if value != "" && value != "null" && value != "none" && value != "minimal" {
					return true
				}
			case "thinking":
				if strings.Contains(value, "true") || strings.Contains(value, "enabled") {
					return true
				}
			}
		}
	}
	return false
}
