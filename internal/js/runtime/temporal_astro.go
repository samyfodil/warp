package runtime

// Astronomy for the lunisolar calendars (chinese, dangi).
//
// Every calendar before these two is a CLOSED FORMULA — even hebrew, whose molad is a fixed mean
// lunation. chinese and dangi are not: a month begins on the DAY OF THE TRUE NEW MOON in a particular
// time zone, and a leap month is one that contains no MAJOR SOLAR TERM (zhongqi, a crossing of a
// multiple of 30° of solar longitude). Both are positions of real bodies, so the calendar cannot be
// tabulated from a cycle; it has to be computed.
//
// What is needed is much less than a full ephemeris. The only question ever asked is "which local
// civil DAY does this event fall on", so an error budget of a few minutes is ample except within a few
// minutes of local midnight — and there no attainable precision helps, because the answer is then
// genuinely sensitive to ΔT (the unpredictable drift of Earth's rotation) rather than to the theory.
// So this file implements the standard low-precision series:
//
//   - SOLAR LONGITUDE: the 49-term series of Meeus, *Astronomical Algorithms* (2nd ed., §25 "Higher
//     accuracy"), as tabulated by Reingold & Dershowitz, *Calendrical Calculations*. ~0.0005° (≈ 0.01 h
//     of the sun's motion) over the historical era.
//   - NEW MOON: Meeus §49 ("Phases of the Moon"), the direct series for the time of the k-th mean
//     conjunction plus its periodic corrections. ~5 s over 1900–2100, ~1 min over several millennia.
//   - ΔT: Reingold & Dershowitz's piecewise `ephemeris-correction`, following Morrison & Stephenson.
//
// ΔT IS REQUIRED. The series above are in DYNAMICAL time; civil days are in universal time, and the
// two differ by ~64 s today and by minutes to hours in past centuries, so an event within ΔT of local
// midnight lands on the wrong day without it. No published vector in the tests exercises it; it is kept
// because Meeus and Reingold & Dershowitz specify it.
//
// Everything here is a pure function of its arguments: no tables of expected values, no per-VM state,
// no cache. A "moment" is a float64 R.D. day number (see rdEpochDay), whose fractional part is the
// time of day; an integer moment is local midnight.

import "math"

// rdEpochDay converts between Temporal's epoch-day scale (days since ISO 1970-01-01, what
// daysFromCivil returns) and the R.D. scale the astronomical literature uses, on which day 1 is
// proleptic-Gregorian 0001-01-01. ISO 1970-01-01 is R.D. 719163.
const rdEpochDay = 719163

func rdFromEpochDay(d int) float64 { return float64(d + rdEpochDay) }

// epochDayFromRD floors a moment to its day and returns that day on the epoch-day scale.
func epochDayFromRD(t float64) int { return int(math.Floor(t)) - rdEpochDay }

// gregYearAtRD is the ISO year the day containing moment t falls in — the argument every historical
// time-zone rule below is written against.
func gregYearAtRD(t float64) int { return isoFromCivilDays(epochDayFromRD(t)).year }

const (
	// meanSynodicMonth is the mean interval between conjunctions, and meanTropicalYear the mean
	// interval between vernal equinoxes. Both are only ever used to ESTIMATE which event is wanted;
	// the event's time itself always comes from the series, so their precision is not load-bearing.
	meanSynodicMonth = 29.530588861
	meanTropicalYear = 365.242189

	// j2000 is the moment of the epoch J2000.0 = 2000-01-01 12:00 TT, on the R.D. scale.
	j2000 = 730120.5

	// solsticeWinter is the solar longitude of the (northern) winter solstice. The chinese year is
	// anchored on it: the month containing it is always month 11.
	solsticeWinter = 270.0
)

// ── degree-argument trigonometry ────────────────────────────────────────────────────
//
// Every series below is published with its arguments in degrees, so the conversion lives here once
// rather than being open-coded at ~90 call sites where a missing factor would be a silent bias.

func sinDeg(d float64) float64 { return math.Sin(d * math.Pi / 180) }
func cosDeg(d float64) float64 { return math.Cos(d * math.Pi / 180) }

// modDeg reduces an angle to [0, 360).
func modDeg(d float64) float64 {
	d = math.Mod(d, 360)
	if d < 0 {
		d += 360
	}
	return d
}

