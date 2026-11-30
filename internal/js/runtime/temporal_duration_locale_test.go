package runtime

import "testing"

// TestDurationToLocaleStringUsesDurationFormat pins that Temporal.Duration.prototype.toLocaleString is
// the ECMA-402 wrapper over Intl.DurationFormat rather than an alias for toString: it must honour the
// locales and options arguments, and it must throw whatever Intl.DurationFormat throws for them.
func TestDurationToLocaleStringUsesDurationFormat(t *testing.T) {
	runR4(t, []r4Case{
		{"matches Intl.DurationFormat with no arguments",
			`var d = Temporal.Duration.from({years:1,months:2,weeks:3,days:4,hours:5,minutes:6,seconds:7});
			 String(d.toLocaleString() === new Intl.DurationFormat().format(d));`,
			"true"},
		{"honours the locale argument",
			`var d = Temporal.Duration.from({years:1,months:2});
			 String(d.toLocaleString("de") === new Intl.DurationFormat("de").format(d));`,
			"true"},
		{"honours the options argument",
			`var d = Temporal.Duration.from({years:1,months:2});
			 String(d.toLocaleString("en", {style:"long"}) === new Intl.DurationFormat("en", {style:"long"}).format(d));`,
			"true"},
		{"is not the ISO-8601 spelling",
			`var d = Temporal.Duration.from({years:1}); String(d.toLocaleString("en") === d.toString());`,
			"false"},
		{"rejects a bad option exactly as the formatter does",
			`Temporal.Duration.from({years:1}).toLocaleString("en", {style:"bogus"});`,
			"throws:RangeError"},
	})
}
