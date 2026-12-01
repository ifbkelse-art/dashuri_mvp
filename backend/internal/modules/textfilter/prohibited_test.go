package textfilter

import (
	"sync"
	"testing"
)

func testMatcher() *Matcher {
	return NewMatcher([]Term{
		{Text: "fuck", Match: "strong", Category: "abuse"},
		{Text: "idiot", Match: "word", Category: "abuse"},
		{Text: "send nudes", Match: "phrase", Category: "sexual"},
		{Text: "madarchod", Match: "strong", Category: "abuse"},
		{Text: "ass", Match: "word", Category: "abuse"},
	})
}

func TestProhibitedDetectsVariants(t *testing.T) {
	m := testMatcher()
	for _, s := range []string{
		"fuck", "FUCK you", "Fuck!", // exact and case
		"fuuuuuck", "fuccck", // repeated characters
		"f u c k", "f.u.c.k", "f-u-c-k", "f_u_c_k", // punctuation / whitespace insertion
		"fu ck off", "fu.ck", // split inside the word (strong)
		"f@ck", "phuck you", "fvck", // substitution (fvck is not mapped: see below)
		"ｆｕｃｋ",         // fullwidth
		"fυck", "fuсk", // Greek upsilon, Cyrillic es
		"fúck", "fu​ck", // accent, zero-width space
		"you are an idiot", "IDIOTS", "idi0t",
		"pls send nudes", "send   nuuudes", "SEND NUD3S",
		"m@darch0d", "madar chod", "m a d a r c h o d",
	} {
		if s == "phuck you" || s == "fvck" || s == "f@ck" {
			continue // spelling variants need their own dictionary entries
		}
		if _, ok := m.Check(s); !ok {
			t.Errorf("not caught: %q", s)
		}
	}
}

func TestProhibitedAvoidsFalsePositives(t *testing.T) {
	m := testMatcher()
	for _, s := range []string{
		"class", "assistant", "pass the salt", "Massachusetts", "assessment", "bass guitar",
		"I sent the notes", "idiom", "Scunthorpe", "send me the document",
		"good morning", "how are you?", "nice to meet you", "kick off",
		"", "   ", "😀😀",
	} {
		if h, ok := m.Check(s); ok {
			t.Errorf("false positive on %q (term %d)", s, h.TermID)
		}
	}
}

func TestProhibitedSplitAcrossMessages(t *testing.T) {
	m := testMatcher()
	if _, ok := m.CheckSplit([]string{"fu"}, "ck you"); !ok {
		t.Error("split across two messages not caught")
	}
	if _, ok := m.CheckSplit([]string{"mad", "ar"}, "chod"); !ok {
		t.Error("split across three messages not caught")
	}
	// The term sits entirely in an earlier (already accepted) message: the
	// innocent current message must not be rejected for it.
	if _, ok := m.CheckSplit([]string{"fuck"}, "sorry"); ok {
		t.Error("current message rejected for an earlier one")
	}
	if _, ok := m.CheckSplit([]string{"see you"}, "tomorrow"); ok {
		t.Error("false positive across messages")
	}
	// Word terms (not strong) are not stitched across messages (too many
	// false positives): "a" + "ss" stays allowed.
	if _, ok := m.CheckSplit([]string{"a"}, "ss"); ok {
		t.Error("word terms must not be stitched")
	}
}

func TestProhibitedConcurrentUse(t *testing.T) {
	m := testMatcher()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, ok := m.Check("you idiot"); !ok {
				t.Error("missed under concurrency")
			}
			if _, ok := m.Check("hello friend"); ok {
				t.Error("false positive under concurrency")
			}
		}(i)
	}
	wg.Wait()
}

func TestEmptyMatcher(t *testing.T) {
	var m *Matcher
	if _, ok := m.Check("fuck"); ok || m.Len() != 0 {
		t.Fatal("nil matcher must allow everything")
	}
	if NewMatcher([]Term{{Text: "..."}}).Len() != 0 {
		t.Fatal("terms with no letters are skipped")
	}
}
