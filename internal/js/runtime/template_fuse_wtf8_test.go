package runtime

import "testing"

// TestFusedTemplateCanonicalisesSurrogatePair covers the LOWERED untagged-template fill
// (compile.emitConcatTemplateFused), the one splice generated code performs itself: it bump-allocs a
// single flat cell and byte-copies the 2N+1 parts into it, so a part ending in a lone high surrogate
// followed by one starting with a lone low would spell the pair in 3+3 bytes. The bytecode tier routes
// through concatStrRefs and is always right, so every row runs evalStrTier on all three tiers.
//
// The fill falls back to emitTemplatePairwise (every boundary through concatStrRefs) whenever a seam could
// carry a pair. templateFusePlan drops EMPTY literal segments first, so every surviving segment is
// non-empty and breaks a seam chain; only a substitution can be empty at runtime. The plan settles at
// compile time that no segment ENDS in a lone high surrogate unless it is the last part, and none BEGINS
// with a lone low unless it is the first (tmpl_seg_high_last / tmpl_seg_low_first), and the only seam
// left with two unknown halves is a substitution DIRECTLY followed by another. That gets a runtime test on
// the RIGHT half (the following part must not BEGIN with a lone low surrogate): sufficient, since a 3+3
// pair needs both halves, and cheaper, since a part's head is at a fixed offset while its tail needs a
// length that for a cons cell is the whole rope's. It holds across EMPTY parts because an empty part is
// itself a substitution and so is guarded (tmpl_empty_middle, tmpl_two_empty_between).
// wtf8.EndsWithHighSurrogate / StartsWithLowSurrogate are the shared predicates.
//
// tmpl_len, tmpl_codepoint and tmpl_property_key do not move without the guard: length and codePointAt
// DECODE, and both spellings decode alike, so only byte identity sees the bug.
func TestFusedTemplateCanonicalisesSurrogatePair(t *testing.T) {
	// hi+lo spell U+1F600; lit is those same two code units as one astral literal, i.e. the canonical
	// four bytes the fill has to reproduce. d7 is U+D7FF — ED 9F BF, the same 0xED lead byte as a
	// surrogate but NOT one, so it must stay on the fused path.
	const decl = `var hi='\uD83D', lo='\uDE00', lit='\u{1F600}', e='', d7='퟿'; `
	for _, c := range []struct{ name, body, want string }{
		// --- The seam between two parts, in each of the shapes that can supply its two halves.
		{"tmpl_two_subs", "return \"\" + (`${hi}${lo}` === lit)", "true"},
		{"tmpl_seg_before_sub", "return \"\" + (`\\uD83D${lo}` === lit)", "true"},
		{"tmpl_sub_before_seg", "return \"\" + (`${hi}\\uDE00` === lit)", "true"},
		{"tmpl_seg_both_sides", "return \"\" + (`\\uD83D\\uDE00` === lit)", "true"},
		// An empty part between the two halves: the seam moves right but is still a seam.
		{"tmpl_empty_middle", "return \"\" + (`${hi}${e}${lo}` === lit)", "true"},
		{"tmpl_two_empty_between", "return \"\" + (`${e}${hi}${e}${e}${lo}${e}` === lit)", "true"},
		// A segment ending in a lone high surrogate is only a hazard when something FOLLOWS it, and one
		// beginning with a lone low surrogate only when something PRECEDES it. Both exemptions keep the
		// fused path, so these rows pin that the plan does not decline them — and that they are correct.
		{"tmpl_seg_high_last", "return \"\" + (`${lo}\\uD83D` === lo + hi)", "true"},
		{"tmpl_seg_low_first", "return \"\" + (`\\uDE00${hi}` === lo + hi)", "true"},
		{"tmpl_prefix_suffix", "return \"\" + (`a${hi}${lo}b` === 'a' + lit + 'b')", "true"},
		{"tmpl_three_subs", "return \"\" + (`${hi}${lo}${hi}` === lit + hi)", "true"},
		{"tmpl_len", "return \"\" + (`${hi}${lo}`).length", "2"},
		{"tmpl_agrees_with_plus", "return \"\" + (`${hi}${lo}` === hi + lo)", "true"},

		// --- What a non-canonical result costs downstream: interning, hashing, ordering, iteration.
		{"tmpl_set_dedupes", "return \"\" + new Set([lit, `${hi}${lo}`]).size", "1"},
		{"tmpl_property_key", "var o={}; o[`${hi}${lo}`]=1; return \"\" + (Object.keys(o)[0] === lit)", "true"},
		{"tmpl_codepoint", "var x=`${hi}${lo}`; return \"\" + [x.codePointAt(0), x.length].join(',')", "128512,2"},
		{"tmpl_trichotomy", "var x=`${hi}${lo}`; return \"\" + [x===lit, x<lit, x>lit].join(',')", "true,false,false"},

		// --- NEGATIVE rows: everything the guard must NOT divert or alter. A template with no split pair
		// keeps the fused fill, and its result is unchanged.
		{"neg_astral_sub", "return \"\" + [`${lit}${lit}`.length, `${lit}` === lit].join(',')", "4,true"},
		{"neg_ascii", "return \"\" + `a${1}b${'c'}`", "a1bc"},
		{"neg_number_subs", "return \"\" + `${1}${2}${3}`", "123"},
		// U+D7FF and Hangul lead with 0xED but their second byte is < 0xA0, which is exactly why the
		// guard tests that bound rather than the lead byte alone: these keep the fast path.
		{"neg_d7ff", "return \"\" + [`${d7}${d7}`.length, `${d7}${lo}`.length].join(',')", "2,2"},
		{"neg_hangul", "var k='한글'; return \"\" + [`${k}${k}`, `${k}${k}`.length].join(',')", "한글한글,4"},
		// Orderings that are NOT a pair must stay two lone surrogates, not fuse into one character.
		{"neg_low_then_high", "return \"\" + `${lo}${hi}`.length", "2"},
		{"neg_two_highs", "return \"\" + `${hi}${hi}`.length", "2"},
		// The head test's load-safety corner: a zero-length flat cell is exactly contentOff bytes, so
		// the emitted offset is zeroed for an empty part (reading the cell's own header instead); these rows
		// drive an EMPTY substitution through the guarded position.
		{"neg_empty_sub_pair", "return \"\" + [`${e}${e}`.length, `${e}${e}` === ''].join(',')", "0,true"},
		{"neg_empty_then_text", "var s='ab'; return \"\" + [`${e}${s}${e}${s}${e}`, `${e}${s}`.length].join(',')", "abab,2"},
		// The two halves separated by a NON-EMPTY literal. templateFusePlan's forward walk stops at "-",
		// sees it cannot begin a pair, and emits no guard at all — so this row both pins that the halves
		// stay two lone surrogates and exercises the no-guard arm with surrogates present.
		{"neg_separated_by_text", "return \"\" + [`${hi}-${lo}`.length, `${hi}-${lo}`.charCodeAt(0)].join(',')", "3,55357"},
		// The two paths the fused fill declines on its own were already correct and must stay so: more
		// than maxTemplateFuseSubs substitutions, and a total large enough to build a cons rope.
		{"neg_many_subs", "var a='x'; return \"\" + (`${a}${a}${a}${a}${a}${a}${a}${a}${a}${hi}${lo}` === 'xxxxxxxxx' + lit)", "true"},
		// A CONS substitution: strLen sits at body offset 0 for a cons cell too, but there it is the whole
		// ROPE's length while the cell is only ConsBodySize bytes, so the guard zeroes that offset for a
		// non-flat part.
		{"neg_cons_substitution", "var r='', i=0; for (i=0;i<300;i++) r+='abcdefghij';" +
			" var t=`${hi}${r}${lo}`; return \"\" + [t.length, t.charCodeAt(0), t.charCodeAt(3001)].join(',')", "3002,55357,56832"},
		// A template whose total clears ConsThreshold, so the boundaries build a cons rope and the seam is
		// repaired by flattenStr. Read through length/charCodeAt rather than `===` (OpStrEq byte-compares a
		// cons cell's body, so a lowered `===` between two ropes is separately broken).
		{"neg_long_cons", "var pad='', i=0; for (i=0;i<200;i++) pad+='abcdefghij'; var t=`${pad}${hi}${lo}${pad}`;" +
			" return \"\" + [t.length, t.codePointAt(2000), t.charCodeAt(2001)].join(',')", "4002,128512,56832"},
	} {
		src := "(function(){" + decl + c.body + ";})()"
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
