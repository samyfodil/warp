package runtime

import "testing"

// Intl.supportedValuesOf("collation") is AvailableCollations(): it must list exactly the collation
// types Intl.Collator honours.
func TestSupportedCollationsRoundTrip(t *testing.T) {
	got := evalString(t, `
		var locales = ["en", "ar", "de", "es", "hi", "ko", "ln", "si", "sv", "zh"];
		var cos = Intl.supportedValuesOf("collation");
		function resolves(co) {
			for (var i = 0; i < locales.length; i++) {
				if (new Intl.Collator(locales[i], {collation: co}).resolvedOptions().collation === co) return true;
			}
			return false;
		}
		var bad = [];
		for (var i = 0; i < cos.length; i++) if (!resolves(cos[i])) bad.push("unhonoured:" + cos[i]);
		// …and nothing outside the list may resolve either.
		["big5han","compat","dict","direct","ducet","emoji","eor","gb2312","reformed","searchjl","trad","unihan","zhuyin"]
			.forEach(function (co) { if (resolves(co) && !cos.includes(co)) bad.push("missing:" + co); });
		if (cos.includes("standard") || cos.includes("search")) bad.push("standard/search must not be listed");
		bad.join(",")`)
	if got != "" {
		t.Errorf("supportedValuesOf(\"collation\") inconsistent with Intl.Collator: %s", got)
	}
}
