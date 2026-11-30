package runtime

// Non-ISO calendar support for Temporal.
//
// A calendar never changes what is STORED: every Temporal cell holds an ISO 8601 (proleptic Gregorian)
// date. A calendar is a bidirectional mapping between that ISO date and the calendar's
// own {era, eraYear, year, month, monthCode, day} field space, plus the arithmetic that field space
// implies. The calendar itself rides in the cell as a value.Cal* int32 ENUM (never a string ref), so no
// Temporal cell gains an outgoing reference and every Plain* cell is still a GC leaf.
//
// This file is the substrate — canonicalization, the dispatch table, era handling, and the generic field
// resolution every calendar shares. One file per concrete calendar holds its own definition.

import (
	"strconv"

	"github.com/samyfodil/warp/internal/value"
)

// calID is the calendar enum stored in a Temporal cell (value.CalISO8601, value.CalGregory, …).
type calID = int32

// calDate is a date in a calendar's OWN field space: an arithmetic (era-less, monotonically increasing)
// year, a 1-based month ordinal, and a day. It reuses isoDate's shape because the two coincide for the
// ISO and Gregorian calendars; for a calendar with a different year structure the fields are its own.
type calDate = isoDate

// eraSpec is one era of a calendar. An era numbers years by an affine map of the calendar's arithmetic
// year: arithmeticYear = sign*eraYear + offset, invertible as eraYear = sign*(arithmeticYear - offset).
// "ce" is forward-counting (sign +1, offset 0: year 2024 == 2024 CE); "bce" is backward-counting
// (sign -1, offset 1: year 0 == 1 BCE). `from`/`fromMonth`/`fromDay` are the first DATE the era covers,
// used to pick the era a date falls in; the earliest era in the list is open-ended backwards.
//
// The boundary is a DATE, not a year. A regnal era begins the day the reign does — japanese "reiwa"
// starts 2019-05-01, so ISO 2019-04-30 is still "heisei" 31 while 2019-05-01 is "reiwa" 1, both inside
// arithmetic year 2019. fromMonth/fromDay default to 1/1, so an era whose boundary IS a year boundary
// (every era of gregory, buddhist and roc) sets `from` alone.
type eraSpec struct {
	code      string
	aliases   []string
	sign      int
	offset    int
	from      int
	fromMonth int // 0 == 1 (January)
	fromDay   int // 0 == 1 (the 1st)
}

// covers reports whether a date in the calendar's own field space falls on or after this era's start.
func (e eraSpec) covers(d calDate) bool {
	if d.year != e.from {
		return d.year > e.from
	}
	m, day := e.fromMonth, e.fromDay
	if m == 0 {
		m = 1
	}
	if day == 0 {
		day = 1
	}
	if d.month != m {
		return d.month > m
	}
	return d.day >= day
}

// yearOf maps an era year to the calendar's arithmetic year.
func (e eraSpec) yearOf(eraYear int) int { return e.sign*eraYear + e.offset }

// eraYearOf maps an arithmetic year back to this era's year numbering.
func (e eraSpec) eraYearOf(year int) int { return e.sign * (year - e.offset) }

