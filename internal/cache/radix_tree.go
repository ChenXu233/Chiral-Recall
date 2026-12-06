package cache

import (
	"strconv"
	"sync"
	"time"
)

// Leaf holds session metadata stored at tree leaf nodes.
type Leaf struct {
	SessionID  string
	TurnNumber int
	RequestID  string
	ParentID   string
	BranchID   string
	LastAccess time.Time
}

// node represents a node in the compressed radix tree (PATRICIA trie).
// Each edge is labeled with a string prefix, not just a single byte.
type node struct {
	prefix   []byte
	children map[byte]*node
	leaf     *Leaf // non-nil if this node terminates a key
}

// RadixTree is a compressed prefix tree supporting insert, lookup,
// longest-common-prefix (LCP) matching, and TTL-based eviction.
type RadixTree struct {
	mu   sync.RWMutex
	root *node
	size int
}

// New creates an empty RadixTree.
func New() *RadixTree {
	return &RadixTree{
		root: &node{
			prefix:   []byte{},
			children: make(map[byte]*node),
		},
	}
}

// commonPrefixLen returns the length of the longest common prefix of a and b.
func commonPrefixLen(a, b []byte) int {
	max := len(a)
	if len(b) < max {
		max = len(b)
	}
	for i := 0; i < max; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return max
}

// collectLeaves performs a DFS from n and returns all leaves in its subtree,
// including n's own leaf if present.
func collectLeaves(n *node) []Leaf {
	var result []Leaf
	stack := []*node{n}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur.leaf != nil {
			result = append(result, *cur.leaf)
		}
		for _, child := range cur.children {
			stack = append(stack, child)
		}
	}
	return result
}

// Insert adds or updates a key in the tree.
func (t *RadixTree) Insert(key []byte, sessionID string, turnNumber int, now time.Time) {
	t.InsertNode(key, Leaf{
		SessionID:  sessionID,
		TurnNumber: turnNumber,
		LastAccess: now,
	}, now)
}

// InsertNode adds or updates a key with full request-DAG metadata.
func (t *RadixTree) InsertNode(key []byte, leaf Leaf, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if leaf.LastAccess.IsZero() {
		leaf.LastAccess = now
	}
	t.root = t.insertRec(t.root, key, &leaf)
}

func (t *RadixTree) insertRec(n *node, remaining []byte, leaf *Leaf) *node {
	// If remaining key is empty, this node is the target.
	if len(remaining) == 0 {
		if n.leaf == nil {
			t.size++
		}
		n.leaf = leaf
		return n
	}

	first := remaining[0]

	// No child with matching first byte — create a new child node.
	child, exists := n.children[first]
	if !exists {
		n.children[first] = &node{
			prefix:   append([]byte(nil), remaining...),
			children: make(map[byte]*node),
			leaf:     leaf,
		}
		t.size++
		return n
	}

	// Child exists — find common prefix with remaining key.
	common := commonPrefixLen(child.prefix, remaining)

	if common == len(child.prefix) {
		// Full match on child's prefix — recurse into child.
		n.children[first] = t.insertRec(child, remaining[common:], leaf)
		return n
	}

	// Partial match — must split the child node.
	// 1. Create a new internal node with the common prefix.
	// 2. Old child keeps its suffix as its new prefix.
	// 3. New sibling gets the remaining suffix.

	split := &node{
		prefix:   append([]byte(nil), child.prefix[:common]...),
		children: make(map[byte]*node),
	}

	// Old child: trim prefix to the suffix after the common part.
	child.prefix = append([]byte(nil), child.prefix[common:]...)

	// New sibling for the inserted key.
	sibling := &node{
		prefix:   append([]byte(nil), remaining[common:]...),
		children: make(map[byte]*node),
		leaf:     leaf,
	}

	// Wire children of the split node.
	split.children[child.prefix[0]] = child
	split.children[sibling.prefix[0]] = sibling

	if leaf != nil {
		t.size++
	}

	n.children[first] = split
	return n
}

