package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Intl.Segmenter end-to-end through the JS surface.
//
// This exists because test262 barely tests segmentation. The suite is overwhelmingly about object shape, and the few
// files that do look at boundaries only check that SOME split happened. The rules themselves are
// covered by the UCD conformance suite (see internal/uax29), which is an input rather than repo data;
// these cases are the part of that coverage that is cheap to carry in-tree, chosen so each one is the
// visible consequence of a specific named rule.
func TestIntlSegmenter(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		// ── grapheme clusters ────────────────────────────────────────────────────────
		{"GB9 a + combining acute is one cluster",
			`[...new Intl.Segmenter().segment("á")].map(s=>s.segment).join("|")`, "á"},
		{"GB3 CRLF is one cluster",
			`[...new Intl.Segmenter().segment("\r\n")].length + ""`, "1"},
		{"GB4/GB5 LF then CR is two",
			`[...new Intl.Segmenter().segment("\n\r")].length + ""`, "2"},
		{"GB12/GB13 four regional indicators are two flags",
			`[...new Intl.Segmenter().segment("🇺🇸🇺🇸")].length + ""`, "2"},
		{"GB12/GB13 an odd regional indicator stands alone",
			`[...new Intl.Segmenter().segment("🇺🇸🇺")].length + ""`, "2"},
		{"GB9/GB11 emoji + modifier + ZWJ + emoji is one cluster",
			`[...new Intl.Segmenter().segment("👨🏻‍🦰")].length + ""`, "1"},
		{"GB9c a devanagari conjunct is one cluster",
			`[...new Intl.Segmenter().segment("क्ष")].length + ""`, "1"},
		{"GB6/GB7/GB8 a jamo L V T sequence is one cluster",
			`[...new Intl.Segmenter().segment("낶")].length + ""`, "1"},
		{"a surrogate pair is never split",
			`[...new Intl.Segmenter().segment("😀")].map(s=>s.segment).join("|")`, "\U0001F600"},

		// ── words ────────────────────────────────────────────────────────────────────
		{"WB5/WB999 punctuation and spaces are their own segments",
			`[...new Intl.Segmenter([],{granularity:"word"}).segment("Hello, world!")].map(s=>s.segment).join("|")`,
			"Hello|,| |world|!"},
		{"WB11/WB12 a decimal number is one word",
			`[...new Intl.Segmenter([],{granularity:"word"}).segment("3.14")].map(s=>s.segment).join("|")`, "3.14"},
		{"WB6/WB7 an apostrophe inside a word does not break it",
			`[...new Intl.Segmenter([],{granularity:"word"}).segment("can't")].map(s=>s.segment).join("|")`, "can't"},
		{"WB13a/WB13b ExtendNumLet joins",
			`[...new Intl.Segmenter([],{granularity:"word"}).segment("a_b")].map(s=>s.segment).join("|")`, "a_b"},
		{"isWordLike marks letters and numbers, not spaces or punctuation",
			`[...new Intl.Segmenter([],{granularity:"word"}).segment("Hi, 42!")].map(s=>s.isWordLike?"1":"0").join("")`,
			"10010"},

		// ── sentences ────────────────────────────────────────────────────────────────
		{"SB11 a full stop plus space ends a sentence",
			`[...new Intl.Segmenter([],{granularity:"sentence"}).segment("Hi. Bye.")].map(s=>s.segment).join("|")`,
			"Hi. |Bye."},
		{"SB11 an untailored abbreviation ends a sentence too",
			`[...new Intl.Segmenter([],{granularity:"sentence"}).segment("Dr. Smith went.")].map(s=>s.segment).join("|")`,
			"Dr. |Smith went."},
		{"SB11 a question mark ends a sentence",
			`[...new Intl.Segmenter([],{granularity:"sentence"}).segment("one? two!")].map(s=>s.segment).join("|")`,
			"one? |two!"},

		// ── the object surface ───────────────────────────────────────────────────────
		{"a Segment Data object carries segment, index and input in that order",
			`Object.getOwnPropertyNames(new Intl.Segmenter().segment("ab").containing(1)).join(",")`,
			"segment,index,input"},
		{"isWordLike is appended for word granularity only",
			`Object.getOwnPropertyNames(new Intl.Segmenter([],{granularity:"word"}).segment("ab").containing(0)).join(",")`,
			"segment,index,input,isWordLike"},
		{"containing reports the containing segment's start",
			`new Intl.Segmenter().segment("áb").containing(1).index + ""`, "0"},
		{"containing is undefined out of range",
			`new Intl.Segmenter().segment("ab").containing(2) + ""`, "undefined"},
		{"resolvedOptions is [locale, granularity]",
			`Object.getOwnPropertyNames(new Intl.Segmenter("en-us",{granularity:"word"}).resolvedOptions()).join(",")`,
			"locale,granularity"},
		{"resolvedOptions canonicalizes the locale",
			`new Intl.Segmenter("en-us").resolvedOptions().locale`, "en-US"},
		{"each @@iterator call gets a fresh cursor",
			`var s=new Intl.Segmenter().segment("ab"); [...s].length + "," + [...s].length`, "2,2"},
		{"containing does not disturb an active iteration",
			`var s=new Intl.Segmenter().segment("abc"), o=""; for (const v of s) { s.containing(2); o+=v.segment } o`, "abc"},
		{"the segment iterator inherits %IteratorPrototype%",
			`Object.getPrototypeOf(Object.getPrototypeOf(Object.getPrototypeOf(new Intl.Segmenter().segment("a")[Symbol.iterator]()))) === Object.prototype ? "y" : "n"`,
			"y"},
		{"the segment iterator is tagged",
			`Object.prototype.toString.call(new Intl.Segmenter().segment("a")[Symbol.iterator]())`,
			"[object Segmenter String Iterator]"},
		{"a Segments object is a plain object with no tag",
			`Object.prototype.toString.call(new Intl.Segmenter().segment("a"))`, "[object Object]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<22, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			if s := v.toString(got); s != tc.want {
				t.Fatalf("run(%q) = %q, want %q", tc.src, s, tc.want)
			}
		})
	}
}