// calendar is one calendar's implementation: the mapping to/from ISO, its year structure, and its date
// arithmetic. A calendar whose year/month structure IS the ISO one (iso8601, gregory) leaves fromISO and
// toISO nil (identity) and points its arithmetic at the shared ISO implementation in temporal_iso.go.
type calendar struct {
	id string // the canonical BCP-47 calendar identifier, e.g. "gregory"

	// eras, latest-starting first, so the first era whose `from` is ≤ an arithmetic year wins. nil for a
	// calendar without eras (iso8601), whose era/eraYear are always undefined and never read as fields.
	eras []eraSpec

	// fromISO / toISO map between ISO and this calendar's field space. nil means the identity (the
	// calendar's arithmetic year/month/day ARE the ISO ones), which is the case for iso8601 and gregory.
	fromISO func(isoDate) calDate
	toISO   func(calDate) isoDate

	// monthsInYear / daysInMonth / daysInYear / leap describe the year structure in the calendar's own
	// field space. nil means the ISO structure (12 months, Gregorian lengths).
	monthsInYear func(year int) int
	daysInMonth  func(year, month int) int
	daysInYear   func(year int) int
	leap         func(year int) bool

	// monthCodeAt / monthIndex are the month-CODE mapping, in both directions. nil means the 1:1 mapping
	// every calendar without leap months has ("M" + the ordinal, and back). A leap-month calendar
	// (hebrew) supplies both: its ordinals shift when the leap month is inserted, so the code and the
	// ordinal are different things and only the CODE is stable across years. See temporal_calendar_hebrew.go.
	monthCodeAt func(year, month int) string
	monthIndex  func(year, n int, leap bool) (month int, exact, ok bool)

	// addYM is the year+month step in the calendar's own field space, replacing calAddYM's balance +
	// constrain. nil means the generic one, which is right for any calendar with a constant month count.
	// The second result reports whether the YEAR step landed on the month the start NAMES: false when the
	// target year does not have it and one was substituted (hebrew Adar I in a common year). That is the
	// one thing `overflow: "reject"` still governs on a PlainYearMonth, whose day is the engine's choice.
	addYM func(cd calDate, years, months int) (calDate, bool)

	// weeks reports whether the calendar has a well-defined week-numbering system. Only iso8601 does;
	// weekOfYear and yearOfWeek are undefined for every other calendar (see the spec's CalendarISOToDate,
	// which leaves [[WeekOfYear]] unset outside the ISO calendar).
	weeks bool

	// dateAdd / dateUntil are the calendar's date arithmetic, in ISO in and ISO out. nil means the shared
	// ISO arithmetic — correct for any calendar whose year and month boundaries coincide with the ISO
	// ones (iso8601, gregory) or differ from them only by a constant year offset.
	dateAdd   func(vm *VM, d isoDate, years, months, weeks, days int, overflow string) (isoDate, error)
	dateUntil func(d1, d2 isoDate, largest tunit) (years, months, weeks, days int)

	// monthDayRef overrides the PlainMonthDay reference-date rule. nil means the generic search — walk
	// back from ISO 1972-12-31 to the latest year holding the pair — which is right for every calendar
	// whose months recur on a short cycle. chinese and dangi supply their own because the spec
	// TABULATES their leap-month reference years instead (see temporal_calendar_chinese.go): a leap
	// month of a given number can skip centuries, so the search would either leave the range in which
	// the calendar is computable or find nothing at all.
	monthDayRef func(vm *VM, c *calendar, code string, day int, overflow string) (isoDate, error)
}

// ── the registry ────────────────────────────────────────────────────────────────────

// calendars maps a stored calID to its implementation. A calID only ever reaches a cell through
// canonicalCalendarID, which rejects anything not in this table, so a lookup here cannot miss.
var calendars = map[calID]*calendar{
	value.CalISO8601:         &isoCalendar,
	value.CalGregory:         &gregoryCalendar,
	value.CalBuddhist:        &buddhistCalendar,
	value.CalRoc:             &rocCalendar,
	value.CalJapanese:        &japaneseCalendar,
	value.CalCoptic:          &copticCalendar,
	value.CalEthiopic:        &ethiopicCalendar,
	value.CalEthioaa:         &ethioaaCalendar,
	value.CalIndian:          &indianCalendar,
	value.CalPersian:         &persianCalendar,
	value.CalHebrew:          &hebrewCalendar,
	value.CalChinese:         &chineseCalendar,
	value.CalDangi:           &dangiCalendar,
	value.CalIslamicCivil:    &islamicCivilCalendar,
	value.CalIslamicTbla:     &islamicTblaCalendar,
	value.CalIslamicUmalqura: &islamicUmalquraCalendar,
}

// calendarAliases maps every accepted spelling of a calendar identifier (canonical id plus its BCP-47
// aliases, all lowercase) to its calID. Identifiers are matched case-insensitively per
// CanonicalizeCalendar, which lowercases before comparing.
//
// The alias entries are the ones ECMA-402 / CLDR define; a calendar that is not yet implemented has no
// entry at all, so it is rejected as an unknown identifier rather than silently behaving as ISO.
var calendarAliases = map[string]calID{
	"iso8601":             value.CalISO8601,
	"gregory":             value.CalGregory,
	"buddhist":            value.CalBuddhist,
	"roc":                 value.CalRoc,
	"japanese":            value.CalJapanese,
	"coptic":              value.CalCoptic,
	"ethiopic":            value.CalEthiopic,
	"ethioaa":             value.CalEthioaa,
	"ethiopic-amete-alem": value.CalEthioaa, // the BCP-47 spelling of ethioaa
	"indian":              value.CalIndian,
	"persian":             value.CalPersian,
	"hebrew":              value.CalHebrew,

	// The two lunisolar calendars. They share one algorithm at two meridians — chinese reads the new
	// moon in China standard time, dangi in Korea's — so both entries point at the same code with a
	// different zone. Neither has any BCP-47 alias.
	"chinese": value.CalChinese,
	"dangi":   value.CalDangi,

	// "islamic" and "islamic-rgsa" are NOT here. They are deprecated CLDR calendar types that
	// Intl.DateTimeFormat still accepts and substitutes a fallback for (isAvailableCalendar /
	// dtfResolvedCalendar), but Temporal takes only the calendars it actually implements, so both are
	// a RangeError here. "islamicc" is different: it is the deprecated BCP-47 SPELLING of
	// islamic-civil, so it resolves to that calendar and reports its canonical id.
	"islamic-civil":    value.CalIslamicCivil,
	"islamicc":         value.CalIslamicCivil,
	"islamic-tbla":     value.CalIslamicTbla,
	"islamic-umalqura": value.CalIslamicUmalqura,
}

