package runtime

// Legacy Date.parse. ES2024 21.4.3.2 requires the Date Time String Format (parseISODate, date.go) and
// then says: "If the String does not conform to that format the function may fall back to any
// implementation-specific heuristics or implementation-specific date formats." There is no spec to
// follow here, only interop: the two reference engines run the same design, and this is a port of it.
//
// The design: a tokenizer over numbers / words / punctuation feeds three composers — calendar fields,
// clock fields, zone offset — through one loop that decides what each number is from what has already
// been filled in. Ahead of the loop sits a permissive ISO-ish prefix pass; when the string stops
// looking ISO the pass hands its first unconsumed token to the loop, which carries on with whatever
// the composers already hold. That handoff is the whole reason "2020-01-01 00:00:00" works: the
// prefix pass takes the date, the loop takes the clock.

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// ── tokens ───────────────────────────────────────────────────────────────────────────

type dateTokenKind uint8

const (
	dtEnd dateTokenKind = iota
	dtNumber
	dtSymbol     // one of : - + . )
	dtKeyword    // a word that the keyword table recognises, or not (dkNone)
	dtWhitespace // one or more JS whitespace code points
	dtOther      // anything else, including a balanced (comment)
)

// keyword classes.
const (
	dkNone = iota
	dkMonth
	dkAMPM    // value is the hour offset added after hour %= 12
	dkZone    // value is a whole-hour UTC offset
	dkTimeSep // a bare "t"
)

type dateToken struct {
	kind  dateTokenKind
	num   int    // dtNumber, saturating — every consumer range-checks
	text  string // dtNumber: the digits exactly as written (length and padding both matter)
	sym   byte   // dtSymbol
	kw    int    // dtKeyword class
	kwVal int    // dtKeyword payload
	kwLen int    // dtKeyword: length of the whole word, not of the matched prefix
}

func (t dateToken) isNumber() bool           { return t.kind == dtNumber }
func (t dateToken) isSymbol(c byte) bool     { return t.kind == dtSymbol && t.sym == c }
func (t dateToken) isSign() bool             { return t.kind == dtSymbol && (t.sym == '+' || t.sym == '-') }
func (t dateToken) isFixedNumber(n int) bool { return t.kind == dtNumber && len(t.text) == n }

// isKeywordZ is the single-letter "z", the only zone name allowed to follow a bare seconds field.
func (t dateToken) isKeywordZ() bool {
	return t.kind == dtKeyword && t.kw == dkZone && t.kwVal == 0 && t.kwLen == 1
}

// The keyword table. A word matches on its first three letters, lowercased; a longer word is only
// allowed to match a MONTH (so "January" is January but "gmtfoo" is not GMT). The named zones are the
// US abbreviations both engines carry — no more, because a name nobody agrees on is worse than none.
var dateKeywords = []struct {
	prefix string
	kind   int
	val    int
}{
	{"jan", dkMonth, 1}, {"feb", dkMonth, 2}, {"mar", dkMonth, 3}, {"apr", dkMonth, 4},
	{"may", dkMonth, 5}, {"jun", dkMonth, 6}, {"jul", dkMonth, 7}, {"aug", dkMonth, 8},
	{"sep", dkMonth, 9}, {"oct", dkMonth, 10}, {"nov", dkMonth, 11}, {"dec", dkMonth, 12},
	{"am", dkAMPM, 0}, {"pm", dkAMPM, 12},
	{"ut", dkZone, 0}, {"utc", dkZone, 0}, {"z", dkZone, 0}, {"gmt", dkZone, 0},
	{"cdt", dkZone, -5}, {"cst", dkZone, -6}, {"edt", dkZone, -4}, {"est", dkZone, -5},
	{"mdt", dkZone, -6}, {"mst", dkZone, -7}, {"pdt", dkZone, -7}, {"pst", dkZone, -8},
	{"t", dkTimeSep, 0},
}

func lookupDateKeyword(word string, length int) (kind, val int) {
	prefix := strings.ToLower(word)
	if len(prefix) > 3 {
		prefix = prefix[:3]
	}
	for _, k := range dateKeywords {
		if k.prefix == prefix && (length <= 3 || k.kind == dkMonth) {
			return k.kind, k.val
		}
	}
	return dkNone, 0
}

// ── scanner ──────────────────────────────────────────────────────────────────────────

