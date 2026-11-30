package runtime

import "testing"

// A conjunction's own moment names its lunation across Temporal's whole range: the estimate the new
// moon searches start from is off by at most one, not by the ~1,300 lunations the series' secular
// terms add at ±2,700 centuries.
func TestNearestNewMoonIndexAcrossTheRange(t *testing.T) {
	for n := -3_400_000; n <= 3_400_000; n += 9973 {
		if got := nearestNewMoonIndex(nthNewMoon(n)); got < n-1 || got > n+1 {
			t.Fatalf("nearestNewMoonIndex(nthNewMoon(%d)) = %d", n, got)
		}
	}
}

// A lunisolar month's absolute index leads back to the month at the ends of the range too, so a
// month difference there counts lunations instead of leaving them to the day remainder.
func TestLunisolarAbsMonthRoundTripsAtTheRangeEnds(t *testing.T) {
	for _, m := range []meridian{chineseMeridian, dangiMeridian} {
		for _, y := range []int{-271000, -150000, 2019, 150000, 273000} {
			tab := m.yearTable(y)
			for month := 1; month <= tab.count; month++ {
				if gy, gm := m.yearMonthOf(m.absMonth(y, month)); gy != y || gm != month {
					t.Errorf("%s: yearMonthOf(absMonth(%d, %d)) = %d, %d", m.id, y, month, gy, gm)
				}
			}
		}
	}
}