// isoCalendar is the ISO 8601 calendar: the identity mapping, no eras, and the only calendar with a
// week-numbering system — and the only one whose DIFFERENCE is not the generic one (see calDateUntil).
var isoCalendar = calendar{id: "iso8601", weeks: true}

// canonicalCalendarID resolves a calendar identifier string to its calID, case-insensitively and through
// the BCP-47 aliases. It is the single gate on what may be stored in a cell's calID field.
//
// The case folding is ASCII-ONLY. strings.ToLower is Unicode-aware and maps U+0130 (LATIN CAPITAL
// LETTER I WITH DOT ABOVE) to plain "i", which would make "İSO8601" a valid spelling of "iso8601"; the
// spec lowercases ASCII only, and test262 checks exactly that character.
func canonicalCalendarID(s string) (calID, bool) {
	id, ok := calendarAliases[lowerASCII(s)]
	return id, ok
}

// lowerASCII lowercases the ASCII letters of s and leaves every other byte alone.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// isISOCalendarID reports whether a calendar annotation names the ISO calendar (an empty annotation is
// the ISO default). The year-month and month-day SHORT string forms accept nothing else — see
// parseISOYearMonth / parseISOMonthDay.
func isISOCalendarID(s string) bool {
	if s == "" {
		return true
	}
	id, ok := canonicalCalendarID(s)
	return ok && id == value.CalISO8601
}

// calendarOf returns the implementation for a stored calID, defaulting to ISO for a zero/unknown value
// (a zero-initialised cell is an ISO cell by construction).
func calendarOf(id calID) *calendar {
	if c, ok := calendars[id]; ok {
		return c
	}
	return &isoCalendar
}

// calendarIDString returns the canonical identifier string for a stored calID.
func calendarIDString(id calID) string { return calendarOf(id).id }

// ── year structure (in the calendar's own field space) ─────────────────────────────

func (c *calendar) toCal(d isoDate) calDate {
	if c.fromISO == nil {
		return d
	}
	return c.fromISO(d)
}

func (c *calendar) toISODate(d calDate) isoDate {
	if c.toISO == nil {
		return d
	}
	return c.toISO(d)
}

func (c *calendar) monthCount(year int) int {
	if c.monthsInYear == nil {
		return 12
	}
	return c.monthsInYear(year)
}

func (c *calendar) monthLength(year, month int) int {
	if c.daysInMonth == nil {
		return daysInISOMonth(year, month)
	}
	return c.daysInMonth(year, month)
}

func (c *calendar) yearLength(year int) int {
	if c.daysInYear == nil {
		return daysInISOYear(year)
	}
	return c.daysInYear(year)
}

func (c *calendar) isLeap(year int) bool {
	if c.leap == nil {
		return isLeapISO(year)
	}
	return c.leap(year)
}

// ── eras ────────────────────────────────────────────────────────────────────────────

// eraOf returns the era a date falls in, and its year's number within that era. ok is false for a
// calendar without eras (its era/eraYear are undefined). It takes the whole date, not just the year,
// because a regnal era starts mid-year — see eraSpec.covers.
func (c *calendar) eraOf(d calDate) (code string, eraYear int, ok bool) {
	for _, e := range c.eras {
		if e.covers(d) {
			return e.code, e.eraYearOf(d.year), true
		}
	}
	if n := len(c.eras); n > 0 { // before the earliest era's start: the earliest era counts backwards
		e := c.eras[n-1]
		return e.code, e.eraYearOf(d.year), true
	}
	return "", 0, false
}

// lookupEra resolves an input era code (canonical or alias, case-sensitive per the spec's era codes,
// which are already lowercase) to its spec.
func (c *calendar) lookupEra(code string) (eraSpec, bool) {
	for _, e := range c.eras {
		if e.code == code {
			return e, true
		}
		for _, a := range e.aliases {
			if a == code {
				return e, true
			}
		}
	}
	return eraSpec{}, false
}

// yearFromEra maps an era code + era year to the calendar's arithmetic year. Out-of-bounds era years are
// interpreted LENIENTLY rather than rejected (CalendarResolveFields recommends this so that regnal eras
// stay consistent): the era's affine map is applied unconditionally, and the resulting arithmetic year is
// then re-labelled with whichever era actually contains it. "ce" year 0 is therefore 1 "bce", and "bce"
// year 0 is 1 "ce".
func (c *calendar) yearFromEra(code string, eraYear int) (int, bool) {
	e, ok := c.lookupEra(code)
	if !ok {
		return 0, false
	}
	return e.yearOf(eraYear), true
}

