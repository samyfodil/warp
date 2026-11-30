package runtime

import "testing"

// Collator has [[RelevantExtensionKeys]] = « "co", "kf", "kn" », and all three obey the ResolveLocale
// rule as "nu": the resolved locale carries a key only when it was actually APPLIED
// (en-u-kf-lower + {caseFirst:"upper"} → "en", not "en-u-kf-upper").
func TestCollatorResolvedLocaleReflectsOnlyAppliedKeys(t *testing.T) {
	cases := []struct{ src, want string }{
		// option differs from the extension → addition cleared
		{`new Intl.Collator("en-u-kf-lower", {caseFirst:"upper"}).resolvedOptions().locale`, "en"},
		{`new Intl.Collator("en-u-kf-lower", {caseFirst:"upper"}).resolvedOptions().caseFirst`, "upper"},
		{`new Intl.Collator("en-u-kn-false", {numeric:true}).resolvedOptions().locale`, "en"},
		{`String(new Intl.Collator("en-u-kn-false", {numeric:true}).resolvedOptions().numeric)`, "true"},
		// option equals the extension → the extension stays
		{`new Intl.Collator("en-u-kf-lower", {caseFirst:"lower"}).resolvedOptions().locale`, "en-u-kf-lower"},
		{`new Intl.Collator("en-u-kn-true", {numeric:true}).resolvedOptions().locale`, "en-u-kn"},
		// extension alone is honoured, including the explicit "false" values
		{`new Intl.Collator("en-u-kn").resolvedOptions().locale`, "en-u-kn"},
		{`new Intl.Collator("en-u-kn-false").resolvedOptions().locale`, "en-u-kn-false"},
		{`new Intl.Collator("en-u-kf-false").resolvedOptions().locale`, "en-u-kf-false"},
		{`new Intl.Collator("en-u-kn-false-kf-upper").resolvedOptions().locale`, "en-u-kf-upper-kn-false"},
		// a collation we have no tailoring for is dropped from BOTH the locale and the collation
		{`new Intl.Collator("en-u-co-phonebk").resolvedOptions().locale`, "en"},
		{`new Intl.Collator("en-u-co-phonebk").resolvedOptions().collation`, "default"},
		{`new Intl.Collator("de-u-co-phonebk").resolvedOptions().locale`, "de-u-co-phonebk"},
		{`new Intl.Collator("de-u-co-phonebk", {collation:"pinyin"}).resolvedOptions().collation`, "phonebk"},
		{`new Intl.Collator("de-u-co-phonebk", {collation:"phonebk"}).resolvedOptions().locale`, "de-u-co-phonebk"},
		// usage "search" selects no collation at all
		{`new Intl.Collator("de-u-co-phonebk", {usage:"search"}).resolvedOptions().locale`, "de"},
		{`new Intl.Collator("de-u-co-phonebk", {usage:"search"}).resolvedOptions().collation`, "default"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
