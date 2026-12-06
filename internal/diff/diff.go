package diff

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// DiffType constants matching the spec's classification table.
const (
	TypeIdentical              = "identical"
	TypeStructureOrderChanged  = "structure_order_changed"
	TypeToolsOrderChanged      = "tools_order_changed"
	TypeToolsDefinitionChanged = "tools_definition_changed"
	TypeMessagesOrderChanged   = "messages_order_changed"
	TypeMessageContentChanged  = "message_content_changed"
	TypeSystemPromptChanged    = "system_prompt_changed"
	TypeModelChanged           = "model_changed"
	TypeParameterChanged       = "parameter_changed"
	TypeWhitespaceOnly         = "whitespace_only"
	TypeDynamicContent         = "dynamic_content"
	TypeUnknown                = "unknown"
)

// DiffResult holds the output of a diff computation.
type DiffResult struct {
	DiffType    string    `json:"diff_type"`
	Hunks       []string  `json:"hunks"`
	Raw         string    `json:"raw"`
	Stats       DiffStats `json:"stats"`
	Optimizable *bool     `json:"optimizable,omitempty"` // nil=N/A, true=optimizer can fix, false=unoptimizable
}

// DiffStats counts change lines.
type DiffStats struct {
	Insertions int `json:"insertions"`
	Deletions  int `json:"deletions"`
	Lines      int `json:"lines"`
}

