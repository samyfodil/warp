package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// strMaxBytes bounds the strings the string kernels copy or scan: longer ones decline, so a kernel,
// which nothing can interrupt, stays short.
const strMaxBytes = 1 << 16

// strHeader is a fresh flat string cell's header word without its size: the tag and ASCII known.
const strHeader = uint64(value.TagString) | uint64(value.StrAsciiYes)<<16

// asciiState is the ASCII classification of flat string cell s (value.StrAscii*).
func asciiState(b *kbuild.B, s kbuild.V) kbuild.V {
	return b.And(b.Load8(s, strAux), b.Const(uint64(value.StrAsciiMask)))
}

// markASCII records classification state on flat string cell s when it is still unknown: a store of
// metadata, which the collector never reads.
func markASCII(b *kbuild.B, s kbuild.V, state uint16) {
	aux := b.Load8(s, strAux)
	b.If(b.Zero(b.And(aux, b.Const(uint64(value.StrAsciiMask)))), func() {
		b.Store8(s, strAux, b.Or(aux, b.Const(uint64(state))))
	})
}

// stringArg is the flat cell of string operand p, of at most strMaxBytes bytes and not known to hold
// a non-ASCII byte. Anything else declines.
func stringArg(b *kbuild.B, p kbuild.Pair) kbuild.V {
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), b.Decline)
	s := flatString(b, b.And(p.Payload, b.Const(0xFFFFFFFF)))
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiNo))), b.Decline)
	b.If(b.GtU(b.Load32(s, cellBody), b.Const(strMaxBytes)), b.Decline)
	return s
}

// allocASCII is a fresh flat ASCII string cell of n bytes, its bytes for the caller to write, bumped
// from the allocation buffer (a young cell: no barrier); a full buffer asks for room. Nothing may
// decline after it: the kernel answers the cell.
func allocASCII(b *kbuild.B, n kbuild.V) kbuild.V {
	size := b.And(b.Add(n, b.Const(strBytes+7)), b.Const(^uint64(7)))
	cell := b.Load64(b.Const(0), mem.HdrHeapNext)
	end := b.Add(cell, size)
	b.If(b.GtU(end, b.Load64(b.Const(0), mem.HdrHeapLimit)), func() { b.Room(size) })
	b.Store64(b.Const(0), mem.HdrHeapNext, end)
	b.Store64(cell, 0, b.Or(b.Shl(size, 32), b.Const(strHeader)))
	b.Store32(cell, cellBody, n)
	b.Store32(cell, cellBody+4, n)
	return cell
}

// allocASCIIUnchecked is allocASCII of a caller that has checked the allocation buffer's room.
func allocASCIIUnchecked(b *kbuild.B, n kbuild.V) kbuild.V {
	size := b.And(b.Add(n, b.Const(strBytes+7)), b.Const(^uint64(7)))
	cell := b.Load64(b.Const(0), mem.HdrHeapNext)
	b.Store64(b.Const(0), mem.HdrHeapNext, b.Add(cell, size))
	b.Store64(cell, 0, b.Or(b.Shl(size, 32), b.Const(strHeader)))
	b.Store32(cell, cellBody, n)
	b.Store32(cell, cellBody+4, n)
	return cell
}

// asciiScan runs over the bytes of flat string cell s from byte i on: stop gets each byte and returns
// the condition on which the scan stops there. It is the index it stopped at, or the length.
func asciiScan(b *kbuild.B, s, i kbuild.V, stop func(c kbuild.V) kbuild.C) kbuild.V {
	n := b.Load32(s, cellBody)
	at := b.Var(i)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(at.Get(), n), l.Break)
		b.If(stop(b.Load8(b.Add(s, at.Get()), strBytes)), l.Break)
		at.Set(b.Add(at.Get(), b.Const(1)))
	})
	return at.Get()
}

// nonASCII is whether byte c is not ASCII.
func nonASCII(b *kbuild.B, c kbuild.V) kbuild.C { return b.NonZero(b.And(c, b.Const(0x80))) }

