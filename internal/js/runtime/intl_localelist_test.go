package runtime

import "testing"

// CanonicalizeLocaleList processes each element completely — including its ToString — before probing
// the next index, so an element's own toString can install a later index and step 7.b's HasProperty
// must see it. Collecting all the elements first and coercing them afterwards is observably different.
func TestCanonicalizeLocaleListCoercesInIndexOrder(t *testing.T) {
	got := evalString(t, `
		var locales = {
			'0': { toString: function() { locales[1] = 'pt-BR'; return 'en-US'; } },
			length: 2
		};
		Intl.getCanonicalLocales(locales).join("|")`)
	if want := "en-US|pt-BR"; got != want {
		t.Errorf("getCanonicalLocales = %q, want %q", got, want)
	}
}