// dynamicPatterns matches timestamp, UUID, and session-ID tokens.
var dynamicPatterns = []*regexp.Regexp{
	// ISO 8601 timestamp
	regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})\b`),
	// Date only
	regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`),
	// Time only
	regexp.MustCompile(`\b\d{2}:\d{2}:\d{2}\b`),
	// UUID
	regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`),
	// Session IDs
	regexp.MustCompile(`\b(?:ses|sess|session)_[a-zA-Z0-9]+\b`),
	// UNIX epoch ms
	regexp.MustCompile(`\b\d{13}\b`),
}

// GenerateDiff computes a unified diff between prev and curr byte slices,
// classifies the type of change, and returns the result.
func GenerateDiff(prev, curr []byte) *DiffResult {
	prevStr := string(prev)
	currStr := string(curr)

	dmp := diffmatchpatch.New()

	// Line-based diff for structured output
	a, b, lineArray := dmp.DiffLinesToChars(prevStr, currStr)
	diffs := dmp.DiffMain(a, b, false)
	diffs = dmp.DiffCharsToLines(diffs, lineArray)
	diffs = dmp.DiffCleanupSemantic(diffs)

	result := &DiffResult{}
	hunks := buildHunks(diffs)
	stats := computeStats(diffs)

	// 1. Identical — byte-wise equal
	if prevStr == currStr {
		result.DiffType = TypeIdentical
		result.Stats = stats
		classifyOptimizable(result)
		return result
	}

	// 2. Whitespace-only
	if isWhitespaceOnly(prev, curr) {
		result.DiffType = TypeWhitespaceOnly
		result.Hunks = hunks
		result.Raw = rawFromHunks(hunks)
		result.Stats = stats
		classifyOptimizable(result)
		return result
	}

	// 3. Parse JSON maps for deeper analysis
	prevMap, currMap, parseErr := parseMaps(prev, curr)
	if parseErr != nil {
		classifyNonJSON(result, diffs, hunks, stats, dmp, prevStr, currStr)
		classifyOptimizable(result)
		return result
	}

	// 4. Structure order changed — semantically equal, different key order
	if isStructureOrderChanged(prev, curr, prevMap, currMap) {
		result.DiffType = TypeStructureOrderChanged
		result.Hunks = hunks
		result.Raw = rawFromHunks(hunks)
		result.Stats = stats
		classifyOptimizable(result)
		return result
	}

	// 5. Dynamic content check — before more specific classification
	if isDynamicContent(diffs) {
		result.DiffType = TypeDynamicContent
		result.Hunks = hunks
		result.Raw = rawFromHunks(hunks)
		result.Stats = stats
		classifyOptimizable(result)
		return result
	}

	// 6. Field-level classification
	changedFields := findChangedFields(prevMap, currMap)

	result.DiffType = classifyDiffType(prevStr, currStr, prevMap, currMap, changedFields, diffs)
	result.Hunks = hunks
	result.Raw = rawFromHunks(hunks)
	result.Stats = stats
	classifyOptimizable(result)
	return result
}

// classifyNonJSON handles content that isn't valid JSON on both sides.
func classifyNonJSON(result *DiffResult, diffs []diffmatchpatch.Diff, hunks []string, stats DiffStats, dmp *diffmatchpatch.DiffMatchPatch, prevStr, currStr string) {
	result.Hunks = hunks
	result.Raw = rawFromHunks(hunks)
	result.Stats = stats
	if prevStr == "" && currStr != "" {
		result.DiffType = TypeParameterChanged
	} else {
		result.DiffType = TypeUnknown
	}
}

// ---------------------------------------------------------------------------
// JSON helpers
// ---------------------------------------------------------------------------

func parseMaps(prev, curr []byte) (map[string]json.RawMessage, map[string]json.RawMessage, error) {
	var prevMap, currMap map[string]json.RawMessage
	if err := json.Unmarshal(prev, &prevMap); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(curr, &currMap); err != nil {
		return nil, nil, err
	}
	return prevMap, currMap, nil
}

// findChangedFields returns the set of top-level keys whose values differ
// (by normalized comparison).
func findChangedFields(prevMap, currMap map[string]json.RawMessage) map[string]bool {
	changed := make(map[string]bool)
	allKeys := make(map[string]bool)
	for k := range prevMap {
		allKeys[k] = true
	}
	for k := range currMap {
		allKeys[k] = true
	}
	for k := range allKeys {
		pv, pok := prevMap[k]
		cv, cok := currMap[k]
		if !pok || !cok {
			changed[k] = true
			continue
		}
		if stripWhitespace(pv) != stripWhitespace(cv) {
			changed[k] = true
		}
	}
	return changed
}

// classifyDiffType classifies the diff based on which top-level fields changed.
func classifyDiffType(prevStr, currStr string, prevMap, currMap map[string]json.RawMessage, changedFields map[string]bool, diffs []diffmatchpatch.Diff) string {
	if len(changedFields) == 1 {
		for field := range changedFields {
			switch field {
			case "tools":
				if isOnlyArrayOrderChanged(prevMap["tools"], currMap["tools"]) {
					return TypeToolsOrderChanged
				}
				return TypeToolsDefinitionChanged
			case "messages":
				if isOnlyArrayOrderChanged(prevMap["messages"], currMap["messages"]) {
					return TypeMessagesOrderChanged
				}
				return TypeMessageContentChanged
			case "system":
				return TypeSystemPromptChanged
			case "model":
				return TypeModelChanged
			default:
				// Any other top-level parameter
				return TypeParameterChanged
			}
		}
	}

	// Multiple fields changed
	return TypeUnknown
}

// ---------------------------------------------------------------------------
// Whitespace detection
// ---------------------------------------------------------------------------

func isWhitespaceOnly(prev, curr []byte) bool {
	return stripWhitespace(prev) == stripWhitespace(curr)
}

func stripWhitespace(b []byte) string {
	var buf strings.Builder
	buf.Grow(len(b))
	for _, c := range b {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			buf.WriteByte(c)
		}
	}
	return buf.String()
}

// ---------------------------------------------------------------------------
// Structure order detection
// ---------------------------------------------------------------------------

// isStructureOrderChanged returns true when both JSON objects are semantically
// identical (same keys, same normalized values) but differ only in key ordering.
func isStructureOrderChanged(prev, curr []byte, prevMap, currMap map[string]json.RawMessage) bool {
	if len(prevMap) != len(currMap) {
		return false
	}
	for k, pv := range prevMap {
		cv, ok := currMap[k]
		if !ok {
			return false
		}
		if stripWhitespace(pv) != stripWhitespace(cv) {
			return false
		}
	}
	// All keys + normalized values match; raw bytes must differ (not caught by
	// identical check) due to key ordering.
	return string(prev) != string(curr)
}

// ---------------------------------------------------------------------------
// Array reorder detection
// ---------------------------------------------------------------------------

// isOnlyArrayOrderChanged checks whether two JSON arrays contain the same
// elements but in a different order.
func isOnlyArrayOrderChanged(prevRaw, currRaw json.RawMessage) bool {
	var prevArr, currArr []json.RawMessage
	if err := json.Unmarshal(prevRaw, &prevArr); err != nil {
		return false
	}
	if err := json.Unmarshal(currRaw, &currArr); err != nil {
		return false
	}
	if len(prevArr) != len(currArr) {
		return false
	}

	prevStrs := make([]string, len(prevArr))
	for i, elem := range prevArr {
		prevStrs[i] = stripWhitespace(elem)
	}
	currStrs := make([]string, len(currArr))
	for i, elem := range currArr {
		currStrs[i] = stripWhitespace(elem)
	}

	sort.Strings(prevStrs)
	sort.Strings(currStrs)

	for i := range prevStrs {
		if prevStrs[i] != currStrs[i] {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// Dynamic content detection
// ---------------------------------------------------------------------------

// isDynamicContent returns true when the changed portions between two payloads
// are limited to fields whose values match dynamic patterns (timestamp, UUID,
// session IDs).  It compares JSON leaf-string values from both sides and
// verifies (1) every changed string contains at least one dynamic pattern,
// (2) the non-dynamic remains of each changed pair are identical — proving the
// only difference is the dynamic token itself.
func isDynamicContent(diffs []diffmatchpatch.Diff) bool {
	for i := 0; i < len(diffs); i++ {
		if diffs[i].Type == diffmatchpatch.DiffEqual {
			continue
		}

		// Pair: a delete followed by an insert (or vice versa) — same line changed.
		if i+1 < len(diffs) && diffs[i].Type != diffs[i+1].Type &&
			(diffs[i].Type == diffmatchpatch.DiffDelete || diffs[i].Type == diffmatchpatch.DiffInsert) {
			aText, bText := diffs[i].Text, diffs[i+1].Text
			if strings.TrimSpace(aText) == "" && strings.TrimSpace(bText) == "" {
				i++
				continue
			}
			if !isDiffDynamic(aText, bText) {
				return false
			}
			i++
			continue
		}

		// Unpaired change — check the text directly.
		text := strings.TrimSpace(diffs[i].Text)
		if text == "" {
			continue
		}
		if !isOnlyDynamicPatterns(text) {
			return false
		}
	}
	return true
}

// isDiffDynamic compares two full JSON texts at the semantic level. Every leaf
// string value that differs must contain at least one dynamic pattern, and
// after stripping all dynamic tokens the two values must be identical
// (confirming the only actual change is the dynamic token itself).
func isDiffDynamic(oldText, newText string) bool {
	oldVal, newVal := unmarshalAny([]byte(oldText)), unmarshalAny([]byte(newText))
	if oldVal == nil || newVal == nil {
		return false
	}

	oldStrs := leafStrings(oldVal)
	newStrs := leafStrings(newVal)

	// Build frequency maps.
	oldFreq := make(map[string]int)
	for _, s := range oldStrs {
		oldFreq[s]++
	}
	newFreq := make(map[string]int)
	for _, s := range newStrs {
		newFreq[s]++
	}

	// Strings that appear more in the old text.
	var removed []string
	for s, c := range oldFreq {
		nc := newFreq[s]
		for range c - nc {
			removed = append(removed, s)
		}
	}
	// Strings that appear more in the new text.
	var added []string
	for s, c := range newFreq {
		oc := oldFreq[s]
		for range c - oc {
			added = append(added, s)
		}
	}

	// No leaf-string values changed.  If the full values differ the change must
	// be in non-string fields (numbers, booleans, structure order) — none of
	// which are dynamic content.
	if len(removed) == 0 && len(added) == 0 {
		return false
	}

	if len(removed) != len(added) {
		return false
	}

	sort.Strings(removed)
	sort.Strings(added)

	for i := range removed {
		if !matchesAnyDynamicPattern(removed[i]) || !matchesAnyDynamicPattern(added[i]) {
			return false
		}
		if normalizeDynamic(removed[i]) != normalizeDynamic(added[i]) {
			return false
		}
	}
	return true
}

// unmarshalAny unmarshals JSON into a generic interface{}, returning nil on
// failure.
func unmarshalAny(b []byte) interface{} {
	var v interface{}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil
	}
	return v
}

// leafStrings recursively extracts every leaf string value from a decoded JSON
// tree.
func leafStrings(v interface{}) []string {
	switch val := v.(type) {
	case string:
		return []string{val}
	case []interface{}:
		var out []string
		for _, item := range val {
			out = append(out, leafStrings(item)...)
		}
		return out
	case map[string]interface{}:
		var out []string
		for _, item := range val {
			out = append(out, leafStrings(item)...)
		}
		return out
	default:
		return nil
	}
}

// normalizeDynamic removes all known dynamic patterns from s for equality
// comparison.
func normalizeDynamic(s string) string {
	for _, pat := range dynamicPatterns {
		s = pat.ReplaceAllString(s, "")
	}
	return strings.TrimSpace(s)
}

// isOnlyDynamicPatterns returns true when removing all known dynamic patterns
// and JSON-structural characters from text leaves nothing meaningful.
func isOnlyDynamicPatterns(text string) bool {
	remaining := text
	for _, pat := range dynamicPatterns {
		remaining = pat.ReplaceAllString(remaining, "")
	}
	// Strip JSON structural chars and whitespace
	var buf strings.Builder
	for _, c := range remaining {
		if c != '"' && c != '{' && c != '}' && c != '[' && c != ']' && c != ':' && c != ',' && c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			buf.WriteRune(c)
		}
	}
	return strings.TrimSpace(buf.String()) == ""
}

// ContainsDynamicPattern reports whether s contains a known dynamic token
// (timestamp, UUID, session id, epoch ms).
func ContainsDynamicPattern(s string) bool {
	return matchesAnyDynamicPattern(s)
}

// NormalizeDynamicText removes known dynamic tokens for comparison.
func NormalizeDynamicText(s string) string {
	return normalizeDynamic(s)
}

func matchesAnyDynamicPattern(word string) bool {
	for _, pat := range dynamicPatterns {
		if pat.MatchString(word) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Hunks
// ---------------------------------------------------------------------------

// rawFromHunks returns a plain unified-diff string. The previous
// DiffPrettyText implementation embedded ANSI escapes, which browsers render as
// literal control sequences and which cannot be colored by line prefix.
func rawFromHunks(hunks []string) string {
	return strings.Join(hunks, "\n")
}

// buildHunks groups diff operations into unified-diff-style hunk lines.
func buildHunks(diffs []diffmatchpatch.Diff) []string {
	if len(diffs) == 0 {
		return nil
	}

	var lines []string
	const beforeContext = 3

	type changeLine struct {
		text   string
		prefix byte // ' ', '-', '+'
	}

	var changes []changeLine
	for _, d := range diffs {
		text := d.Text
		// Strip trailing newline(s) that DiffLinesToChars produces
		text = strings.TrimRight(text, "\n")
		parts := strings.Split(text, "\n")
		for _, part := range parts {
			switch d.Type {
			case diffmatchpatch.DiffEqual:
				changes = append(changes, changeLine{text: part, prefix: ' '})
			case diffmatchpatch.DiffDelete:
				changes = append(changes, changeLine{text: part, prefix: '-'})
			case diffmatchpatch.DiffInsert:
				changes = append(changes, changeLine{text: part, prefix: '+'})
			}
		}
	}

	// Find change regions and group with context
	type hunk struct {
		start int
		lines []changeLine
	}

	var hunks []hunk
	for i := 0; i < len(changes); i++ {
		if changes[i].prefix != ' ' {
			start := i - beforeContext
			if start < 0 {
				start = 0
			}
			var h hunk
			h.start = start
			end := i
			for end < len(changes) {
				if changes[end].prefix == ' ' {
					// Look ahead: if next change is within context range, continue
					nextChange := -1
					for j := end + 1; j < len(changes); j++ {
						if changes[j].prefix != ' ' {
							nextChange = j
							break
						}
					}
					if nextChange >= 0 && nextChange-end <= beforeContext {
						end = nextChange
						continue
					}
					break
				}
				end++
			}
			// Add trailing context
			end += beforeContext
			if end > len(changes) {
				end = len(changes)
			}
			// Trim leading/trailing context for minimal hunk
			for start < end && changes[start].prefix == ' ' && (end-start) > beforeContext*2+1 {
				// Check if there's enough context on the other side
				nextNonCtx := start
				for nextNonCtx < end && changes[nextNonCtx].prefix == ' ' {
					nextNonCtx++
				}
				if nextNonCtx-start >= beforeContext {
					start = nextNonCtx - beforeContext
					if start < 0 {
						start = 0
					}
					break
				}
				start++
			}

			h.lines = changes[start:end]
			hunks = append(hunks, h)
			i = end
		}
	}

	if len(hunks) == 0 {
		return nil
	}

	// Flatten hunks with unified diff headers
	for _, h := range hunks {
		oldLine := h.start + 1
		oldCount := 0
		newLine := h.start + 1
		newCount := 0
		for _, l := range h.lines {
			switch l.prefix {
			case ' ', '-':
				oldCount++
			}
			switch l.prefix {
			case ' ', '+':
				newCount++
			}
		}
		lines = append(lines,
			fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldLine, oldCount, newLine, newCount),
		)
		for _, l := range h.lines {
			lines = append(lines, string(l.prefix)+l.text)
		}
	}

	return lines
}

// ---------------------------------------------------------------------------
// Stats
// ---------------------------------------------------------------------------

func computeStats(diffs []diffmatchpatch.Diff) DiffStats {
	var s DiffStats
	for _, d := range diffs {
		lines := strings.Split(d.Text, "\n")
		// Last element is empty if text ends with newline
		for _, line := range lines {
			if line == "" {
				continue
			}
			switch d.Type {
			case diffmatchpatch.DiffInsert:
				s.Insertions++
			case diffmatchpatch.DiffDelete:
				s.Deletions++
			}
		}
	}
	s.Lines = s.Insertions + s.Deletions
	return s
}

// classifyOptimizable sets the Optimizable field based on DiffType.
// nil = not applicable (identical/hit), true = optimizer can fix, false = unoptimizable.
func classifyOptimizable(result *DiffResult) {
	switch result.DiffType {
	case TypeIdentical:
		result.Optimizable = nil // not a MISS
	case TypeWhitespaceOnly, TypeStructureOrderChanged, TypeToolsOrderChanged,
		TypeMessagesOrderChanged, TypeMessageContentChanged, TypeDynamicContent:
		opt := true
		result.Optimizable = &opt
	case TypeToolsDefinitionChanged, TypeSystemPromptChanged, TypeModelChanged,
		TypeParameterChanged, TypeUnknown:
		opt := false
		result.Optimizable = &opt
	}
}
