package runtime

// The Gregorian ("gregory") calendar.
//
// gregory is the ISO 8601 calendar's year/month/day structure — the same proleptic Gregorian reckoning,
// the same 12 months, the same leap rule — relabelled with the BC/AD eras. So its ISO mapping is the
// IDENTITY (fromISO/toISO nil) and its arithmetic is the shared ISO arithmetic; the whole difference is
// the era pair and the fact that, having no ISO week-numbering system, weekOfYear and yearOfWeek are
// undefined for it.
//
// Eras (ECMA-402 / CLDR):
//
//	ce  ("ad")  forward-counting from arithmetic year 1: eraYear == year        → year = eraYear
//	bce ("bc")  backward-counting below it:              eraYear == 1 - year    → year = 1 - eraYear
//
// So arithmetic year 1 is 1 CE, year 0 is 1 BCE and year -43 is 44 BCE. Both maps are affine and total,
// which is what makes out-of-bounds era years resolve leniently rather than throw: "ce" year 0 maps to
// arithmetic year 0, which is then relabelled 1 "bce".
var gregoryCalendar = calendar{
	id: "gregory",
	eras: []eraSpec{
		{code: "ce", aliases: []string{"ad"}, sign: 1, offset: 0, from: 1},
		{code: "bce", aliases: []string{"bc"}, sign: -1, offset: 1, from: -1 << 62},
	},
}
