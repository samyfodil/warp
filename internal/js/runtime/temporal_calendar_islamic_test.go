package runtime

import "testing"

// The islamic family's two irreducible facts: the 30-year leap cycle the tabular calendars compute
// with, and the published Umm al-Qura table the third one reads, checked against test262's expectations
// rather than against the code that produced them.

// The 30-year cycle holds exactly 11 leap years, at fixed positions. A "% 4" rule, or a cycle with the
// leap years anywhere else, reproduces neither the count nor the positions.
func TestIslamicTabularLeapCycle(t *testing.T) {
	// intl402/Temporal/PlainDate/prototype/add/leap-year-islamic-civil.js states AH 1442, 1445 and 1447
	// are leap and works only if 1443, 1444 and 1446 are not.
	for y, want := range map[int]bool{1442: true, 1443: false, 1444: false, 1445: true, 1446: false, 1447: true} {
		if islamicLeap(y) != want {
			t.Errorf("AH %d: leap %v, want %v", y, islamicLeap(y), want)
		}
	}
	// The cycle itself: the "Kuwaiti" leap set CLDR gives for islamic-civil and islamic-tbla.
	var got []int
	for y := 1; y <= 30; y++ {
		if islamicLeap(y) {
			got = append(got, y)
		}
	}
	want := []int{2, 5, 7, 10, 13, 16, 18, 21, 24, 26, 29}
	if len(got) != len(want) {
		t.Fatalf("cycle has %d leap years %v, want %d %v", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cycle leap years %v, want %v", got, want)
		}
	}
	// The cycle repeats, including below year 1 where a truncating division would break it.
	for _, y := range want {
		for _, c := range []int{-100, -1, 0, 1, 33} {
			if !islamicLeap(y + 30*c) {
				t.Errorf("AH %d (cycle offset %d) is not leap", y+30*c, c)
			}
		}
	}
}

// islamic-tbla IS islamic-civil moved one day: its epoch is the day before, so the same ISO date reads
// one day further into the tbla month, everywhere.
func TestIslamicTblaIsCivilShiftedOneDay(t *testing.T) {
	civil, tbla := &islamicCivilCalendar, &islamicTblaCalendar
	for _, w := range []struct{ base, span, step int }{
		{daysFromCivil(1970, 1, 1), 4000, 1},
		{-100000001, 200000002, 99991},
	} {
		for i := 0; i < w.span; i += w.step {
			iso := isoFromCivilDays(w.base + i)
			// The same FIELDS name ISO dates one day apart...
			cd := civil.toCal(iso)
			a, b := civil.calEpochDays(cd), tbla.calEpochDays(cd)
			if a-b != 1 {
				t.Fatalf("%v: fields %v are epoch day %d civil but %d tbla (want a 1-day gap)", iso, cd, a, b)
			}
			// ...and the same ISO date reads one day further into the tbla month.
			td := tbla.toCal(iso)
			if got := tbla.calEpochDays(calDate{td.year, td.month, td.day}); got != w.base+i {
				t.Fatalf("%v: tbla round trip landed on %d", iso, got)
			}
			if civil.calEpochDays(calDate{td.year, td.month, td.day}) != w.base+i+1 {
				t.Fatalf("%v: tbla fields %v do not sit one day ahead of civil's", iso, td)
			}
		}
	}
}