// inRange is whether lo <= c < lo+n, unsigned.
func inRange(b *kbuild.B, c kbuild.V, lo, n uint64) kbuild.C {
	return b.LtU(b.Sub(c, b.Const(lo)), b.Const(n))
}

// jsonPlain is whether byte c stands for itself in a JSON string literal both JSON.stringify and
// Python's json write: printable ASCII other than '"' and '\\'.
func jsonPlain(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.And2(inRange(b, c, 0x20, 0x7f-0x20), b.Ne(c, b.Const('"')), b.Ne(c, b.Const('\\')))
}

// jsonPlainWord is whether every byte of word x is jsonPlain: none has its top bit set, nor gets it
// with one added (0x7f) or 0x20 taken (a control character), and none is '"' or '\\'. Only a lane
// that is not plain carries or borrows into the next, so the test is exact.
func jsonPlainWord(b *kbuild.B, x kbuild.V) kbuild.C {
	zero := func(v kbuild.V) kbuild.V { return b.And(b.Sub(v, b.Const(lanes)), b.Not(v)) }
	bad := b.Or(b.Or(x, b.Add(x, b.Const(lanes))), b.Sub(x, b.Const(0x20*lanes)))
	bad = b.Or(bad, b.Or(zero(b.Xor(x, b.Const('"'*lanes))), zero(b.Xor(x, b.Const('\\'*lanes)))))
	return b.Zero(b.And(bad, b.Const(0x80*lanes)))
}

// jsonQuote answers the JSON string literal of flat string cell s when every byte is jsonPlain: s
// between double quotes. Any byte to escape declines. It tests the bytes a word at a time, polling
// after each.
func jsonQuote(b *kbuild.B, s kbuild.V) {
	n := b.Load32(s, cellBody)
	at := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LtU(b.Sub(n, at.Get()), b.Const(8)), l.Break)
		b.If(b.NotC(jsonPlainWord(b, b.Load64(b.Add(s, at.Get()), strBytes))), b.Decline)
		at.Set(b.Add(at.Get(), b.Const(8)))
		b.Poll()
	})
	i := asciiScan(b, s, at.Get(), func(c kbuild.V) kbuild.C { return b.NotC(jsonPlain(b, c)) })
	b.If(b.Ne(i, n), b.Decline)
	d := allocASCII(b, b.Add(n, b.Const(2)))
	b.Store8(d, strBytes, b.Const('"'))
	b.Store8(b.Add(d, n), strBytes+1, b.Const('"'))
	copyBytes(b, b.Add(d, b.Const(strBytes+1)), b.Add(s, b.Const(strBytes)), n)
	b.AnswerKind(value.KindString, d)
}

// requireASCII declines unless flat string cell s holds only ASCII bytes, classified so or scanned
// (the scan's finding recorded).
func requireASCII(b *kbuild.B, s kbuild.V) {
	b.If(b.Ne(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() {
		at := asciiScan(b, s, b.Const(0), func(c kbuild.V) kbuild.C { return nonASCII(b, c) })
		b.If(b.Ne(at, b.Load32(s, cellBody)), func() {
			markASCII(b, s, value.StrAsciiNo)
			b.Decline()
		})
		markASCII(b, s, value.StrAsciiYes)
	})
}

// copyBytes copies n bytes from arena offset src to arena offset dst, which do not overlap, a word
// at a time and then the bytes left: the offset past the last byte written.
func copyBytes(b *kbuild.B, dst, src, n kbuild.V) kbuild.V {
	q := b.Var(dst)
	s := b.Var(src)
	end := b.Add(src, n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.LtU(b.Sub(end, s.Get()), b.Const(8)), l.Break)
		b.Store64(q.Get(), 0, b.Load64(s.Get(), 0))
		q.Set(b.Add(q.Get(), b.Const(8)))
		s.Set(b.Add(s.Get(), b.Const(8)))
	})
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(s.Get(), end), l.Break)
		b.Store8(q.Get(), 0, b.Load8(s.Get(), 0))
		q.Set(b.Add(q.Get(), b.Const(1)))
		s.Set(b.Add(s.Get(), b.Const(1)))
	})
	return q.Get()
}

