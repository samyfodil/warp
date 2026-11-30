// Package fdlibm is the math of V8's base/ieee754 (fdlibm 5.3), written once over Ops: built as
// jitcore kernel IR (kbuild), or evaluated at once (Eager) for the Go bodies of the architectures
// jitcore has no machine code for. Both make the same float operations in the same order, so they
// answer the same bits.
package fdlibm

import "math"

// A Var is a variable of a function written over Ops.
type Var[V any] interface {
	Get() V
	Set(V)
}

// Ops are the operations the functions are written in: V is a word, the bits of a float64 for the
// float operations; C is a condition; L is a label.
type Ops[V, C, L any] interface {
	Const(x uint64) V
	Add(x, y V) V
	Sub(x, y V) V
	DivU(x, y V) V
	And(x, y V) V
	Or(x, y V) V
	Xor(x, y V) V
	Shl(x V, n uint8) V
	ShrU(x V, n uint8) V
	Sar(x V, n uint8) V
	I2F(x V) V
	F2I(x V) V
	FAdd(x, y V) V
	FSub(x, y V) V
	FMul(x, y V) V
	FDiv(x, y V) V
	FSqrt(x V) V
	// FMA is x*y + z rounded once.
	FMA(x, y, z V) V
	Eq(x, y V) C
	Ne(x, y V) C
	LtU(x, y V) C
	GeU(x, y V) C
	GtU(x, y V) C
	Lt(x, y V) C
	Le(x, y V) C
	Gt(x, y V) C
	Ge(x, y V) C
	FEq(x, y V) C
	FLt(x, y V) C
	FLe(x, y V) C
	FGt(x, y V) C
	FGe(x, y V) C
	And2(cs ...C) C
	Or2(cs ...C) C
	NotC(c C) C
	If(c C, then func())
	IfElse(c C, then, els func())
	Var(init V) Var[V]
	Loop(body func(brk, cont func()))
	Scratch(words int) V
	// Tab is the address of Table.
	Tab() V
	Load(base V, disp int32) V
	Store(base V, disp int32, x V)
	Label() L
	Jump(l L)
	Bind(l L)
}

// M has the functions, made with O.
type M[V, C, L any] struct {
	O Ops[V, C, L]
	// Unfused is Pow as glibc builds it for a machine without fused multiply-add: its other path
	// and no products contracted into the sums they feed.
	Unfused bool
}

// F is the constant float64 x.
func (m M[V, C, L]) F(x float64) V { return m.O.Const(math.Float64bits(x)) }

// W is the constant word of x, sign-extended: the int32 words of fdlibm are kept sign-extended.
func (m M[V, C, L]) W(x int64) V { return m.O.Const(uint64(x)) }

// hi is the high word of x, sign-extended (fdlibm's int32 GET_HIGH_WORD); lo the low word.
func (m M[V, C, L]) hi(x V) V { return m.O.Sar(x, 32) }
func (m M[V, C, L]) lo(x V) V { return m.O.And(x, m.O.Const(0xffffffff)) }

// insert is INSERT_WORDS: the float64 of high word h and low word l.
func (m M[V, C, L]) insert(h, l V) V { return m.O.Or(m.O.Shl(h, 32), m.lo(l)) }

// setHi and setLo are SET_HIGH_WORD and SET_LOW_WORD of x.
func (m M[V, C, L]) setHi(x, h V) V { return m.O.Or(m.lo(x), m.O.Shl(h, 32)) }
func (m M[V, C, L]) setLo(x, l V) V {
	return m.O.Or(m.O.And(x, m.O.Const(0xffffffff00000000)), m.lo(l))
}

func (m M[V, C, L]) add(x, y V) V { return m.O.FAdd(x, y) }
func (m M[V, C, L]) sub(x, y V) V { return m.O.FSub(x, y) }
func (m M[V, C, L]) mul(x, y V) V { return m.O.FMul(x, y) }
func (m M[V, C, L]) div(x, y V) V { return m.O.FDiv(x, y) }

// neg is -x and abs |x|: the sign bit flipped, cleared.
func (m M[V, C, L]) neg(x V) V { return m.O.Xor(x, m.O.Const(1<<63)) }
func (m M[V, C, L]) abs(x V) V { return m.O.And(x, m.O.Const(1<<63-1)) }

// fn runs body, which ends each of its paths with ret, and is what ret got.
func (m M[V, C, L]) fn(body func(ret func(V))) V {
	o := m.O
	res := o.Var(o.Const(0))
	done := o.Label()
	body(func(v V) {
		res.Set(v)
		o.Jump(done)
	})
	o.Bind(done)
	return res.Get()
}

// fns is fn of k results.
func (m M[V, C, L]) fns(k int, body func(ret func(...V))) []V {
	o := m.O
	res := make([]Var[V], k)
	for i := range res {
		res[i] = o.Var(o.Const(0))
	}
	done := o.Label()
	body(func(v ...V) {
		for i, x := range v {
			res[i].Set(x)
		}
		o.Jump(done)
	})
	o.Bind(done)
	out := make([]V, k)
	for i, r := range res {
		out[i] = r.Get()
	}
	return out
}

// table is t[i], i a word from 0 to len(t)-1, by a tree of compares.
func (m M[V, C, L]) table(i V, t []int64) V {
	o := m.O
	r := o.Var(m.W(t[0]))
	var pick func(lo, hi int)
	pick = func(lo, hi int) {
		if hi-lo == 1 {
			r.Set(m.W(t[lo]))
			return
		}
		mid := (lo + hi) / 2
		o.IfElse(o.LtU(i, m.W(int64(mid))), func() { pick(lo, mid) }, func() { pick(mid, hi) })
	}
	pick(0, len(t))
	return r.Get()
}

// poly is c[0] + x*(c[1] + x*(c[2] + ...)), Horner's rule as fdlibm writes it.
func (m M[V, C, L]) poly(x V, c ...float64) V {
	r := m.F(c[len(c)-1])
	for i := len(c) - 2; i >= 0; i-- {
		r = m.add(m.F(c[i]), m.mul(x, r))
	}
	return r
}

var (
	inf  = math.Inf(1)
	nan  = math.Float64frombits(0x7ff8000000000000)
	zero = 0.0
)

// shlv and shrv shift x by the word n, 0 to 63: one constant shift per bit of n.
func (m M[V, C, L]) shlv(x, n V) V { return m.shiftv(x, n, m.O.Shl) }
func (m M[V, C, L]) shrv(x, n V) V { return m.shiftv(x, n, m.O.ShrU) }

func (m M[V, C, L]) shiftv(x, n V, sh func(V, uint8) V) V {
	o := m.O
	v := o.Var(x)
	for k := range 6 {
		o.If(o.Ne(o.And(n, o.Const(1<<k)), o.Const(0)), func() { v.Set(sh(v.Get(), uint8(1<<k))) })
	}
	return v.Get()
}
