package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// eq builds a source expression comparing a JS expression to an expected string, so the assertion is a
// Number (heap strings are refs and are not comparable as value.Value).
func eq(expr, want string) string {
	return `(function(){ const r = ` + expr + `; return r === ` + want + ` ? 1 : 0 })()`
}

// The calendar substrate: a Temporal cell carries a calendar id ENUM, and every field read, every
// construction from fields and every string form goes through that calendar. The gregory cases throw
// "unsupported calendar identifier" at the CanonicalizeCalendar choke point without it; the ISO-only
// cases (era/eraYear present-but-undefined, CalendarResolveFields ordering) cover iso8601 itself.
func TestCalendarGregoryFields(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// ── identity ────────────────────────────────────────────────────────────────
		{"a gregory date keeps its calendar id",
			eq(`new Temporal.PlainDate(2000, 3, 6, "gregory").calendarId`, `"gregory"`), value.Number(1)},
		{"the calendar id is matched case-insensitively",
			eq(`new Temporal.PlainDate(2000, 3, 6, "GREGORY").calendarId`, `"gregory"`), value.Number(1)},
		{"an unknown calendar is still a RangeError",
			`(function(){ try { new Temporal.PlainDate(2000,1,1,"nosuchcalendar"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// ── eras ────────────────────────────────────────────────────────────────────
		{"a CE date reports the ce era",
			eq(`new Temporal.PlainDate(2000, 3, 6, "gregory").era`, `"ce"`), value.Number(1)},
		{"a CE date reports its era year",
			`new Temporal.PlainDate(2000, 3, 6, "gregory").eraYear`, value.Number(2000)},
		// ISO year 0 is 1 BCE and ISO year -43 is 44 BCE: the bce era counts BACKWARDS.
		{"ISO year 0 is 1 bce",
			eq(`new Temporal.PlainDate(0, 1, 1, "gregory").era + " " + new Temporal.PlainDate(0, 1, 1, "gregory").eraYear`,
				`"bce 1"`), value.Number(1)},
		{"ISO year -43 is 44 bce",
			`new Temporal.PlainDate(-43, 3, 15, "gregory").eraYear`, value.Number(44)},
		// The ISO calendar has NO eras, so both getters must EXIST and return undefined.
		{"an ISO date has an era getter returning undefined",
			`(function(){ const d = Object.getOwnPropertyDescriptor(Temporal.PlainDate.prototype, "era");
				return typeof d.get === "function" && new Temporal.PlainDate(2000,3,6).era === undefined ? 1 : 0 })()`,
			value.Number(1)},
		{"an ISO date has an eraYear getter returning undefined",
			`(function(){ const d = Object.getOwnPropertyDescriptor(Temporal.PlainDate.prototype, "eraYear");
				return typeof d.get === "function" && new Temporal.PlainDate(2000,3,6).eraYear === undefined ? 1 : 0 })()`,
			value.Number(1)},

		// ── era-based construction, with LENIENT out-of-bounds remapping ────────────
		{"an era alias is accepted",
			`Temporal.PlainDate.from({ calendar:"gregory", era:"ad", eraYear:2024, month:1, day:1 }).year`,
			value.Number(2024)},
		{"the bc alias maps to a negative ISO year",
			`Temporal.PlainDate.from({ calendar:"gregory", era:"bc", eraYear:44, month:3, day:15 }).year`,
			value.Number(-43)},
		// CE 0 is not an error: the affine map lands on ISO year 0, relabelled 1 BCE.
		{"ce year 0 remaps to 1 bce",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"gregory", era:"ce", eraYear:0, monthCode:"M01", day:1 },
				{ overflow:"reject" }); return d.year + " " + d.era + " " + d.eraYear })()`, `"0 bce 1"`), value.Number(1)},
		{"bce year 0 remaps to 1 ce",
			eq(`(function(){ const d = Temporal.PlainDate.from({ calendar:"gregory", era:"bce", eraYear:0, monthCode:"M01", day:1 },
				{ overflow:"reject" }); return d.year + " " + d.era + " " + d.eraYear })()`, `"1 ce 1"`), value.Number(1)},
		{"a negative bce era year remaps forward",
			`Temporal.PlainDate.from({ calendar:"gregory", era:"bce", eraYear:-20, monthCode:"M04", day:25 }).year`,
			value.Number(21)},
		{"an era unknown to the calendar is a RangeError",
			`(function(){ try { Temporal.PlainDate.from({ year:2025, month:1, day:1, era:"xyz", eraYear:2025, calendar:"gregory" }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"exactly one of era/eraYear is a TypeError",
			`(function(){ try { Temporal.PlainDate.from({ year:2000, month:5, day:2, era:"ce", calendar:"gregory" }); return 0 }
				catch (e) { return e instanceof TypeError ? 1 : -1 } })()`, value.Number(1)},
		// The ISO calendar does not READ era/eraYear at all, so a lone one is simply ignored.
		{"an ISO bag ignores a lone era field",
			`Temporal.PlainDate.from({ year:2000, month:5, day:2, era:"ce" }).year`, value.Number(2000)},

		// ── with(): era+eraYear and year are mutually exclusive inputs ──────────────
		{"with era+eraYear replaces the year",
			eq(`(function(){ const d = Temporal.PlainDate.from({ year:1981, monthCode:"M12", day:15, calendar:"gregory" });
				const r = d.with({ era:"bce", eraYear:1 }); return r.year + " " + r.month + " " + r.day })()`,
				`"0 12 15"`), value.Number(1)},
		{"with year re-derives the era",
			eq(`(function(){ const d = Temporal.PlainDate.from({ year:1981, monthCode:"M12", day:15, calendar:"gregory" });
				const r = d.with({ year:-2 }); return r.era + " " + r.eraYear })()`, `"bce 3"`), value.Number(1)},
		{"with a lone eraYear is a TypeError",
			`(function(){ const d = new Temporal.PlainDate(1981,12,15,"gregory");
				try { d.with({ eraYear: 1 }); return 0 } catch (e) { return e instanceof TypeError ? 1 : -1 } })()`,
			value.Number(1)},

		// ── week numbering is ISO-only ──────────────────────────────────────────────
		{"gregory has no week numbering",
			`new Temporal.PlainDate(2024, 1, 1, "gregory").weekOfYear`, value.Undefined},
		{"gregory has no week-numbering year",
			`new Temporal.PlainDate(2024, 1, 1, "gregory").yearOfWeek`, value.Undefined},
		{"the ISO calendar still numbers weeks",
			`new Temporal.PlainDate(2024, 1, 1).weekOfYear`, value.Number(1)},

		// ── the calendar propagates and is compared ────────────────────────────────
		{"arithmetic keeps the calendar",
			eq(`new Temporal.PlainDate(2000,1,1,"gregory").add({ months: 1 }).calendarId`, `"gregory"`), value.Number(1)},
		{"a conversion keeps the calendar",
			eq(`new Temporal.PlainDate(2000,1,1,"gregory").toPlainYearMonth().calendarId`, `"gregory"`), value.Number(1)},
		{"a date-time conversion keeps the calendar",
			eq(`new Temporal.PlainDate(2000,1,1,"gregory").toPlainDateTime().calendarId`, `"gregory"`), value.Number(1)},
		{"withCalendar switches the calendar",
			eq(`new Temporal.PlainDate(2000,1,1).withCalendar("gregory").era`, `"ce"`), value.Number(1)},
		{"equals compares the calendar",
			`new Temporal.PlainDate(2000,1,1,"gregory").equals(new Temporal.PlainDate(2000,1,1))`, value.Bool(false)},
		{"compare ignores the calendar",
			`Temporal.PlainDate.compare(new Temporal.PlainDate(2000,1,1,"gregory"), new Temporal.PlainDate(2000,1,1))`,
			value.Number(0)},
		{"a difference across calendars is a RangeError",
			`(function(){ try { new Temporal.PlainDate(2000,1,1,"gregory").until(new Temporal.PlainDate(2001,1,1)); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a same-calendar difference still works",
			`new Temporal.PlainDate(2000,1,1,"gregory").until(new Temporal.PlainDate(2001,1,1,"gregory"), { largestUnit:"year" }).years`,
			value.Number(1)},

		// ── toString: FormatCalendarAnnotation ─────────────────────────────────────
		{"auto shows a non-ISO calendar",
			eq(`new Temporal.PlainDate(2000,5,2,"gregory").toString()`, `"2000-05-02[u-ca=gregory]"`), value.Number(1)},
		{"auto still hides the ISO calendar",
			eq(`new Temporal.PlainDate(2000,5,2).toString()`, `"2000-05-02"`), value.Number(1)},
		{"never hides a non-ISO calendar",
			eq(`new Temporal.PlainDate(2000,5,2,"gregory").toString({ calendarName:"never" })`, `"2000-05-02"`), value.Number(1)},
		{"always shows the ISO calendar",
			eq(`new Temporal.PlainDate(2000,5,2).toString({ calendarName:"always" })`, `"2000-05-02[u-ca=iso8601]"`), value.Number(1)},
		{"critical marks the annotation",
			eq(`new Temporal.PlainDate(2000,5,2,"gregory").toString({ calendarName:"critical" })`,
				`"2000-05-02[!u-ca=gregory]"`), value.Number(1)},
		{"a [u-ca=gregory] annotation round-trips through a string",
			eq(`Temporal.PlainDate.from("2000-05-02[u-ca=gregory]").calendarId`, `"gregory"`), value.Number(1)},
		{"a ZonedDateTime carries and prints its calendar",
			eq(`new Temporal.ZonedDateTime(0n, "UTC", "gregory").toString()`,
				`"1970-01-01T00:00:00+00:00[UTC][u-ca=gregory]"`), value.Number(1)},
	}
	runTierCases(t, cases)
}

// Widening the calendar choke point must not break ASCII-only case folding or the short string forms.
func TestCalendarIdentifierEdges(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Case folding is ASCII-only: strings.ToLower maps U+0130 to "i", which would accept "İSO8601".
		{"an ASCII-cased identifier is accepted",
			eq(`new Temporal.PlainDate(2000,5,2,"iSo8601").calendarId`, `"iso8601"`), value.Number(1)},
		{"a capital dotted I is NOT lowercased into iso8601",
			`(function(){ try { new Temporal.PlainDate(2000,5,2,"İSO8601"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a capital dotted I is NOT lowercased into gregory either",
			`(function(){ try { new Temporal.PlainDate(2000,5,2,"GREGORYİ"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},

		// The day-less / year-less SHORT string forms name no day (resp. year) to locate in a non-ISO
		// calendar, so they accept only iso8601; the full annotated-date form does not.
		{"a day-less year-month string cannot name a non-ISO calendar",
			`(function(){ try { Temporal.PlainYearMonth.from("1976-11[u-ca=gregory]"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a year-less month-day string cannot name a non-ISO calendar",
			`(function(){ try { Temporal.PlainMonthDay.from("11-18[u-ca=gregory]"); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a plain year-month string still works",
			eq(`Temporal.PlainYearMonth.from("1976-11").toString()`, `"1976-11"`), value.Number(1)},
		{"a plain month-day string still works",
			eq(`Temporal.PlainMonthDay.from("11-18").toString()`, `"11-18"`), value.Number(1)},
		{"a full annotated date DOES carry a non-ISO calendar into a year-month",
			eq(`Temporal.PlainYearMonth.from("1976-11-18[u-ca=gregory]").calendarId`, `"gregory"`), value.Number(1)},
		{"a full annotated date DOES carry a non-ISO calendar into a month-day",
			eq(`Temporal.PlainMonthDay.from("2023-01-01[u-ca=gregory]").calendarId`, `"gregory"`), value.Number(1)},

		// A month-day DISCARDS the resolved year, so an absurd one must be checked here, before the month is
		// constrained.
		{"a month-day bails out on an unrepresentable year",
			`(function(){ try { Temporal.PlainMonthDay.from({ year:999999, monthCode:"M02", day:29, calendar:"gregory" }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a month-day bails out on an unrepresentable negative year",
			`(function(){ try { Temporal.PlainMonthDay.from({ year:-999999, monthCode:"M02", day:29, calendar:"gregory" }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a month-day bails out on an unrepresentable era year",
			`(function(){ try { Temporal.PlainMonthDay.from({ eraYear:999999, era:"ce", monthCode:"M02", day:29, calendar:"gregory" }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		// The ISO calendar is a stated special case: the year only applies the overflow option and is never
		// range-checked, so an absurd ISO year constrains instead of throwing.
		{"an ISO month-day does NOT range-check the year, it constrains",
			eq(`(function(){ const md = Temporal.PlainMonthDay.from({ year:-999999, monthCode:"M02", day:29 });
				return md.monthCode + " " + md.day })()`, `"M02 28"`), value.Number(1)},
		{"an ISO month-day still uses that year to decide leap day",
			eq(`(function(){ const md = Temporal.PlainMonthDay.from({ year:-1000000, monthCode:"M02", day:29 });
				return md.monthCode + " " + md.day })()`, `"M02 29"`), value.Number(1)},
		{"an ISO month-day still rejects under overflow reject",
			`(function(){ try { Temporal.PlainMonthDay.from({ year:-999999, monthCode:"M02", day:29 }, { overflow:"reject" }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a month-day still accepts an ordinary year",
			eq(`(function(){ const md = Temporal.PlainMonthDay.from({ year:2024, monthCode:"M02", day:29, calendar:"gregory" });
				return md.monthCode + " " + md.day })()`, `"M02 29"`), value.Number(1)},
		// era/eraYear and year must AGREE on a month-day too, not just on a full date.
		{"a month-day rejects a year that disagrees with era/eraYear",
			`(function(){ try { Temporal.PlainMonthDay.from({ calendar:"gregory", era:"ce", eraYear:2024, year:2023, monthCode:"M01", day:1 }); return 0 }
				catch (e) { return e instanceof RangeError ? 1 : -1 } })()`, value.Number(1)},
		{"a month-day accepts a year that agrees with era/eraYear",
			eq(`(function(){ const md = Temporal.PlainMonthDay.from({ calendar:"gregory", era:"ce", eraYear:2024, year:2024, monthCode:"M01", day:1 });
				return md.monthCode + " " + md.day })()`, `"M01 1"`), value.Number(1)},
	}
	runTierCases(t, cases)
}

// CalendarResolveFields validates field TYPES before field RANGES: a bag missing a required field AND
// carrying an out-of-range or conflicting one must report the TypeError, not the RangeError, for the ISO
// calendar too.
func TestCalendarResolveFieldsErrorOrdering(t *testing.T) {
	errOf := func(bag, opts string) string {
		return `(function(){ try { Temporal.PlainDate.from(` + bag + `, ` + opts + `); return "none" }
			catch (e) { return e.constructor.name } })()`
	}
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"missing year beats an invalid monthCode",
			eq(errOf(`{ monthCode:"M99L", day:1 }`, `undefined`), `"TypeError"`), value.Number(1)},
		{"missing month beats an out-of-range day",
			eq(errOf(`{ year:2021, day:32 }`, `{ overflow:"reject" }`), `"TypeError"`), value.Number(1)},
		{"missing day beats an invalid monthCode",
			eq(errOf(`{ year:2021, monthCode:"M99L" }`, `undefined`), `"TypeError"`), value.Number(1)},
		{"missing year beats a month/monthCode conflict (gregory)",
			eq(errOf(`{ calendar:"gregory", monthCode:"M05", month:6, day:1 }`, `undefined`), `"TypeError"`), value.Number(1)},
		{"missing day beats a month/monthCode conflict (gregory)",
			eq(errOf(`{ calendar:"gregory", year:2020, monthCode:"M05", month:6 }`, `undefined`), `"TypeError"`), value.Number(1)},
		// Once every required field is present, the range errors are reached as before.
		{"a complete bag still reports an invalid monthCode",
			eq(errOf(`{ year:2021, monthCode:"M99L", day:1 }`, `undefined`), `"RangeError"`), value.Number(1)},
		{"a complete bag still reports a month/monthCode conflict",
			eq(errOf(`{ year:2021, month:11, monthCode:"M12", day:18 }`, `undefined`), `"RangeError"`), value.Number(1)},
		{"a complete bag still reports an out-of-range day",
			eq(errOf(`{ year:2021, month:1, day:32 }`, `{ overflow:"reject" }`), `"RangeError"`), value.Number(1)},
		{"a valid bag still builds a date",
			eq(`Temporal.PlainDate.from({ year:2021, monthCode:"M12", day:18 }).toString()`, `"2021-12-18"`), value.Number(1)},
	}
	runTierCases(t, cases)
}
