package runtime

import "testing"

// A numbering system is only supported if we can render its digits: ECMA-402 Table 4 lists the
// numbering systems with simple digit mappings, and PartitionNotationSubPattern substitutes those
// digits for the ASCII ones. Accepting any well-formed -u-nu- type would make resolvedOptions
// promise digits format() never produced.
func TestNumberFormatNumberingSystemDigits(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.NumberFormat("en", {numberingSystem:"arab"}).format(405)`, "٤٠٥"},
		// Only the DIGITS are substituted; the group/decimal separators are pattern text.
		{`new Intl.NumberFormat("en", {numberingSystem:"thai"}).format(9876543210)`, "๙,๘๗๖,๕๔๓,๒๑๐"},
		{`new Intl.NumberFormat("en", {numberingSystem:"hanidec"}).format(2024)`, "二,〇二四"},
		{`new Intl.NumberFormat("en-u-nu-deva").format(505)`, "५०५"},
		// Non-BMP digits (adlm is U+1E950…) must survive the substitution as whole code points.
		{`new Intl.NumberFormat("en", {numberingSystem:"adlm"}).format(90)`, "𞥙𞥐"},
		// The exponent digits are localized too (ICU/CLDR: the whole numeric run uses the system).
		{`new Intl.NumberFormat("en", {numberingSystem:"thai", notation:"scientific"}).format(12000)`, "๑.๒E๔"},
		// An unsupported (algorithmic) numbering system is dropped, not echoed: the default applies.
		{`new Intl.NumberFormat("en", {numberingSystem:"roman"}).resolvedOptions().numberingSystem`, "latn"},
		{`new Intl.NumberFormat("en-u-nu-invalid").resolvedOptions().numberingSystem`, "latn"},
		{`new Intl.NumberFormat("en", {numberingSystem:"roman"}).format(12)`, "12"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// ResolveLocale (ECMA-402 9.2.7) rebuilds the resolved locale from the extension keys it ACTUALLY
// applied: an unsupported -u- value is dropped, and an options value that overrides the extension
// clears the extension's contribution — while an options value that agrees with it leaves it in place.
func TestResolveLocaleReflectsOnlyAppliedKeys(t *testing.T) {
	cases := []struct{ src, want string }{
		// extension supported, option unsupported → extension wins and stays in the locale
		{`new Intl.NumberFormat("en-u-nu-arab", {numberingSystem:"invalid"}).resolvedOptions().locale`, "en-u-nu-arab"},
		{`new Intl.NumberFormat("en-u-nu-arab", {numberingSystem:"invalid"}).resolvedOptions().numberingSystem`, "arab"},
		// neither supported → default, and the locale carries nothing
		{`new Intl.NumberFormat("en-u-nu-invalid", {numberingSystem:"invalid2"}).resolvedOptions().locale`, "en"},
		{`new Intl.NumberFormat("en-u-nu-invalid", {numberingSystem:"invalid2"}).resolvedOptions().numberingSystem`, "latn"},
		// option overrides a DIFFERENT supported extension → extension addition dropped
		{`new Intl.NumberFormat("en-u-nu-latn", {numberingSystem:"arab"}).resolvedOptions().locale`, "en"},
		{`new Intl.NumberFormat("en-u-nu-latn", {numberingSystem:"arab"}).resolvedOptions().numberingSystem`, "arab"},
		// option EQUALS the extension → the extension stays
		{`new Intl.NumberFormat("en-u-nu-arab", {numberingSystem:"arab"}).resolvedOptions().locale`, "en-u-nu-arab"},
		// a service with no relevant extension keys reflects none of them
		{`new Intl.PluralRules("en-u-nu-arab").resolvedOptions().locale`, "en"},
		{`new Intl.ListFormat("en-u-nu-arab").resolvedOptions().locale`, "en"},
		// RelativeTimeFormat has « "nu" » and formats through it
		{`new Intl.RelativeTimeFormat("en-u-nu-arab").resolvedOptions().locale`, "en-u-nu-arab"},
		{`new Intl.RelativeTimeFormat("en", {numberingSystem:"thai"}).format(120, "second")`, "in ๑๒๐ seconds"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}

// Intl.supportedValuesOf("numberingSystem") is AvailableNumberingSystems(): it must list exactly what
// the constructors honour, so every entry has to round-trip through resolvedOptions.
func TestSupportedNumberingSystemsRoundTrip(t *testing.T) {
	got := evalString(t, `
		var ns = Intl.supportedValuesOf("numberingSystem");
		var bad = [];
		for (var i = 0; i < ns.length; i++) {
			if (new Intl.NumberFormat("en", {numberingSystem: ns[i]}).resolvedOptions().numberingSystem !== ns[i]) bad.push(ns[i]);
			if (new Intl.RelativeTimeFormat("en", {numberingSystem: ns[i]}).resolvedOptions().numberingSystem !== ns[i]) bad.push("rtf:" + ns[i]);
		}
		(ns.includes("latn") && ns.includes("hanidec") && ns.length > 50 ? "" : "list too small: " + ns.length) + bad.join(",")`)
	if got != "" {
		t.Errorf("supportedValuesOf(\"numberingSystem\") inconsistent with the constructors: %s", got)
	}
}
