package attrib

// NGramSimilarity computes the Jaccard similarity between two strings
// using character-level n-grams of size n. Returns a value in [0, 1].
// When both strings are empty or produce no valid n-grams, returns 1.0.
func NGramSimilarity(a, b string, n int) float64 {
	if n <= 0 {
		return 0.0
	}
	gramsA := buildNGramSet(a, n)
	gramsB := buildNGramSet(b, n)

	if len(gramsA) == 0 && len(gramsB) == 0 {
		return 1.0
	}
	if len(gramsA) == 0 || len(gramsB) == 0 {
		return 0.0
	}

	intersection := 0
	for g := range gramsA {
		if gramsB[g] {
			intersection++
		}
	}

	union := len(gramsA) + len(gramsB) - intersection
	if union == 0 {
		return 1.0
	}
	return float64(intersection) / float64(union)
}

// buildNGramSet returns the set of all character-level n-grams in s.
func buildNGramSet(s string, n int) map[string]bool {
	runes := []rune(s)
	grams := make(map[string]bool, max(0, len(runes)-n+1))
	if n <= 0 || len(runes) < n {
		return grams
	}
	for i := 0; i <= len(runes)-n; i++ {
		grams[string(runes[i:i+n])] = true
	}
	return grams
}