// modFloat is the floored modulus for real arguments (Go's math.Mod truncates towards zero).
func modFloat(x, y float64) float64 {
	r := math.Mod(x, y)
	if r != 0 && (r < 0) != (y < 0) {
		r += y
	}
	return r
}

// polyAt evaluates c[0] + c[1]x + c[2]x² + … by Horner.
func polyAt(x float64, c ...float64) float64 {
	s := 0.0
	for i := len(c) - 1; i >= 0; i-- {
		s = s*x + c[i]
	}
	return s
}

// ── ΔT: dynamical time minus universal time ─────────────────────────────────────────

// ephemerisCorrection is ΔT expressed in DAYS at moment t: the amount by which dynamical (ephemeris)
// time runs ahead of universal time, i.e. how much a series evaluated in dynamical time must be
// shifted to be read on a civil clock. Piecewise per Reingold & Dershowitz, after Morrison &
// Stephenson's fits to eclipse records; the far-past/far-future branch is the parabola
// ΔT = -20 + 32·((y-1820)/100)² seconds that those fits asymptote to.
func ephemerisCorrection(t float64) float64 {
	year := gregYearAtRD(t)
	const s = 1.0 / 86400 // the tabulated fits below are in SECONDS; a moment is in days
	switch {
	case year >= 2051 && year <= 2150:
		u := float64(year-1820) / 100
		return s * (-20 + 32*u*u + 0.5628*float64(2150-year))
	case year >= 2006 && year <= 2050:
		return s * polyAt(float64(year-2000), 62.92, 0.32217, 0.005589)
	case year >= 1987 && year <= 2005:
		return s * polyAt(float64(year-2000), 63.86, 0.3345, -0.060374, 0.0017275, 0.000651814, 0.00002373599)
	case year >= 1900 && year <= 1986:
		// These two branches are fitted in CENTURIES since 1900-01-01 and yield DAYS directly.
		c := float64(daysFromCivil(year, 7, 1)-daysFromCivil(1900, 1, 1)) / 36525
		return polyAt(c, -0.00002, 0.000297, 0.025184, -0.181133, 0.55304, -0.861938, 0.677066, -0.212591)
	case year >= 1800 && year <= 1899:
		c := float64(daysFromCivil(year, 7, 1)-daysFromCivil(1900, 1, 1)) / 36525
		return polyAt(c, -0.000009, 0.003844, 0.083563, 0.865736, 4.867575, 15.845535,
			31.332267, 38.291999, 28.316289, 11.636204, 2.043794)
	case year >= 1700 && year <= 1799:
		return s * polyAt(float64(year-1700), 8.118780842, -0.005092142, 0.003336121, -0.0000266484)
	case year >= 1600 && year <= 1699:
		return s * polyAt(float64(year-1600), 120, -0.9808, -0.01532, 0.000140272128)
	case year >= 500 && year <= 1599:
		return s * polyAt(float64(year-1000)/100, 1574.2, -556.01, 71.23472, 0.319781,
			-0.8503463, -0.005050998, 0.0083572073)
	case year > -500 && year < 500:
		return s * polyAt(float64(year)/100, 10583.6, -1014.41, 33.78311, -5.952053,
			-0.1798452, 0.022174192, 0.0090316521)
	}
	u := float64(year-1820) / 100
	return s * (-20 + 32*u*u)
}

// dynamicalFromUniversal / universalFromDynamical move a moment between the two time scales.
func dynamicalFromUniversal(t float64) float64 { return t + ephemerisCorrection(t) }

// universalFromDynamical inverts it. ΔT is evaluated at the dynamical moment rather than the
// universal one it is solving for; the two differ by ΔT itself (at most hours), and ΔT's own
// variation over that interval is far below a second, so no iteration is warranted.
func universalFromDynamical(t float64) float64 { return t - ephemerisCorrection(t) }

// julianCenturies is the time argument every series below is written in: Julian centuries of
// dynamical time from J2000.0.
func julianCenturies(t float64) float64 {
	return (dynamicalFromUniversal(t) - j2000) / 36525
}

// ── solar longitude ─────────────────────────────────────────────────────────────────

// The 49 periodic terms of the solar-longitude series: amplitude (arcseconds), phase (degrees) and
// frequency (degrees per Julian century). Meeus §25 / Reingold & Dershowitz table.
var solarTermCoeff = [49]float64{
	403406, 195207, 119433, 112392, 3891, 2819, 1721, 660, 350, 334, 314, 268, 242, 234, 158, 132,
	129, 114, 99, 93, 86, 78, 72, 68, 64, 46, 38, 37, 32, 29, 28, 27, 27, 25, 24, 21, 21, 20, 18, 17,
	14, 13, 13, 13, 12, 10, 10, 10, 10,
}