// dateScanner tokenizes over runes, not bytes: a word is "runes from 'A' up that are not whitespace",
// and U+00A0 is both above 'A' and whitespace, so the two tests have to see whole code points.
type dateScanner struct {
	r      []rune
	pos    int
	peeked dateToken
	valid  bool
}

func (sc *dateScanner) peek() dateToken {
	if !sc.valid {
		sc.peeked, sc.valid = sc.scan(), true
	}
	return sc.peeked
}

func (sc *dateScanner) next() dateToken {
	t := sc.peek()
	sc.valid = false
	return t
}

// skipSymbol consumes the next token only if it is that symbol — the conditional consume the loop
// below is written in terms of.
func (sc *dateScanner) skipSymbol(c byte) bool {
	if sc.peek().isSymbol(c) {
		sc.valid = false
		return true
	}
	return false
}

func (sc *dateScanner) scan() dateToken {
	if sc.pos >= len(sc.r) {
		return dateToken{kind: dtEnd}
	}
	c := sc.r[sc.pos]
	if c >= '0' && c <= '9' {
		start := sc.pos
		n := 0
		for sc.pos < len(sc.r) && sc.r[sc.pos] >= '0' && sc.r[sc.pos] <= '9' {
			if n < 1<<40 { // saturate rather than wrap; a value this large fails every range check
				n = n*10 + int(sc.r[sc.pos]-'0')
			}
			sc.pos++
		}
		return dateToken{kind: dtNumber, num: n, text: string(sc.r[start:sc.pos])}
	}
	switch c {
	case ':', '-', '+', '.', ')':
		sc.pos++
		return dateToken{kind: dtSymbol, sym: byte(c)}
	}
	if c >= 'A' && !value.IsJSWhiteSpace(c) {
		start := sc.pos
		for sc.pos < len(sc.r) && sc.r[sc.pos] >= 'A' && !value.IsJSWhiteSpace(sc.r[sc.pos]) {
			sc.pos++
		}
		word := string(sc.r[start:sc.pos])
		kind, val := lookupDateKeyword(word, sc.pos-start)
		return dateToken{kind: dtKeyword, kw: kind, kwVal: val, kwLen: sc.pos - start}
	}
	if value.IsJSWhiteSpace(c) {
		for sc.pos < len(sc.r) && value.IsJSWhiteSpace(sc.r[sc.pos]) {
			sc.pos++
		}
		return dateToken{kind: dtWhitespace}
	}
	if c == '(' { // a parenthesised comment — "(Central Standard Time)" — nests, and is skipped whole
		depth := 0
		for sc.pos < len(sc.r) {
			switch sc.r[sc.pos] {
			case '(':
				depth++
			case ')':
				depth--
			}
			sc.pos++
			if depth == 0 {
				break
			}
		}
		return dateToken{kind: dtOther}
	}
	sc.pos++
	return dateToken{kind: dtOther}
}

// readMilliseconds turns a fraction-of-a-second digit run into milliseconds: the first three digits,
// right-padded with zeros. ".5" is 500ms and ".123456" is 123ms — the spec format's exactly-three
// digits is one point on that scale, not the only one.
func readMilliseconds(t dateToken) int {
	d := t.text
	switch {
	case len(d) < 3:
		d += strings.Repeat("0", 3-len(d))
	case len(d) > 3:
		d = d[:3]
	}
	n, _ := strconv.Atoi(d)
	return n
}

// ── composers ────────────────────────────────────────────────────────────────────────

func inRange(x, lo, hi int) bool { return x >= lo && x <= hi }
func isDayNumber(x int) bool     { return inRange(x, 1, 31) }

// dayComposer collects up to three bare numbers plus an optional month NAME, and only decides at the
// end which is the year: with no name, a leading value that cannot be a day of the month means the
// string was Y-M-D, otherwise it was M/D/Y. That single test is what separates "2020/01/02" from
// "01/02/2020".
type dayComposer struct {
	comp  [3]int
	n     int
	named int  // 1..12 from a month name, 0 = none
	iso   bool // the prefix pass consumed a complete ISO date: no two-digit-year folding
}

func (d *dayComposer) add(n int) bool {
	if d.n >= 3 {
		return false
	}
	d.comp[d.n] = n
	d.n++
	return true
}

