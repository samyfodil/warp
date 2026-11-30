package runtime

// The Umm al-Qura calendar ("islamic-umalqura"), the civil calendar of Saudi Arabia.
//
// Unlike the tabular calendars in temporal_calendar_islamic.go, its 29/30-day month lengths are
// published DATA (ICU's UMALQURA_MONTHLENGTH, the JDK's Hijrah-umalqura configuration), covering
// AH 1300–1600. Outside that window the spec falls back to islamic-civil, with no seam: AH 1300-01-01
// is where the civil rule puts it (ISO 1882-11-12, umalquraEpochDays), and the 301 tabulated years sum
// to 106,665 days, the civil span from AH 1300 to AH 1601. TestCalendarMappingIsConsistent checks both.

const (
	umalquraFirstYear = 1300
	umalquraLastYear  = 1600
	umalquraYears     = umalquraLastYear - umalquraFirstYear + 1
)

// umalquraMonths[y-1300] holds one year's month lengths as twelve bits, MOST significant first: bit
// 11 is Muharram, bit 0 is Dhu al-Hijjah, and a set bit means 30 days. That is the encoding the
// published tables use, so a value here can be compared against a published one as written.
var umalquraMonths = [umalquraYears]uint16{
	0xAAA, 0xD54, 0xEC9, 0x6D4, 0x6EA, 0x36C, 0xAAD, 0x555, 0x6A9, 0x792, // 1300
	0xBA9, 0x5D4, 0xADA, 0x55C, 0xD2D, 0x695, 0x74A, 0xB54, 0xB6A, 0x5AD, // 1310
	0x4AE, 0xA4F, 0x517, 0x68B, 0x6A5, 0xAD5, 0x2D6, 0x95B, 0x49D, 0xA4D, // 1320
	0xD26, 0xD95, 0x5AC, 0x9B6, 0x2BA, 0xA5B, 0x52B, 0xA95, 0x6CA, 0xAE9, // 1330
	0x2F4, 0x976, 0x2B6, 0x956, 0xACA, 0xBA4, 0xBD2, 0x5D9, 0x2DC, 0x96D, // 1340
	0x54D, 0xAA5, 0xB52, 0xBA5, 0x5B4, 0x9B6, 0x557, 0x297, 0x54B, 0x6A3, // 1350
	0x752, 0xB65, 0x56A, 0xAAB, 0x52B, 0xC95, 0xD4A, 0xDA5, 0x5CA, 0xAD6, // 1360
	0x957, 0x4AB, 0x94B, 0xAA5, 0xB52, 0xB6A, 0x575, 0x276, 0x8B7, 0x45B, // 1370
	0x555, 0x5A9, 0x5B4, 0x9DA, 0x4DD, 0x26E, 0x936, 0xAAA, 0xD54, 0xDB2, // 1380
	0x5D5, 0x2DA, 0x95B, 0x4AB, 0xA55, 0xB49, 0xB64, 0xB71, 0x5B4, 0xAB5, // 1390
	0xA55, 0xD25, 0xE92, 0xEC9, 0x6D4, 0xAE9, 0x96B, 0x4AB, 0xA93, 0xD49, // 1400
	0xDA4, 0xDB2, 0xAB9, 0x4BA, 0xA5B, 0x52B, 0xA95, 0xB2A, 0xB55, 0x55C, // 1410
	0x4BD, 0x23D, 0x91D, 0xA95, 0xB4A, 0xB5A, 0x56D, 0x2B6, 0x93B, 0x49B, // 1420
	0x655, 0x6A9, 0x754, 0xB6A, 0x56C, 0xAAD, 0x555, 0xB29, 0xB92, 0xBA9, // 1430
	0x5D4, 0xADA, 0x55A, 0xAAB, 0x595, 0x749, 0x764, 0xBAA, 0x5B5, 0x2B6, // 1440
	0xA56, 0xE4D, 0xB25, 0xB52, 0xB6A, 0x5AD, 0x2AE, 0x92F, 0x497, 0x64B, // 1450
	0x6A5, 0x6AC, 0xAD6, 0x55D, 0x49D, 0xA4D, 0xD16, 0xD95, 0x5AA, 0x5B5, // 1460
	0x2DA, 0x95B, 0x4AD, 0x595, 0x6CA, 0x6E4, 0xAEA, 0x4F5, 0x2B6, 0x956, // 1470
	0xAAA, 0xB54, 0xBD2, 0x5D9, 0x2EA, 0x96D, 0x4AD, 0xA95, 0xB4A, 0xBA5, // 1480
	0x5B2, 0x9B5, 0x4D6, 0xA97, 0x547, 0x693, 0x749, 0xB55, 0x56A, 0xA6B, // 1490
	0x52B, 0xA8B, 0xD46, 0xDA3, 0x5CA, 0xAD6, 0x4DB, 0x26B, 0x94B, 0xAA5, // 1500
	0xB52, 0xB69, 0x575, 0x176, 0x8B7, 0x25B, 0x52B, 0x565, 0x5B4, 0x9DA, // 1510
	0x4ED, 0x16D, 0x8B6, 0xAA6, 0xD52, 0xDA9, 0x5D4, 0xADA, 0x95B, 0x4AB, // 1520
	0x653, 0x729, 0x762, 0xBA9, 0x5B2, 0xAB5, 0x555, 0xB25, 0xD92, 0xEC9, // 1530
	0x6D2, 0xAE9, 0x56B, 0x4AB, 0xA55, 0xD29, 0xD54, 0xDAA, 0x9B5, 0x4BA, // 1540
	0xA3B, 0x49B, 0xA4D, 0xAAA, 0xAD5, 0x2DA, 0x95D, 0x45E, 0xA2E, 0xC9A, // 1550
	0xD55, 0x6B2, 0x6B9, 0x4BA, 0xA5D, 0x52D, 0xA95, 0xB52, 0xBA8, 0xBB4, // 1560
	0x5B9, 0x2DA, 0x95A, 0xB4A, 0xDA4, 0xED1, 0x6E8, 0xB6A, 0x56D, 0x535, // 1570
	0x695, 0xD4A, 0xDA8, 0xDD4, 0x6DA, 0x55B, 0x29D, 0x62B, 0xB15, 0xB4A, // 1580
	0xB95, 0x5AA, 0xAAE, 0x92E, 0xC8F, 0x527, 0x695, 0x6AA, 0xAD6, 0x55D, // 1590
	0x29D, // 1600
}

