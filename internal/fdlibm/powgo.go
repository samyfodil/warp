package fdlibm

import (
	"encoding/binary"
	"math"
	"runtime"

	"golang.org/x/sys/cpu"
)

// NoFMA is whether this is an amd64 machine without fused multiply-add, for which glibc's pow is
// its unfused build (M.Unfused).
var NoFMA = runtime.GOARCH == "amd64" && !cpu.X86.HasFMA

// JSPow is M.JSPow as this machine's V8 makes it: the same computation, written in Go for the
// callers that are no kernel.
func JSPow(x, y float64) float64 { return jsPowGo(x, y, NoFMA) }

func jsPowGo(x, y float64, unfused bool) float64 {
	switch {
	case y != y, math.IsInf(y, 0) && math.Abs(x) == 1:
		return math.NaN()
	case y == 2:
		return x * x
	case y == 0.5:
		if math.IsInf(x, 0) {
			return math.Inf(1)
		}
		return math.Sqrt(x + 0)
	}
	return powGo(x, y, unfused)
}

// Pow is glibc's pow as this machine's build of it computes it, as CPython's float pow calls it.
func Pow(x, y float64) float64 { return powGo(x, y, NoFMA) }

var powTab = func() []uint64 {
	t := Table()
	w := make([]uint64, len(t)/8)
	for i := range w {
		w[i] = binary.LittleEndian.Uint64(t[8*i:])
	}
	return w
}()

func tabF(off int) float64 { return math.Float64frombits(powTab[off/8]) }

// fmaU is a*b + c, rounded once unless unfused. Every product is rounded on its own (float64):
// Go may fuse one with the sum it feeds.
func fmaU(unfused bool, a, b, c float64) float64 {
	if unfused {
		return float64(a*b) + c
	}
	return math.FMA(a, b, c)
}

func powLogGo(ix uint64, unfused bool) (hi, lo float64) {
	tmp := ix - powOff
	row := tabPowLog + int(tmp>>45&127)<<5
	kd := float64(int64(tmp) >> 52)
	iz := ix - tmp&(0xfff<<52)
	z := math.Float64frombits(iz)
	invc, logc, logctail := tabF(row), tabF(row+16), tabF(row+24)
	var r, rhi, rlo float64
	if unfused {
		zhi := math.Float64frombits((iz + 1<<31) & 0xffffffff00000000)
		zlo := z - zhi
		rhi = float64(zhi*invc) - 1
		rlo = float64(zlo * invc)
		r = rhi + rlo
	} else {
		r = math.FMA(z, invc, -1)
	}
	t1 := fmaU(unfused, kd, powLn2hi, logc)
	t2 := t1 + r
	lo1 := fmaU(unfused, kd, powLn2lo, logctail)
	lo2 := t1 - t2 + r
	ar := float64(powA[0] * r)
	ar2 := float64(r * ar)
	ar3 := float64(r * ar2)
	var lo3, lo4 float64
	if unfused {
		arhi := float64(powA[0] * rhi)
		arhi2 := float64(rhi * arhi)
		hi = t2 + arhi2
		lo3 = float64(rlo * (ar + arhi))
		lo4 = t2 - hi + arhi2
	} else {
		hi = t2 + ar2
		lo3 = math.FMA(ar, r, -ar2)
		lo4 = t2 - hi + ar2
	}
	p := float64(ar3 * fmaU(unfused, ar2, fmaU(unfused, ar2, fmaU(unfused, r, powA[6], powA[5]), fmaU(unfused, r, powA[4], powA[3])),
		fmaU(unfused, r, powA[2], powA[1])))
	l := lo1 + lo2 + lo3 + lo4 + p
	y := hi + l
	return y, hi - y + l
}

