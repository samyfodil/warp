package runtime

import "testing"

// TestBuiltinSpliceCanonicalisesSurrogatePair covers the six host builtins that assemble a result by
// SPLICING WTF-8 bytes in Go — Array#join, String#concat, String#replace, String#replaceAll,
// String#repeat and String.raw. A piece ending in a lone high surrogate meeting one starting with a lone
// low would spell the pair in 3+3 bytes where the encoding writes 4, breaking byte identity (===, property
// keys, ordering).
//
// The repair is wtf8.Canonicalize called once in vm.AllocString, the single point where Go-built bytes
// enter the arena; it returns its argument untouched (no allocation) when there is nothing to fix.
func TestBuiltinSpliceCanonicalisesSurrogatePair(t *testing.T) {
	// hi+lo spell U+1F600. `lit` is the same two code units written as one astral literal, i.e. the
	// canonical four bytes — the value every splice below has to reproduce byte for byte.
	const decl = `var hi='\uD83D', lo='\uDE00', lit='\u{1F600}'; `
	for _, c := range []struct{ name, expr, want string }{
		// --- Array.prototype.join: the seam is between two elements, or inside the separator.
		{"join_elements", `"" + ([hi,lo].join("") === lit)`, "true"},
		{"join_separator_seam", `"" + ([hi,lo].join(hi) === (hi + lit))`, "true"},
		{"join_length", `"" + [hi,lo].join("").length`, "2"},
		{"split_join_roundtrip", `"" + (lit.split("").join("") === lit)`, "true"},
		{"split_reverse_join", `"" + ("a"+lit+"b").split("").reverse().join("").length`, "4"},
		{"array_tostring", `"" + String([hi,lo]).length`, "3"}, // the "," keeps them apart

		// --- String.prototype.concat, which must agree with the `+` operator on the same operands.
		{"concat", `"" + (hi.concat(lo) === lit)`, "true"},
		{"concat_agrees_with_plus", `"" + ((hi + lo) === hi.concat(lo))`, "true"},
		{"concat_across_empty_arg", `"" + (hi.concat("", lo) === lit)`, "true"},

		// --- String.prototype.replace: only the plain-template fast path spliced bytes.
		{"replace_joins_prefix_suffix", `"" + ((hi + "-" + lo).replace("-", "") === lit)`, "true"},
		{"replace_left_seam", `"" + (("a" + lo).replace("a", hi) === lit)`, "true"},
		{"replace_right_seam", `"" + ((hi + "a").replace("a", lo) === lit)`, "true"},

		// --- String.prototype.replaceAll, including the empty-search branch, whose per-code-unit
		// pieces take a canonical pair APART and so broke the identity transform s.replaceAll("","").
		{"replaceall_identity", `"" + (lit.replaceAll("", "") === lit)`, "true"},
		{"replaceall_one_gap", `"" + ((hi + "-" + lo).replaceAll("-", "") === lit)`, "true"},
		{"replaceall_two_gaps", `"" + ((hi + "--" + lo).replaceAll("-", "") === lit)`, "true"},

		// --- String.prototype.repeat: n-1 internal seams. Needs a receiver that both starts with a
		// lone low and ends with a lone high, so each seam is a high meeting a low.
		{"repeat_fuses_seam", `"" + ((lo + hi).repeat(2) === (lo + lit + hi))`, "true"},
		{"repeat_three", `"" + (lo + hi).repeat(3).length`, "6"},

		// --- String.raw, tagged form and both array forms (segment/segment and segment/substitution).
		{"raw_tagged", "\"\" + (String.raw`${hi}${lo}` === lit)", "true"},
		{"raw_array_segments", `"" + (String.raw({raw:[hi,lo]}) === lit)`, "true"},
		{"raw_array_substitution", `"" + (String.raw({raw:[hi,""]}, lo) === lit)`, "true"},

		// --- What a non-canonical result actually costs downstream: interning, hashing, ordering.
		{"set_dedupes", `"" + new Set([lit, hi.concat(lo)]).size`, "1"},
		{"map_lookup", `var m=new Map(); m.set([hi,lo].join(""), 7); "" + m.get(lit)`, "7"},
		{"property_key", `var o={}; o[hi.concat(lo)]=1; "" + (Object.keys(o)[0] === lit)`, "true"},
		{"trichotomy", `var x=hi.concat(lo); "" + [x===lit, x<lit, x>lit].join(",")`, "true,false,false"},
		{"code_point_at", `var x=[hi,lo].join(""); "" + [x.codePointAt(0), x.length, x.charCodeAt(0)].join(",")`, "128512,2,55357"},
		{"iterates_as_one_code_point", `var x=[hi,lo].join(""), n=0; for (var ch of x) n++; "" + [n, Array.from(x).length].join(",")`, "1,1"},

		// --- NEGATIVE rows: the repair must fire ONLY where a lone high actually meets a lone low.
		// A low followed by a high is not a pair; two highs are not; a lone surrogate next to anything
		// else stays lone; and U+D7FF encodes ED 9F BF — the same 0xED lead byte, not a surrogate.
		{"neg_low_then_high_join", `"" + [lo,hi].join("").length`, "2"},
		{"neg_low_then_high_concat", `"" + lo.concat(hi).length`, "2"},
		{"neg_two_highs_repeat", `"" + hi.repeat(2).length`, "2"},
		{"neg_lone_high_kept", `var x=[hi,"a"].join(""); "" + [x.length, x.charCodeAt(0)].join(",")`, "2,55357"},
		{"neg_d7ff_repeat", `"" + '퟿'.repeat(2).length`, "2"},
		{"neg_hangul_untouched", `var s='한글'; "" + [s.repeat(2), s.concat(s).length].join(",")`, "한글한글,4"},
		{"neg_replace_dollar_path", `"" + (hi + "-" + lo).replace("-", "$&").length`, "3"},
		{"neg_replace_no_match", `"" + (lit.replace("z", "y") === lit)`, "true"},
		{"neg_replaceall_no_fuse", `"" + (lo + hi).replaceAll("", "").length`, "2"},
		{"neg_repeat_zero", `"" + (lo + hi).repeat(0).length`, "0"},
		{"neg_ascii_join", `"" + ["a","b","c"].join("-")`, "a-b-c"},
		{"neg_ascii_concat", `"" + "ab".concat("cd", "ef")`, "abcdef"},
		{"neg_ascii_replace", `"" + "a-b".replace("-", "+")`, "a+b"},
		{"neg_ascii_replaceall", `"" + "aaa".replaceAll("a", "b")`, "bbb"},
		{"neg_ascii_repeat", `"" + "ab".repeat(3)`, "ababab"},
		{"neg_ascii_raw", "\"\" + String.raw`a${1}b`", "a1b"},
		{"neg_replaceall_empty_search_shape", `var x=lit.replaceAll("","-");
		                                       "" + [x.length,x.charCodeAt(1),x.charCodeAt(3)].join(",")`, "5,55357,56832"},
		// fromCharCode and JSON.parse build []uint16 and hand them to wtf8.Encode, which fuses at the encoder.
		{"neg_from_char_code", `"" + (String.fromCharCode(0xD83D, 0xDE00) === lit)`, "true"},
		{"neg_json_parse", `"" + (JSON.parse('"\\ud83d\\ude00"') === lit)`, "true"},
	} {
		if got := evalStr(t, decl+c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestDefaultSortComparesByCodeUnit pins Array#sort / Array#toSorted with no comparator. SortCompare
// step 5 is IsLessThan over the two ToString results, and a JS String orders by UTF-16 CODE UNIT (6.1.4),
// not by WTF-8 bytes. The two disagree where a supplementary character (4-byte, lead 0xF0) meets a BMP one
// in U+E000..U+FFFF (lead 0xEE/0xEF): by code units its lead surrogate D800..DBFF < E000.
//
// sortValues' default arm uses wtf8.Compare, the same function as `<` (jsRelational). Plain `<` is kept
// where neither key has a supplementary character (wtf8.HasSupplementary), since the orders cannot
// disagree there and Compare's per-code-unit decode is far slower; the astral rows pin that shortcut.
func TestDefaultSortComparesByCodeUnit(t *testing.T) {
	for _, c := range []struct{ name, expr, want string }{
		{"astral_before_specials", `"" + (["�","\u{1F600}"].sort()[0] === "\u{1F600}")`, "true"},
		{"astral_before_fullwidth", `"" + ["\u{1F600}","Ａ","A"].sort().join("|")`, "A|\U0001F600|Ａ"},
		{"code_unit_order", `var a=["\u{1F600}","","�","A"].sort(), r="";
		                     for (var i=0;i<a.length;i++) r += a[i].charCodeAt(0) + " "; "" + r`, "65 55357 57344 65533 "},
		{"agrees_with_less_than", `var a=["\u{1F600}","�"], b=a.slice().sort();
		                           "" + [a[0] < a[1], b[0] === a[0]].join(",")`, "true,true"},
		{"to_sorted", `"" + (["�","\u{1F600}"].toSorted()[0] === "\u{1F600}")`, "true"},
		{"astral_vs_astral", `"" + (["\u{12345}","\u{10000}"].sort()[0] === "\u{10000}")`, "true"},
		// NEGATIVE rows: below U+E000 byte order is code-unit order, undefined sorts to the end, and an explicit comparator is untouched.
		{"neg_ascii_order", `"" + ["b","a","C","10","9"].sort().join(",")`, "10,9,C,a,b"},
		{"neg_bmp_below_e000", `var a=["퟿","é","z"].sort(), r="";
		                        for (var i=0;i<a.length;i++) r += a[i].charCodeAt(0) + " "; "" + r`, "122 233 55295 "},
		{"neg_undefined_last", `"" + [undefined,"b","a",undefined].sort().map(String).join(",")`, "a,b,undefined,undefined"},
		{"neg_explicit_comparator", `"" + (["\u{1F600}","�"].sort(function(a,b){return a<b?-1:a>b?1:0})[0] === "\u{1F600}")`, "true"},
		{"neg_stable_equal_keys", `var a=[{k:"x",i:1},{k:"x",i:2}]; a.sort(function(p,q){return 0});
		                           "" + [a[0].i,a[1].i].join(",")`, "1,2"},
		{"neg_numbers_by_string", `"" + [10,9,1].sort().join(",")`, "1,10,9"},
	} {
		if got := evalStr(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
