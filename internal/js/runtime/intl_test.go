package runtime

import (
	"sort"
	"testing"
)

// Intl.supportedValuesOf requires each list be sorted (default %Array.prototype.sort% order = byte
// order for these ASCII identifiers) and duplicate-free. Guards against a typo in the literals.
func TestIntlSupportedValueListsSortedUnique(t *testing.T) {
	lists := map[string][]string{
		"calendar": intlCalendars, "collation": intlCollations,
		"numberingSystem": intlNumberingSystems, "unit": intlUnits,
		"currency": intlCurrencies, "timeZone": ianaTZPrimaryIdentifiers,
	}
	for key, l := range lists {
		if !sort.StringsAreSorted(l) {
			t.Errorf("%s list not sorted", key)
		}
		seen := map[string]bool{}
		for _, s := range l {
			if seen[s] {
				t.Errorf("%s list has duplicate %q", key, s)
			}
			seen[s] = true
		}
	}
	// Spec-mandated membership constraints the test262 core tests assert.
	if !contains(intlCalendars, "gregory") {
		t.Error("calendars must include gregory")
	}
	if contains(intlCollations, "standard") {
		t.Error("collations must not include standard")
	}
}