func powExpGo(x, xtail float64, sign uint64, unfused bool) float64 {
	signed := func(v float64) float64 {
		if sign != 0 {
			return -v
		}
		return v
	}
	abstop := math.Float64bits(x) >> 52 & 0x7ff
	special := abstop-0x3c9 >= 0x408-0x3c9
	if special {
		if abstop < 0x3c9 {
			return signed(1)
		}
		if abstop >= 0x409 {
			if math.Signbit(x) {
				return signed(0)
			}
			return signed(math.Inf(1))
		}
	}
	kd := fmaU(unfused, expInvLn2N, x, expShift)
	ki := math.Float64bits(kd)
	kd -= expShift
	r := fmaU(unfused, kd, expNegLn2loN, fmaU(unfused, kd, expNegLn2hiN, x)) + xtail
	row := tabExp + int(ki&127)<<4
	top := (ki + sign) << 45
	tail := tabF(row)
	sbits := powTab[(row+8)/8] + top
	r2 := float64(r * r)
	tmp := fmaU(unfused, float64(r2*r2), fmaU(unfused, r, expPoly[3], expPoly[2]),
		fmaU(unfused, r2, fmaU(unfused, r, expPoly[1], expPoly[0]), tail+r))
	if special {
		if ki&0x80000000 == 0 {
			scale := math.Float64frombits(sbits - 1009<<52)
			return 0x1p1009 * fmaU(unfused, scale, tmp, scale)
		}
		scale := math.Float64frombits(sbits + 1022<<52)
		st := float64(scale * tmp)
		y := scale + st
		if math.Abs(y) < 1 {
			one := 1.0
			if y < 0 {
				one = -1
			}
			lo := scale - y + st
			hi := one + y
			lo = one - hi + y + lo
			y = hi + lo - one
			if y == 0 {
				y = math.Float64frombits(math.Float64bits(scale) & (1 << 63))
			}
		}
		return 0x1p-1022 * y
	}
	scale := math.Float64frombits(sbits)
	return fmaU(unfused, scale, tmp, scale)
}

func checkintGo(iy uint64) int {
	e := iy >> 52 & 0x7ff
	switch {
	case e < 0x3ff:
		return 0
	case e > 0x3ff+52:
		return 2
	case iy&(1<<(0x3ff+52-e)-1) != 0:
		return 0
	case iy&(1<<(0x3ff+52-e)) != 0:
		return 1
	}
	return 2
}

// powGo is M.Pow.
func powGo(x, y float64, unfused bool) float64 {
	ix, iy := math.Float64bits(x), math.Float64bits(y)
	zeroInfNaN := func(i uint64) bool { return 2*i-1 >= 2*powInfBits-1 }
	signaling := func(i uint64) bool { return 2*(i^1<<51) > 2*0x7ff8000000000000 }
	var sign uint64
	topx, topy := ix>>52, iy>>52
	ytop := topy & 0x7ff
	yOut := ytop-0x3be >= powSpecialStep
	if topx-1 >= 0x7fe || yOut {
		if zeroInfNaN(iy) {
			switch {
			case 2*iy == 0:
				if signaling(ix) {
					return x + y
				}
				return 1
			case ix == powOneBits:
				if signaling(iy) {
					return x + y
				}
				return 1
			case 2*ix > 2*powInfBits || 2*iy > 2*powInfBits:
				return x + y
			case 2*ix == 2*powOneBits:
				return 1
			case (2*ix < 2*powOneBits) == (iy>>63 == 0):
				return 0
			}
			return y * y
		}
		if zeroInfNaN(ix) {
			x2 := x * x
			if ix>>63 != 0 && checkintGo(iy) == 1 {
				x2 = -x2
			}
			if iy>>63 != 0 {
				return 1 / x2
			}
			return x2
		}
		if ix>>63 != 0 {
			switch checkintGo(iy) {
			case 0:
				d := x - x
				return d / d
			case 1:
				sign = powSignBias
			}
			ix &= 1<<63 - 1
			topx &= 0x7ff
		}
		if yOut {
			switch {
			case ix == powOneBits:
				return 1
			case ytop < 0x3be:
				if ix > powOneBits {
					return 1 + y
				}
				return 1 - y
			case (ix > powOneBits) == (topy < 0x800):
				return math.Inf(1)
			}
			return 0
		}
		if topx == 0 {
			ix = math.Float64bits(math.Abs(x*0x1p52)) - 52<<52
		}
	}
	hi, lo := powLogGo(ix, unfused)
	var ehi, elo float64
	if unfused {
		yhi := math.Float64frombits(iy & powHiMask27)
		ylo := y - yhi
		lhi := math.Float64frombits(math.Float64bits(hi) & powHiMask27)
		llo := hi - lhi + lo
		ehi = float64(yhi * lhi)
		elo = float64(ylo*lhi) + float64(y*llo)
	} else {
		ehi = float64(y * hi)
		elo = math.FMA(y, lo, math.FMA(y, hi, -ehi))
	}
	return powExpGo(ehi, elo, sign, unfused)
}