// notFound is a search's answer when it finds nothing.
const notFound = ^uint64(0)

// fnvBasis is the FNV-1a (32-bit) offset basis fnv starts from: arenastr.HashString's, the intern
// index's and the Map and Set tables' string hash.
const fnvBasis = 2166136261

// fnv folds the n bytes at p into the FNV-1a hash x.
func fnv(b *kbuild.B, x *kbuild.Var, p, n kbuild.V) {
	prime := b.Const(16777619)
	pv, nv := b.Var(p), b.Var(n)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(nv.Get()), l.Break)
		x.Set(b.Mul32(b.Xor(x.Get(), b.Load8(pv.Get(), 0)), prime))
		pv.Set(b.Add(pv.Get(), b.Const(1)))
		nv.Set(b.Sub(nv.Get(), b.Const(1)))
	})
}

// bytesEq is whether the n bytes at offsets p and q are the same.
func bytesEq(b *kbuild.B, p, q, n kbuild.V) kbuild.C {
	j := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(j.Get(), n), l.Break)
		b.If(b.Ne(b.Load8(b.Add(p, j.Get()), 0), b.Load8(b.Add(q, j.Get()), 0)), l.Break)
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	return b.Eq(j.Get(), n)
}

// findIn is the offset of the first (last) occurrence of the m bytes at needle among bytes lo to hi
// of the bytes at hay, or notFound: by findScan for a needle shorter than rkMin, else by findRK.
// With poll it polls as it goes.
func findIn(b *kbuild.B, hay, lo, hi, needle, m kbuild.V, last, poll bool) kbuild.V {
	i := b.Var(b.Const(notFound))
	b.If(b.LeU(b.Add(lo, m), hi), func() {
		b.IfElse(b.GeU(m, b.Const(rkMin)), func() { i.Set(findRK(b, hay, lo, hi, needle, m, last, poll)) }, func() {
			b.IfElse(b.Zero(m), func() {
				if last {
					i.Set(hi)
				} else {
					i.Set(lo)
				}
			}, func() { i.Set(findScan(b, hay, lo, hi, needle, m, last, poll)) })
		})
	})
	return i.Get()
}

// lanes is a byte in every lane of a word, times the byte.
const lanes = 0x0101010101010101

// hasZeroByte is whether a byte of word x is zero: a borrow out of a zero lane sets its top bit,
// and only a zero lane or one above it lends, so it never misses one.
func hasZeroByte(b *kbuild.B, x kbuild.V) kbuild.C {
	return b.NonZero(b.And(b.And(b.Sub(x, b.Const(lanes)), b.Not(x)), b.Const(0x80*lanes)))
}

