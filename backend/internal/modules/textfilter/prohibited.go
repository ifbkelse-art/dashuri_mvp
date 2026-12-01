package textfilter

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Prohibited-term screening for chat (production moderation spec, 1 Dec
// 2026). Deterministic, dictionary-based, no network calls: a Matcher is
// built once from the server-side term list (moderation.blocked_terms) and
// is safe for concurrent use.
//
// Matching works on normalized tokens, not raw substrings, so ordinary words
// that merely contain a term ("class", "Scunthorpe") are not flagged:
//
//  1. Unicode NFKD, combining marks dropped, fullwidth/compat forms folded,
//     zero-width characters removed, lowercase.
//  2. Look-alike letters (Cyrillic/Greek) and digit/symbol substitutions
//     (0→o, 1→i, 3→e, 4→a, 5→s, 7→t, @→a, $→s, !→i …) mapped to letters.
//  3. Runs of the same letter collapsed ("fuuuck" → "fuck"); terms are
//     collapsed the same way.
//  4. Split on anything that is not a letter; runs of one-letter tokens
//     are joined ("f u c k", "f.u.c.k" → "fuck").
//
// Term kinds:
//   - word:   equals a token, or a token plus a common suffix (s, es, ing, er, ed, y).
//   - phrase: a sequence of words matching consecutive tokens.
//   - strong: distinctive terms also searched in the letters-only stream,
//     so "fu ck" or "mother-f***er" style splits are caught; also used for
//     the split-across-messages check.

// Term is one dictionary entry.
type Term struct {
	Text     string
	Match    string // word | phrase | strong
	Category string
}

// Hit describes a match. Term text is never returned to clients.
type Hit struct {
	Category string
	TermID   int // index into the matcher's terms (for logs/tests)
}

type compiled struct {
	words    []string // collapsed tokens of the term
	compact  string   // collapsed letters-only form
	match    string
	category string
}

// Matcher screens text against a fixed term list.
type Matcher struct {
	terms []compiled
	// first token → term indexes, for word/phrase lookups.
	byFirst map[string][]int
	strong  []int
}

// NewMatcher compiles terms. Terms that normalize to nothing are skipped.
func NewMatcher(terms []Term) *Matcher {
	m := &Matcher{byFirst: map[string][]int{}}
	for _, t := range terms {
		toks := Tokens(t.Text)
		if len(toks) == 0 {
			continue
		}
		c := compiled{words: toks, compact: strings.Join(toks, ""), match: t.Match, category: t.Category}
		if c.match == "" {
			c.match = "word"
		}
		idx := len(m.terms)
		m.terms = append(m.terms, c)
		m.byFirst[toks[0]] = append(m.byFirst[toks[0]], idx)
		if c.match == "strong" {
			m.strong = append(m.strong, idx)
		}
	}
	return m
}

// Len is the number of compiled terms.
func (m *Matcher) Len() int {
	if m == nil {
		return 0
	}
	return len(m.terms)
}

var suffixes = []string{"", "s", "es", "ing", "in", "er", "ers", "ed", "y"}

// Check reports the first prohibited term in s.
func (m *Matcher) Check(s string) (Hit, bool) {
	if m == nil || len(m.terms) == 0 {
		return Hit{}, false
	}
	toks := Tokens(s)
	for i := range toks {
		for _, idx := range m.candidates(toks[i]) {
			t := m.terms[idx]
			if matchAt(toks, i, t.words) {
				return Hit{Category: t.category, TermID: idx}, true
			}
		}
	}
	if hit, ok := m.strongIn(toks, 0); ok {
		return hit, true
	}
	return Hit{}, false
}

// CheckSplit catches a strong term split across messages: prev holds the
// sender's recent messages in the same conversation (oldest first). It only
// reports a match that ends inside current, so an earlier message alone
// (already accepted) never causes a rejection of an innocent current one.
func (m *Matcher) CheckSplit(prev []string, current string) (Hit, bool) {
	if m == nil || len(m.strong) == 0 || len(prev) == 0 {
		return Hit{}, false
	}
	var head []string
	for _, p := range prev {
		head = append(head, Tokens(p)...)
	}
	cur := Tokens(current)
	if len(cur) == 0 {
		return Hit{}, false
	}
	// Keep only as many earlier tokens as the longest strong term could span.
	maxLen := 0
	for _, idx := range m.strong {
		maxLen = max(maxLen, len(m.terms[idx].compact))
	}
	if len(head) > maxLen {
		head = head[len(head)-maxLen:]
	}
	return m.strongIn(append(head, cur...), len(head))
}

// strongIn finds a strong term written across two or more consecutive
// tokens ("fu ck", "mad ar chod"), or at the start of one token
// ("fuckface"). A match must start at a token start and end at a token end,
// so a term hidden inside an ordinary word ("Scunthorpe") never matches.
// Only matches that include a token at index >= minTok count (the split
// check must not reject the current message for an earlier one).
func (m *Matcher) strongIn(toks []string, minTok int) (Hit, bool) {
	for _, idx := range m.strong {
		c := m.terms[idx].compact
		if len(c) < 4 {
			continue
		}
		for i := range toks {
			if i >= minTok && strings.HasPrefix(toks[i], c) && i >= minTok {
				return Hit{Category: m.terms[idx].category, TermID: idx}, true
			}
			// Concatenate toks[i:j] while it is still a prefix of c.
			acc := toks[i]
			if !strings.HasPrefix(c, acc) {
				continue
			}
			for j := i + 1; j < len(toks) && len(acc) < len(c); j++ {
				acc += toks[j]
				if acc == c || (len(acc) > len(c) && strings.HasPrefix(acc, c) && hasSuffixForm(acc, c)) {
					if j >= minTok {
						return Hit{Category: m.terms[idx].category, TermID: idx}, true
					}
					break
				}
				if !strings.HasPrefix(c, acc) {
					break
				}
			}
		}
	}
	return Hit{}, false
}

// candidates returns term indexes whose first word may match token tok
// (exactly or with a common suffix).
func (m *Matcher) candidates(tok string) []int {
	out := m.byFirst[tok]
	for _, suf := range suffixes[1:] {
		if base, ok := strings.CutSuffix(tok, suf); ok && base != "" {
			out = append(out, m.byFirst[base]...)
		}
	}
	return out
}

func matchAt(toks []string, i int, words []string) bool {
	if i+len(words) > len(toks) {
		return false
	}
	for k, w := range words {
		t := toks[i+k]
		if t == w {
			continue
		}
		// Suffix allowed on the last word only ("idiots", "fucking").
		if k == len(words)-1 && hasSuffixForm(t, w) {
			continue
		}
		return false
	}
	return true
}

func hasSuffixForm(tok, word string) bool {
	if !strings.HasPrefix(tok, word) {
		return false
	}
	rest := tok[len(word):]
	for _, s := range suffixes[1:] {
		if rest == s {
			return true
		}
	}
	return false
}

// leet maps digits and symbols commonly used in place of letters.
var leet = map[rune]rune{
	'0': 'o', '1': 'i', '2': 'z', '3': 'e', '4': 'a', '5': 's', '6': 'g', '7': 't', '8': 'b', '9': 'g',
	'@': 'a', '$': 's', '!': 'i', '|': 'i', '€': 'e', '£': 'l', '+': 't',
}

// confusables maps look-alike letters from other scripts to Latin.
var confusables = map[rune]rune{
	'а': 'a', 'в': 'b', 'е': 'e', 'ё': 'e', 'к': 'k', 'м': 'm', 'н': 'h', 'о': 'o', 'р': 'p',
	'с': 'c', 'т': 't', 'у': 'y', 'х': 'x', 'і': 'i', 'ї': 'i', 'ј': 'j', 'ѕ': 's', 'ԁ': 'd',
	'α': 'a', 'β': 'b', 'ε': 'e', 'ι': 'i', 'κ': 'k', 'ν': 'v', 'ο': 'o', 'ρ': 'p', 'τ': 't',
	'υ': 'u', 'χ': 'x', 'ω': 'w', 'ℓ': 'l',
}

// Tokens normalizes s and returns its collapsed letter tokens, with runs of
// single-letter tokens joined. Exported for tests and the term loader.
func Tokens(s string) []string {
	var raw []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			raw = append(raw, collapse(cur))
			cur = cur[:0]
		}
	}
	for _, r := range norm.NFKD.String(s) {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
			continue // accents, zero-width joiners
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		r = unicode.ToLower(r)
		if c, ok := confusables[r]; ok {
			r = c
		} else if l, ok := leet[r]; ok {
			r = l
		}
		if unicode.IsLetter(r) {
			cur = append(cur, r)
			continue
		}
		flush()
	}
	flush()
	// Join runs of one-letter tokens: "f u c k" → "fuck".
	var out []string
	var run strings.Builder
	runLen := 0
	endRun := func() {
		if runLen >= 2 {
			out = append(out, collapse([]rune(run.String())))
		} else if runLen == 1 {
			out = append(out, run.String())
		}
		run.Reset()
		runLen = 0
	}
	for _, t := range raw {
		if len([]rune(t)) == 1 {
			run.WriteString(t)
			runLen++
			continue
		}
		endRun()
		out = append(out, t)
	}
	endRun()
	return out
}

// collapse replaces runs of the same rune with one rune.
func collapse(rs []rune) string {
	var b strings.Builder
	var last rune = -1
	for _, r := range rs {
		if r != last {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}
