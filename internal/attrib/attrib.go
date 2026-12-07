package attrib

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ChenXu233/Chiral-Recall/internal/cache"
	"github.com/ChenXu233/Chiral-Recall/internal/lineage"
	"github.com/ChenXu233/Chiral-Recall/internal/promptview"
	"github.com/ChenXu233/Chiral-Recall/internal/storage"
	"github.com/ChenXu233/Chiral-Recall/internal/types"
)

// ContentSet holds stable-content hashes for a request, used for Stage 2
// multi-candidate discrimination.
type ContentSet struct {
	ModelHash    string // SHA256 of model
	SystemHash   string // SHA256 of system content
	MessagesHash string // multiset hash of historical messages' content
	ToolsHash    string // multiset hash of tool name->schema pairs
}

// DefaultThreshold is the minimum LCP match length for Stage 1 attribution.
const DefaultThreshold = 200

// defaultSimilarity is the minimum Jaccard similarity for Stage 3 n-gram attribution.
const defaultSimilarity = 0.80

// Attributor orchestrates the three-stage session attribution process.
type Attributor struct {
	mu         sync.Mutex // serializes turn-number assignment for now
	tree       *cache.RadixTree
	blobs      *storage.BlobStore
	threshold  int     // minimum LCP length for stage 1 (default 200)
	similarity float64 // n-gram similarity threshold (default 0.80)
	nextTurn   func(sessionID string, proposed int) int
	lastTurn   map[string]int
	nodes      lineage.Store
}

// New creates an Attributor with default thresholds.
func New(tree *cache.RadixTree, blobs *storage.BlobStore) *Attributor {
	return &Attributor{
		tree:       tree,
		blobs:      blobs,
		threshold:  DefaultThreshold,
		similarity: defaultSimilarity,
		lastTurn:   make(map[string]int),
	}
}

// SetNextTurn installs a callback that can move a proposed turn number past
// existing turns in a session. This keeps regeneration / branch requests from
// overwriting an existing turn's blob or colliding with its SQLite primary key.
func (a *Attributor) SetNextTurn(fn func(sessionID string, proposed int) int) {
	a.nextTurn = fn
}

// SetNodeStore installs the durable request-DAG store. When nil, the DAG still
// works in memory via the radix tree leaves, but nodes are not queryable.
func (a *Attributor) SetNodeStore(store lineage.Store) {
	a.nodes = store
}

// Attribute determines whether req belongs to an existing session or starts a
// new one. It is the compatibility wrapper around AttributeNode.
func (a *Attributor) Attribute(req *types.Request) (sessionID string, turnNumber int, isNew bool, diffType string, err error) {
	node, isNew, diffType, err := a.AttributeNode(req)
	if err != nil {
		return "", 0, false, "", err
	}
	return node.SessionID, node.TurnNumber, isNew, diffType, nil
}