var solarTermPhase = [49]float64{
	270.54861, 340.19128, 63.91854, 331.2622, 317.843, 86.631, 240.052, 310.26, 247.23, 260.87,
	297.82, 343.14, 166.79, 81.53, 3.50, 132.75, 182.95, 162.03, 29.8, 266.4, 249.2, 157.6, 257.8,
	185.1, 69.9, 8.0, 197.1, 250.4, 65.3, 162.7, 341.5, 291.6, 98.5, 146.7, 110.0, 5.2, 342.6, 230.9,
	256.1, 45.3, 242.9, 115.2, 151.8, 285.3, 53.3, 126.6, 205.7, 85.9, 146.1,
}

var solarTermRate = [49]float64{
	0.9287892, 35999.1376958, 35999.4089666, 35998.7287385, 71998.20261, 71998.4403, 36000.35726,
	71997.4812, 32964.4678, -19.4410, 445267.1117, 45036.8840, 3.1008, 22518.4434, -19.9739,
	65928.9345, 9038.0293, 3034.7684, 33718.148, 3034.448, -2280.773, 29929.992, 31556.493, 149.588,
	9037.750, 107997.405, -4444.176, 151.771, 67555.316, 31556.080, -4561.540, 107996.706, 1221.655,
	62894.167, 31437.369, 14578.298, -31931.757, 34777.243, 1221.999, 62894.511, -4442.039,
	107997.909, 119.066, 16859.071, -4.578, 26895.292, -39.127, 12297.536, 90073.778,
}

// solarLongitude is the sun's apparent geocentric longitude, in degrees, at universal moment t.
//
// The leading pair is the mean longitude; the sum is the periodic perturbation. Its coefficient is
// (180/π)·1e-7 — the amplitudes are tabulated in units of 1e-7 radians, and a solar term is defined in
// degrees. Aberration and nutation then convert the geometric longitude to the APPARENT one, which is
// what both a solar term and the conjunction are actually defined on.
func solarLongitude(t float64) float64 {
	c := julianCenturies(t)
	sum := 0.0
	for i := 0; i < 49; i++ {
		sum += solarTermCoeff[i] * sinDeg(solarTermPhase[i]+solarTermRate[i]*c)
	}
	l := 282.7771834 + 36000.76953744*c + 0.000005729577951308232*sum
	return modDeg(l + aberration(c) + nutation(c))
}

// nutation is the (longitude) nutation, the small wobble of the equinox driven by the moon's node
// (period ~18.6 y, the A term) and the sun (period ~0.5 y, the B term).
func nutation(c float64) float64 {
	a := 124.90 - 1934.134*c + 0.002063*c*c
	b := 201.11 + 72001.5377*c + 0.00057*c*c
	return -0.004778*sinDeg(a) - 0.0003667*sinDeg(b)
}

// aberration is the apparent displacement of the sun caused by the finite speed of light combined
// with Earth's orbital motion — a near-constant -20.5″ plus a small annual term.
func aberration(c float64) float64 {
	return 0.0000974*cosDeg(177.63+35999.01848*c) - 0.005575
}

// solarLongitudeAfter is the first moment at or after t at which the solar longitude is exactly
// lambda. The sun's longitude is monotone in time at ~1°/day, so a linear estimate from the current
// longitude lands within a few days and a bisection on the 10-day window around it converges to well
// under a second — far finer than the day-resolution the answer is read at.
func solarLongitudeAfter(lambda, t float64) float64 {
	rate := meanTropicalYear / 360
	tau := t + rate*modDeg(lambda-solarLongitude(t))
	lo := math.Max(t, tau-5)
	hi := tau + 5
	for hi-lo > 1e-7 {
		mid := (lo + hi) / 2
		if modDeg(solarLongitude(mid)-lambda) < 180 {
			hi = mid
		} else {
			lo = mid
		}
	}
	return (lo + hi) / 2
}

