package runtime

// The Republic of China / Minguo ("roc") calendar.
//
// The ISO year structure relabelled: ROC year == ISO year - 1911. See offsetCalendar for why the leap
// rule has to map back to the ISO year.
//
// Eras (ECMA-402 / CLDR), a forward/backward pair around arithmetic year 1 with no year zero:
//
//	roc   forward-counting from arithmetic year 1: eraYear == year       → year = eraYear
//	broc  backward-counting below it:              eraYear == 1 - year   → year = 1 - eraYear
//
// The ROC era begins on 1912-01-01, the arithmetic year boundary, so no fromMonth/fromDay is needed.
var rocCalendar = offsetCalendar("roc", -1911, []eraSpec{
	{code: "roc", sign: 1, offset: 0, from: 1},
	{code: "broc", sign: -1, offset: 1, from: -1 << 62},
})
