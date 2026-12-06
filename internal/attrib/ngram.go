package attrib

// NGramSimilarity computes a multiset Jaccard similarity between two strings
// using character-level n-grams of size n. Unlike a set-based Jaccard, repeated
// n-grams (for example a long repeated system prompt) retain their weight, so a
// small change in a long repetitive prompt still scores as highly similar.
func NGramSimilarity(a, b string, n int) float64 {
	if n <= 0 {
		return 0.0
	}
	gramsA := buildNGramCounts(a, n)
	gramsB := buildNGramCounts(b, n)

	totalA, totalB := 0, 0
	for _, count := range gramsA {
		totalA += count
	}
	for _, count := range gramsB {
		totalB += count
	}
	if totalA == 0 && totalB == 0 {
		return 1.0
	}
	if totalA == 0 || totalB == 0 {
		return 0.0
	}

	intersection := 0
	for gram, countA := range gramsA {
		countB := gramsB[gram]
		if countA < countB {
			intersection += countA
		} else {
			intersection += countB
		}
	}
	union := totalA + totalB - intersection
	if union == 0 {
		return 1.0
	}
	return float64(intersection) / float64(union)
}

func buildNGramCounts(s string, n int) map[string]int {
	runes := []rune(s)
	grams := make(map[string]int, max(0, len(runes)-n+1))
	if n <= 0 || len(runes) < n {
		return grams
	}
	for i := 0; i <= len(runes)-n; i++ {
		grams[string(runes[i:i+n])]++
	}
	return grams
}
