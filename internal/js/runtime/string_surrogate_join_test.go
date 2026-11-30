package runtime

import "testing"

// TestConcatCanonicalisesSplitSurrogatePair: string identity is BYTE identity (sameStringContent;
// property keys intern by bytes). Concatenation can produce a non-canonical encoding — a lone high then
// a lone low spells in 3+3 bytes the pair WTF-8 writes in 4 — so without the wtf8.JoinPair fixup
// '\uD834'+'\uDF06' would not be === to its own literal.
func TestConcatCanonicalisesSplitSurrogatePair(t *testing.T) {
	const decl = `var lo='\uD834', hi='\uDF06', pair=lo+hi, lit='\u{1D306}'; `
	for _, c := range []struct{ name, expr, want string }{
		{"strict_equals", `"" + (pair === lit)`, "true"},
		{"property_key", `var o={}; o[pair]=1; "" + (o[lit] === 1)`, "true"},
		{"map_key", `var m=new Map(); m.set(pair,1); "" + m.has(lit)`, "true"},
		{"length", `"" + pair.length`, "2"},
		{"code_point", `"" + pair.codePointAt(0)`, "119558"},
		{"iterator_yields_pair", `var it=('a'+pair)[Symbol.iterator](); it.next(); "" + (it.next().value === pair)`, "true"},
		// The fixup must not fire on anything that is not an actual high+low meeting.
		{"lone_high_kept", `"" + ('x'+lo).length`, "2"},
		{"two_highs_kept", `"" + (lo+lo).length`, "2"},
		{"low_then_high_kept", `"" + (hi+lo).length`, "2"},
		{"astral_plus_low", `"" + (lit+hi).length`, "3"},
	} {
		if got := evalStr(t, decl+c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestConsCanonicalisesSplitSurrogatePair is the same property at or above value.ConsThreshold, where
// `a + b` builds a lazy CONS node that defers the join. The repair is in flattenStr at every LEAF
// boundary, so it also covers ropes built by the native tier's inline cons (emitConcat never calls
// concatStrRefs). A fusion makes the result two bytes shorter than ConsLen predicted, so flattenStr
// shrinks the flat cell and heals the node's ConsLen; sameStringContent does not trust an unflattened
// rope's length as exact (the `strict_equals_*` rows).
func TestConsCanonicalisesSplitSurrogatePair(t *testing.T) {
	// p is 40 bytes, so every concatenation below clears ConsThreshold (32) and takes the cons path.
	const decl = `var p='x'.repeat(40), lo='\uD834', hi='\uDF06', lit='\u{1D306}';
	              var a=p+lo, b=hi+p, cons=a+b, flat=p+lit+p; `
	for _, c := range []struct{ name, expr, want string }{
		{"strict_equals_cons", `"" + (cons === flat)`, "true"},
		{"strict_equals_symmetric", `"" + (flat === cons)`, "true"},
		{"byte_length_healed", `"" + (cons.length === flat.length)`, "true"},
		{"length", `"" + cons.length`, "82"},
		{"code_point_at_join", `"" + cons.codePointAt(40)`, "119558"},
		{"property_key", `var o={}; o[cons]=1; "" + (o[flat] === 1)`, "true"},
		{"map_key", `var m=new Map(); m.set(cons,1); "" + m.has(flat)`, "true"},
		// The idiomatic shape: split an astral string to code units and rebuild it with `+`.
		{"split_join_roundtrip", `var s=p+lit+p; "" + (s.split("").reduce(function(x,y){return x+y},"") === s)`, "true"},
		// A rope whose LEFT is a deep spine: the boundary is found at the leaf, not at the root node.
		{"deep_left_spine", `var s=''; for (var i=0;i<50;i++) s+='abcdefgh'; s+=lo;
		                     "" + ((s+(hi+p)) === (s.slice(0,-1)+lit+p))`, "true"},
		// A rope whose RIGHT is a deep spine starting with the lone low.
		{"deep_right_spine", `var r=hi; for (var i=0;i<50;i++) r+='abcdefgh';
		                      "" + (((p+lo)+r) === (p+lit+r.slice(1)))`, "true"},
		// Repeated fusion: one at every iteration, and the fused result re-concatenated.
		{"many_fusions", `var out=''; for (var i=0;i<30;i++) out += 'zzzz'+lo+hi;
		                  "" + (out === ('zzzz'+lit).repeat(30))`, "true"},
		{"fused_then_reconcatenated", `"" + ((cons+cons) === (flat+flat))`, "true"},
		// Negatives at cons size — the fixup must fire ONLY on a real high-then-low meeting.
		{"lone_high_kept", `"" + ((p+lo)+('y'+p)).length`, "82"},
		{"two_highs_kept", `"" + ((p+lo)+('\uD835'+p)).length`, "82"},
		{"low_then_high_kept", `"" + ((p+hi)+(lo+p)).length`, "82"},
		{"astral_plus_low", `"" + ((p+lit)+(hi+p)).length`, "83"},
		{"high_plus_astral", `"" + ((p+lo)+(lit+p)).length`, "83"},
		// U+D7FF encodes as ED 9F BF — the same 0xED lead byte as a surrogate, but not one.
		{"ed_lead_not_surrogate", `"" + ((p+'퟿')+('퟿'+p) === (p+'퟿퟿'+p))`, "true"},
	} {
		if got := evalStr(t, decl+c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestLoneSurrogateInSourceText: source handed to eval() is a JS string, i.e. a sequence of UTF-16
// code units, so a lone surrogate is an ordinary SourceCharacter — legal in a comment, a string
// literal and a regular-expression literal, and (correctly) a SyntaxError anywhere the grammar wants
// a meaningful character, since no surrogate is an IdentifierStart or IdentifierPart.
// Three places decoded those WTF-8 bytes as UTF-8 and disagreed with Node: the parser lexer read()
// (rejected them), parseStringLiteral (grew the literal by three U+FFFD, tripping its length assertion)
// and vm escapeRegExpSource ([]rune over WTF-8).
// Corpus: language/comments/S7.4_A{5,6}.js, language/literals/regexp/S7.8.5_A{1.1,1.4,2.1,2.4}_T2.js.
func TestLoneSurrogateInSourceText(t *testing.T) {
	// 0xD800 = 55296. Built with fromCharCode so the surrogate reaches eval as a VALUE, exactly as
	// the corpus files do — writing it as a literal here would only test the outer parser.
	const decl = `var lone = String.fromCharCode(0xD800); `
	for _, c := range []struct{ name, expr, want string }{
		{"regexp_literal_source", `"" + eval("/" + lone + "/").source.charCodeAt(0)`, "55296"},
		{"regexp_literal_source_len", `"" + eval("/" + lone + "/").source.length`, "1"},
		{"regexp_ctor_source", `"" + new RegExp(lone).source.charCodeAt(0)`, "55296"},
		{"string_literal", `"" + eval("'" + lone + "'").charCodeAt(0)`, "55296"},
		{"string_literal_len", `"" + eval("'" + lone + "'").length`, "1"},
		// A single-line comment swallows it: yy must stay 0, not become -1.
		{"single_line_comment", `var yy = 0; eval("//var " + lone + "yy = -1"); "" + yy`, "0"},
		{"multi_line_comment", `var zz = 0; eval("/*" + lone + "*/ zz = 1;"); "" + zz`, "1"},
		// Still a SyntaxError where a real character is required — the surrogate is no identifier.
		{"not_an_identifier", `try { eval("var " + lone + " = 1;"); "no-throw" } catch (e) { e.name }`, "SyntaxError"},
	} {
		if got := evalStr(t, decl+c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
