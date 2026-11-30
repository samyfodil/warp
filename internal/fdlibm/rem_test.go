package fdlibm

import (
	"math"
	"math/rand/v2"
	"testing"
)

// remValues are edge floats and random ones of every exponent, both signs.
func remValues() []float64 {
	xs := []float64{0, 1, 0.5, 1.5, 2.5, 3, 5, 6, 7, 7.5, 1e-310, 5e-324, 2.2250738585072014e-308, 2.225073858507201e-308,
		1e-9, 1e22, 1e300, math.MaxFloat64, math.Inf(1), 0.1, 4503599627370495.5, 4503599627370497, 9007199254740993, 1 << 60}
	r := rand.New(rand.NewPCG(1, 2))
	for range 100 {
		xs = append(xs, math.Float64frombits(r.Uint64()&^(1<<63)))
	}
	for i := range 32 {
		xs = append(xs, math.Ldexp(1+r.Float64(), r.IntN(2098)-1074))
		xs = append(xs, float64(i+1))
	}
	out := make([]float64, 0, 2*len(xs))
	for _, x := range xs {
		if !math.IsNaN(x) {
			out = append(out, x, -x)
		}
	}
	return out
}

// Fmod, Remainder, NextAfter, Modf and Frexp answer exact results, so they agree bit for bit with
// Go's math wherever it answers a number (NextAfter of equal x and y is y, as C's is); a NaN
// argument comes back quiet, as glibc picks it.
func TestRemainders(t *testing.T) {
	m := eagerM{O: &Eager{}}
	xs := remValues()
	same := func(name string, x, y, got, want float64) {
		t.Helper()
		if math.Float64bits(got) != math.Float64bits(want) && !(math.IsNaN(got) && math.IsNaN(want)) {
			t.Errorf("%s(%v, %v) = %v (%x), want %v (%x)", name, x, y, got, math.Float64bits(got), want, math.Float64bits(want))
		}
	}
	for _, x := range xs {
		for _, y := range xs {
			same("Fmod", x, y, f(m.Fmod(w(x), w(y))), math.Mod(x, y))
			same("Remainder", x, y, f(m.Remainder(w(x), w(y))), math.Remainder(x, y))
			na := math.Nextafter(x, y)
			if x == y {
				na = y // C's, where Go's is x
			}
			same("NextAfter", x, y, f(m.NextAfter(w(x), w(y))), na)
		}
		fr, in := m.Modf(w(x))
		wi, wf := math.Modf(x)
		if math.IsInf(x, 0) {
			wi, wf = x, math.Copysign(0, x)
		}
		same("Modf frac", x, 0, f(fr), wf)
		same("Modf int", x, 0, f(in), wi)
		mf, e := m.Frexp(w(x))
		wm, we := math.Frexp(x)
		same("Frexp", x, 0, f(mf), wm)
		if int64(e) != int64(we) {
			t.Errorf("Frexp(%v) exponent %d, want %d", x, int64(e), we)
		}
	}
	nx, qy := math.Float64frombits(0xfff0000000000001), math.Float64frombits(0x7ff8000000000002)
	if got := m.NextAfter(w(qy), w(nx)); got != 0xfff8000000000001 {
		t.Errorf("NextAfter of two NaNs = %x, want y's made quiet", got)
	}
	for name, fn := range map[string]func(eagerM, uint64, uint64) uint64{"Fmod": eagerM.Fmod, "NextAfter": eagerM.NextAfter} {
		if got := fn(m, w(nx), w(1)); got != 0xfff8000000000001 {
			t.Errorf("%s(NaN, 1) = %x, want x's made quiet", name, got)
		}
		if got := fn(m, w(math.Inf(1)), 0xfff8000000000000); got != 0xfff8000000000000 {
			t.Errorf("%s(inf, -NaN) = %x, want y", name, got)
		}
	}
	// glibc's fmod of each pair of these NaNs (CPython 3.12.3 on glibc 2.43, x86-64), then of equal
	// significands.
	nans := []uint64{0x7ff8000000000002, 0xfff8000000000003, 0x7ff8000000000009, 0xfff8000000000001, 0x7ff0000000000004, 0xfff0000000000007}
	want := [][]uint64{
		{0x7ff8000000000002, 0xfff8000000000003, 0x7ff8000000000009, 0x7ff8000000000002, 0x7ff8000000000004, 0xfff8000000000007},
		{0xfff8000000000003, 0xfff8000000000003, 0x7ff8000000000009, 0xfff8000000000003, 0x7ff8000000000004, 0xfff8000000000007},
		{0x7ff8000000000009, 0x7ff8000000000009, 0x7ff8000000000009, 0x7ff8000000000009, 0x7ff8000000000009, 0x7ff8000000000009},
		{0x7ff8000000000002, 0xfff8000000000003, 0x7ff8000000000009, 0xfff8000000000001, 0x7ff8000000000004, 0xfff8000000000007},
		{0x7ff8000000000004, 0x7ff8000000000004, 0x7ff8000000000009, 0x7ff8000000000004, 0x7ff8000000000004, 0xfff8000000000007},
		{0xfff8000000000007, 0xfff8000000000007, 0x7ff8000000000009, 0xfff8000000000007, 0xfff8000000000007, 0xfff8000000000007},
	}
	for i, x := range nans {
		for j, y := range nans {
			if got := m.Fmod(x, y); got != want[i][j] {
				t.Errorf("Fmod(%x, %x) = %x, want %x", x, y, got, want[i][j])
			}
		}
	}
	for _, p := range [][3]uint64{{0x7ff8000000000005, 0xfff8000000000005, 0x7ff8000000000005}, {0xfff8000000000005, 0x7ff8000000000005, 0x7ff8000000000005},
		{0xfff0000000000005, 0x7ff8000000000005, 0x7ff8000000000005}, {0x7ff8000000000005, 0xfff0000000000005, 0x7ff8000000000005}} {
		if got := m.Fmod(p[0], p[1]); got != p[2] {
			t.Errorf("Fmod(%x, %x) = %x, want %x", p[0], p[1], got, p[2])
		}
	}
	if got := m.Remainder(w(nx), w(qy)); got != w(nx) {
		t.Errorf("Remainder of two NaNs = %x, want x itself", got)
	}
}
