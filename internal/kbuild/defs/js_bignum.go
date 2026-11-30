package defs

import "github.com/samyfodil/warp/internal/kbuild"

// A bignum is n little-endian 32-bit limbs at an arena address: the kernels have no wide
// arithmetic, so the digit generators of Number's formatting work on these, a limb a word's half.
type bignum struct {
	b       *kbuild.B
	base, n kbuild.V
}

const limbMask = 1<<32 - 1

func (x bignum) at(i kbuild.V) kbuild.V { return x.b.Add(x.base, x.b.Shl(i, 2)) }

func (x bignum) each(f func(i, p kbuild.V)) {
	b := x.b
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), x.n), l.Break)
		f(i.Get(), x.at(i.Get()))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
}

func (x bignum) zero() {
	x.each(func(_, p kbuild.V) { x.b.Store32(p, 0, x.b.Const(0)) })
}

func (x bignum) limb(i, v kbuild.V) { x.b.Store32(x.at(i), 0, v) }

// setSmall makes x the word v below 2^32.
func (x bignum) setSmall(v kbuild.V) {
	x.zero()
	x.b.Store32(x.base, 0, v)
}

// setShifted makes x the integer f below 2^53 shifted left by sh bits.
func (x bignum) setShifted(f, sh kbuild.V) {
	b := x.b
	x.zero()
	q := b.ShrU(sh, 5)
	rb := b.And(sh, b.Const(31))
	t0 := shlv(b, b.And(f, b.Const(limbMask)), rb)
	x.limb(q, b.And(t0, b.Const(limbMask)))
	t1 := b.Add(shlv(b, b.ShrU(f, 32), rb), b.ShrU(t0, 32))
	x.limb(b.Add(q, b.Const(1)), b.And(t1, b.Const(limbMask)))
	x.limb(b.Add(q, b.Const(2)), b.ShrU(t1, 32))
}

// setPow2 makes x the integer 2^sh.
func (x bignum) setPow2(sh kbuild.V) {
	b := x.b
	x.zero()
	x.limb(b.ShrU(sh, 5), shlv(b, b.Const(1), b.And(sh, b.Const(31))))
}

// mulSmall multiplies x by the word m below 2^32.
func (x bignum) mulSmall(m kbuild.V) {
	b := x.b
	carry := b.Var(b.Const(0))
	x.each(func(_, p kbuild.V) {
		t := b.Add(b.Mul(b.Load32(p, 0), m), carry.Get())
		b.Store32(p, 0, t)
		carry.Set(b.ShrU(t, 32))
	})
}

// mulPow multiplies x by radix^k for the word k: by the largest power of the radix below 2^32 as
// often as it fits, then by the radix.
func (x bignum) mulPow(radix, k kbuild.V) {
	b := x.b
	chunk := b.Var(radix)
	width := b.Var(b.Const(1))
	b.Loop(func(l *kbuild.Loop) {
		next := b.Mul(chunk.Get(), radix)
		b.If(b.GeU(next, b.Const(1<<32)), l.Break)
		chunk.Set(next)
		width.Set(b.Add(width.Get(), b.Const(1)))
	})
	left := b.Var(k)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LtU(left.Get(), width.Get()), l.Break)
		x.mulSmall(chunk.Get())
		left.Set(b.Sub(left.Get(), width.Get()))
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(left.Get()), l.Break)
		x.mulSmall(radix)
		left.Set(b.Sub(left.Get(), b.Const(1)))
	})
}

// add sets x to y + z, or adds y to x for z = x.
func (x bignum) add(y, z bignum) {
	b := x.b
	carry := b.Var(b.Const(0))
	x.each(func(i, p kbuild.V) {
		t := b.Add(b.Add(b.Load32(y.at(i), 0), b.Load32(z.at(i), 0)), carry.Get())
		b.Store32(p, 0, t)
		carry.Set(b.ShrU(t, 32))
	})
}

// sub subtracts y from x, which is not less.
func (x bignum) sub(y bignum) {
	b := x.b
	borrow := b.Var(b.Const(0))
	x.each(func(i, p kbuild.V) {
		t := b.Sub(b.Sub(b.Load32(p, 0), b.Load32(y.at(i), 0)), borrow.Get())
		b.Store32(p, 0, t)
		borrow.Set(b.ShrU(t, 63))
	})
}

const (
	cmpEq = iota
	cmpLt
	cmpGt
)

// cmp is cmpLt, cmpEq or cmpGt for x against y.
func (x bignum) cmp(y bignum) kbuild.V {
	b := x.b
	res := b.Var(b.Const(cmpEq))
	i := b.Var(x.n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(i.Get()), l.Break)
		i.Set(b.Sub(i.Get(), b.Const(1)))
		p, q := b.Load32(x.at(i.Get()), 0), b.Load32(y.at(i.Get()), 0)
		b.If(b.Ne(p, q), func() {
			res.Set(b.Const(cmpGt))
			b.If(b.LtU(p, q), func() { res.Set(b.Const(cmpLt)) })
			l.Break()
		})
	})
	return res.Get()
}
