// Copyright 2026 MongoDB Inc
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package suggest finds the valid values closest to a mistyped one.
package suggest

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

const (
	maxSuggestions = 3
	minDistance    = 2
	// a candidate qualifies by edit distance when it is within len(input)/distanceDivisor edits.
	distanceDivisor = 4
)

// Closest returns up to three candidates that look like input, closest first.
// Comparison is case-insensitive and treats values as words split on
// punctuation, so OPCOUNTER_COMMAND, CACHE_BYTES_USED, and REPLICATION_LAG
// map to OPCOUNTER_CMD, CACHE_USED_BYTES, and OPLOG_REPLICATION_LAG_TIME.
// A candidate qualifies when any of these hold:
//   - its Levenshtein distance to input, as written or with words sorted, is at most a quarter of the input's length;
//   - one contains the other;
//   - it starts with the same word and shares more than half of the input's words.
//
// Returns nil when nothing is close enough.
func Closest(input string, candidates []string) []string {
	in := strings.ToUpper(input)
	inWords := words(in)
	inSorted := sortedWords(inWords)
	maxDistance := max(minDistance, len(in)/distanceDivisor)

	type match struct {
		value    string
		distance int
	}
	var matches []match
	for _, c := range candidates {
		if c == input {
			continue
		}
		uc := strings.ToUpper(c)
		cWords := words(uc)
		d := min(Levenshtein(in, uc), Levenshtein(inSorted, sortedWords(cWords)))
		if d <= maxDistance || contains(in, uc) || sharesMostWords(inWords, cWords) {
			matches = append(matches, match{c, d})
		}
	}

	slices.SortFunc(matches, func(a, b match) int {
		return cmp.Or(cmp.Compare(a.distance, b.distance), cmp.Compare(a.value, b.value))
	})

	if len(matches) == 0 {
		return nil
	}
	n := min(len(matches), maxSuggestions)
	out := make([]string, 0, n)
	for _, m := range matches[:n] {
		out = append(out, m.value)
	}
	return out
}

const minContainsLen = 3

func contains(a, b string) bool {
	if min(len(a), len(b)) < minContainsLen {
		return false
	}
	return strings.Contains(a, b) || strings.Contains(b, a)
}

func sharesMostWords(in, c []string) bool {
	if len(in) < 2 || len(c) == 0 || in[0] != c[0] {
		return false
	}
	shared := 0
	for _, w := range in {
		if slices.Contains(c, w) {
			shared++
		}
	}
	return shared*2 > len(in)
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func sortedWords(w []string) string {
	return strings.Join(slices.Sorted(slices.Values(w)), "_")
}

// Levenshtein returns the number of single-byte insertions, deletions, or
// substitutions needed to turn a into b.
func Levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}