// estimatePriorSolarLongitude is a fast approximation to the last moment at or before t at which the
// solar longitude was lambda. It is only ever used to seed a day-by-day search that verifies the
// answer, so being a little early is harmless and being late is what the final `min` prevents.
func estimatePriorSolarLongitude(lambda, t float64) float64 {
	rate := meanTropicalYear / 360
	tau := t - rate*modDeg(solarLongitude(t)-lambda)
	// One Newton-style correction: how far the estimate's actual longitude overshoots lambda,
	// reduced to (-180, 180] so it is a signed error rather than a wrap.
	delta := modFloat(solarLongitude(tau)-lambda+180, 360) - 180
	return math.Min(t, tau-rate*delta)
}

// ── new moon ────────────────────────────────────────────────────────────────────────

// The periodic corrections to the time of the k-th new moon, Meeus §49 (the new-moon column of the
// table on p. 351), in the published order. Each row is one term of
//
//	amp · E^ePow · sin(mSolar·M + mLunar·M′ + mArg·F)
//
// where M is the sun's mean anomaly, M′ the moon's, F its argument of latitude and E the slowly
// shrinking eccentricity factor that scales the terms involving M. The table's own `sin Ω` row is not
// here: it is the one term whose argument is the lunar node, and nthNewMoon applies it separately.
//
// The signed multiples are the whole content of this table and a transposition is silent: it perturbs
// the conjunction by up to the row's amplitude in DAYS, moving a month boundary only near local midnight.
var newMoonCorr = [24]struct {
	amp                  float64
	ePow                 int
	mSolar, mLunar, mArg float64
}{
	{-0.40720, 0, 0, 1, 0},   // sin M′
	{+0.17241, 1, 1, 0, 0},   // E sin M
	{+0.01608, 0, 0, 2, 0},   // sin 2M′
	{+0.01039, 0, 0, 0, 2},   // sin 2F
	{+0.00739, 1, -1, 1, 0},  // E sin(M′ − M)
	{-0.00514, 1, 1, 1, 0},   // E sin(M′ + M)
	{+0.00208, 2, 2, 0, 0},   // E² sin 2M
	{-0.00111, 0, 0, 1, -2},  // sin(M′ − 2F)
	{-0.00057, 0, 0, 1, 2},   // sin(M′ + 2F)
	{+0.00056, 1, 1, 2, 0},   // E sin(2M′ + M)
	{-0.00042, 0, 0, 3, 0},   // sin 3M′
	{+0.00042, 1, 1, 0, 2},   // E sin(M + 2F)
	{+0.00038, 1, 1, 0, -2},  // E sin(M − 2F)
	{-0.00024, 1, -1, 2, 0},  // E sin(2M′ − M)
	{-0.00007, 0, 2, 1, 0},   // sin(M′ + 2M)
	{+0.00004, 0, 0, 2, -2},  // sin(2M′ − 2F)
	{+0.00004, 0, 3, 0, 0},   // sin 3M
	{+0.00003, 0, 1, 1, -2},  // sin(M′ + M − 2F)
	{+0.00003, 0, 0, 2, 2},   // sin(2M′ + 2F)
	{-0.00003, 0, 1, 1, 2},   // sin(M′ + M + 2F)
	{+0.00003, 0, -1, 1, 2},  // sin(M′ − M + 2F)
	{-0.00002, 0, -1, 1, -2}, // sin(M′ − M − 2F)
	{-0.00002, 0, 1, 3, 0},   // sin(3M′ + M)
	{+0.00002, 0, 0, 4, 0},   // sin 4M′
}

// The 13 "additional" corrections of Meeus §49: long-period planetary perturbations, each a plain
// sinusoid in k with its own phase, frequency and amplitude (days).
var newMoonAddPhase = [13]float64{
	251.88, 251.83, 349.42, 84.66, 141.74, 207.14, 154.84, 34.52, 207.19, 291.34, 161.72, 239.56, 331.55,
}
var newMoonAddRate = [13]float64{
	0.016321, 26.651886, 36.412478, 18.206239, 53.303771, 2.453732, 7.306860, 27.261239, 0.121824,
	1.844379, 24.198154, 25.513099, 3.592518,
}
var newMoonAddAmp = [13]float64{
	0.000165, 0.000164, 0.000126, 0.000110, 0.000062, 0.000060, 0.000056, 0.000047, 0.000042,
	0.000040, 0.000037, 0.000035, 0.000023,
}