// ── month codes ─────────────────────────────────────────────────────────────────────

// calMonthCode formats a month ordinal as a spec month code ("M01".."M13"). A calendar with leap months
// supplies its own mapping (hebrew); every other one here is 1:1.
func (c *calendar) calMonthCode(year, month int) string {
	if c.monthCodeAt != nil {
		return c.monthCodeAt(year, month)
	}
	return "M" + padInt(month, 2)
}

// parseCalMonthCode validates the spec MonthCode grammar ("M" + 2 digits + an optional "L" leap marker)
// and returns the month number plus whether the leap marker was present.
func parseCalMonthCode(s string) (month int, leap, ok bool) {
	if len(s) < 3 || len(s) > 4 || s[0] != 'M' {
		return 0, false, false
	}
	digits := s[1:3]
	if digits[0] < '0' || digits[0] > '9' || digits[1] < '0' || digits[1] > '9' {
		return 0, false, false
	}
	if len(s) == 4 {
		if s[3] != 'L' {
			return 0, false, false
		}
		leap = true
	}
	n, err := strconv.Atoi(digits)
	if err != nil || n < 1 {
		return 0, false, false
	}
	return n, leap, true
}

// monthFromCode resolves a month code to this calendar's month ordinal for the given year.
//
// `ok` is false when the code is not one this calendar ever has — a leap-marked code for a calendar
// without leap months, or a number past its month count. `exact` is false when the code IS one of this
// calendar's but that particular YEAR does not have it (hebrew "M05L" outside a leap year): the ordinal
// returned is then the constrained substitute, and it is the caller's `overflow` that decides whether
// that is an answer or a RangeError. The two are distinct because a PlainMonthDay names no year and must
// keep an inexact code intact so the reference-date search can find a year that does have it.
func (c *calendar) monthFromCode(year int, code string) (month int, exact, ok bool) {
	n, leap, valid := parseCalMonthCode(code)
	if !valid {
		return 0, false, false
	}
	if c.monthIndex != nil {
		return c.monthIndex(year, n, leap)
	}
	if leap || n > c.monthCount(year) {
		return 0, false, false
	}
	return n, true, true
}

// ── the calendar view of an ISO date (CalendarISOToDate) ───────────────────────────

// calFieldsOf is CalendarISOToDate: the calendar's own view of a stored ISO date. era/eraYear are only
// meaningful when hasEra is set.
type calFieldsOf struct {
	era       string
	eraYear   int
	hasEra    bool
	year      int
	month     int
	monthCode string
	day       int
}

func (c *calendar) isoToDate(d isoDate) calFieldsOf {
	cd := c.toCal(d)
	out := calFieldsOf{year: cd.year, month: cd.month, day: cd.day, monthCode: c.calMonthCode(cd.year, cd.month)}
	out.era, out.eraYear, out.hasEra = c.eraOf(cd)
	return out
}

// ── the shared calendar-date getters ────────────────────────────────────────────────
//
// PlainDate, PlainDateTime and ZonedDateTime expose the same calendar-date field surface over different
// cells, so the field logic lives here once and each type only supplies the cell→(calendar, isoDate)
// reader. A getter returns value.Undefined for a field this calendar does not define: era/eraYear on an
// era-less calendar, weekOfYear/yearOfWeek on any calendar without a week-numbering system.

// calGetter computes one calendar-date field of an ISO date under a calendar.
type calGetter func(vm *VM, c *calendar, d isoDate) (value.Value, error)

func calGetEra(vm *VM, c *calendar, d isoDate) (value.Value, error) {
	f := c.isoToDate(d)
	if !f.hasEra {
		return value.Undefined, nil
	}
	return vm.AllocString(f.era)
}

func calGetEraYear(vm *VM, c *calendar, d isoDate) (value.Value, error) {
	f := c.isoToDate(d)
	if !f.hasEra {
		return value.Undefined, nil
	}
	return num(f.eraYear), nil
}

func calGetYear(_ *VM, c *calendar, d isoDate) (value.Value, error) { return num(c.toCal(d).year), nil }
func calGetMonth(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	return num(c.toCal(d).month), nil
}
func calGetDay(_ *VM, c *calendar, d isoDate) (value.Value, error) { return num(c.toCal(d).day), nil }

func calGetMonthCode(vm *VM, c *calendar, d isoDate) (value.Value, error) {
	cd := c.toCal(d)
	return vm.AllocString(c.calMonthCode(cd.year, cd.month))
}

