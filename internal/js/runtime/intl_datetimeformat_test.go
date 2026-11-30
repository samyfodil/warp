package runtime

import "testing"

// DateTimeFormat has [[RelevantExtensionKeys]] = « "ca", "hc", "nu" »: resolvedOptions().locale may
// carry only keys the formatter actually applied.
func TestDateTimeFormatExtensionResolution(t *testing.T) {
	cases := []struct{ src, want string }{
		// -u-hc- is honoured, and drives hour12.
		{`new Intl.DateTimeFormat("de-u-hc-h23", {hour:"numeric"}).resolvedOptions().hourCycle`, "h23"},
		{`String(new Intl.DateTimeFormat("de-u-hc-h11", {hour:"numeric"}).resolvedOptions().hour12)`, "true"},
		{`String(new Intl.DateTimeFormat("de-u-hc-h24", {hour:"numeric"}).resolvedOptions().hour12)`, "false"},
		// An hourCycle option that DIFFERS from the extension wins and drops it from the locale.
		{`new Intl.DateTimeFormat("en-u-hc-h23", {hour:"numeric", hourCycle:"h11"}).resolvedOptions().locale`, "en"},
		{`new Intl.DateTimeFormat("en-u-hc-h23", {hour:"numeric", hourCycle:"h11"}).resolvedOptions().hourCycle`, "h11"},
		// An hourCycle option EQUAL to the extension leaves it in place.
		{`new Intl.DateTimeFormat("en-u-hc-h23", {hour:"numeric", hourCycle:"h23"}).resolvedOptions().locale`, "en-u-hc-h23"},
		// hour12 sets the hc option to null, which is itself a locale-data member: it overrides the
		// extension and drops it, then selects the locale's 12/24-hour cycle.
		{`new Intl.DateTimeFormat("en-u-hc-h11", {hour:"numeric", hour12:false}).resolvedOptions().locale`, "en"},
		{`new Intl.DateTimeFormat("en-u-hc-h11", {hour:"numeric", hour12:false}).resolvedOptions().hourCycle`, "h23"},
		{`new Intl.DateTimeFormat("en-u-hc-h11", {hour:"numeric"}).resolvedOptions().locale`, "en-u-hc-h11"},

		// -u-ca- is honoured when the calendar is available, and dropped when it is not.
		{`new Intl.DateTimeFormat("en-u-ca-iso8601", {calendar:"invalid"}).resolvedOptions().locale`, "en-u-ca-iso8601"},
		{`new Intl.DateTimeFormat("en-u-ca-iso8601", {calendar:"invalid"}).resolvedOptions().calendar`, "iso8601"},
		{`new Intl.DateTimeFormat("en-u-ca-invalid", {calendar:"invalid2"}).resolvedOptions().locale`, "en"},
		{`new Intl.DateTimeFormat("en-u-ca-invalid", {calendar:"invalid2"}).resolvedOptions().calendar`, "gregory"},
		{`new Intl.DateTimeFormat("en-u-ca-gregory", {calendar:"iso8601"}).resolvedOptions().locale`, "en"},
		// The deprecated calendar types are accepted but replaced by an available calendar.
		{`new Intl.DateTimeFormat("en", {calendar:"islamic"}).resolvedOptions().calendar`, "islamic-civil"},
		{`new Intl.DateTimeFormat("en-u-ca-islamic-rgsa").resolvedOptions().calendar`, "islamic-civil"},
		// …and so must not be listed as available.
		{`String(Intl.supportedValuesOf("calendar").includes("islamic"))`, "false"},
		{`String(Intl.supportedValuesOf("calendar").includes("islamic-civil"))`, "true"},

		// -u-nu- reaches the rendered digits.
		{`new Intl.DateTimeFormat("en-u-nu-thai", {year:"numeric", timeZone:"UTC"}).format(0)`, "๑๙๗๐"},
		{`new Intl.DateTimeFormat("en-u-nu-invalid").resolvedOptions().numberingSystem`, "latn"},
		{`new Intl.DateTimeFormat("en-u-nu-invalid").resolvedOptions().locale`, "en"},
	}
	for _, c := range cases {
		if got := evalString(t, c.src); got != c.want {
			t.Errorf("%s = %q, want %q", c.src, got, c.want)
		}
	}
}
