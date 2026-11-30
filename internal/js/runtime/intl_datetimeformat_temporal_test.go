package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// ECMA-402 HandleDateTimeValue: an Intl.DateTimeFormat argument that is a Temporal object is dispatched
// to its own HandleDateTimeTemporal* operation instead of being coerced with ToNumber. Two of those
// operations' checks are observable here:
//
//   - the CALENDAR check — an object whose calendar is neither "iso8601" nor the formatter's own is a
//     RangeError; and
//   - PartitionDateTimeRangePattern step 3 — formatRange endpoints that select different [[Format]]
//     slots are a TypeError.
//
// Both checks must fail for the right reason: a TypeError out of `valueOf` or a RangeError at
// construction would pass the type-mismatch and different-calendar assertions vacuously.
func TestDateTimeFormatHandlesTemporalValues(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// A japanese-calendar object against a gregory formatter is a RangeError, not the valueOf TypeError.
		{"a mismatched calendar is a RangeError, not a TypeError", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			var a = Temporal.PlainDateTime.from("1976-11-18T14:23:30");
			var b = Temporal.PlainDateTime.from("2020-02-20T15:44:56").withCalendar("japanese");
			try { dtf.formatRange(a, b); return -1 } catch (e) { return e instanceof RangeError ? 1 : 0 } })()`,
			value.Number(1)},
		{"…for PlainDate too", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			var a = Temporal.PlainDate.from("1976-11-18");
			var b = Temporal.PlainDate.from("2020-02-20").withCalendar("japanese");
			try { dtf.formatRange(a, b); return -1 } catch (e) { return e instanceof RangeError ? 1 : 0 } })()`,
			value.Number(1)},
		{"…and from formatRangeToParts", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			var a = Temporal.PlainDate.from("1976-11-18");
			var b = Temporal.PlainDate.from("2020-02-20").withCalendar("japanese");
			try { dtf.formatRangeToParts(a, b); return -1 } catch (e) { return e instanceof RangeError ? 1 : 0 } })()`,
			value.Number(1)},
		{"…and from plain format", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			try { dtf.format(Temporal.PlainDate.from("2020-02-20").withCalendar("japanese")); return -1 }
			catch (e) { return e instanceof RangeError ? 1 : 0 } })()`, value.Number(1)},

		// The formatter's OWN calendar is of course accepted — the check is a mismatch test, not a
		// blanket "non-ISO is refused".
		{"the formatter's own calendar is accepted", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US", {calendar: "japanese"});
			return typeof dtf.format(Temporal.PlainDate.from("2020-02-20").withCalendar("japanese")) === "string" ? 1 : 0 })()`,
			value.Number(1)},
		// The iso8601 escape covers PlainDate and PlainDateTime ONLY: PlainYearMonth and PlainMonthDay
		// take the STRICT check (HandleDateTimeTemporalYearMonth/MonthDay step 1), so even an ISO one is
		// a RangeError against a gregory formatter. SameTemporalType throws its TypeError before either
		// calendar is examined (PartitionDateTimeRangePattern).
		{"an iso8601 date/datetime is accepted by a gregory formatter", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			var ok = 0;
			[new Temporal.PlainDate(2000,5,2), new Temporal.PlainDateTime(2000,5,2)].forEach(function(v){
				if (typeof dtf.format(v) === "string") ok++ });
			return ok })()`, value.Number(2)},
		{"an iso8601 year-month/month-day is a RangeError against a gregory formatter", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			var ok = 0;
			[new Temporal.PlainYearMonth(2019,6), new Temporal.PlainMonthDay(5,2)].forEach(function(v){
				try { dtf.format(v) } catch (e) { if (e instanceof RangeError) ok++ } });
			return ok })()`, value.Number(2)},

		// PartitionDateTimeRangePattern step 3. Each type selects its own [[Format]] slot, so a legacy
		// Date and an Instant disagree even though both denote an instant in time.
		{"formatRange refuses two different Temporal types", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			try { dtf.formatRange(new Temporal.PlainDate(2000,5,2), new Temporal.PlainDateTime(2000,5,2)); return -1 }
			catch (e) { return e instanceof TypeError ? 1 : 0 } })()`, value.Number(1)},
		{"…and a legacy Date paired with an Instant", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			try { dtf.formatRange(new Date(1580527800000), new Temporal.Instant(0n)); return -1 }
			catch (e) { return e instanceof TypeError ? 1 : 0 } })()`, value.Number(1)},
		{"…while two of the same type are accepted", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			return typeof dtf.formatRange(new Temporal.PlainDate(2000,5,2), new Temporal.PlainDate(2001,6,3)) === "string" ? 1 : 0 })()`,
			value.Number(1)},

		// HandleDateTimeValue step 1.g — a ZonedDateTime carries its own zone, which would silently
		// contradict the formatter's, so it is refused outright rather than reconciled.
		{"a ZonedDateTime is refused", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			try { dtf.format(new Temporal.ZonedDateTime(0n, "UTC")); return -1 }
			catch (e) { return e instanceof TypeError ? 1 : 0 } })()`, value.Number(1)},

		// [[IsPlain]]. A plain Temporal object's fields are read AS IF UTC (GetUTCEpochNanoseconds), so
		// the formatter's zone has no effect on it.
		{"a plain value ignores the formatter's zone", `(function(){
			var pdt = new Temporal.PlainDateTime(2011, 12, 30, 12, 0, 0);
			var apia = new Intl.DateTimeFormat("en-US", {day: "numeric", hour: "numeric", timeZone: "Pacific/Apia"});
			var la   = new Intl.DateTimeFormat("en-US", {day: "numeric", hour: "numeric", timeZone: "America/Los_Angeles"});
			return apia.format(pdt) === la.format(pdt) ? 1 : 0 })()`, value.Number(1)},
		{"a PlainDate does not shift day across a zone", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US", {day: "numeric", timeZone: "America/Los_Angeles"});
			return dtf.format(new Temporal.PlainDate(2024, 9, 20)) === "20" ? 1 : 0 })()`, value.Number(1)},
		// …while an Instant IS a real instant, so its rendering follows the zone.
		{"an Instant still follows the formatter's zone", `(function(){
			var i = new Temporal.Instant(0n);
			var utc = new Intl.DateTimeFormat("en-US", {hour: "numeric", timeZone: "UTC"});
			var la  = new Intl.DateTimeFormat("en-US", {hour: "numeric", timeZone: "America/Los_Angeles"});
			return utc.format(i) !== la.format(i) ? 1 : 0 })()`, value.Number(1)},
		// There is no TimeClip on this path, so the extreme plain values must still format.
		{"the minimum and maximum plain values still format", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US", {calendar: "iso8601", timeZone: "America/Vancouver"});
			var n = 0;
			if (typeof dtf.format(new Temporal.PlainDate(-271821, 4, 19)) === "string") n++;
			if (typeof dtf.format(new Temporal.PlainDate(275760, 9, 13)) === "string") n++;
			if (typeof dtf.format(new Temporal.PlainDateTime(275760, 9, 13, 23, 59, 59)) === "string") n++;
			if (typeof dtf.format(new Temporal.PlainYearMonth(-271821, 4)) === "string") n++;
			return n })()`, value.Number(4)},

		// A non-Temporal argument is untouched: still ToNumber + TimeClip.
		{"a number argument still formats", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US", {year: "numeric", timeZone: "UTC"});
			return dtf.format(0) === "1970" ? 1 : 0 })()`, value.Number(1)},
		{"a non-finite argument is still a RangeError", `(function(){
			var dtf = new Intl.DateTimeFormat("en-US");
			try { dtf.format(Infinity); return -1 } catch (e) { return e instanceof RangeError ? 1 : 0 } })()`,
			value.Number(1)},
	}
	runTierCases(t, cases)
}
