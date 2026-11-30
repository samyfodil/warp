package runtime

import "testing"

// The group/decimal separators, the nan/infinity strings, the percent affixes and the grouping SIZES
// are locale data, not constants. golang.org/x/text carries the CLDR
// tables (it is what message.Printer formats from) even though it does not export the symbol table.
func TestNumberFormatLocaleSymbols(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.NumberFormat("de-DE").format(1234567.891)`, "1.234.567,891"},
		{`new Intl.NumberFormat("de-DE").format(-0.5)`, "-0,5"},
		{`new Intl.NumberFormat("fr-FR").format(1234567)`, "1 234 567"},
		// The Indic lakh grouping is 3 digits then 2s, not 3s all the way up.
		{`new Intl.NumberFormat("en-IN").format(100000)`, "1,00,000"},
		{`new Intl.NumberFormat("en-IN").format(1234567890)`, "1,23,45,67,890"},
		{`new Intl.NumberFormat("en-US").format(100000)`, "100,000"},
		// nan / infinity are locale strings too.
		{`new Intl.NumberFormat("zh-TW").format(NaN)`, "非數值"},
		{`new Intl.NumberFormat("en-US").format(NaN)`, "NaN"},
		{`new Intl.NumberFormat("de-DE").format(-Infinity)`, "-∞"},
		// The percent pattern carries its own affix (de puts a non-breaking space before the sign).
		{`new Intl.NumberFormat("de-DE", {style:"percent"}).format(0.25)`, "25 %"},
		{`new Intl.NumberFormat("en-US", {style:"percent"}).format(0.25)`, "25%"},
		// A -u-nu- extension must not disturb the symbol lookup: the digits are substituted after.
		{`new Intl.NumberFormat("de-DE-u-nu-thai").format(1234.5)`, "๑.๒๓๔,๕"},

		// useGrouping: "min2" groups only when the most significant group holds ≥2 digits.
		{`new Intl.NumberFormat("en-US", {useGrouping:"min2"}).format(1000)`, "1000"},
		{`new Intl.NumberFormat("en-US", {useGrouping:"min2"}).format(10000)`, "10,000"},
		{`new Intl.NumberFormat("en-IN", {useGrouping:"min2"}).format(1000)`, "1000"},
		{`new Intl.NumberFormat("en-IN", {useGrouping:"min2"}).format(100000)`, "1,00,000"},
		{`new Intl.NumberFormat("en-US", {useGrouping:"always"}).format(1000)`, "1,000"},
		{`new Intl.NumberFormat("en-US", {useGrouping:false}).format(100000)`, "100000"},
		// formatToParts sees the same separators.
		{`JSON.stringify(new Intl.NumberFormat("de-DE").formatToParts(1234.5))`,
			`[{"type":"integer","value":"1"},{"type":"group","value":"."},{"type":"integer","value":"234"},{"type":"decimal","value":","},{"type":"fraction","value":"5"}]`},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