// The weekday cycle is calendar-independent, so dayOfWeek is the ISO weekday for every calendar.
func calGetDayOfWeek(_ *VM, _ *calendar, d isoDate) (value.Value, error) {
	return num(isoDayOfWeek(d)), nil
}

// dayOfYear counts from the first day of the CALENDAR's year, which is not the ISO one in general.
func calGetDayOfYear(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	start := c.toISODate(calDate{year: c.toCal(d).year, month: 1, day: 1})
	return num(daysFromCivil(d.year, d.month, d.day) - daysFromCivil(start.year, start.month, start.day) + 1), nil
}

// weekOfYear/yearOfWeek are undefined for every calendar without a week-numbering system — which is
// every calendar except iso8601 (the spec leaves [[WeekOfYear]] unset outside it).
func calGetWeekOfYear(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	if !c.weeks {
		return value.Undefined, nil
	}
	w, _ := isoWeekOfYear(d)
	return num(w), nil
}

func calGetYearOfWeek(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	if !c.weeks {
		return value.Undefined, nil
	}
	_, y := isoWeekOfYear(d)
	return num(y), nil
}

func calGetDaysInWeek(_ *VM, _ *calendar, _ isoDate) (value.Value, error) { return num(7), nil }

func calGetDaysInMonth(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	cd := c.toCal(d)
	return num(c.monthLength(cd.year, cd.month)), nil
}

func calGetDaysInYear(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	return num(c.yearLength(c.toCal(d).year)), nil
}

func calGetMonthsInYear(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	return num(c.monthCount(c.toCal(d).year)), nil
}

func calGetInLeapYear(_ *VM, c *calendar, d isoDate) (value.Value, error) {
	return boolv(c.isLeap(c.toCal(d).year)), nil
}

func calGetCalendarID(vm *VM, c *calendar, _ isoDate) (value.Value, error) {
	return vm.AllocString(c.id)
}

// calDateGetters is the full calendar-date field surface, shared by PlainDate, PlainDateTime and
// ZonedDateTime. PlainYearMonth and PlainMonthDay expose documented subsets of it.
var calDateGetters = map[string]calGetter{
	"era": calGetEra, "eraYear": calGetEraYear,
	"year": calGetYear, "month": calGetMonth, "monthCode": calGetMonthCode, "day": calGetDay,
	"dayOfWeek": calGetDayOfWeek, "dayOfYear": calGetDayOfYear,
	"weekOfYear": calGetWeekOfYear, "yearOfWeek": calGetYearOfWeek,
	"daysInWeek": calGetDaysInWeek, "daysInMonth": calGetDaysInMonth, "daysInYear": calGetDaysInYear,
	"monthsInYear": calGetMonthsInYear, "inLeapYear": calGetInLeapYear,
	"calendarId": calGetCalendarID,
}

// calGetterSubset picks named getters out of calDateGetters (the partial types' field lists).
func calGetterSubset(names ...string) map[string]calGetter {
	out := make(map[string]calGetter, len(names))
	for _, n := range names {
		out[n] = calDateGetters[n]
	}
	return out
}

// ── field resolution (CalendarResolveFields + CalendarDateToISO) ───────────────────