// AttributeToSession attaches req to an existing session when one of that
// session's turns is a strict prompt prefix. It is used only for a
// client-provided alias, so it stays conservative: append-only continuation,
// no n-gram matching. It never creates a new session.
func (a *Attributor) AttributeToSession(req *types.Request, sessionID string) (*types.RequestNode, bool, error) {
	if sessionID == "" || a.nodes == nil {
		return nil, false, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	nodes, err := a.nodes.ListSessionNodes(sessionID)
	if err != nil || len(nodes) == 0 {
		return nil, false, err
	}
	view := promptview.FromRequest(req)
	for i := len(nodes) - 1; i >= 0; i-- {
		parent := nodes[i]
		prevReq, err := a.loadRequest(sessionID, parent.TurnNumber)
		if err != nil {
			continue
		}
		if !view.AppendOnly(promptview.FromRequest(prevReq)) {
			continue
		}
		turn := a.allocTurn(sessionID, parent.TurnNumber+1)
		node := a.newNode(sessionID, parent.RequestID, parent.BranchID, turn, view.Hash())
		node, _, _, err = a.persistNode(req, node, view.Canonical(), false, "")
		if err != nil {
			return nil, false, err
		}
		return node, true, nil
	}
	return nil, false, nil
}

// AttributeNode places a request in the request-prefix DAG. The prompt view is
// content-addressed; parent selection prefers an append-only continuation, then
// the legacy content-set/n-gram fallback for branches, then a new root.
func (a *Attributor) AttributeNode(req *types.Request) (*types.RequestNode, bool, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	view := promptview.FromRequest(req)
	key := view.Canonical()
	hash := view.Hash()

	candidates, _ := a.tree.LCP(key)
	if len(candidates) == 0 {
		return a.createRootNode(req, key, hash)
	}

	// Prefer the most recent leaf when several share the same prefix.
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].TurnNumber > candidates[j].TurnNumber
	})
	latest := make(map[string]int, len(candidates))
	for _, c := range candidates {
		if c.TurnNumber > latest[c.SessionID] {
			latest[c.SessionID] = c.TurnNumber
		}
	}

	// Fast path: append-only continuation (normal chat growth, tool loops).
	for _, c := range candidates {
		prevReq, loadErr := a.loadRequest(c.SessionID, c.TurnNumber)
		if loadErr != nil {
			continue
		}
		if view.AppendOnly(promptview.FromRequest(prevReq)) {
			branch := c.BranchID
			// Extending an older turn is a regeneration/branch, not a normal
			// continuation; give it its own branch id. Compare against the
			// floor before allocTurn updates it.
			if branch == "" || c.TurnNumber < latest[c.SessionID] || c.TurnNumber < a.lastTurn[c.SessionID] {
				branch = newBranchID(requestIDOf(c), hash)
			}
			turn := a.allocTurn(c.SessionID, c.TurnNumber+1)
			node := a.newNode(c.SessionID, requestIDOf(c), branch, turn, hash)
			return a.persistNode(req, node, key, false, "")
		}
	}

	// Divergence fallback: same content set, or one segment with high n-gram
	// similarity. This keeps the legacy "same conversation, dynamic content"
	// behavior while the DAG becomes the primary model.
	if c, diffType, ok := a.findContentMatch(req, candidates); ok {
		branch := c.BranchID
		if branch == "" {
			branch = branchFor(c.SessionID, c.TurnNumber)
		}
		if diffType != "" || c.TurnNumber < latest[c.SessionID] {
			branch = newBranchID(requestIDOf(c), hash)
		}
		turn := a.allocTurn(c.SessionID, c.TurnNumber+1)
		node := a.newNode(c.SessionID, requestIDOf(c), branch, turn, hash)
		return a.persistNode(req, node, key, false, diffType)
	}

	return a.createRootNode(req, key, hash)
}

func (a *Attributor) createRootNode(req *types.Request, key []byte, hash string) (*types.RequestNode, bool, string, error) {
	sessionID := "sess_" + hash[:15]
	turn := 1
	if a.lastTurn == nil {
		a.lastTurn = make(map[string]int)
	}
	a.lastTurn[sessionID] = turn
	node := &types.RequestNode{
		RequestID:  requestIDFor(sessionID, turn),
		SessionID:  sessionID,
		BranchID:   "br_" + hash[:16],
		TurnNumber: turn,
		PromptHash: hash,
		CreatedAt:  time.Now(),
	}
	return a.persistNode(req, node, key, true, "")
}

func (a *Attributor) newNode(sessionID, parentID, branchID string, turn int, hash string) *types.RequestNode {
	if branchID == "" {
		branchID = branchFor(sessionID, turn)
	}
	return &types.RequestNode{
		RequestID:  requestIDFor(sessionID, turn),
		SessionID:  sessionID,
		ParentID:   parentID,
		BranchID:   branchID,
		TurnNumber: turn,
		PromptHash: hash,
		CreatedAt:  time.Now(),
	}
}

func (a *Attributor) persistNode(req *types.Request, node *types.RequestNode, key []byte, isNew bool, diffType string) (*types.RequestNode, bool, string, error) {
	if err := a.saveRequest(node.SessionID, node.TurnNumber, key, req); err != nil {
		return nil, false, "", err
	}
	leaf := cache.Leaf{
		SessionID:  node.SessionID,
		TurnNumber: node.TurnNumber,
		RequestID:  node.RequestID,
		ParentID:   node.ParentID,
		BranchID:   node.BranchID,
		LastAccess: time.Now(),
	}
	a.tree.InsertNode(key, leaf, time.Now())
	if a.nodes != nil {
		if err := a.nodes.SaveNode(node); err != nil {
			return nil, false, "", err
		}
	}
	return node, isNew, diffType, nil
}