// findScan is findIn of a needle of 1 to rkMin-1 bytes. Eight windows at a time it tests whether any
// starts with the needle's first byte (a zero byte in the word of their first bytes xor that byte
// in every lane), polling after each word; where one may, it takes the next eight windows one by
// one, each starting with that byte compared whole. The needle's first byte is read where it is
// used, which leaves registers to the caller. Offsets are signed, so a backward search stops below
// lo even at 0.
func findScan(b *kbuild.B, hay, lo, hi, needle, m kbuild.V, last, poll bool) kbuild.V {
	end := b.Sub(hi, m)
	at := b.Var(lo)
	if last {
		at.Set(end)
	}
	b.Loop(func(l *kbuild.Loop) {
		b.Loop(func(w *kbuild.Loop) {
			pat := b.Mul(b.Load8(needle, 0), b.Const(lanes))
			if last {
				b.If(b.Lt(b.Sub(at.Get(), b.Const(7)), lo), w.Break)
				b.If(hasZeroByte(b, b.Xor(b.Load64(b.Add(hay, at.Get()), -7), pat)), w.Break)
				at.Set(b.Sub(at.Get(), b.Const(8)))
			} else {
				b.If(b.Gt(b.Add(at.Get(), b.Const(7)), end), w.Break)
				b.If(hasZeroByte(b, b.Xor(b.Load64(b.Add(hay, at.Get()), 0), pat)), w.Break)
				at.Set(b.Add(at.Get(), b.Const(8)))
			}
			if poll {
				b.Poll()
			}
		})
		k := b.Var(b.Const(8))
		b.Loop(func(c *kbuild.Loop) {
			b.If(b.Zero(k.Get()), c.Break)
			if last {
				b.If(b.Lt(at.Get(), lo), func() {
					at.Set(b.Const(notFound))
					l.Break()
				})
			} else {
				b.If(b.Gt(at.Get(), end), func() {
					at.Set(b.Const(notFound))
					l.Break()
				})
			}
			p := b.Add(hay, at.Get())
			b.If(b.Eq(b.Load8(p, 0), b.Load8(needle, 0)), func() {
				b.If(bytesEq(b, b.Add(p, b.Const(1)), b.Add(needle, b.Const(1)), b.Sub(m, b.Const(1))), l.Break)
			})
			if last {
				at.Set(b.Sub(at.Get(), b.Const(1)))
			} else {
				at.Set(b.Add(at.Get(), b.Const(1)))
			}
			k.Set(b.Sub(k.Get(), b.Const(1)))
		})
		if poll {
			b.Poll()
		}
	})
	return at.Get()
}

// rkMin is the needle length from which findIn hashes: comparing at every position costs up to
// the needle's length at each, quadratic for a long needle.
const (
	rkMin   = 32
	primeRK = 16777619
)

// findRK is findIn of a needle that fits between lo and hi by Rabin-Karp, as Go's strings.Index
// and LastIndex fall back to: a rolling polynomial hash of the window (mod 2^64), the bytes compared
// only where it equals the needle's. Linear but for inputs made to collide, which cost a compare each.
func findRK(b *kbuild.B, hay, lo, hi, needle, m kbuild.V, last, poll bool) kbuild.V {
	prime := b.Const(primeRK)
	at := b.Var(lo)
	if last {
		at.Set(b.Sub(hi, m))
	}
	want, h, pow, j := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(1)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(j.Get(), m), l.Break)
		k := j.Get()
		if last {
			k = b.Sub(b.Sub(m, j.Get()), b.Const(1))
		}
		want.Set(b.Add(b.Mul(want.Get(), prime), b.Load8(b.Add(needle, k), 0)))
		h.Set(b.Add(b.Mul(h.Get(), prime), b.Load8(b.Add(hay, b.Add(at.Get(), k)), 0)))
		pow.Set(b.Mul(pow.Get(), prime))
		j.Set(b.Add(j.Get(), b.Const(1)))
	})
	res := b.Var(b.Const(notFound))
	b.Loop(func(l *kbuild.Loop) {
		if poll {
			b.Poll()
		}
		b.If(b.Eq(h.Get(), want.Get()), func() {
			b.If(bytesEq(b, b.Add(hay, at.Get()), needle, m), func() {
				res.Set(at.Get())
				l.Break()
			})
		})
		if last {
			b.If(b.Eq(at.Get(), lo), l.Break)
			at.Set(b.Sub(at.Get(), b.Const(1)))
			in, out := b.Load8(b.Add(hay, at.Get()), 0), b.Load8(b.Add(hay, b.Add(at.Get(), m)), 0)
			h.Set(b.Sub(b.Add(b.Mul(h.Get(), prime), in), b.Mul(pow.Get(), out)))
		} else {
			b.If(b.Eq(b.Add(at.Get(), m), hi), l.Break)
			in, out := b.Load8(b.Add(hay, b.Add(at.Get(), m)), 0), b.Load8(b.Add(hay, at.Get()), 0)
			h.Set(b.Sub(b.Add(b.Mul(h.Get(), prime), in), b.Mul(pow.Get(), out)))
			at.Set(b.Add(at.Get(), b.Const(1)))
		}
	})
	return res.Get()
}
