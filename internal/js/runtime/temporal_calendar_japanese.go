package runtime

// The Japanese ("japanese") calendar.
//
// Structurally the ISO calendar (the arithmetic year is the ISO year unshifted), so fromISO/toISO are
// the identity and arithmetic is the shared ISO arithmetic; the whole calendar is its ERA table.
//
// A regnal era starts on the DAY the reign does, not on a year boundary, hence eraSpec's
// fromMonth/fromDay: 2019-04-30 is Heisei 31 and 2019-05-01 is Reiwa 1.
//
//	meiji   1873-01-01   (see below)
//	taisho  1912-07-30
//	showa   1926-12-25
//	heisei  1989-01-08
//	reiwa   2019-05-01
//
// meiji starts at the Gregorian adoption (Meiji 6), not the 1868-10-23 proclamation: before it the
// calendar was lunisolar, so earlier dates fall back to ce/bce (test262 pins 1868-10-23 as "ce" 1868).
//
// The affine maps are total: an era year outside its era's span is relabelled with the era that really
// contains the resulting arithmetic year ("reiwa" 1 with month-day 04-30 reports Heisei 31).
// Below Meiji the calendar uses the Gregorian ce/bce pair, aliases included ("ad"/"bc").
var japaneseCalendar = calendar{
	id: "japanese",
	eras: []eraSpec{
		{code: "reiwa", sign: 1, offset: 2018, from: 2019, fromMonth: 5, fromDay: 1},
		{code: "heisei", sign: 1, offset: 1988, from: 1989, fromMonth: 1, fromDay: 8},
		{code: "showa", sign: 1, offset: 1925, from: 1926, fromMonth: 12, fromDay: 25},
		{code: "taisho", sign: 1, offset: 1911, from: 1912, fromMonth: 7, fromDay: 30},
		{code: "meiji", sign: 1, offset: 1867, from: 1873, fromMonth: 1, fromDay: 1},
		{code: "ce", aliases: []string{"ad"}, sign: 1, offset: 0, from: 1},
		{code: "bce", aliases: []string{"bc"}, sign: -1, offset: 1, from: -1 << 62},
	},
}