func (d *dayComposer) write() (year, month, day int, ok bool) {
	if d.n < 1 {
		return 0, 0, 0, false
	}
	for d.n < 3 { // a missing month or day is 1; a missing year is 0, which folds to 2000 below
		d.comp[d.n] = 1
		d.n++
	}
	if d.named == 0 {
		if d.iso || !isDayNumber(d.comp[0]) {
			year, month, day = d.comp[0], d.comp[1], d.comp[2]
		} else {
			month, day, year = d.comp[0], d.comp[1], d.comp[2]
		}
	} else {
		month = d.named
		if !isDayNumber(d.comp[0]) { // "2020 Jan 2"
			year, day = d.comp[0], d.comp[1]
		} else { // "Jan 2 2020" and "2 Jan 2020" both land here
			day, year = d.comp[0], d.comp[1]
		}
	}
	if !d.iso { // the legacy two-digit year: 0..49 is 20xx, 50..99 is 19xx
		if inRange(year, 0, 49) {
			year += 2000
		} else if inRange(year, 50, 99) {
			year += 1900
		}
	}
	if !inRange(month, 1, 12) || !isDayNumber(day) {
		return 0, 0, 0, false
	}
	return year, month, day, true
}

// timeComposer collects hour, minute, second, millisecond in order. isExpecting answers "could this
// number be the NEXT clock field?", which is how a trailing number is told from a year.
type timeComposer struct {
	comp   [4]int
	n      int
	hourOf int // AM/PM hour offset, -1 = none
}

func (t *timeComposer) isExpecting(n int) bool {
	return (t.n == 1 && inRange(n, 0, 59)) || (t.n == 2 && inRange(n, 0, 59)) ||
		(t.n == 3 && inRange(n, 0, 999))
}

func (t *timeComposer) add(n int) bool {
	if t.n >= 4 {
		return false
	}
	t.comp[t.n] = n
	t.n++
	return true
}

func (t *timeComposer) addFinal(n int) bool {
	if !t.add(n) {
		return false
	}
	for t.n < 4 {
		t.comp[t.n] = 0
		t.n++
	}
	return true
}

func (t *timeComposer) write() (h, m, s, ms int, ok bool) {
	for t.n < 4 {
		t.comp[t.n] = 0
		t.n++
	}
	h, m, s, ms = t.comp[0], t.comp[1], t.comp[2], t.comp[3]
	if t.hourOf >= 0 {
		if !inRange(h, 0, 12) {
			return 0, 0, 0, 0, false
		}
		h = h%12 + t.hourOf
	}
	if !inRange(h, 0, 23) || !inRange(m, 0, 59) || !inRange(s, 0, 59) || !inRange(ms, 0, 999) {
		// 24:00:00.000 is the one reading past 23, and only when it is exactly midnight.
		if h != 24 || m != 0 || s != 0 || ms != 0 {
			return 0, 0, 0, 0, false
		}
	}
	return h, m, s, ms, true
}

// zoneComposer accumulates a UTC offset from either a name ("GMT", "PST") or a sign plus digits.
// An absent offset is not zero — it means the wall clock is LOCAL, which write() reports separately.
type zoneComposer struct {
	sign int // 0 = nothing seen
	hour int // -1 = not yet known
	min  int // -1 = not yet known
}

func (z *zoneComposer) set(hours int) {
	z.sign = 1
	if hours < 0 {
		z.sign, hours = -1, -hours
	}
	z.hour, z.min = hours, 0
}

func (z *zoneComposer) isExpecting(n int) bool { return z.hour >= 0 && z.min < 0 && inRange(n, 0, 59) }
func (z *zoneComposer) isUTC() bool            { return z.hour == 0 && z.min == 0 }

func (z *zoneComposer) write() (offsetSeconds int, known bool) {
	if z.sign == 0 {
		return 0, false
	}
	h, m := z.hour, z.min
	if h < 0 {
		h = 0
	}
	if m < 0 {
		m = 0
	}
	total := h*3600 + m*60
	if z.sign < 0 {
		total = -total
	}
	return total, true
}

// ── the ISO-ish prefix pass ──────────────────────────────────────────────────────────

