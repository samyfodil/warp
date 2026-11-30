package runtime

// Time-zone support for Temporal.ZonedDateTime / Temporal.Now. Named IANA zones resolve through Go's
// time package; importing time/tzdata embeds the IANA database so this works without OS tzdata files.
// Offset zones ("+05:30") have a constant offset. UTC is the trivial zero-offset zone.

import (
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // embed the IANA tz database

	"github.com/samyfodil/warp/internal/value"
)

// offsetZoneRe matches an OFFSET time-zone identifier: a sign, a two-digit hour, and an optional
// two-digit minute (with or without the colon). The hour and minute ranges are part of the grammar:
// "+24" and "-2400" name no offset.
var offsetZoneRe = regexp.MustCompile(`^[+-](?:[01]\d|2[0-3])(?::?[0-5]\d)?$`)

// canonicalTimeZone validates a time-zone identifier and returns its canonical form (or ok=false).
//
// "Canonical form" is the canonical SPELLING, not the primary identifier: ECMA-402 matches a named
// identifier ASCII-case-insensitively but reports a Link name unchanged ("us/eastern" → "US/Eastern").
// Folding to the primary happens only where the spec compares two zones; see primaryTimeZone.
// The spelling table is required because time.LoadLocation is case-sensitive.
func canonicalTimeZone(id string) (string, bool) {
	if id == "" {
		return "", false // time.LoadLocation("") quirkily returns UTC; an empty id is not a zone
	}
	if offsetZoneRe.MatchString(id) {
		ns := parseOffsetNs(id)
		return formatOffsetNs(ns, false), true
	}
	if canon, ok := ianaTZSpelling()[asciiLower(id)]; ok {
		return canon, true
	}
	// Not a name the generated tzdata table knows. Fall back to the Go database so an identifier added
	// by a newer toolchain than the pinned tzdata release still resolves (exact spelling only).
	//
	// Only for a name spelled the way an IANA identifier is: time.LoadLocation opens a file in the HOST's
	// zoneinfo directory, and a case-insensitive, Unicode-folding filesystem (APFS folds "ß" to "ss")
	// would accept an identifier the spec requires be rejected. asciiLower keeps non-ASCII spellings out
	// of the table lookup; this keeps them off the filesystem.
	if !isIANATZSpelling(id) {
		return "", false
	}
	if _, err := loadLocation(id); err == nil {
		return id, true
	}
	return "", false
}

// isIANATZSpelling reports whether id uses only the characters an IANA time-zone identifier is made
// of. It is a spelling test, not a validity test — the load below decides whether the zone exists.
func isIANATZSpelling(id string) bool {
	for i := 0; i < len(id); i++ {
		switch c := id[i]; {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '/', c == '_', c == '-', c == '+', c == '.':
		default:
			return false
		}
	}
	return true
}

