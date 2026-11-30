package runtime

import "testing"

// canonicalizeUnicodeLocale is the heart of Intl.Locale — exercise the canonicalization rules the
// test262 vectors pin down (case, variant sort, -u- keyword dedup/sort/value-normalization).
func TestCanonicalizeUnicodeLocale(t *testing.T) {
	ok := map[string]string{
		"DE-de":                       "de-DE",
		"cmn-hans-cn":                 "cmn-Hans-CN", // no CLDR alias yet: cmn stays cmn (structure preserved)
		"en-ca-newfound":              "en-CA-newfound",
		"da-u-ca-gregory-ca-buddhist": "da-u-ca-gregory",         // duplicate keyword → first wins
		"zh-u-nu-hans-ca-chinese":     "zh-u-ca-chinese-nu-hans", // keywords sorted by key
		"de-u-nu-latn-cu-eur":         "de-u-cu-eur-nu-latn",
		"pt-u-attr2-attr1-ca-gregory": "pt-u-attr1-attr2-ca-gregory", // attributes sorted
		"de-gregory-u-ca-gregory":     "de-gregory-u-ca-gregory",     // variant preserved (x/text drops it)
		"en-US-u-kn":                  "en-US-u-kn",
	}
	for in, want := range ok {
		l, valid := canonicalizeUnicodeLocale(in)
		if !valid {
			t.Errorf("%q: unexpectedly invalid", in)
			continue
		}
		if got := l.compose(); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "a", "en-", "-en", "en--US", "de-u"} {
		if _, valid := canonicalizeUnicodeLocale(bad); valid {
			t.Errorf("%q: expected structurally invalid", bad)
		}
	}
}