func (a *Attributor) allocTurn(sessionID string, proposed int) int {
	if a.nextTurn != nil {
		proposed = a.nextTurn(sessionID, proposed)
	}
	if last := a.lastTurn[sessionID]; last >= proposed {
		proposed = last + 1
	}
	a.lastTurn[sessionID] = proposed
	return proposed
}

func (a *Attributor) findContentMatch(req *types.Request, candidates []cache.Leaf) (cache.Leaf, string, bool) {
	currSet := extractCurrentContentSet(req)
	for _, c := range candidates {
		prevReq, loadErr := a.loadRequest(c.SessionID, c.TurnNumber)
		if loadErr != nil {
			continue
		}
		prevSet := extractPreviousContentSet(prevReq)
		allMatch, mismatchedFields := compareContentSets(currSet, prevSet)
		if allMatch {
			return c, "", true
		}
		if len(mismatchedFields) == 1 {
			segA := extractSegment(mismatchedFields[0], prevReq)
			segB := extractSegment(mismatchedFields[0], req)
			if NGramSimilarity(segA, segB, 5) >= a.similarity {
				return c, "dynamic_content", true
			}
		}
	}
	return cache.Leaf{}, "", false
}

func requestIDOf(c cache.Leaf) string {
	if c.RequestID != "" {
		return c.RequestID
	}
	return requestIDFor(c.SessionID, c.TurnNumber)
}

func requestIDFor(sessionID string, turn int) string {
	suffix := strings.TrimPrefix(sessionID, "sess_")
	return fmt.Sprintf("req_%s_%d", suffix, turn)
}

func branchFor(sessionID string, turn int) string {
	return "br_" + hashString(fmt.Sprintf("%s:%d", sessionID, turn))[:16]
}

func newBranchID(parentID, promptHash string) string {
	return "br_" + hashString(parentID + ":" + promptHash)[:16]
}

// ---------------------------------------------------------------------------
// Stage 1: serialization
// ---------------------------------------------------------------------------

// canonicalReq is a struct with deterministic field order for JSON serialization.
type canonicalReq struct {
	Provider   string          `json:"provider"`
	Model      string          `json:"model"`
	System     string          `json:"system"`
	Messages   []types.Message `json:"messages"`
	Tools      []types.Tool    `json:"tools"`
	ToolChoice json.RawMessage `json:"tool_choice"`
	Params     []types.Param   `json:"params"`
}

// SerializeRequestCanonical produces a deterministic byte representation of a
// request for prefix matching in the radix tree. Field order is fixed.
func SerializeRequestCanonical(req *types.Request) []byte {
	cr := canonicalReq{
		Provider:   req.Provider,
		Model:      req.Model,
		System:     req.System,
		Messages:   req.Messages,
		Tools:      req.Tools,
		ToolChoice: req.ToolChoice,
		Params:     req.Params,
	}
	data, _ := json.Marshal(cr)
	return data
}

// ---------------------------------------------------------------------------
// Stage 2: content-set hashing
// ---------------------------------------------------------------------------

// extractCurrentContentSet builds a ContentSet for the current (incoming)
// request. The last user message is excluded because it is the new prompt.
func extractCurrentContentSet(req *types.Request) ContentSet {
	return ContentSet{
		ModelHash:    hashString(req.Model),
		SystemHash:   hashString(req.System),
		MessagesHash: hashMessages(req.Messages, true),
		ToolsHash:    hashTools(req.Tools),
	}
}

// extractPreviousContentSet builds a ContentSet for a previous turn's request.
// All messages are included because the previous turn's full context is the
// history the current turn builds on.
func extractPreviousContentSet(req *types.Request) ContentSet {
	return ContentSet{
		ModelHash:    hashString(req.Model),
		SystemHash:   hashString(req.System),
		MessagesHash: hashMessages(req.Messages, false),
		ToolsHash:    hashTools(req.Tools),
	}
}
func hashString(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

// hashMessages returns a multiset hash of the messages. When excludeLastUser
// is true, the last user message is omitted from the hash set.
func hashMessages(msgs []types.Message, excludeLastUser bool) string {
	if len(msgs) == 0 {
		return hashString("")
	}

	if excludeLastUser {
		msgs = excludeLastUserMessage(msgs)
		if len(msgs) == 0 {
			return hashString("")
		}
	}

	hashes := make([]string, 0, len(msgs))
	for _, m := range msgs {
		// Serialize the message to a canonical string
		msgStr := messageToCanonicalString(m)
		h := sha256.Sum256([]byte(msgStr))
		hashes = append(hashes, fmt.Sprintf("%x", h))
	}
	sort.Strings(hashes)

	combined := strings.Join(hashes, ",")
	ch := sha256.Sum256([]byte(combined))
	return fmt.Sprintf("%x", ch)
}

// excludeLastUserMessage returns the messages slice with the last user message
// (by position) removed, if one exists.
func excludeLastUserMessage(msgs []types.Message) []types.Message {
	lastUserIdx := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			lastUserIdx = i
			break
		}
	}
	if lastUserIdx < 0 {
		return msgs
	}
	result := make([]types.Message, 0, len(msgs)-1)
	result = append(result, msgs[:lastUserIdx]...)
	result = append(result, msgs[lastUserIdx+1:]...)
	return result
}

