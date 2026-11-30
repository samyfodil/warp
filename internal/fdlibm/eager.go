package fdlibm

import (
	"encoding/binary"
	"math"
)

// Eager evaluates the operations at once. A jump makes it skip the operations up to its label.
type Eager struct {
	dead bool
	to   int
	n    int
	mem  []uint64
	tab  uint64
	has  bool
}

type eagerVar struct {
	e *Eager
	v uint64
}

func (v *eagerVar) Get() uint64 { return v.v }
func (v *eagerVar) Set(x uint64) {
	if !v.e.dead {
		v.v = x
	}
}

func f(x uint64) float64 { return math.Float64frombits(x) }
func w(x float64) uint64 { return math.Float64bits(x) }

func (e *Eager) Const(x uint64) uint64         { return x }
func (e *Eager) Add(x, y uint64) uint64        { return x + y }
func (e *Eager) Sub(x, y uint64) uint64        { return x - y }
func (e *Eager) DivU(x, y uint64) uint64       { return x / y }
func (e *Eager) And(x, y uint64) uint64        { return x & y }
func (e *Eager) Or(x, y uint64) uint64         { return x | y }
func (e *Eager) Xor(x, y uint64) uint64        { return x ^ y }
func (e *Eager) Shl(x uint64, n uint8) uint64  { return x << (n & 63) }
func (e *Eager) ShrU(x uint64, n uint8) uint64 { return x >> (n & 63) }
func (e *Eager) Sar(x uint64, n uint8) uint64  { return uint64(int64(x) >> (n & 63)) }
func (e *Eager) I2F(x uint64) uint64           { return w(float64(int64(x))) }
func (e *Eager) FAdd(x, y uint64) uint64       { return w(f(x) + f(y)) }
func (e *Eager) FSub(x, y uint64) uint64       { return w(f(x) - f(y)) }
func (e *Eager) FMul(x, y uint64) uint64       { return w(float64(f(x) * f(y))) }
func (e *Eager) FDiv(x, y uint64) uint64       { return w(f(x) / f(y)) }
func (e *Eager) FMA(x, y, z uint64) uint64     { return w(math.FMA(f(x), f(y), f(z))) }
func (e *Eager) FSqrt(x uint64) uint64         { return w(math.Sqrt(f(x))) }
func (e *Eager) Eq(x, y uint64) bool           { return x == y }
func (e *Eager) Ne(x, y uint64) bool           { return x != y }
func (e *Eager) LtU(x, y uint64) bool          { return x < y }
func (e *Eager) GeU(x, y uint64) bool          { return x >= y }
func (e *Eager) GtU(x, y uint64) bool          { return x > y }
func (e *Eager) Lt(x, y uint64) bool           { return int64(x) < int64(y) }
func (e *Eager) Le(x, y uint64) bool           { return int64(x) <= int64(y) }
func (e *Eager) Gt(x, y uint64) bool           { return int64(x) > int64(y) }
func (e *Eager) Ge(x, y uint64) bool           { return int64(x) >= int64(y) }
func (e *Eager) FEq(x, y uint64) bool          { return f(x) == f(y) }
func (e *Eager) FLt(x, y uint64) bool          { return f(x) < f(y) }
func (e *Eager) FLe(x, y uint64) bool          { return f(x) <= f(y) }
func (e *Eager) FGt(x, y uint64) bool          { return f(x) > f(y) }
func (e *Eager) FGe(x, y uint64) bool          { return f(x) >= f(y) }
func (e *Eager) NotC(c bool) bool              { return !c }
func (e *Eager) Var(init uint64) Var[uint64]   { return &eagerVar{e, init} }
func (e *Eager) Label() int                    { e.n++; return e.n }
func (e *Eager) If(c bool, then func())        { e.IfElse(c, then, func() {}) }

// F2I truncates as amd64's conversion does past the range: fdlibm converts only values in it.
func (e *Eager) F2I(x uint64) uint64 {
	v := f(x)
	if !(v >= -1<<63 && v < 1<<63) {
		return 1 << 63
	}
	return uint64(int64(v))
}

func (e *Eager) And2(cs ...bool) bool {
	for _, c := range cs {
		if !c {
			return false
		}
	}
	return true
}

func (e *Eager) Or2(cs ...bool) bool {
	for _, c := range cs {
		if c {
			return true
		}
	}
	return false
}

func (e *Eager) IfElse(c bool, then, els func()) {
	switch {
	case e.dead:
	case c:
		then()
	default:
		els()
	}
}

func (e *Eager) Jump(l int) {
	if !e.dead {
		e.dead, e.to = true, l
	}
}

func (e *Eager) Bind(l int) {
	if e.dead && e.to == l {
		e.dead = false
	}
}

func (e *Eager) Loop(body func(brk, cont func())) {
	for !e.dead {
		exit, next := e.Label(), e.Label()
		body(func() { e.Jump(exit) }, func() { e.Jump(next) })
		e.Bind(next)
		if e.dead {
			e.Bind(exit)
			return
		}
	}
}

// Scratch is the address of words new words of a memory of the evaluation's own.
func (e *Eager) Scratch(words int) uint64 {
	base := len(e.mem) * 8
	e.mem = append(e.mem, make([]uint64, words)...)
	return uint64(base)
}

func (e *Eager) Tab() uint64 {
	if !e.has {
		t := Table()
		e.tab, e.has = e.Scratch(len(t)/8), true
		for i := range len(t) / 8 {
			e.mem[int(e.tab)/8+i] = binary.LittleEndian.Uint64(t[8*i:])
		}
	}
	return e.tab
}

func (e *Eager) Load(base uint64, disp int32) uint64 {
	if e.dead {
		return 0
	}
	return e.mem[(base+uint64(int64(disp)))/8]
}

func (e *Eager) Store(base uint64, disp int32, x uint64) {
	if !e.dead {
		e.mem[(base+uint64(int64(disp)))/8] = x
	}
}

// Eval1 is fn of x, evaluated at once.
func Eval1(fn func(m M[uint64, bool, int], x uint64) uint64, x float64) float64 {
	return f(fn(M[uint64, bool, int]{O: &Eager{}}, w(x)))
}

// Eval2 is fn of x and y, evaluated at once.
func Eval2(fn func(m M[uint64, bool, int], x, y uint64) uint64, x, y float64) float64 {
	return f(fn(M[uint64, bool, int]{O: &Eager{}}, w(x), w(y)))
}
