// SPDX-License-Identifier: GPL-2.0-only

package service

import "strings"

// FuzzyMatch reports whether query matches name using case-insensitive
// token-prefix matching.
//
// The name is split into tokens on '-', '_' and '.' (the ".service" suffix
// is ignored). The query is split into non-empty parts; each part must be a
// prefix of one name token, and parts must match tokens in order (a token
// may only be used once, and earlier tokens may be skipped). For example,
// both "gmor" and "gomo" match "good-morning" (g + mor / go + mo), and
// "mor" matches via the "morning" token. An empty query matches everything.
//
// This is deliberately stricter than generic subsequence matching: "moring"
// does NOT match "good-morning" ("mor" is a prefix of "morning", but "ing"
// is not a prefix of any later token), nor does "ng".
func FuzzyMatch(query, name string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	n := strings.ToLower(strings.TrimSuffix(name, ".service"))
	tokens := strings.FieldsFunc(n, func(r rune) bool {
		return r == '-' || r == '_' || r == '.'
	})
	if len(tokens) == 0 {
		return false
	}

	// reach holds query positions p such that q[:p] can be fully consumed
	// as parts matching prefixes of the tokens processed so far.
	reach := map[int]bool{0: true}
	for _, tok := range tokens {
		if reach[len(q)] {
			return true
		}
		next := make(map[int]bool, len(reach))
		for p := range reach {
			// Query may finish before this token.
			next[p] = true
			// Extend a part anchored at q[p] against the token's prefix:
			// part i is q[p+i], token prefix is tok[0..i].
			for t := p; t < len(q) && t-p < len(tok); t++ {
				if q[t] != tok[t-p] {
					break
				}
				next[t+1] = true
			}
		}
		reach = next
	}
	return reach[len(q)]
}
