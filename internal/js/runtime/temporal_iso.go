package runtime

// Shared ISO 8601 (proleptic Gregorian) calendar arithmetic for the Temporal Plain* types: pure integer
// math (Howard Hinnant's civil/days algorithms), exact and timezone-free over the ±10^8-day range.

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

type isoDate struct{ year, month, day int }

func isLeapISO(y int) bool { return (y%4 == 0 && y%100 != 0) || y%400 == 0 }

var isoDaysInMonth = [13]int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}

func daysInISOMonth(y, m int) int {
	if m == 2 && isLeapISO(y) {
		return 29
	}
	return isoDaysInMonth[m]
}

func daysInISOYear(y int) int {
	if isLeapISO(y) {
		return 366
	}
	return 365
}

// daysFromCivil returns days since 1970-01-01 for a proleptic-Gregorian date (m in 1..12).
func daysFromCivil(y, m, d int) int {
	if m <= 2 {
		y--
	}
	era := y
	if y < 0 {
		era = y - 399
	}
	era /= 400
	yoe := y - era*400
	mp := m + 9
	if m > 2 {
		mp = m - 3
	}
	doy := (153*mp+2)/5 + d - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// isoFromCivilDays is the inverse of daysFromCivil.
func isoFromCivilDays(z int) isoDate {
	z += 719468
	era := z
	if z < 0 {
		era = z - 146096
	}
	era /= 146097
	doe := z - era*146097
	yoe := (doe - doe/1460 + doe/36524 - doe/146096) / 365
	y := yoe + era*400
	doy := doe - (365*yoe + yoe/4 - yoe/100)
	mp := (5*doy + 2) / 153
	d := doy - (153*mp+2)/5 + 1
	m := mp + 3
	if mp >= 10 {
		m = mp - 9
	}
	if m <= 2 {
		y++
	}
	return isoDate{y, m, d}
}

func isValidISODate(d isoDate) bool {
	return d.month >= 1 && d.month <= 12 && d.day >= 1 && d.day <= daysInISOMonth(d.year, d.month)
}

// isoDateWithinLimits reports whether a date is in Temporal's representable range (midnight epoch-ns
// within ±8.64e21, i.e. |epochDays| ≤ 1e8 + 1).
func isoDateWithinLimits(d isoDate) bool {
	ed := daysFromCivil(d.year, d.month, d.day)
	return ed >= -100000001 && ed <= 100000000
}

// isoYearMonthWithinLimits is ISOYearMonthWithinLimits: a PlainYearMonth is bounded by its MONTH
// (-271821-04 through 275760-09), not by the date its reference day lands on.
func isoYearMonthWithinLimits(d isoDate) bool {
	switch {
	case d.year < -271821 || d.year > 275760:
		return false
	case d.year == -271821 && d.month < 4:
		return false
	case d.year == 275760 && d.month > 9:
		return false
	}
	return true
}

// regulateISODate clamps (constrain) or rejects (reject) an out-of-range month/day.
func (vm *VM) regulateISODate(d isoDate, overflow string) (isoDate, error) {
	if overflow == "reject" {
		if !isValidISODate(d) {
			return d, vm.throwRange("date out of range")
		}
		return d, nil
	}
	if d.month < 1 {
		d.month = 1
	} else if d.month > 12 {
		d.month = 12
	}
	if d.day < 1 {
		d.day = 1
	} else if dim := daysInISOMonth(d.year, d.month); d.day > dim {
		d.day = dim
	}
	return d, nil
}

// isoDayOfWeek returns the ISO weekday (Mon=1 .. Sun=7).
func isoDayOfWeek(d isoDate) int {
	w := (daysFromCivil(d.year, d.month, d.day) + 3) % 7 // epoch day 0 = Thursday = 4 → ((0+3)%7)+1
	if w < 0 {
		w += 7
	}
	return w + 1
}

func isoDayOfYear(d isoDate) int {
	return daysFromCivil(d.year, d.month, d.day) - daysFromCivil(d.year, 1, 1) + 1
}

// isoWeekOfYear returns the ISO 8601 week number and the week-numbering year.
func isoWeekOfYear(d isoDate) (week, year int) {
	dow := isoDayOfWeek(d)
	doy := isoDayOfYear(d)
	week = (doy - dow + 10) / 7
	year = d.year
	if week < 1 {
		// belongs to the last week of the previous year
		return isoWeekOfYear(isoDate{d.year - 1, 12, 31})
	}
	if week > 52 {
		// week 53 only if the year has one; otherwise it's week 1 of next year
		if week > weeksInISOYear(d.year) {
			week, year = 1, d.year+1
		}
	}
	return week, year
}

func weeksInISOYear(y int) int {
	p := func(y int) int { return (y + y/4 - y/100 + y/400) % 7 }
	if p(y) == 4 || p(y-1) == 3 {
		return 53
	}
	return 52
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}
func mod(a, b int) int {
	m := a % b
	if m != 0 && ((m < 0) != (b < 0)) {
		m += b
	}
	return m
}

func compareISO(a, b isoDate) int {
	ea, eb := daysFromCivil(a.year, a.month, a.day), daysFromCivil(b.year, b.month, b.day)
	switch {
	case ea < eb:
		return -1
	case ea > eb:
		return 1
	}
	return 0
}

// Month codes are calendar-specific (a calendar may have leap months, or a different month count), so
// they are formatted and parsed through the calendar — see calMonthCode / monthFromCode.

// formatISOYear renders an ISO year: 4 digits, or a signed 6-digit extended year outside [0,9999].
func formatISOYear(y int) string {
	if y < 0 || y > 9999 {
		sign := "+"
		if y < 0 {
			sign = "-"
			y = -y
		}
		return sign + padInt(y, 6)
	}
	return padInt(y, 4)
}

// ── ISO date/datetime string parsing ─────────────────────────────────────────────────

// isoParse holds the parsed pieces of a Temporal ISO string.
type isoParse struct {
	date      isoDate
	hasTime   bool
	time      wallTime
	hasZ      bool
	hasOffset bool
	offsetNs  int64
	offsetStr string // the raw offset substring (to check minute-precision when used as a zone)
	tzName    string // bracketed [IANA] annotation, if any
	calendar  string // [u-ca=...] annotation, default "iso8601"
}

// toTemporalCalendar validates a constructor's calendar argument: CanonicalizeCalendar, a bare
// identifier only. A property-bag calendar FIELD is more permissive (toTemporalCalendarValue, field=true).
func (vm *VM) toTemporalCalendar(v value.Value) (calID, error) {
	return vm.toTemporalCalendarValue(v, false)
}

// toTemporalCalendarValue resolves a calendar value to its stored calID. When field is true (a
// property-bag calendar field) a String may be an ISO date/time string (ParseTemporalCalendarString);
// otherwise (a constructor argument) only a bare identifier is accepted (CanonicalizeCalendar).
func (vm *VM) toTemporalCalendarValue(v value.Value, field bool) (calID, error) {
	if v == value.Undefined {
		return value.CalISO8601, nil
	}
	if v.IsObjectLike() {
		// a Temporal object's [[Calendar]]; any other object is not a valid calendar identifier.
		if cell, tag, ok := vm.anyTemporalCalendarHolder(v); ok {
			return vm.cellCalendar(cell, tag), nil
		}
		return 0, vm.throwType("calendar must be a string or a Temporal object")
	}
	// A non-string, non-object value (null/number/boolean/bigint/symbol) is a TypeError, not a
	// RangeError — only a String goes on to be parsed/canonicalized.
	if !v.IsString() && !v.IsStringConst() {
		return 0, vm.throwType("calendar must be a string or a Temporal object")
	}
	s := vm.toString(v)
	if s == "" {
		return 0, vm.throwRange("invalid calendar identifier ''")
	}
	if field {
		return vm.parseCalendarFieldString(s)
	}
	return vm.toTemporalCalendarString(s)
}

// isoDateTimeRe matches the DateTime production loosely (range checks are left to parseISODateTime) but
// STRICTLY on separator shape: ISO 8601 forbids mixing extended and basic formats, so "2025-0101" and
// "00:0000" are not dates or times. That needs one alternation per component, so the date and the time
// each capture through two mutually exclusive branches:
//
//	1 year | 2,3 extended month,day | 4,5 basic month,day | 6 hour
//	7,8,9 extended minute,second,fraction | 10,11,12 basic minute,second,fraction
//	13 offset-or-Z | 14 annotations
//
// The offset is separator-checked by utcOffsetRe once captured.
var isoDateTimeRe = regexp.MustCompile(`^([+-]\d{6}|\d{4})(?:-(\d{2})-(\d{2})|(\d{2})(\d{2}))` +
	`(?:[Tt ](\d{2})(?::(\d{2})(?::(\d{2})(?:[.,](\d{1,9}))?)?|(\d{2})(?:(\d{2})(?:[.,](\d{1,9}))?)?)?)?` +
	`([Zz]|[+-]\d{2}(?::?\d{2}(?::?\d{2}(?:[.,]\d{1,9})?)?)?)?((?:\[[^\]]*\])*)$`)

// isoDateTimeSyntaxRe answers "does the DateTime production MATCH?": the grammar pins DateMonth to
// 01-12, DateDay to 01-31 and TimeHour to 00-23 (TimeSecond admits 60). Callers that must tell "not a
// date-time at all" from "invalid" need it: the loose form reads the basic time "152330-08" as the date
// 1523-30-08.
var isoDateTimeSyntaxRe = regexp.MustCompile(`^(?:[+-]\d{6}|\d{4})` +
	`(?:-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12]\d|3[01])|(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01]))` +
	`(?:[Tt ](?:[01]\d|2[0-3])(?::[0-5]\d(?::(?:[0-5]\d|60)(?:[.,]\d{1,9})?)?|[0-5]\d(?:(?:[0-5]\d|60)(?:[.,]\d{1,9})?)?)?)?` +
	`(?:[Zz]|[+-]\d{2}(?::?\d{2}(?::?\d{2}(?:[.,]\d{1,9})?)?)?)?(?:\[[^\]]*\])*$`)

// parseISODateTime is ParseISODateTime: it validates the GRAMMAR and calendar-date semantics but NOT the
// representable range, which every caller draws differently (PlainDate bounds at NOON, PlainYearMonth
// by its MONTH, PlainTime and a [Zone] annotation discard the date).
func (vm *VM) parseISODateTime(s string) (isoParse, error) {
	var p isoParse
	p.calendar = "iso8601"
	m := isoDateTimeRe.FindStringSubmatch(s)
	if m == nil {
		return p, vm.throwRange("invalid ISO 8601 string")
	}
	atoi := func(x string) int { n, _ := strconv.Atoi(strings.TrimPrefix(x, "+")); return n }
	// Each component came through one of two mutually exclusive branches (extended vs basic format);
	// exactly one of the pair is non-empty.
	either := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	month, day := either(m[2], m[4]), either(m[3], m[5])
	minute, second, frac := either(m[7], m[10]), either(m[8], m[11]), either(m[9], m[12])
	p.date = isoDate{atoi(m[1]), atoi(month), atoi(day)}
	if m[6] != "" {
		p.hasTime = true
		p.time.hour = atoi(m[6])
		if minute != "" {
			p.time.minute = atoi(minute)
		}
		if second != "" {
			p.time.second = atoi(second)
		}
		if frac != "" {
			frac += strings.Repeat("0", 9-len(frac))
			p.time.ms = atoi(frac[0:3])
			p.time.us = atoi(frac[3:6])
			p.time.ns = atoi(frac[6:9])
		}
		if p.time.second == 60 {
			p.time.second = 59 // leap second → clamp
		}
	}
	if off := m[13]; off != "" {
		if off == "Z" || off == "z" {
			p.hasZ = true
		} else {
			if !utcOffsetRe.MatchString(off) { // reject inconsistent separators / out-of-range fields
				return p, vm.throwRange("invalid UTC offset '" + off + "'")
			}
			p.hasOffset = true
			p.offsetStr = off
			p.offsetNs = parseOffsetNs(off)
		}
	}
	// bracketed annotations (RFC 9557): an optional time-zone annotation, then [key=value] pairs, each
	// optionally critical ("!"). Enforce: ≤1 time-zone annotation; lowercase key-value keys; an
	// unrecognized critical annotation is rejected; >1 calendar annotation is rejected if any is critical.
	if err := vm.parseAnnotations(m[14], &p); err != nil {
		return p, err
	}
	// A UTC offset may only follow a TIME (the grammar attaches DateTimeUTCOffset to Time), so a date-only
	// string carrying one, including the Z designator, is not a valid Temporal string.
	if (p.hasOffset || p.hasZ) && !p.hasTime {
		return p, vm.throwRange("a UTC offset or Z designator requires a time")
	}
	// The extended-year form "-000000" (negative-sign zero) is invalid; "+000000"/"0000" (year 0) is fine.
	if strings.HasPrefix(m[1], "-") && p.date.year == 0 {
		return p, vm.throwRange("the extended year -000000 is not allowed")
	}
	if !isValidISODate(p.date) {
		return p, vm.throwRange("date out of range")
	}
	if p.hasTime && !isValidTime(p.time) {
		return p, vm.throwRange("time out of range")
	}
	return p, nil
}

// parseAnnotations validates and applies the RFC 9557 bracketed annotation run onto p (tzName +
// calendar). The grammar: an optional leading time-zone annotation [Zone], then [key=value] pairs;
// each may carry a leading "!" critical flag.
func (vm *VM) parseAnnotations(raw string, p *isoParse) error {
	tzCount, calCount := 0, 0
	calCritical := false
	for _, b := range bracketAnnotations(raw) {
		critical := false
		if rest, ok := strings.CutPrefix(b, "!"); ok {
			critical, b = true, rest
		}
		key, val, isKV := strings.Cut(b, "=")
		if !isKV { // a bare annotation is the time-zone annotation
			tzCount++
			if tzCount > 1 {
				return vm.throwRange("more than one time-zone annotation is not allowed")
			}
			// A TimeZoneIdentifier is a TimeZoneIANAName (components start with Alpha, "." or "_") or a
			// TimeZoneUTCOffsetName (hours and minutes only), so an identifier beginning with a sign MUST be
			// the offset form: "[-07:00:01]" is a syntax error for every caller.
			if b != "" && (b[0] == '+' || b[0] == '-') && !minutePrecisionOffsetRe.MatchString(b) {
				return vm.throwRange("invalid time-zone annotation: " + b)
			}
			p.tzName = b
			continue
		}
		if !isAnnotationKey(key) { // AnnotationKey must be lowercase (capitalized/invalid → reject)
			return vm.throwRange("invalid annotation key: " + key)
		}
		if key == "u-ca" {
			if calCount == 0 {
				p.calendar = val
			}
			calCount++
			calCritical = calCritical || critical
			continue
		}
		if critical { // an unrecognized annotation with the critical flag must be rejected
			return vm.throwRange("unrecognized critical annotation: " + key)
		}
		// a non-critical unrecognized annotation is ignored
	}
	if calCount > 1 && calCritical {
		return vm.throwRange("more than one calendar annotation is not allowed when any is critical")
	}
	return nil
}

// parseAnnotationCalendar validates a bracketed annotation run (per RFC 9557) and returns its calendar
// id — for the YearMonth/MonthDay parsers, which only need the calendar from the annotations.
func (vm *VM) parseAnnotationCalendar(raw string) (string, error) {
	tmp := isoParse{calendar: "iso8601"}
	if err := vm.parseAnnotations(raw, &tmp); err != nil {
		return "", err
	}
	return tmp.calendar, nil
}

// isAnnotationKey reports whether k is a valid RFC 9557 AnnotationKey:
//
//	AKeyLeadingChar ::: LowercaseAlpha | _
//	AKeyChar        ::: AKeyLeadingChar | DecimalDigit | -
//
// "_" is a LEADING char, not merely a continuation one.
func isAnnotationKey(k string) bool {
	if k == "" {
		return false
	}
	for i, c := range k {
		switch {
		case c >= 'a' && c <= 'z', c == '_':
		case i > 0 && (c >= '0' && c <= '9' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// bracketAnnotations splits a run of "[...]" groups into their contents.
func bracketAnnotations(s string) []string {
	var out []string
	for len(s) > 0 {
		i := strings.IndexByte(s, ']')
		if i < 0 || s[0] != '[' {
			break
		}
		out = append(out, s[1:i])
		s = s[i+1:]
	}
	return out
}

// utcOffsetRe matches a ParseDateTimeUTCOffset string: a required sign, then ±HH, ±HH:MM/±HHMM, or
// ±HH:MM:SS/±HHMMSS (with optional fractional seconds). The ':' separators must be all-or-nothing.
// The hour is the grammar's `Hour ::: 0 Digit | 1 Digit | 20 | 21 | 22 | 23`, so "+24:00" is a RangeError.
var utcOffsetRe = regexp.MustCompile(`^[+\-\x{2212}](?:[01]\d|2[0-3])(:[0-5]\d(:[0-5]\d([.,]\d{1,9})?)?|[0-5]\d([0-5]\d([.,]\d{1,9})?)?)?$`)

// minutePrecisionOffsetRe matches an offset usable as a time-zone identifier: ±HH, ±HH:MM or ±HHMM —
// a seconds component (sub-minute precision) is not allowed for a time-zone offset.
var minutePrecisionOffsetRe = regexp.MustCompile(`^[+\-\x{2212}](?:[01]\d|2[0-3])(:?[0-5]\d)?$`)

// toOffsetString is the spec ToPrimitiveAndRequireString + ParseDateTimeUTCOffset for a property-bag
// `offset` field: it must coerce to a String (else TypeError) in a valid offset format (else RangeError).
func (vm *VM) toOffsetString(v value.Value) (string, error) {
	p, err := vm.toPrimitiveErr(v, hintString)
	if err != nil {
		return "", err
	}
	if !p.IsString() && !p.IsStringConst() {
		return "", vm.throwType("offset must be a string")
	}
	s := vm.toString(p)
	if !utcOffsetRe.MatchString(s) {
		return "", vm.throwRange("invalid offset string '" + s + "'")
	}
	return s, nil
}

// parseOffsetNs parses a UTC offset like "+05:30" / "-0800" / "+01:00:00.5" into signed nanoseconds.
func parseOffsetNs(s string) int64 {
	sign := int64(1)
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "−") {
		sign = -1
	}
	body := strings.NewReplacer(":", "", "+", "", "-", "", "−", "").Replace(s)
	var h, mi, sec int64
	if len(body) >= 2 {
		h, _ = strconv.ParseInt(body[0:2], 10, 64)
	}
	if len(body) >= 4 {
		mi, _ = strconv.ParseInt(body[2:4], 10, 64)
	}
	if len(body) >= 6 {
		sec, _ = strconv.ParseInt(body[4:6], 10, 64)
	}
	ns := (h*3600 + mi*60 + sec) * 1_000_000_000
	if dot := strings.IndexAny(s, ".,"); dot >= 0 {
		frac := s[dot+1:]
		frac = (frac + strings.Repeat("0", 9))[:9]
		f, _ := strconv.ParseInt(frac, 10, 64)
		ns += f
	}
	return sign * ns
}

// anyTemporalCalendarHolder reports whether v is a Temporal type that carries a [[Calendar]], returning
// its internal cell and the tag that says where in the cell the calendar id lives.
func (vm *VM) anyTemporalCalendarHolder(v value.Value) (uint32, uint8, bool) {
	for _, tag := range []uint8{value.TagTemporalDate, value.TagTemporalDateTime, value.TagTemporalYearMonth, value.TagTemporalMonthDay, value.TagTemporalZonedDateTime} {
		if cell, ok := vm.temporalCell(v, tag); ok {
			return cell, tag, true
		}
	}
	return 0, 0, false
}

// cellCalendar reads the calID field of a calendar-carrying Temporal cell (the offset is per-type).
func (vm *VM) cellCalendar(cell uint32, tag uint8) calID {
	switch tag {
	case value.TagTemporalDate:
		return calID(vm.readI32(cell, value.DateCalOff))
	case value.TagTemporalDateTime:
		return calID(vm.readI32(cell, value.DTCalOff))
	case value.TagTemporalYearMonth:
		return calID(vm.readI32(cell, value.YMCalOff))
	case value.TagTemporalMonthDay:
		return calID(vm.readI32(cell, value.MDCalOff))
	case value.TagTemporalZonedDateTime:
		return calID(vm.readI32(cell, value.ZDTCalOff))
	}
	return value.CalISO8601
}
