package runtime

import "testing"

// The number symbols are each numbering system's in the pinned CLDR: a locale's own, its parent's,
// root's (the arab and arabext symbols any locale formatting -u-nu-arab takes), then latn's. Every
// want is node 26.15's (CLDR 48). ICU reports a symbol's bidi marks and spaces as literals, and the
// minus sign "؜-" as a literal mark and a minusSign "-".
func TestNumberSymbolsCLDR(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.NumberFormat("ar").format(-1234.5)`, "\u200e-1,234.5"},
		{`new Intl.NumberFormat("ar-EG").format(-1234.5)`, "\u061c-\u0661\u066c\u0662\u0663\u0664\u066b\u0665"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG").formatToParts(-1234.5))`, "[{\"type\":\"literal\",\"value\":\"\u061c\"},{\"type\":\"minusSign\",\"value\":\"-\"},{\"type\":\"integer\",\"value\":\"\u0661\"},{\"type\":\"group\",\"value\":\"\u066c\"},{\"type\":\"integer\",\"value\":\"\u0662\u0663\u0664\"},{\"type\":\"decimal\",\"value\":\"\u066b\"},{\"type\":\"fraction\",\"value\":\"\u0665\"}]"},
		{`new Intl.NumberFormat("fa").format(-1234.5)`, "\u200e\u2212\u06f1\u066c\u06f2\u06f3\u06f4\u066b\u06f5"},
		{`new Intl.NumberFormat("de-AT").format(-1234567.5)`, "-1\u00a0234\u00a0567,5"},
		{`new Intl.NumberFormat("de-CH").format(-1234567.5)`, "-1'234'567.5"},
		{`new Intl.NumberFormat("sv").format(-1234567.5)`, "\u22121\u00a0234\u00a0567,5"},
		{`new Intl.NumberFormat("fr").format(1234567.5)`, "1\u202f234\u202f567,5"},
		{`new Intl.NumberFormat("en-u-nu-arab").format(-1234.5)`, "\u061c-\u0661\u066c\u0662\u0663\u0664\u066b\u0665"},
		{`new Intl.NumberFormat("de-u-nu-arab").format(-1234.5)`, "\u061c-\u0661\u066c\u0662\u0663\u0664\u066b\u0665"},
		{`new Intl.NumberFormat("en-u-nu-thai").format(-1234.5)`, "-\u0e51,\u0e52\u0e53\u0e54.\u0e55"},
		{`new Intl.NumberFormat("fr-u-nu-arabext").format(-1234.5)`, "\u200e-\u200e\u06f1\u066c\u06f2\u06f3\u06f4\u066b\u06f5"},
		{`JSON.stringify(new Intl.NumberFormat("ar", {style: "percent"}).formatToParts(-0.25))`, "[{\"type\":\"literal\",\"value\":\"\u200e\"},{\"type\":\"minusSign\",\"value\":\"-\"},{\"type\":\"integer\",\"value\":\"25\"},{\"type\":\"literal\",\"value\":\"\u200e\"},{\"type\":\"percentSign\",\"value\":\"%\"},{\"type\":\"literal\",\"value\":\"\u200e\"}]"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG", {style: "percent", signDisplay: "always"}).formatToParts(0.25))`, "[{\"type\":\"literal\",\"value\":\"\u061c\"},{\"type\":\"plusSign\",\"value\":\"+\"},{\"type\":\"integer\",\"value\":\"\u0662\u0665\"},{\"type\":\"percentSign\",\"value\":\"\u066a\"},{\"type\":\"literal\",\"value\":\"\u061c\"}]"},
		{`new Intl.NumberFormat("tr", {style: "percent"}).format(0.25)`, "%25"},
		{`new Intl.NumberFormat("de", {style: "percent"}).format(0.25)`, "25\u00a0%"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG", {notation: "scientific"}).formatToParts(1e-21))`, "[{\"type\":\"integer\",\"value\":\"\u0661\"},{\"type\":\"exponentSeparator\",\"value\":\"\u0623\u0633\"},{\"type\":\"literal\",\"value\":\"\u061c\"},{\"type\":\"exponentMinusSign\",\"value\":\"-\"},{\"type\":\"exponentInteger\",\"value\":\"\u0662\u0661\"}]"},
		{`JSON.stringify(new Intl.NumberFormat("sv", {notation: "scientific"}).formatToParts(-1e-21))`, "[{\"type\":\"minusSign\",\"value\":\"\u2212\"},{\"type\":\"integer\",\"value\":\"1\"},{\"type\":\"exponentSeparator\",\"value\":\"\u00d710^\"},{\"type\":\"exponentMinusSign\",\"value\":\"\u2212\"},{\"type\":\"exponentInteger\",\"value\":\"21\"}]"},
		{`new Intl.NumberFormat("ar").format(NaN)`, "\u0644\u064a\u0633\u00a0\u0631\u0642\u0645\u064b\u0627"},
		{`new Intl.NumberFormat("ar-EG").format(-Infinity)`, "\u061c-\u221e"},
		{`new Intl.NumberFormat("ar", {signDisplay: "always"}).format(5)`, "\u200e+5"},
		{`new Intl.NumberFormat("en-IN").format(1234567.5)`, "12,34,567.5"},
		{`new Intl.NumberFormat("hi-u-nu-deva").format(1234567.5)`, "\u0967\u0968,\u0969\u096a,\u096b\u096c\u096d.\u096b"},
		{`new Intl.NumberFormat("bn").format(1234567.5)`, "\u09e7\u09e8,\u09e9\u09ea,\u09eb\u09ec\u09ed.\u09eb"},
		{`new Intl.NumberFormat("my").format(-1234567.5)`, "-\u1041,\u1042\u1043\u1044,\u1045\u1046\u1047.\u1045"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG", {style: "currency", currency: "EGP"}).formatToParts(-1234.5))`, "[{\"type\":\"literal\",\"value\":\"\u061c\"},{\"type\":\"minusSign\",\"value\":\"-\"},{\"type\":\"literal\",\"value\":\"\u200f\"},{\"type\":\"integer\",\"value\":\"\u0661\"},{\"type\":\"group\",\"value\":\"\u066c\"},{\"type\":\"integer\",\"value\":\"\u0662\u0663\u0664\"},{\"type\":\"decimal\",\"value\":\"\u066b\"},{\"type\":\"fraction\",\"value\":\"\u0665\u0660\"},{\"type\":\"literal\",\"value\":\"\u00a0\"},{\"type\":\"currency\",\"value\":\"\u062c.\u0645.\"},{\"type\":\"literal\",\"value\":\"\u200f\"}]"},
		{`new Intl.NumberFormat("ar-EG", {style: "currency", currency: "USD"}).format(1234.5)`, "\u200f\u0661\u066c\u0662\u0663\u0664\u066b\u0665\u0660\u00a0US$"},
		{`JSON.stringify(new Intl.NumberFormat("ar", {style: "currency", currency: "USD"}).formatToParts(-1234.5))`, "[{\"type\":\"literal\",\"value\":\"\u200f\u200e\"},{\"type\":\"minusSign\",\"value\":\"-\"},{\"type\":\"integer\",\"value\":\"1\"},{\"type\":\"group\",\"value\":\",\"},{\"type\":\"integer\",\"value\":\"234\"},{\"type\":\"decimal\",\"value\":\".\"},{\"type\":\"fraction\",\"value\":\"50\"},{\"type\":\"literal\",\"value\":\"\u00a0\"},{\"type\":\"currency\",\"value\":\"US$\"}]"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG", {style: "unit", unit: "kilometer-per-hour"}).formatToParts(-12))`, "[{\"type\":\"literal\",\"value\":\"\u061c\"},{\"type\":\"minusSign\",\"value\":\"-\"},{\"type\":\"integer\",\"value\":\"\u0661\u0662\"},{\"type\":\"literal\",\"value\":\" \"},{\"type\":\"unit\",\"value\":\"\u0643\u0645/\u0633\"}]"},
		{`JSON.stringify(new Intl.NumberFormat("ar-EG").formatRangeToParts(-3, 5))`, "[{\"type\":\"literal\",\"value\":\"\u061c\",\"source\":\"startRange\"},{\"type\":\"minusSign\",\"value\":\"-\",\"source\":\"startRange\"},{\"type\":\"integer\",\"value\":\"\u0663\",\"source\":\"startRange\"},{\"type\":\"literal\",\"value\":\" \u2013 \",\"source\":\"shared\"},{\"type\":\"integer\",\"value\":\"\u0665\",\"source\":\"endRange\"}]"},
		{`new Intl.NumberFormat("ar-EG", {notation: "compact"}).format(-12345)`, "\u061c-\u0661\u0662\u00a0\u0623\u0644\u0641"},
		{`new Intl.NumberFormat("fa", {style: "percent"}).format(-0.25)`, "\u200e\u2212\u06f2\u06f5\u066a"},
		{`(1234.5).toLocaleString("ar-SA")`, "\u0661\u066c\u0662\u0663\u0664\u066b\u0665"},
		{`(1234.5).toLocaleString("de-CH", {style: "currency", currency: "CHF"})`, "CHF\u00a01'234.50"},
		{`new Intl.NumberFormat("es", {useGrouping: "always"}).format(1234)`, "1.234"},
		{`new Intl.NumberFormat("ar-EG", {maximumFractionDigits: 0, useGrouping: false}).format(-1234.5)`, "\u061c-\u0661\u0662\u0663\u0665"},
		{`new Intl.RelativeTimeFormat("ar-EG").format(-1234, "day")`, "\u0642\u0628\u0644 \u0661\u066c\u0662\u0663\u0664 \u064a\u0648\u0645\u064b\u0627"},
		{`new Intl.RelativeTimeFormat("fa").format(-3, "day")`, "\u06f3 \u0631\u0648\u0632 \u067e\u06cc\u0634"},
		{`new Intl.DurationFormat("ar-EG").format({hours: 1, minutes: 2})`, "\u0661 \u0633 \u0648\u0662 \u062f"},
		{`new Intl.DurationFormat("fa", {style: "digital"}).format({hours: 1, minutes: 2, seconds: 3})`, "\u06f1:\u06f0\u06f2:\u06f0\u06f3"},
		// A pattern or symbol the numbering system has none of its own for is the locale's latn one: root
		// has arab's percent and currency patterns but not its decimal one (en-IN keeps lakh grouping).
		{`new Intl.NumberFormat("de-u-nu-arab", {style: "percent"}).format(0.25)`, "\u0662\u0665\u066a\u061c"},
		{`new Intl.NumberFormat("de-u-nu-arabext", {style: "percent"}).format(0.25)`, "\u06f2\u06f5\u00a0\u066a"},
		{`new Intl.NumberFormat("de-u-nu-thai", {style: "percent"}).format(0.25)`, "\u0e52\u0e55\u00a0%"},
		{`new Intl.NumberFormat("tr-u-nu-thai", {style: "percent"}).format(0.25)`, "%\u0e52\u0e55"},
		{`new Intl.NumberFormat("en-IN-u-nu-arab").format(-1234567.5)`, "\u061c-\u0661\u0662\u066c\u0663\u0664\u066c\u0665\u0666\u0667\u066b\u0665"},
		{`new Intl.NumberFormat("en-IN-u-nu-thai").format(-1234567.5)`, "-\u0e51\u0e52,\u0e53\u0e54,\u0e55\u0e56\u0e57.\u0e55"},
		{`new Intl.NumberFormat("de-u-nu-arab", {style: "currency", currency: "EUR"}).format(-1234567.5)`, "\u061c-\u0661\u066c\u0662\u0663\u0664\u066c\u0665\u0666\u0667\u066b\u0665\u0660\u00a0\u20ac"},
		{`new Intl.NumberFormat("de-u-nu-thai", {style: "currency", currency: "EUR"}).format(-1234567.5)`, "-\u0e51.\u0e52\u0e53\u0e54.\u0e55\u0e56\u0e57,\u0e55\u0e50\u00a0\u20ac"},
		{`new Intl.NumberFormat("en-u-nu-arab", {notation: "compact"}).format(-1234567.5)`, "\u061c-\u0661\u066b\u0662M"},
		{`new Intl.NumberFormat("ar-u-nu-arab", {style: "currency", currency: "USD"}).format(-1)`, "\u061c-\u200f\u0661\u066b\u0660\u0660\u00a0US$"},
		{`new Intl.NumberFormat("ar-u-nu-latn", {style: "currency", currency: "USD"}).format(-1234567.5)`, "\u200f\u200e-1,234,567.50\u00a0US$"},
		{`new Intl.NumberFormat("ar-EG-u-nu-latn", {style: "percent"}).format(0.25)`, "25\u200e%\u200e"},
		{`new Intl.NumberFormat("ar-EG", {style: "currency", currency: "EGP", currencySign: "accounting"}).format(-1234.5)`, "\u061c-\u200f\u0661\u066c\u0662\u0663\u0664\u066b\u0665\u0660\u00a0\u062c.\u0645.\u200f"},
		{`new Intl.NumberFormat("lo", {notation: "compact"}).format(12345)`, "12\u00a0\u0e9e\u0eb1\u0e99"},
		{`new Intl.NumberFormat("lo-u-nu-laoo", {notation: "compact"}).format(12345)`, "\u0ed1\u0ed2\u0e9e\u0eb1\u0e99"},
		{`new Intl.NumberFormat("fa", {style: "currency", currency: "IRR"}).format(-1234.5)`, "\u200e\u2212\u200e\u0631\u06cc\u0627\u0644\u00a0\u06f1\u066c\u06f2\u06f3\u06f5"},
		{`new Intl.NumberFormat("gu-u-nu-gujr", {style: "percent"}).format(0.25)`, "\u0ae8\u0aeb%"},
		{`new Intl.NumberFormat("gu-u-nu-gujr", {style: "currency", currency: "INR"}).format(1234567.5)`, "\u20b9\u0ae7,\u0ae8\u0ae9\u0aea,\u0aeb\u0aec\u0aed.\u0aeb\u0ae6"},
		{`new Intl.NumberFormat("ta-u-nu-tamldec", {style: "currency", currency: "INR"}).format(1234567.5)`, "\u20b9\u0be7,\u0be8\u0be9\u0bea,\u0beb\u0bec\u0bed.\u0beb\u0be6"},
		{`new Intl.NumberFormat("te-u-nu-telu").format(1234567.5)`, "\u0c67,\u0c68\u0c69\u0c6a,\u0c6b\u0c6c\u0c6d.\u0c6b"},
		{`new Intl.NumberFormat("bn", {style: "percent"}).format(0.25)`, "\u09e8\u09eb%"},
		{`new Intl.NumberFormat("ne", {style: "percent"}).format(0.25)`, "\u0968\u096b%"},
		{`new Intl.NumberFormat("en-IN", {style: "currency", currency: "INR"}).format(1234567.5)`, "\u20b912,34,567.50"},
		{`new Intl.NumberFormat("ur").format(-1234.5)`, "\u200e-1,234.5"},
		{`new Intl.NumberFormat("ur-IN").format(-1234.5)`, "\u200e-\u200e\u06f1\u066c\u06f2\u06f3\u06f4\u066b\u06f5"},
		{`new Intl.NumberFormat("km-u-nu-khmr").format(-1234.5)`, "-\u17e1.\u17e2\u17e3\u17e4,\u17e5"},
	}
	for _, c := range cases {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s\n got  %+q\n want %+q", c.src, got, c.want)
		}
	}
}

// A formatToParts part is {type, value} (and a range part's source after), in that order, for every
// part: the order of the keys is observable.
func TestIntlPartKeyOrder(t *testing.T) {
	const src = `(() => { const keys = new Set(); for (let i = 0; i < 32; i++) {
		for (const p of new Intl.NumberFormat("en").formatRangeToParts(1, 2)) keys.add(Object.keys(p).join());
		for (const p of new Intl.RelativeTimeFormat("en", {numeric: "auto"}).formatToParts(-1, "day")) keys.add(Object.keys(p).join());
		for (const p of new Intl.RelativeTimeFormat("en").formatToParts(-2, "day")) keys.add(Object.keys(p).join());
	} return [...keys].sort().join("|") })()`
	if got, want := evalStr(t, src), "type,value|type,value,source|type,value,unit"; got != want {
		t.Errorf("part keys = %q, want %q", got, want)
	}
}