// calDateFromFields resolves a property bag's calendar fields to a stored ISO date.
//
// `base` is the receiver's ISO date for the partial (with()) path and is ignored otherwise; `hasOther`
// lets a caller whose type has non-date fields (PlainDateTime/ZonedDateTime with()) satisfy the
// "at least one field" requirement with a time field or an offset.
//
// Validation order is the spec's and is observable: every missing-required-field TypeError fires before
// any RangeError, so an under-specified bag that ALSO has a bad monthCode or an out-of-range day reports
// the TypeError. Only once the fields are complete are era codes, month codes, month/monthCode agreement
// and the overflow range checked.
func (vm *VM) calDateFromFields(c *calendar, f calFields, base isoDate, partial, hasOther bool, overflow string) (isoDate, error) {
	hasEraPair, err := vm.checkEraFields(c, f)
	if err != nil {
		return isoDate{}, err
	}
	if !partial {
		// TypeErrors first: a field that is required and absent, regardless of the other fields' values.
		if !f.hasYear && !hasEraPair {
			return isoDate{}, vm.throwType("year is required")
		}
		if !f.hasMonth && !f.hasMonthCode {
			return isoDate{}, vm.throwType("month or monthCode is required")
		}
		if !f.hasDay {
			return isoDate{}, vm.throwType("day is required")
		}
	} else if !f.hasYear && !hasEraPair && !f.hasMonth && !f.hasMonthCode && !f.hasDay && !hasOther {
		return isoDate{}, vm.throwType("at least one field is required")
	}

	cur := c.toCal(base) // the receiver's date in the calendar's own field space (partial path only)
	d := calDate{year: cur.year, month: cur.month, day: cur.day}

	if d.year, err = vm.resolveCalYear(c, f, hasEraPair, cur.year); err != nil {
		return isoDate{}, err
	}

	// On the partial path the receiver contributes its month as a CODE, never as an ordinal — the
	// spec's ISODateToFields sets [[MonthCode]] and no [[Month]] for exactly this reason. It is invisible
	// in a calendar whose ordinals and codes are 1:1, but a hebrew `with({year})` must keep the same
	// NAMED month, whose ordinal differs between a leap and a common year: 5786-M12 is ordinal 12 and
	// 5784-M12 is ordinal 13. A code the target year lacks (M05L) constrains here, or rejects.
	if partial && d.year != cur.year {
		mc, exact, ok := c.monthFromCode(d.year, c.calMonthCode(cur.year, cur.month))
		if ok {
			if !exact && overflow == "reject" {
				return isoDate{}, vm.throwRange("the " + c.id + " calendar has no such month in the target year")
			}
			d.month = mc
		}
	}

	// month: monthCode wins, but a month given alongside it must agree.
	if f.hasMonthCode {
		mc, exact, ok := c.monthFromCode(d.year, f.monthCode)
		if !ok {
			return isoDate{}, vm.throwRange("invalid monthCode '" + f.monthCode + "'")
		}
		if f.hasMonth && f.month != mc {
			return isoDate{}, vm.throwRange("month and monthCode disagree")
		}
		if !exact && overflow == "reject" {
			return isoDate{}, vm.throwRange("monthCode '" + f.monthCode + "' does not occur in that year")
		}
		d.month = mc
	} else if f.hasMonth {
		d.month = f.month
	}

	if f.hasDay {
		d.day = f.day
	}
	return vm.regulateCalDate(c, d, overflow)
}

// resolveCalYear produces the calendar's arithmetic year from the fields: an era+eraYear pair and a bare
// year are mutually exclusive INPUTS, and when a bag supplies both they must agree. Whichever is present
// replaces `base` (the receiver's year on the partial path, or a type's reference year) entirely.
//
// hasEraPair comes from checkEraFields, which has already reported the TypeError case; everything this
// reports is a RangeError, so it must run AFTER the missing-required-field checks.
func (vm *VM) resolveCalYear(c *calendar, f calFields, hasEraPair bool, base int) (int, error) {
	switch {
	case hasEraPair:
		y, ok := c.yearFromEra(f.era, f.eraYear)
		if !ok {
			return 0, vm.throwRange("invalid era '" + f.era + "' for the " + c.id + " calendar")
		}
		if f.hasYear && f.year != y {
			return 0, vm.throwRange("year and era/eraYear disagree")
		}
		return y, nil
	case f.hasYear:
		return f.year, nil
	}
	return base, nil
}

// yearRepresentable reports whether ANY date in this calendar year falls inside Temporal's range. A
// month-day resolution discards the year, so nothing downstream would catch an absurd one; the spec bails
// out on the year BEFORE constraining the month, which is why this tests the year's span rather than a
// particular date (the first and last representable ISO dates fall mid-year, so testing January 1st alone
// would reject the legitimate earliest year).
//
// No calendar's year is far from the ISO years it spans (ethioaa, the farthest ahead, leads by 5,500; an
// islamic year is 0.97 ISO years), so a year past ±yearRepresentableBound is out without converting a
// date, which in chinese and dangi is astronomy taking seconds at year 999999.
func (c *calendar) yearRepresentable(year int) bool {
	if year < -yearRepresentableBound || year > yearRepresentableBound {
		return false
	}
	return c.yearSpanInRange(year)
}

// yearRepresentableBound is a calendar year past which no calendar reaches Temporal's ISO range.
const yearRepresentableBound = 300000

// yearSpanInRange is yearRepresentable by converting the year's first and last days.
func (c *calendar) yearSpanInRange(year int) bool {
	first := c.toISODate(calDate{year: year, month: 1, day: 1})
	lastMonth := c.monthCount(year)
	last := c.toISODate(calDate{year: year, month: lastMonth, day: c.monthLength(year, lastMonth)})
	return daysFromCivil(last.year, last.month, last.day) >= -100000001 &&
		daysFromCivil(first.year, first.month, first.day) <= 100000000
}

// checkEraFields validates the era/eraYear pair. For a calendar with eras exactly one of the two present
// is a TypeError (they are only meaningful together). For a calendar WITHOUT eras the fields are not read
// at all, so nothing to check.
func (vm *VM) checkEraFields(c *calendar, f calFields) (bool, error) {
	if len(c.eras) == 0 {
		return false, nil
	}
	if f.hasEra != f.hasEraYear {
		return false, vm.throwType("era and eraYear must be provided together")
	}
	return f.hasEra, nil
}