// nthNewMoon is the universal moment of the n-th new moon after (n=0) the one of R.D. 11, i.e.
// January of 1 CE. It is a DIRECT evaluation, not a search: Meeus's series gives the time of the k-th
// conjunction from k alone.
func nthNewMoon(n int) float64 {
	k := float64(n - 24724)
	c := k / lunationsPerCentury
	approx := secularNewMoon(n)
	// E is the slowly shrinking eccentricity of Earth's orbit; terms involving the SOLAR anomaly are
	// scaled by it (once or twice), which is what newMoonCorrE selects.
	e := polyAt(c, 1, -0.002516, -0.0000074)
	solarAnomaly := polyAt(c, 2.5534, 29.10535670*lunationsPerCentury, -0.0000014, -0.00000011)
	lunarAnomaly := polyAt(c, 201.5643, 385.81693528*lunationsPerCentury, 0.0107582, 0.00001238, -0.000000058)
	moonArgument := polyAt(c, 160.7108, 390.67050284*lunationsPerCentury, -0.0016118, -0.00000227, 0.000000011)
	omega := polyAt(c, 124.7746, -1.56375588*lunationsPerCentury, 0.0020672, 0.00000215)

	correction := -0.00017 * sinDeg(omega)
	for _, c := range newMoonCorr {
		arg := c.mSolar*solarAnomaly + c.mLunar*lunarAnomaly + c.mArg*moonArgument
		correction += c.amp * math.Pow(e, float64(c.ePow)) * sinDeg(arg)
	}
	extra := 0.000325 * sinDeg(polyAt(c, 299.77, 132.8475848, -0.009173))
	additional := 0.0
	for i := 0; i < 13; i++ {
		additional += newMoonAddAmp[i] * sinDeg(newMoonAddPhase[i]+newMoonAddRate[i]*k)
	}
	return universalFromDynamical(approx + correction + extra + additional)
}

// nearestNewMoonIndex estimates which lunation contains universal moment t. Successive conjunctions
// are 29.27–29.83 days apart and never stray more than ~0.7 d from the mean, so this is off by at
// most one and the callers' single-step corrections settle it — no search over a range is needed.
//
// Two terms keep that "at most one" true at the edges of Temporal's ±273,000-year range.
// nthNewMoon's series runs on dynamical time and is pulled back to universal time by ΔT, which grows
// quadratically (over a thousand lunations at year ±10⁶). And the series' own secular terms in c², c³
// and c⁴ move a conjunction ~39,000 days (~1,300 lunations) off the mean at ±2,700 centuries, so the
// mean estimate is refined against them: the mean-plus-secular time is nearly linear in the index,
// and each step cuts the error by a factor of ~600.
func nearestNewMoonIndex(t float64) int {
	td := dynamicalFromUniversal(t)
	n := int(math.Round((td - nthNewMoon0Dynamical) / meanSynodicMonth))
	for range 4 {
		d := int(math.Round((td - secularNewMoon(n)) / meanSynodicMonth))
		if d == 0 {
			break
		}
		n += d
	}
	return n
}

// lunationsPerCentury is the mean lunations per Julian century: the time unit of nthNewMoon's series.
const lunationsPerCentury = 1236.85

// secularNewMoon is nthNewMoon(n) on the dynamical scale without its periodic corrections.
func secularNewMoon(n int) float64 {
	c := float64(n-24724) / lunationsPerCentury
	return j2000 + 5.09766 + meanSynodicMonth*lunationsPerCentury*c +
		polyAt(c, 0, 0, 0.00015437, -0.000000150, 0.00000000073)
}

// nthNewMoon0Dynamical is nthNewMoon(0) on the DYNAMICAL scale the estimate above compares against —
// the conjunction of January of 1 CE, before ΔT pulls it back to universal time. Computed once at
// package initialisation from the series itself, so it cannot drift out of step with it.
var nthNewMoon0Dynamical = dynamicalFromUniversal(nthNewMoon(0))

// newMoonBefore is the last new moon strictly before t; newMoonAtOrAfter the first one at or after it.
// Both walk from the estimate, so they are correct however far the estimate is off.
func newMoonBefore(t float64) float64 {
	n := nearestNewMoonIndex(t)
	for nthNewMoon(n) >= t {
		n--
	}
	for nthNewMoon(n+1) < t {
		n++
	}
	return nthNewMoon(n)
}

func newMoonAtOrAfter(t float64) float64 {
	n := nearestNewMoonIndex(t)
	for nthNewMoon(n) < t {
		n++
	}
	for nthNewMoon(n-1) >= t {
		n--
	}
	return nthNewMoon(n)
}
