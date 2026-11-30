package runtime

// The Thai Buddhist ("buddhist") calendar.
//
// buddhist is the ISO 8601 year structure relabelled by the Buddhist Era epoch: BE year == ISO year +
// 543, with the months, the month lengths and the year boundary all unchanged (ISO 2000-01-01 is BE
// 2543-01-01). See offsetCalendar for why that makes the ISO mapping a pure year shift but forces the
// leap rule back into ISO space.
//
// Era (ECMA-402 / CLDR): a SINGLE era "be", forward-counting with eraYear == the arithmetic year. Being
// the only era it covers everything, negative years included — so, unlike a ce/bce pair, "be" year 0 and
// "be" year -1 are NOT remapped to a backward-counting era but stay years 0 and -1
// (non-positive-single-era-year.js pins this).
var buddhistCalendar = offsetCalendar("buddhist", 543, []eraSpec{
	{code: "be", sign: 1, offset: 0, from: -1 << 62},
})