// messageToCanonicalString produces a deterministic string for a message.
func messageToCanonicalString(m types.Message) string {
	contentStr := contentToString(m.Content)
	return m.Role + ":" + contentStr
}

// contentToString converts the interface{} content to a string for hashing.
func contentToString(c interface{}) string {
	switch v := c.(type) {
	case string:
		return v
	default:
		data, _ := json.Marshal(v)
		return string(data)
	}
}

// hashTools returns a multiset hash of all tools. Each tool's name+raw schema
// is individually SHA256-hashed, the hashes are sorted, concatenated, and
// SHA256-hashed again.
func hashTools(tools []types.Tool) string {
	if len(tools) == 0 {
		return hashString("")
	}
	hashes := make([]string, 0, len(tools))
	for _, t := range tools {
		toolStr := t.Name + ":" + string(t.Schema)
		h := sha256.Sum256([]byte(toolStr))
		hashes = append(hashes, fmt.Sprintf("%x", h))
	}
	sort.Strings(hashes)

	combined := strings.Join(hashes, ",")
	ch := sha256.Sum256([]byte(combined))
	return fmt.Sprintf("%x", ch)
}

// compareContentSets compares two content sets and returns whether all three
// fields match, and which field(s) (by name) mismatch.
func compareContentSets(a, b ContentSet) (allMatch bool, mismatchedFields []string) {
	if a.ModelHash != b.ModelHash {
		mismatchedFields = append(mismatchedFields, "model")
	}
	if a.SystemHash != b.SystemHash {
		mismatchedFields = append(mismatchedFields, "system")
	}
	if a.MessagesHash != b.MessagesHash {
		mismatchedFields = append(mismatchedFields, "messages")
	}
	if a.ToolsHash != b.ToolsHash {
		mismatchedFields = append(mismatchedFields, "tools")
	}
	return len(mismatchedFields) == 0, mismatchedFields
}

// ---------------------------------------------------------------------------
// Stage 3: n-gram similarity
// ---------------------------------------------------------------------------

// extractSegment returns the string form of a named segment from a request.
// Called only for the single mismatched field identified in Stage 2.
func extractSegment(field string, req *types.Request) string {
	switch field {
	case "model":
		return req.Model
	case "system":
		return req.System
	case "messages":
		var b strings.Builder
		for _, m := range req.Messages {
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(messageToCanonicalString(m))
		}
		return b.String()
	case "tools":
		var b strings.Builder
		for i, t := range req.Tools {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(t.Name)
			b.WriteByte(':')
			b.Write(t.Schema)
		}
		return b.String()
	default:
		return ""
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// saveRequest persists both the canonical key and the full request JSON.
func (a *Attributor) saveRequest(sessionID string, turnNumber int, key []byte, req *types.Request) error {
	// Save canonical serialized key for future LCP matching
	if _, err := a.blobs.Save(sessionID, turnNumber, "canonical", key); err != nil {
		return fmt.Errorf("save canonical blob: %w", err)
	}
	// Save full request for content-set extraction in subsequent turns
	reqData, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	if _, err := a.blobs.Save(sessionID, turnNumber, "request", reqData); err != nil {
		return fmt.Errorf("save request blob: %w", err)
	}
	return nil
}

// loadRequest loads a previously saved request from blob storage.
func (a *Attributor) loadRequest(sessionID string, turnNumber int) (*types.Request, error) {
	data, err := a.blobs.Load(sessionID, turnNumber, "request")
	if err != nil {
		return nil, fmt.Errorf("load request blob: %w", err)
	}
	var req types.Request
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, fmt.Errorf("unmarshal request: %w", err)
	}
	return &req, nil
}