// Lookup performs an exact key lookup. Returns the session data and true if found.
func (t *RadixTree) Lookup(key []byte) (sessionID string, turnNumber int, ok bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n := t.root
	remaining := key

	for {
		if len(remaining) == 0 {
			if n.leaf != nil {
				return n.leaf.SessionID, n.leaf.TurnNumber, true
			}
			return "", 0, false
		}

		child, exists := n.children[remaining[0]]
		if !exists {
			return "", 0, false
		}

		if len(remaining) < len(child.prefix) {
			return "", 0, false
		}

		// Check prefix match.
		matched := true
		for i := 0; i < len(child.prefix); i++ {
			if remaining[i] != child.prefix[i] {
				matched = false
				break
			}
		}
		if !matched {
			return "", 0, false
		}

		remaining = remaining[len(child.prefix):]
		n = child
	}
}

// LCP finds the longest common prefix of the given key in the tree.
// It returns every leaf whose key is a prefix of the search key (ancestors),
// plus leaves under the deepest matching node (the previous subtree). This is
// required for branch detection: a regeneration request extends an older turn,
// not the latest one, so the older leaf must remain a candidate.
func (t *RadixTree) LCP(key []byte) (candidates []Leaf, matchLen int) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if len(key) == 0 {
		return nil, 0
	}

	n := t.root
	depth := 0
	seen := make(map[string]bool)
	add := func(leaves []Leaf) {
		for _, leaf := range leaves {
			id := leaf.SessionID + "\x00" + strconv.Itoa(leaf.TurnNumber)
			if seen[id] {
				continue
			}
			seen[id] = true
			candidates = append(candidates, leaf)
		}
	}

	for depth < len(key) {
		child, exists := n.children[key[depth]]
		if !exists {
			// No matching child at this node.
			if depth == 0 {
				// Never left root — no prefix match at all.
				return nil, 0
			}
			// Matched something — collect leaves from current node.
			add(collectLeaves(n))
			return candidates, depth
		}

		common := commonPrefixLen(child.prefix, key[depth:])

		if common < len(child.prefix) {
			// Partial match on child's prefix — deepest match is here.
			// Collect all leaves under the parent, not only the matched child:
			// a sibling can be an older branch root that the current request
			// extends (regeneration), and it must remain a candidate.
			depth += common
			add(collectLeaves(n))
			return candidates, depth
		}

		// Full match on child's prefix — go deeper. The child itself may
		// terminate an earlier request, so add its leaf before descending.
		depth += common
		n = child
		if n.leaf != nil {
			add([]Leaf{*n.leaf})
		}
	}

	// Exhausted the search key — collect all leaves from deepest node.
	add(collectLeaves(n))
	return candidates, depth
}

// RemoveExpired removes all leaves whose LastAccess + ttl is before now.
// Returns the number of removed entries.
func (t *RadixTree) RemoveExpired(ttl time.Duration, now time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	removed := 0
	t.root = t.removeExpiredRec(t.root, ttl, now, &removed)
	t.size -= removed
	return removed
}

// removeExpiredRec does a post-order traversal, removing expired leaves
// and cleaning up empty child nodes.
func (t *RadixTree) removeExpiredRec(n *node, ttl time.Duration, now time.Time, removed *int) *node {
	// Process children first (post-order). Remove nil results inline.
	for first, child := range n.children {
		result := t.removeExpiredRec(child, ttl, now, removed)
		if result == nil {
			delete(n.children, first)
		} else {
			n.children[first] = result
		}
	}

	// Check this node's leaf for expiration.
	if n.leaf != nil {
		if n.leaf.LastAccess.Add(ttl).Before(now) {
			n.leaf = nil
			*removed++
		}
	}

	// If this node is not the root and is empty, return nil so parent removes it.
	if n.prefix != nil && len(n.prefix) > 0 && n.leaf == nil && len(n.children) == 0 {
		return nil
	}

	return n
}

// Len returns the number of entries (leaves) in the tree.
func (t *RadixTree) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.size
}
