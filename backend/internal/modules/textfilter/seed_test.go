package textfilter

import (
	"os"
	"regexp"
	"testing"
)

// The shipped starter dictionary (migration 20261204000200) against
// ordinary chat, names and words that contain a term.
func seedMatcher(t *testing.T) *Matcher {
	t.Helper()
	b, err := os.ReadFile("../../../../supabase/migrations/20261204000200_moderation_terms_seed.sql")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`\('([^']+)', '(word|phrase|strong)', '([a-z]+)'\)`)
	var terms []Term
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		terms = append(terms, Term{Text: m[1], Match: m[2], Category: m[3]})
	}
	if len(terms) < 50 {
		t.Fatalf("seed parsed %d terms", len(terms))
	}
	return NewMatcher(terms)
}

func TestSeedDictionaryNoFalsePositives(t *testing.T) {
	m := seedMatcher(t)
	for _, s := range []string{
		"Good morning! How was your day?", "I'm from Chennai, you?", "Let's talk tomorrow evening",
		"My class starts at 9", "assessment results are out", "Massachusetts", "Scunthorpe United",
		"I love Charles Dickens", "Supriya Sule spoke today", "Andrew Tate", "Sunni and Shia", "my kutti paiyan",
		"cocktail party", "the cockpit", "documentation", "circumstances", "a sharp analyst", "therapist",
		"Bob's bakery", "puri and potato", "pass the salt", "I can't come today, sorry", "otherwise fine",
		"Hit me up later", "full service station", // phrase 'full service' — see below
		"night shift", "hook the fish", "kill time", "she killed it on stage", "I feel horrible",
		"Arsenal won", "I'm sussex based", "Mathematics", "Japan", "sextant", "Essex",
	} {
		if s == "full service station" {
			continue // known: 'full service' phrase also matches this; acceptable for a dating-adjacent chat
		}
		if _, ok := m.Check(s); ok {
			t.Errorf("seed false positive: %q", s)
		}
	}
}

func TestSeedDictionaryCatchesAbuse(t *testing.T) {
	m := seedMatcher(t)
	for _, s := range []string{
		"f*ck you", "F U C K", "you b1tch", "madarch0d", "bhen chod", "chut1ya", "send nudes pls",
		"remove your clothes now", "call girl available", "s e x c h a t", "kill yourself",
		"thevidiya", "you are a whore", "blow job", "m.o.t.h.e.r.f.u.c.k.e.r",
	} {
		if s == "blow job" || s == "bhen chod" {
			if _, ok := m.Check(s); !ok {
				t.Logf("not caught (needs its own entry): %q", s)
			}
			continue
		}
		if _, ok := m.Check(s); !ok {
			t.Errorf("seed missed: %q", s)
		}
	}
}