// umalquraMonthLen reads one month out of a table word.
func umalquraMonthLen(w uint16, month int) int { return 29 + (int(w>>(12-uint(month))) & 1) }

// umalquraTabulated reports whether a year is inside the published table.
func umalquraTabulated(year int) bool {
	return year >= umalquraFirstYear && year <= umalquraLastYear
}

// umalquraStart[i] is the epoch day of AH (1300+i)-01-01, accumulated from the month table so the
// table stays the single source of truth for every derived quantity. The final entry is AH 1601-01-01,
// where the civil fallback takes over.
var umalquraStart = func() [umalquraYears + 1]int {
	var t [umalquraYears + 1]int
	t[0] = islamicCivilEpochDays + islamicYearStart(umalquraFirstYear)
	for i, w := range umalquraMonths {
		n := 0
		for m := 1; m <= 12; m++ {
			n += umalquraMonthLen(w, m)
		}
		t[i+1] = t[i] + n
	}
	return t
}()

func umalquraMonthLength(year, month int) int {
	if !umalquraTabulated(year) {
		return islamicMonthLength(year, month)
	}
	return umalquraMonthLen(umalquraMonths[year-umalquraFirstYear], month)
}

func umalquraYearLength(year int) int {
	if !umalquraTabulated(year) {
		return islamicYearLength(year)
	}
	return umalquraStart[year-umalquraFirstYear+1] - umalquraStart[year-umalquraFirstYear]
}

// A lunar leap year is one that runs 355 days rather than 354. It is NOT the tabular calendars'
// 30-year rule here: AH 1392 is a leap year in the Umm al-Qura table and a common one under that rule.
func umalquraLeap(year int) bool { return umalquraYearLength(year) > 354 }

func umalquraToISO(d calDate) isoDate {
	if !umalquraTabulated(d.year) {
		return islamicToISO(d, islamicCivilEpochDays)
	}
	e, w := umalquraStart[d.year-umalquraFirstYear], umalquraMonths[d.year-umalquraFirstYear]
	for m := 1; m < d.month; m++ {
		e += umalquraMonthLen(w, m)
	}
	return isoFromCivilDays(e + d.day - 1)
}

func umalquraFromISO(d isoDate) calDate {
	e := daysFromCivil(d.year, d.month, d.day)
	if e < umalquraStart[0] || e >= umalquraStart[umalquraYears] {
		return islamicFromISO(d, islamicCivilEpochDays)
	}
	// The year starts are strictly increasing, so a binary search finds the containing year; the two
	// bounds above are what make the invariant umalquraStart[lo] <= e < umalquraStart[hi] hold going in.
	lo, hi := 0, umalquraYears
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if e < umalquraStart[mid] {
			hi = mid
		} else {
			lo = mid
		}
	}
	// Every month's length is its own table bit, so the day-of-year is walked off month by month
	// rather than divided out. It stops at 12: the twelve lengths sum to the year, so the remainder
	// always falls inside the month the walk is standing on.
	doy, w, m := e-umalquraStart[lo], umalquraMonths[lo], 1
	for m < 12 {
		l := umalquraMonthLen(w, m)
		if doy < l {
			break
		}
		doy -= l
		m++
	}
	return calDate{year: umalquraFirstYear + lo, month: m, day: doy + 1}
}

var islamicUmalquraCalendar = calendar{
	id:          "islamic-umalqura",
	eras:        islamicEras,
	fromISO:     umalquraFromISO,
	toISO:       umalquraToISO,
	daysInMonth: umalquraMonthLength,
	daysInYear:  umalquraYearLength,
	leap:        umalquraLeap,
}