// asciiLower lowercases A-Z and nothing else: strings.ToLower is Unicode-aware and folds U+0130 onto
// "i", so "Europe/İstanbul" would match Europe/Istanbul.
func asciiLower(s string) string {
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

// primaryTimeZone returns the primary identifier for a canonically-spelled time-zone identifier: the
// Zone an IANA Link points at, with Etc/UTC, Etc/GMT and GMT folded to UTC per
// AvailableNamedTimeZoneIdentifiers. Two identifiers name the same zone iff their primaries are equal,
// which is what TimeZoneEquals (and hence ZonedDateTime.equals / until / since) compares.
func primaryTimeZone(id string) string {
	if p, ok := ianaTZPrimary()[id]; ok {
		return p
	}
	return id
}

// loadLocation is time.LoadLocation memoized: LoadLocation does not cache and re-parses the whole
// zoneinfo entry per call, and timeZoneTransition calls tzOffsetNs up to ~220k times per scan. A
// *time.Location is immutable, so one process-wide cache is safe.
var (
	tzLocMu    sync.Mutex
	tzLocCache = map[string]*time.Location{}
)

// The lookup goes through the PRIMARY identifier: a Link and its Zone are the same zone and must report
// the same offset at every instant. time.LoadLocation searches the HOST's zoneinfo directory before the
// embedded database, and hosts that drop the backward Links would resolve the two spellings from
// different tzdata releases (Africa/Asmara vs Africa/Asmera disagree before 1936).
func loadLocation(id string) (*time.Location, error) {
	id = primaryTimeZone(id)
	tzLocMu.Lock()
	loc, ok := tzLocCache[id]
	tzLocMu.Unlock()
	if ok {
		if loc == nil {
			return nil, errUnknownZone
		}
		return loc, nil
	}
	loc, err := time.LoadLocation(id)
	if err != nil {
		loc = nil
	}
	tzLocMu.Lock()
	tzLocCache[id] = loc
	tzLocMu.Unlock()
	if loc == nil {
		return nil, errUnknownZone
	}
	return loc, nil
}

var errUnknownZone = errors.New("unknown time zone")

// tzOffsetNs returns the UTC offset (nanoseconds) of zone `id` at the given epoch nanoseconds.
func tzOffsetNs(id string, epochNs *big.Int) int64 {
	if id == "UTC" {
		return 0
	}
	if offsetZoneRe.MatchString(id) {
		return parseOffsetNs(id)
	}
	loc, err := loadLocation(id)
	if err != nil {
		return 0
	}
	sec := new(big.Int).Div(epochNs, big.NewInt(1_000_000_000)) // floor seconds (fits int64)
	t := time.Unix(sec.Int64(), 0).In(loc)
	_, off := t.Zone()
	return int64(off) * 1_000_000_000
}

// timeZoneTransition returns the epoch-ns of the first UTC-offset transition strictly after `from` (or
// strictly before, when previous) in the named zone, or nil if there is none. UTC and fixed-offset zones
// never transition.
//
// This asks the zone itself via time.Time.ZoneBounds, which returns the half-open [start, end) interval
// of the zone period containing an instant, so one lookup answers the question. ZoneBounds honours the
// same data, including the TZ-string extension Go uses past the last recorded transition.
func (vm *VM) timeZoneTransition(tz string, from *big.Int, previous bool) *big.Int {
	if tz == "UTC" || offsetZoneRe.MatchString(tz) {
		return nil // a fixed offset never transitions
	}
	loc, err := loadLocation(tz)
	if err != nil {
		return nil
	}
	billion := big.NewInt(1_000_000_000)
	// Floor to whole seconds; IANA transitions land on second boundaries, and a sub-second remainder can
	// only sit strictly inside a period, never on its edge.
	sec, _ := new(big.Int).DivMod(from, billion, new(big.Int))
	at := time.Unix(sec.Int64(), 0).In(loc)

	toNs := func(t time.Time) *big.Int {
		ns := new(big.Int).Mul(big.NewInt(t.Unix()), billion)
		return ns.Add(ns, big.NewInt(int64(t.Nanosecond())))
	}

	// ZoneBounds delimits a zone PERIOD, and two consecutive periods can carry the SAME offset (a rule or
	// abbreviation change). The spec asks for an OFFSET transition, so each candidate boundary is tested
	// against the offsets immediately on either side of it and a same-offset boundary is walked past.
	// Comparing against the offset at `from` is wrong: the walk can land on a boundary whose far side
	// happens to match where we started. The walk is over periods, not days.
	isOffsetChange := func(t time.Time) bool {
		_, after := t.In(loc).Zone()
		_, before := t.Add(-time.Second).In(loc).Zone()
		return after != before
	}
	const maxPeriods = 4096

	if !previous {
		cur := at
		for i := 0; i < maxPeriods; i++ {
			_, end := cur.ZoneBounds()
			if end.IsZero() {
				return nil // this period runs forever
			}
			ns := toNs(end)
			if !isValidEpochNs(ns) {
				return nil
			}
			if isOffsetChange(end) {
				return ns
			}
			cur = end.In(loc)
		}
		return nil
	}

	cur := at
	for i := 0; i < maxPeriods; i++ {
		start, _ := cur.ZoneBounds()
		if start.IsZero() {
			return nil // this period has run since the beginning of time
		}
		startNs := toNs(start)
		// `start` opened the period holding `cur`. It answers "previous" only when it is STRICTLY before
		// `from`: an instant sitting exactly on a transition must look further back.
		if startNs.Cmp(from) < 0 && isOffsetChange(start) {
			if !isValidEpochNs(startNs) {
				return nil
			}
			return startNs
		}
		cur = start.Add(-time.Second).In(loc)
	}
	return nil
}

// formatOffsetNsRounded is FormatDateTimeUTCOffsetRounded: the offset is ROUNDED to the nearest whole
// minute (halves away from zero) and rendered ±HH:MM.
//
// This is the offset every ISO 8601 / RFC 9557 *string* carries (TemporalZonedDateTimeToString and
// TemporalInstantToString), while `.offset` reports the exact value. The grammar has no room for a
// sub-minute offset (Europe/Paris ran at +00:09:21 until 1911), so it is rounded, not truncated or
// spelled out: either the engine's own parser rejects it or it names a different instant.
func formatOffsetNsRounded(ns int64) string {
	return formatOffsetNs(roundNsToMinute(ns), false)
}

// formatOffsetNs renders an offset in ±HH:MM (or ±HH:MM:SS when withSeconds and the offset has seconds).
func formatOffsetNs(ns int64, withSeconds bool) string {
	sign := "+"
	if ns < 0 {
		sign = "-"
		ns = -ns
	}
	totalSec := ns / 1_000_000_000
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	out := sign + padInt(int(h), 2) + ":" + padInt(int(m), 2)
	if withSeconds && (s != 0 || ns%1_000_000_000 != 0) {
		out += ":" + padInt(int(s), 2)
		if frac := ns % 1_000_000_000; frac != 0 {
			out += "." + strings.TrimRight(padInt(int(frac), 9), "0")
		}
	}
	return out
}

// possibleEpochNs returns the epoch-nanosecond instants for a local date-time in zone id (0, 1, or 2).
func possibleEpochNs(id string, dt isoDateTime) []*big.Int {
	localNs := isoDateTimeToEpochNs(dt)
	if id == "UTC" || offsetZoneRe.MatchString(id) {
		return []*big.Int{new(big.Int).Sub(localNs, big.NewInt(tzOffsetNs(id, localNs)))}
	}
	day := big.NewInt(86_400_000_000_000)
	offBefore := tzOffsetNs(id, new(big.Int).Sub(localNs, day))
	offAfter := tzOffsetNs(id, new(big.Int).Add(localNs, day))
	var out []*big.Int
	seen := map[string]bool{}
	for _, off := range []int64{offBefore, offAfter} {
		cand := new(big.Int).Sub(localNs, big.NewInt(off))
		if tzOffsetNs(id, cand) == off { // round-trips: a real instant for this wall time
			if k := cand.String(); !seen[k] {
				seen[k] = true
				out = append(out, cand)
			}
		}
	}
	return out
}

// disambiguate resolves a local date-time in a zone to a single epoch-ns under a disambiguation mode.
//
// GetPossibleEpochNanoseconds step 4 range-checks EVERY candidate instant up front, so a wall time that
// only resolves outside ±8.64e21 ns is refused rather than clamped. That makes GetStartOfDay throw at the
// edges of the range, as ZonedDateTime.round(smallestUnit "day") needs.
func (vm *VM) disambiguate(id string, dt isoDateTime, mode string) (*big.Int, error) {
	ns, err := vm.disambiguateRaw(id, dt, mode)
	if err != nil {
		return nil, err
	}
	if !isValidEpochNs(ns) {
		return nil, vm.throwRange("date-time is outside the representable instant range in this time zone")
	}
	return ns, nil
}

// getStartOfDay is the spec's GetStartOfDay: the FIRST instant of a local calendar day in a zone.
//
// It is NOT "midnight, disambiguated": a DST shift can skip ACROSS midnight and the day then begins at
// the transition (America/Toronto jumped 1919-03-30T23:30 → 1919-03-31T00:30, so the day starts at
// 00:30, earlier than `compatible` disambiguation of the missing midnight). Step 3 also takes
// possibleEpochNs[0] outright, so a day whose midnight occurs twice starts at the first occurrence.
func (vm *VM) getStartOfDay(id string, d isoDate) (*big.Int, error) {
	dt := isoDateTime{d, wallTime{}}
	if poss := possibleEpochNs(id, dt); len(poss) > 0 {
		first := poss[0]
		for _, p := range poss[1:] {
			if p.Cmp(first) < 0 {
				first = p
			}
		}
		if !isValidEpochNs(first) {
			return nil, vm.throwRange("the start of this day is outside the representable instant range")
		}
		return first, nil
	}
	// Midnight does not exist in this zone: the transition that swallowed it IS the start of the day.
	// Searching forward from a full day earlier (in UTC) finds that transition first, as a zone shift is
	// bounded well below 24 hours.
	dayBefore := new(big.Int).Sub(isoDateTimeToEpochNs(dt), nsPerDay)
	trans := vm.timeZoneTransition(id, dayBefore, false)
	if trans == nil || !isValidEpochNs(trans) {
		return nil, vm.throwRange("the start of this day is outside the representable instant range")
	}
	return trans, nil
}

func (vm *VM) disambiguateRaw(id string, dt isoDateTime, mode string) (*big.Int, error) {
	poss := possibleEpochNs(id, dt)
	for _, p := range poss {
		if !isValidEpochNs(p) {
			return nil, vm.throwRange("date-time is outside the representable instant range in this time zone")
		}
	}
	switch len(poss) {
	case 1:
		return poss[0], nil
	case 2:
		switch mode {
		case "earlier", "compatible":
			if poss[0].Cmp(poss[1]) <= 0 {
				return poss[0], nil
			}
			return poss[1], nil
		case "later":
			if poss[0].Cmp(poss[1]) >= 0 {
				return poss[0], nil
			}
			return poss[1], nil
		default: // reject
			return nil, vm.throwRange("ambiguous local time")
		}
	}
	// gap (skipped time): shift the wall time by the gap and re-resolve
	if mode == "reject" {
		return nil, vm.throwRange("local time falls within a time-zone gap")
	}
	localNs := isoDateTimeToEpochNs(dt)
	day := big.NewInt(86_400_000_000_000)
	offBefore := tzOffsetNs(id, new(big.Int).Sub(localNs, day))
	offAfter := tzOffsetNs(id, new(big.Int).Add(localNs, day))
	gap := offAfter - offBefore
	if mode == "earlier" {
		shifted := epochNsToISODateTime(new(big.Int).Sub(localNs, big.NewInt(gap)))
		p := possibleEpochNs(id, shifted)
		if len(p) > 0 {
			return p[0], nil
		}
	}
	// later / compatible
	shifted := epochNsToISODateTime(new(big.Int).Add(localNs, big.NewInt(gap)))
	p := possibleEpochNs(id, shifted)
	if len(p) > 0 {
		return p[len(p)-1], nil
	}
	// fallback: treat as if offsetBefore applied
	return new(big.Int).Sub(localNs, big.NewInt(offBefore)), nil
}

// parseTimeZoneIdentifier is ParseTimeZoneIdentifier, the STRICT parse the Temporal.ZonedDateTime
// CONSTRUCTOR uses: an IANA name or a minute-precision UTC offset. Everything else reaches a time zone
// through toTemporalTimeZoneId, which is wider (it mines a whole RFC 9557 string).
//
// The two must not be merged: the lenient one would let the constructor accept
// `new Temporal.ZonedDateTime(0n, "1997-12-04T12:34[+01:00]")`; the strict one would break `from`.
// A ZonedDateTime object is not accepted here (constructor step 4: a non-String is a TypeError).
func (vm *VM) parseTimeZoneIdentifier(v value.Value) (string, error) {
	if !v.IsString() && !v.IsStringConst() {
		return "", vm.throwType("time zone must be a string")
	}
	s := vm.toString(v)
	if id, ok := canonicalTimeZone(s); ok {
		return id, nil
	}
	return "", vm.throwRange("invalid time zone '" + s + "'")
}

// toTemporalTimeZoneId coerces a value to a canonical time-zone identifier.
func (vm *VM) toTemporalTimeZoneId(v value.Value) (string, error) {
	if cell, ok := vm.temporalCell(v, value.TagTemporalZonedDateTime); ok {
		return vm.zdtTimeZone(cell), nil // a ZonedDateTime supplies its [[TimeZone]]
	}
	// Only a String identifies a time zone; any other value (null/number/bigint/boolean or a plain
	// object) is a TypeError — the spec requires a String, it does not ToString arbitrary values.
	if !v.IsString() && !v.IsStringConst() {
		return "", vm.throwType("time zone must be a string or a Temporal.ZonedDateTime")
	}
	s := vm.toString(v)
	// a date-time string may carry a [Zone] annotation or a Z/offset designator
	if id, ok := canonicalTimeZone(s); ok {
		return id, nil
	}
	if p, perr := vm.parseISODateTime(s); perr == nil {
		if p.tzName != "" {
			// A [Zone] annotation is the time-zone identity; if it doesn't resolve (e.g. a sub-minute
			// offset name like [+23:59:60]) it is an error — we do not fall back to the offset.
			if id, ok := canonicalTimeZone(p.tzName); ok {
				return id, nil
			}
			return "", vm.throwRange("invalid time-zone annotation '" + p.tzName + "'")
		}
		if p.hasZ {
			return "UTC", nil
		}
		if p.hasOffset {
			// An offset used as a time-zone identifier must be minute-precision: the STRING may not carry
			// a seconds component at all (even "-07:00:00"), independent of its numeric value.
			if !minutePrecisionOffsetRe.MatchString(p.offsetStr) {
				return "", vm.throwRange("a time-zone offset must not have sub-minute precision")
			}
			return formatOffsetNs(p.offsetNs, false), nil
		}
	}
	return "", vm.throwRange("invalid time zone '" + s + "'")
}

// storeTimeZone interns the tz id string and returns its ref (for the ZDT cell).
func (vm *VM) storeTimeZone(id string) (uint32, error) {
	sv, err := vm.AllocString(id)
	if err != nil {
		return 0, err
	}
	return sv.Ref(), nil
}

func (vm *VM) tzString(ref uint32) string {
	s, _ := vm.StringContent(value.NewString(ref))
	return s
}

var _ = strconv.Atoi // keep strconv referenced if unused after edits
