package runtime

import "testing"

// ECMA-402 LookupSupportedLocales keeps a requested locale only when BestAvailableLocale finds data
// for it, and LookupMatcher must agree: supportedLocalesOf and resolvedOptions classify a tag alike.
func TestIntlSupportedLocalesOfNeedsData(t *testing.T) {
	cases := []struct{ src, want string }{
		{`Intl.NumberFormat.supportedLocalesOf(["en-US","zxx"]).join("|")`, "en-US"},
		{`Intl.Collator.supportedLocalesOf(["de-DE","zxx"]).join("|")`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		// A locale with no data falls through to the default, in BOTH directions.
		{`new Intl.NumberFormat("zxx").resolvedOptions().locale`, "en-US"},
		{`new Intl.Collator("zxx").resolvedOptions().locale`, "en-US"},
		// ... and a later requested locale that DOES have data wins over an earlier one that doesn't.
		{`new Intl.NumberFormat(["zxx","de-DE"]).resolvedOptions().locale`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["zxx","de-DE"]).join("|")`, "de-DE"},
		// Locales we do have data for are unaffected, extensions and all.
		{`new Intl.NumberFormat("de-DE").resolvedOptions().locale`, "de-DE"},
		{`Intl.NumberFormat.supportedLocalesOf(["en-US-u-nu-latn"]).join("|")`, "en-US-u-nu-latn"},
		// EVERY constructor's supportedLocalesOf goes through the one predicate.
		{`Intl.ListFormat.supportedLocalesOf(["en-US","zxx"]).join("|")`, "en-US"},
		{`Intl.PluralRules.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.DateTimeFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.RelativeTimeFormat.supportedLocalesOf(["zxx"]).length + ""`, "0"},
		{`Intl.DisplayNames.supportedLocalesOf(["zxx"]).length + ""`, "0"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
	if !intlAvailableLocale("en") || !intlAvailableLocale("de-DE") || !intlAvailableLocale("ja-Jpan-JP") {
		t.Error("common CLDR languages must be available")
	}
	if intlAvailableLocale("zxx") || intlAvailableLocale("zxx-US") {
		t.Error("zxx has no CLDR data and must not be available")
	}
}
