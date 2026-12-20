package runtime

import "testing"

// A relative-time pattern without a {0} placeholder is the whole result, one literal part with no
// number in it (PartitionRelativeTimePattern's MakePartsList), as Arabic's singular and dual are.
// Every want is node 26.15's (CLDR 48, the pinned data).
func TestRTFPatternWithoutPlaceholder(t *testing.T) {
	const src = `JSON.stringify([new Intl.RelativeTimeFormat("ar").formatToParts(-1, "day"),
		new Intl.RelativeTimeFormat("ar").formatToParts(-2, "day"),
		new Intl.RelativeTimeFormat("ar", { numeric: "auto" }).formatToParts(-1, "day"),
		new Intl.RelativeTimeFormat("ar").format(-1, "day"), new Intl.RelativeTimeFormat("ar").format(2, "day"),
		new Intl.RelativeTimeFormat("ar-EG").formatToParts(-3, "day")])`
	const want = `[[{"type":"literal","value":"قبل يوم واحد"}],[{"type":"literal","value":"قبل يومين"}],` +
		`[{"type":"literal","value":"أمس"}],"قبل يوم واحد","خلال يومين",` +
		`[{"type":"literal","value":"قبل "},{"type":"integer","value":"٣","unit":"day"},{"type":"literal","value":" أيام"}]]`
	if got := evalStr(t, src); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A regional locale reads its own relative-time data, then its CLDR parent's: en-GB and en-IN
// inherit en-001's abbreviations, not en's. Every want is node 26.15's.
func TestRTFRegionalData(t *testing.T) {
	cases := []struct{ src, want string }{
		{`new Intl.RelativeTimeFormat("en-GB",{style:"short"}).format(-3,"quarter")`, "3 qtr ago"},
		{`new Intl.RelativeTimeFormat("en-IN",{style:"narrow"}).format(-5,"minute")`, "5 min ago"},
		{`new Intl.RelativeTimeFormat("en-GB",{style:"narrow",numeric:"auto"}).format(2,"day")`, "in 2 days"},
		{`new Intl.RelativeTimeFormat("en-AU",{style:"short"}).format(-3,"quarter")`, "3 qtrs ago"},
		{`new Intl.RelativeTimeFormat("en",{style:"narrow"}).format(-5,"minute")`, "5m ago"},
		{`new Intl.RelativeTimeFormat("fr-CA",{style:"short",numeric:"auto"}).format(1,"quarter")`, "trim. prochain"},
		{`new Intl.RelativeTimeFormat("pt-PT",{style:"narrow"}).format(-5,"minute")`, "-5 min"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