// regulateCalDate clamps (constrain) or rejects (reject) an out-of-range month/day in the calendar's own
// field space, then maps the result back to a stored ISO date.
func (vm *VM) regulateCalDate(c *calendar, d calDate, overflow string) (isoDate, error) {
	months := c.monthCount(d.year)
	if overflow == "reject" {
		if d.month < 1 || d.month > months || d.day < 1 || d.day > c.monthLength(d.year, d.month) {
			return isoDate{}, vm.throwRange("date out of range")
		}
		return c.toISODate(d), nil
	}
	if d.month < 1 {
		d.month = 1
	} else if d.month > months {
		d.month = months
	}
	if d.day < 1 {
		d.day = 1
	} else if dim := c.monthLength(d.year, d.month); d.day > dim {
		d.day = dim
	}
	return c.toISODate(d), nil
}

// ── arithmetic ──────────────────────────────────────────────────────────────────────

// calAddDate is CalendarDateAdd: add a (years, months, weeks, days) span in the calendar's field space.
// The year+month part is added to the start in ONE step with a single constrain (calAddYM), then the
// weeks and days are pure epoch-day arithmetic — see temporal_calendar_arith.go for why that ordering is
// what makes `start + start.until(end) == end` hold.
func (vm *VM) calAddDate(c *calendar, d isoDate, years, months, weeks, days int, overflow string) (isoDate, error) {
	if c.dateAdd != nil {
		return c.dateAdd(vm, d, years, months, weeks, days, overflow)
	}
	cd := c.toCal(d)
	y, m := balanceCalYearMonth(c, cd.year+years, cd.month+months)
	reg, err := vm.regulateCalDate(c, calDate{y, m, cd.day}, overflow)
	if err != nil {
		return isoDate{}, err
	}
	out := isoFromCivilDays(daysFromCivil(reg.year, reg.month, reg.day) + days + weeks*7)
	if !isoDateWithinLimits(out) {
		return isoDate{}, vm.throwRange("date out of range")
	}
	return out, nil
}

// calDateUntil is CalendarDateUntil: date2 - date1 as a span balanced up to largestUnit.
//
// "If calendar is iso8601, return DifferenceISODate(…)" is a real branch, not an optimization: the ISO
// difference compares a REGULATED probe where every other calendar compares the raw field tuple, and the
// two disagree whenever the start's day does not exist in the probed month. gregory has ISO's exact month
// structure and still takes the generic path. See calSurpasses for the vectors that pin both.
func calDateUntil(c *calendar, d1, d2 isoDate, largest tunit) (years, months, weeks, days int) {
	if c.dateUntil != nil {
		return c.dateUntil(d1, d2, largest)
	}
	return calDateUntilCore(c, d1, d2, largest, c.id == "iso8601")
}

// calAddDateRaw is calAddDate with constrain semantics and NO range check — the rounding engine's
// intermediate walk, whose final result the caller validates.
func calAddDateRaw(c *calendar, d isoDate, years, months, weeks, days int) isoDate {
	reg := c.toISODate(c.calAddYM(c.toCal(d), years, months))
	return isoFromCivilDays(daysFromCivil(reg.year, reg.month, reg.day) + days + weeks*7)
}

// balanceCalYearMonth normalizes an out-of-range month into the calendar's month range, carrying into
// the year. A calendar with a variable month count per year (a leap-month calendar) must walk instead;
// none of those is implemented.
func balanceCalYearMonth(c *calendar, year, month int) (int, int) {
	n := c.monthCount(year)
	year += floorDiv(month-1, n)
	return year, mod(month-1, n) + 1
}

// requireSameCalendar is CalendarEquals: two operands of a difference or a comparison must agree on
// their calendar, since the result is expressed in that calendar's years and months.
func (vm *VM) requireSameCalendar(a, b calID) error {
	if a != b {
		return vm.throwRange("cannot compare dates in the " + calendarIDString(a) + " and " + calendarIDString(b) + " calendars")
	}
	return nil
}

// yearMonthRef is the ISO date a PlainYearMonth stores for a calendar year+month: the first day of that
// month in the calendar's own field space (ISO year-month-01 for iso8601 and gregory).
func (c *calendar) yearMonthRef(year, month int) isoDate {
	return c.toISODate(calDate{year: year, month: month, day: 1})
}

