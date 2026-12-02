// Package suggest finds the closest known word for "did you mean" hints.
package suggest

import "strings"

// Closest returns the candidate nearest to word (case-insensitive edit
// distance), or "" when none is close enough: at most 2 edits, or a third of
// the word length for long words.
func Closest(word string, candidates []string) string {
	w := strings.ToLower(word)
	best, bestD := "", -1
	limit := 2
	if l := len(w) / 3; l > limit {
		limit = l
	}
	for _, c := range candidates {
		d := distance(w, strings.ToLower(c))
		if d <= limit && (bestD < 0 || d < bestD) {
			best, bestD = c, d
		}
	}
	return best
}

// distance is the Levenshtein distance with adjacent transpositions.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}

// Hint formats a " (did you mean X?)" suffix, or "" when there is no match.
func Hint(word string, candidates []string) string {
	if c := Closest(word, candidates); c != "" && !strings.EqualFold(c, word) {
		return " (did you mean " + c + "?)"
	}
	return ""
}