// The Umm al-Qura table covers AH 1300–1600 and the spec falls back to islamic-civil outside it with NO
// SEAM: the table starts on the civil AH 1300 and its 301 years span exactly the civil rule's days.
func TestUmalquraTableJoinsTheCivilFallback(t *testing.T) {
	first := islamicCivilEpochDays + islamicYearStart(umalquraFirstYear)
	if umalquraStart[0] != first {
		t.Errorf("AH %d starts on epoch day %d, but the civil rule says %d",
			umalquraFirstYear, umalquraStart[0], first)
	}
	if got, want := isoFromCivilDays(umalquraStart[0]), (isoDate{1882, 11, 12}); got != want {
		t.Errorf("AH %d-01-01 is %v, want %v", umalquraFirstYear, got, want)
	}
	after := islamicCivilEpochDays + islamicYearStart(umalquraLastYear+1)
	if umalquraStart[umalquraYears] != after {
		t.Errorf("the table ends on epoch day %d but the civil rule resumes at %d — a %d-day seam",
			umalquraStart[umalquraYears], after, after-umalquraStart[umalquraYears])
	}
	// Crossing either boundary must be continuous in the calendar's own fields too.
	for _, e := range []int{umalquraStart[0] - 1, umalquraStart[0], umalquraStart[umalquraYears] - 1, umalquraStart[umalquraYears]} {
		d := umalquraFromISO(isoFromCivilDays(e))
		if back := umalquraToISO(d); back != isoFromCivilDays(e) {
			t.Errorf("epoch day %d -> %v -> %v across the table boundary", e, d, back)
		}
	}
	// Every tabulated month is 29 or 30 days and every year is 354 or 355.
	for y := umalquraFirstYear; y <= umalquraLastYear; y++ {
		for m := 1; m <= 12; m++ {
			if l := umalquraMonthLength(y, m); l != 29 && l != 30 {
				t.Fatalf("AH %d-%02d is %d days", y, m, l)
			}
		}
		if l := umalquraYearLength(y); l != 354 && l != 355 {
			t.Fatalf("AH %d is %d days", y, l)
		}
	}
}

// The table is checked against a source that did not produce it: the leap years
// intl402/Temporal/PlainDate/prototype/{inLeapYear,daysInYear}/basic-islamic-umalqura.js list for
// AH 1390–1469. The tabular rule gets several wrong (1392), so this also proves the table is consulted.
func TestUmalquraLeapYearsMatchPublishedTable(t *testing.T) {
	leap := map[int]bool{}
	for _, y := range []int{
		1390, 1392, 1397, 1399, 1403, 1405, 1406, 1411, 1412, 1414, 1418, 1420, 1425, 1426, 1428, 1433,
		1435, 1439, 1441, 1443, 1447, 1448, 1451, 1454, 1455, 1457, 1462, 1463, 1467, 1469,
	} {
		leap[y] = true
	}
	differsFromTabular := 0
	for y := 1390; y < 1470; y++ {
		if umalquraLeap(y) != leap[y] {
			t.Errorf("AH %d: umalqura leap %v, want %v", y, umalquraLeap(y), leap[y])
		}
		want := 354
		if leap[y] {
			want = 355
		}
		if got := umalquraYearLength(y); got != want {
			t.Errorf("AH %d: %d days, want %d", y, got, want)
		}
		if islamicLeap(y) != leap[y] {
			differsFromTabular++
		}
	}
	if differsFromTabular == 0 {
		t.Error("the tabular rule agrees with the table on all 80 years — this test cannot see the table")
	}
	// intl402/Temporal/PlainDate/from/extreme-dates.js names AH 1500-12-30 as the last date the table
	// covers without approximating, so Dhu al-Hijjah AH 1500 has to be a 30-day month.
	if got := umalquraMonthLength(1500, 12); got != 30 {
		t.Errorf("AH 1500-M12 is %d days, but extreme-dates.js dates AH 1500-12-30", got)
	}
	if got := umalquraToISO(calDate{1500, 12, 30}); umalquraFromISO(got) != (calDate{1500, 12, 30}) {
		t.Errorf("AH 1500-12-30 -> %v does not read back", got)
	}
}

// A golden-data guard, not a correctness proof: a bit swap inside one year that keeps its length
// changes real dates and nothing above notices, so this fixes the literal. Correctness rests on the
// table's source, two independently published copies (ICU's and the JDK's) that agree on these years.
func TestUmalquraTableIsUnchanged(t *testing.T) {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64)
	for _, w := range umalquraMonths {
		for _, b := range []byte{byte(w), byte(w >> 8)} {
			h = (h ^ uint64(b)) * prime64
		}
	}
	const want uint64 = 0xf0bacc2ef27cbc9b
	if h != want {
		t.Errorf("the Umm al-Qura table has changed: FNV-1a %#016x, was %#016x.\n"+
			"If the change is deliberate, re-derive the table from a published source and update this "+
			"constant; if it is not, revert it.", h, want)
	}
}
