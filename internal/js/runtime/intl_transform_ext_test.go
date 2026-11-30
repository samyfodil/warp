package runtime

import "testing"

// The -t- transformed extension is not an opaque run of tokens: UTS 35 gives it a grammar —
// tlang tfield* | tfield+, with tlang a unicode_language_id and tfield a tkey (alpha digit) that MUST
// be followed by a tvalue — and canonicalizes both halves.
func TestTransformedExtensionCanonicalization(t *testing.T) {
	cases := []struct{ src, want string }{
		// tlang variants are alphabetically ordered, like any unicode_language_id's.
		{`Intl.getCanonicalLocales("sl-t-sl-rozaj-biske-1994")[0]`, "sl-t-sl-1994-biske-rozaj"},
		// tfields are ordered by tkey, and everything is case-normalized.
		{`Intl.getCanonicalLocales("DE-T-M0-DIN-K0-QWERTZ")[0]`, "de-t-k0-qwertz-m0-din"},
		// a tvalue of "true" is NOT elided: tkey must be followed by tvalue.
		{`Intl.getCanonicalLocales("en-t-m0-true")[0]`, "en-t-m0-true"},
		// the tlang gets the same CLDR alias replacement as the outer language id.
		{`Intl.getCanonicalLocales("en-t-iw")[0]`, "en-t-he"},
		// deprecated tvalue subtags are replaced by their preferred value.
		{`Intl.getCanonicalLocales("und-Latn-t-und-hani-m0-names")[0]`, "und-Latn-t-und-hani-m0-prprname"},
		// a -t- extension coexists with -u- and sorts before it.
		{`Intl.getCanonicalLocales("en-u-ca-gregory-t-en")[0]`, "en-t-en-u-ca-gregory"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}

	// IsStructurallyValidLanguageTag must reject every ill-formed transformed extension.
	invalid := []string{
		"en-t", "en-t-a", "en-t-x", "en-t-0",
		"en-t-root", "en-t-abcdefghi", "en-t-ar-aao",
		"en-t-en-lat0", "en-t-en-latn-latn",
		"en-t-en-0", "en-t-en-00", "en-t-en-0x", "en-t-en-x0",
		"en-t-en-latn-0", "en-t-en-latn-00", "en-t-en-latn-xyz",
		"en-t-en-abcdefghi", "en-t-en-latn-gb-ab", "en-t-en-latn-gb-abc",
		"en-t-en-latn-gb-abcd", "en-t-en-latn-gb-abcdefghi",
		"en-t-d0", "en-t-d0-m0", "en-t-d0-x-private",
		"en-t-en-latn-gb-1994-1994", // duplicate tlang variant
	}
	for _, tag := range invalid {
		got := evalString(t, `(function(){ try { Intl.getCanonicalLocales(`+quoteJS(tag)+`); return "no throw"; }
			catch (e) { return e instanceof RangeError ? "RangeError" : "wrong: " + e; } })()`)
		if got != "RangeError" {
			t.Errorf("Intl.getCanonicalLocales(%q): %s", tag, got)
		}
	}
}

func quoteJS(s string) string { return `"` + s + `"` }
