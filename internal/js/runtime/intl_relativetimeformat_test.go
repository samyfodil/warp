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
