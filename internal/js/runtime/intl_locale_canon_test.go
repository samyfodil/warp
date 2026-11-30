package runtime

import "testing"

// Intl.Locale stores CanonicalizeUnicodeLocaleId(tag), which includes CLDR alias replacement, and
// ApplyOptionsToTag runs it AGAIN after the language/script/region/variants overrides, with the -u-
// keyword options canonicalized after that.
func TestLocaleConstructorCanonicalizesAliases(t *testing.T) {
	cases := []struct{ src, want string }{
		// language alias, from the tag and from the options bag
		{`new Intl.Locale("mo").toString()`, "ro"},
		{`new Intl.Locale("en", {language: "mo"}).toString()`, "ro"},
		// deprecated / numeric region alias
		{`new Intl.Locale("en", {region: "554"}).toString()`, "en-NZ"},
		{`new Intl.Locale("en-SU").toString()`, "en-RU"},
		// -u- keyword type alias, from the tag and from the options bag
		{`new Intl.Locale("en-u-ca-islamicc").calendar`, "islamic-civil"},
		{`new Intl.Locale("en", {calendar: "islamicc"}).calendar`, "islamic-civil"},
		{`new Intl.Locale("en", {calendar: "islamicc"}).toString()`, "en-u-ca-islamic-civil"},
		// script alias
		{`new Intl.Locale("en-Qaai").toString()`, "en-Zinh"},
		// a redundant script is NOT suppressed, and a canonical tag is unchanged
		{`new Intl.Locale("en-Latn-US").toString()`, "en-Latn-US"},
		{`new Intl.Locale("de-DE").toString()`, "de-DE"},
		// maximize/minimize build their result through the same path
		{`new Intl.Locale("mo").maximize().language`, "ro"},
		// A well-formed but UNREGISTERED language must survive canonicalization untouched (x/text
		// reports a ValueError and returns `und`).
		{`new Intl.Locale("xx").toString()`, "xx"},
		{`new Intl.Locale("xx",{variants:"1xyz"}).toString()`, "xx-1xyz"},
		{`Intl.getCanonicalLocales("xx").join("|")`, "xx"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