// parseES5Prefix consumes a leading [±YYYYYY|YYYY][-MM[-DD]][T HH:mm[:ss[.sss…]][Z|±hh:mm|±hhmm]].
// It is deliberately more permissive than the spec format parseISODate implements (any fraction
// length, the "hhmm" offset spelling), because those are the shapes both engines accept here.
//
// It returns the first token it did NOT consume — the loop below resumes from that token with the
// composers as they stand, which is how a date parsed here can be finished by a clock parsed there.
// ok=false means the string is definitively not a date and nothing further should be tried.
func parseES5Prefix(sc *dateScanner, day *dayComposer, tm *timeComposer, z *zoneComposer) (dateToken, bool) {
	invalid := dateToken{kind: dtEnd}
	if sc.peek().isSign() {
		// An expanded year needs exactly six digits after the sign; anything else and the sign token
		// itself goes back to the loop (where it may still be a zone offset).
		sign := sc.next()
		if !sc.peek().isFixedNumber(6) {
			return sign, true
		}
		year := sc.next().num
		if sign.sym == '-' && year == 0 {
			return sign, true // "-000000" is not a year
		}
		if sign.sym == '-' {
			year = -year
		}
		day.add(year)
	} else if sc.peek().isFixedNumber(4) {
		day.add(sc.next().num)
	} else {
		return sc.next(), true
	}
	if sc.skipSymbol('-') {
		if !sc.peek().isFixedNumber(2) || !inRange(sc.peek().num, 1, 12) {
			return sc.next(), true
		}
		day.add(sc.next().num)
		if sc.skipSymbol('-') {
			if !sc.peek().isFixedNumber(2) || !isDayNumber(sc.peek().num) {
				return sc.next(), true
			}
			day.add(sc.next().num)
		}
	}
	if sc.peek().kind != dtKeyword || sc.peek().kw != dkTimeSep {
		if sc.peek().kind != dtEnd {
			return sc.next(), true // e.g. the space in "2020-01-01 00:00:00"
		}
	} else {
		sc.next() // the "T"
		if !sc.peek().isFixedNumber(2) || !inRange(sc.peek().num, 0, 24) {
			return invalid, false
		}
		hour24 := sc.peek().num == 24 // 24:00[:00[.000]] and nothing else starting with 24
		tm.add(sc.next().num)
		if !sc.skipSymbol(':') {
			return invalid, false
		}
		if !sc.peek().isFixedNumber(2) || !inRange(sc.peek().num, 0, 59) || (hour24 && sc.peek().num > 0) {
			return invalid, false
		}
		tm.add(sc.next().num)
		if sc.skipSymbol(':') {
			if !sc.peek().isFixedNumber(2) || !inRange(sc.peek().num, 0, 59) || (hour24 && sc.peek().num > 0) {
				return invalid, false
			}
			tm.add(sc.next().num)
			if sc.skipSymbol('.') {
				if !sc.peek().isNumber() || (hour24 && sc.peek().num > 0) {
					return invalid, false
				}
				tm.addFinal(readMilliseconds(sc.next()))
			}
		}
		if sc.peek().isKeywordZ() {
			sc.next()
			z.set(0)
		} else if sc.peek().isSign() {
			neg := sc.next().sym == '-'
			z.sign = 1
			if neg {
				z.sign = -1
			}
			if sc.peek().isFixedNumber(4) { // the "hhmm" spelling
				hm := sc.next().num
				z.hour, z.min = hm/100, hm%100
			} else {
				if !sc.peek().isFixedNumber(2) {
					return invalid, false
				}
				z.hour = sc.next().num
				if !sc.skipSymbol(':') || !sc.peek().isFixedNumber(2) {
					return invalid, false
				}
				z.min = sc.next().num
			}
			if !inRange(z.hour, 0, 23) || !inRange(z.min, 0, 59) {
				return invalid, false // an out-of-range offset is not a date, here as in the spec format
			}
		}
		if sc.peek().kind != dtEnd {
			return invalid, false
		}
	}
	// A complete ISO date: no two-digit-year folding, and an offsetless DATE-ONLY form is UTC.
	if z.sign == 0 && tm.n == 0 {
		z.set(0)
	}
	day.iso = true
	return dateToken{kind: dtEnd}, true
}

// ── the token loop ───────────────────────────────────────────────────────────────────