// monthDayRef is CalendarMonthDayToISOReferenceDate: the ISO date a PlainMonthDay stores for a calendar
// month-day. A month-day names no year, so the spec pins one — the LATEST ISO date AT OR BEFORE
// 1972-12-31 at which that (month, day) occurs.
//
// For iso8601 and gregory the answer is always inside ISO 1972, which is a leap year and therefore has
// every ISO month-day; that is the whole reason 1972 is the reference year. For a calendar whose months
// do not coincide with ISO months it lands wherever the pair last occurred, and for a pair that exists
// only in a leap year it walks back to the last one — coptic M13-06 is 1971-09-11, ISO year 1971.
//
// It returns the longest this month ever gets in the search window alongside, so a caller that must
// CONSTRAIN a day occurring in no year at all (coptic M13-07) knows what to clamp it to. ok is false
// when no year in the window has the pair.
//
// The month travels as a CODE, not an ordinal, because a month-day names no year and an ordinal does
// not mean the same month in every year: hebrew M06 (Adar) is ordinal 6 in a common year and 7 in a leap
// one, and M05L (Adar I) exists in leap years only. A year that does not have the code at all is skipped
// — that is what walks {monthCode: "M05L"} back from ISO 1972 to the leap year holding ISO 1970.
func (c *calendar) monthDayRefFind(code string, day int) (ref isoDate, longest int, ok bool) {
	limit := daysFromCivil(monthDayRefYear, 12, 31)
	start := c.toCal(isoDate{monthDayRefYear, 12, 31}).year
	// A month-day recurs at worst on the calendar's leap cycle — 4 years for the Alexandrian and ISO
	// calendars, 5 within persian's 33-year cycle, 3 for a hebrew leap month. 20 is far past all of them,
	// and bounding it means a pair that exists in NO year terminates instead of spinning.
	for i := 0; i < 20; i++ {
		y := start - i
		month, exact, valid := c.monthFromCode(y, code)
		if !valid || !exact {
			continue
		}
		if l := c.monthLength(y, month); l > longest {
			longest = l
		}
		if day <= c.monthLength(y, month) {
			cand := c.toISODate(calDate{y, month, day})
			if daysFromCivil(cand.year, cand.month, cand.day) <= limit {
				return cand, longest, true
			}
		}
	}
	return isoDate{}, longest, false
}

// calMonthDayRef resolves a calendar (monthCode, day) — with any year-specific overflow already applied
// — to the ISO reference date a PlainMonthDay stores, applying `overflow` to a day that occurs in no
// year at all.
func (vm *VM) calMonthDayRef(c *calendar, code string, day int, overflow string) (isoDate, error) {
	if c.monthDayRef != nil {
		return c.monthDayRef(vm, c, code, day, overflow)
	}
	return vm.calMonthDayRefSearch(c, code, day, overflow)
}

// calMonthDayRefSearch is the generic reference-date rule: the latest occurrence of the pair at or
// before ISO 1972-12-31. A calendar with its own monthDayRef still reaches it for the month codes
// that DO recur every year.
func (vm *VM) calMonthDayRefSearch(c *calendar, code string, day int, overflow string) (isoDate, error) {
	ref, longest, ok := c.monthDayRefFind(code, day)
	if ok {
		return ref, nil
	}
	if overflow == "reject" || longest == 0 {
		return isoDate{}, vm.throwRange("month-day out of range")
	}
	if ref, _, ok = c.monthDayRefFind(code, longest); ok {
		return ref, nil
	}
	return isoDate{}, vm.throwRange("month-day out of range")
}

// calMonthDayOf is ISODateToFields(…, month-day) followed by CalendarMonthDayFromFields: the ISO
// reference date a PlainMonthDay stores for the month-day OF AN EXISTING DATE, which is what
// PlainDate/PlainDateTime.prototype.toPlainMonthDay produce.
//
// The date's own year is discarded — a month-day names none — so the pair must travel as a month
// CODE and go through the reference search, as a property bag does. Stamping the stored ISO month and day
// into ISO 1972 is right ONLY for a calendar whose months ARE the ISO months; for any other it names a
// different month-day, and for hebrew it loses the leap month.
func (vm *VM) calMonthDayOf(c *calendar, d isoDate) (isoDate, error) {
	cd := c.toCal(d)
	return vm.calMonthDayRef(c, c.calMonthCode(cd.year, cd.month), cd.day, "constrain")
}

// ── string formatting ───────────────────────────────────────────────────────────────

// formatCalendarAnnotation is the spec's FormatCalendarAnnotation: "never" hides the annotation, "auto"
// hides it only for the ISO calendar, "always"/"critical" always show it.
func formatCalendarAnnotation(id calID, show string) string {
	switch {
	case show == "never":
		return ""
	case show == "auto" && id == value.CalISO8601:
		return ""
	case show == "critical":
		return "[!u-ca=" + calendarIDString(id) + "]"
	}
	return "[u-ca=" + calendarIDString(id) + "]"
}