// parseLegacyDate is the whole fallback: the prefix pass, then one pass over the remaining tokens.
// It returns NaN for anything it cannot read as a date.
func (vm *VM) parseLegacyDate(s string) float64 {
	sc := &dateScanner{r: []rune(s)}
	var day dayComposer
	var tm timeComposer
	var z zoneComposer
	tm.hourOf, z.hour, z.min = -1, -1, -1

	token, ok := parseES5Prefix(sc, &day, &tm, &z)
	if !ok {
		return math.NaN()
	}
	// A number has been read: from here on a stray word, sign or ')' is garbage rather than decoration,
	// which is what stops "Wed Jan 01 2020 xyz" while still allowing "Wed Jan 01 2020".
	hasNumber := day.n > 0

	for ; token.kind != dtEnd; token = sc.next() {
		switch {
		case token.isNumber():
			hasNumber = true
			n := token.num
			switch {
			case sc.skipSymbol(':'):
				if sc.skipSymbol(':') { // "hh::ss" — the minute is elided
					if tm.n != 0 {
						return math.NaN()
					}
					tm.add(n)
					tm.add(0)
				} else {
					if !tm.add(n) {
						return math.NaN()
					}
					sc.skipSymbol('.') // "12:.5" — tolerated, and ignored
				}
			case sc.skipSymbol('.') && tm.isExpecting(n):
				tm.add(n)
				if !sc.peek().isNumber() {
					return math.NaN()
				}
				tm.addFinal(readMilliseconds(sc.next()))
			case z.isExpecting(n):
				z.min = n
			case tm.isExpecting(n):
				tm.addFinal(n)
				// A clock has to end at the end of the string, at whitespace, at "z", or at the sign
				// of an offset — a bare number after it means the string was never a time at all.
				if p := sc.peek(); p.kind != dtEnd && p.kind != dtWhitespace && !p.isKeywordZ() && !p.isSign() {
					return math.NaN()
				}
			default:
				if !day.add(n) {
					return math.NaN()
				}
				sc.skipSymbol('-') // "1-Jan-2000"
			}

		case token.kind == dtKeyword:
			switch {
			case token.kw == dkAMPM && tm.n != 0:
				tm.hourOf = token.kwVal
			case token.kw == dkMonth:
				day.named = token.kwVal
				sc.skipSymbol('-')
			case token.kw == dkZone:
				// The name fixes the offset; a sign right after it ("GMT-0600", "UTC-8") is picked up
				// by the sign case below, which is reachable precisely because a named zone leaves the
				// composer at UTC.
				z.set(token.kwVal)
			default:
				// An unrecognised word ("Wednesday", "Xyz"): decoration before the first number,
				// garbage after it. It must also not run straight into a number.
				if hasNumber || sc.peek().isNumber() {
					return math.NaN()
				}
			}

		case token.isSign() && (z.isUTC() || tm.n != 0):
			// A UTC offset, and only after a zone name or a clock — otherwise a leading "-" is part of
			// the date, not an offset.
			if token.sym == '-' {
				z.sign = -1
			} else {
				z.sign = 1
			}
			n, digits := 0, 0
			if sc.peek().isNumber() {
				t := sc.next()
				n, digits = t.num, len(t.text)
			}
			hasNumber = true
			switch {
			case sc.peek().isSymbol(':'): // "+05:30" — the minute arrives as its own number
				z.hour, z.min = n, -1
			case digits == 1 || digits == 2: // "GMT-8"
				z.hour, z.min = n, 0
			case digits == 3 || digits == 4: // "GMT+0530"
				z.hour, z.min = n/100, n%100
			default:
				return math.NaN() // no reading for "GMT-12345", or for a bare sign
			}

		case (token.isSign() || token.isSymbol(')')) && hasNumber:
			return math.NaN()
		}
	}

	year, month, dayOfMonth, dayOK := day.write()
	if !dayOK {
		return math.NaN()
	}
	h, mi, se, ms, timeOK := tm.write()
	if !timeOK {
		return math.NaN()
	}
	offsetSeconds, zoneKnownHere := z.write()
	wall := makeDate(makeDay(float64(year), float64(month-1), float64(dayOfMonth)),
		makeTime(float64(h), float64(mi), float64(se), float64(ms)))
	if zoneKnownHere {
		return timeClip(wall - float64(offsetSeconds)*1000)
	}
	return timeClip(vm.utcFromLocal(wall)) // no offset anywhere in the string: the clock was local
}
