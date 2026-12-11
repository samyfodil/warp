package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "Uint8ArrayFromHex", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array", Name: "fromHex"}}, Build: func(b *kbuild.B) { u8From(b, false) }})
	kbuild.Register(kbuild.Def{Name: "Uint8ArrayFromBase64", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array", Name: "fromBase64"}}, Build: func(b *kbuild.B) { u8From(b, true) }})
	kbuild.Register(kbuild.Def{Name: "Uint8ArraySetFromHex", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array.prototype", Name: "setFromHex"}}, Build: func(b *kbuild.B) { u8SetFrom(b, false) }})
	kbuild.Register(kbuild.Def{Name: "Uint8ArraySetFromBase64", Core: true, JS: []kbuild.Binding{{Holder: "Uint8Array.prototype", Name: "setFromBase64"}}, Build: func(b *kbuild.B) { u8SetFrom(b, true) }})
}

const (
	lastChunkLoose = iota
	lastChunkStrict
	lastChunkStopBeforePartial
)

func isBase64Space(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Or2(b.Eq(c, b.Const(' ')), b.Eq(c, b.Const('\t')), b.Eq(c, b.Const('\n')), b.Eq(c, b.Const('\f')), b.Eq(c, b.Const('\r')))
}

// base64Sextet is the six bits the character c stands for, or 255; plus and slash are the characters
// of 62 and 63 (those of the alphabet in use).
func base64Sextet(b *kbuild.B, c, plus, slash kbuild.V) kbuild.V {
	v := b.Var(b.Const(255))
	t := b.Sub(c, b.Const('A'))
	b.IfElse(b.LtU(t, b.Const(26)), func() { v.Set(t) }, func() {
		u := b.Sub(c, b.Const('a'))
		b.IfElse(b.LtU(u, b.Const(26)), func() { v.Set(b.Add(u, b.Const(26))) }, func() {
			d := b.Sub(c, b.Const('0'))
			b.IfElse(b.LtU(d, b.Const(10)), func() { v.Set(b.Add(d, b.Const(52))) }, func() {
				b.If(b.Eq(c, plus), func() { v.Set(b.Const(62)) })
				b.If(b.Eq(c, slash), func() { v.Set(b.Const(63)) })
			})
		})
	})
	return v.Get()
}

// decodeBase64 is the specification's FromBase64 over the n ASCII bytes at src, at most max bytes
// of them decoded, written at dst when write: how many bytes it consumed and wrote, and the reason
// (b64BadChar...) it ended on a SyntaxError, which leaves the bytes before it written. A chunk that does not fit is read
// to its end, which must be valid, and left.
func decodeBase64(b *kbuild.B, src, n, dst, max, url, mode kbuild.V, write bool) (read, out, bad kbuild.V) {
	i, rd, o, w, cnt, bd, ovf := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	plus, slash := b.Add(b.Const('+'), b.Shl(url, 1)), b.Add(b.Const('/'), b.Mul(url, b.Const('_'-'/')))
	skip := func() {
		b.Loop(func(s *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), s.Break)
			b.If(b.Zero(b.And(i.Get(), b.Const(0xffff))), func() { b.Poll() })
			b.If(b.NotC(isBase64Space(b, b.Load8(b.Add(src, i.Get()), 0))), s.Break)
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}
	put := func(k int32, x kbuild.V) {
		if write {
			b.Store8(b.Add(dst, o.Get()), k, x)
		}
	}
	emit := func(c kbuild.V) {
		b.If(b.Eq(c, b.Const(4)), func() {
			put(0, b.ShrU(w.Get(), 16))
			put(1, b.ShrU(w.Get(), 8))
			put(2, w.Get())
			o.Set(b.Add(o.Get(), b.Const(3)))
		})
		b.If(b.Eq(c, b.Const(3)), func() {
			put(0, b.ShrU(w.Get(), 10))
			put(1, b.ShrU(w.Get(), 2))
			o.Set(b.Add(o.Get(), b.Const(2)))
		})
		b.If(b.Eq(c, b.Const(2)), func() {
			put(0, b.ShrU(w.Get(), 4))
			o.Set(b.Add(o.Get(), b.Const(1)))
		})
	}
	b.If(b.NonZero(max), func() {
		b.Loop(func(l *kbuild.Loop) {
			b.Poll()
			k := b.Var(b.Const(0))
			b.Loop(func(f *kbuild.Loop) {
				b.If(b.Or2(b.NonZero(cnt.Get()), b.GtU(b.Add(i.Get(), b.Const(4)), n), b.GtU(b.Add(o.Get(), b.Const(3)), max), b.GeU(k.Get(), b.Const(1<<14))), f.Break)
				p := b.Add(src, i.Get())
				v0, v1, v2, v3 := base64Sextet(b, b.Load8(p, 0), plus, slash), base64Sextet(b, b.Load8(p, 1), plus, slash), base64Sextet(b, b.Load8(p, 2), plus, slash), base64Sextet(b, b.Load8(p, 3), plus, slash)
				b.If(b.GeU(b.Or(b.Or(v0, v1), b.Or(v2, v3)), b.Const(64)), f.Break)
				if write {
					q := b.Add(dst, o.Get())
					b.Store8(q, 0, b.Or(b.Shl(v0, 2), b.ShrU(v1, 4)))
					b.Store8(q, 1, b.Or(b.Shl(v1, 4), b.ShrU(v2, 2)))
					b.Store8(q, 2, b.Or(b.Shl(v2, 6), v3))
				}
				o.Set(b.Add(o.Get(), b.Const(3)))
				i.Set(b.Add(i.Get(), b.Const(4)))
				rd.Set(i.Get())
				k.Set(b.Add(k.Get(), b.Const(1)))
			})
			skip()
			b.If(b.Eq(i.Get(), n), func() {
				fin := b.Var(b.Const(1))
				b.If(b.NonZero(cnt.Get()), func() {
					b.If(b.Eq(mode, b.Const(lastChunkStopBeforePartial)), func() { fin.Set(b.Const(0)) })
					b.If(b.Eq(mode, b.Const(lastChunkStrict)), func() { fin.Set(b.Const(0)); bd.Set(b.Const(b64Single)) })
					b.If(b.Eq(mode, b.Const(lastChunkLoose)), func() {
						b.IfElse(b.Eq(cnt.Get(), b.Const(1)), func() { fin.Set(b.Const(0)); bd.Set(b.Const(b64Single)) }, func() {
							b.IfElse(b.NonZero(ovf.Get()), func() { fin.Set(b.Const(0)) }, func() { emit(cnt.Get()) })
						})
					})
				})
				b.If(b.NonZero(fin.Get()), func() { rd.Set(n) })
				l.Break()
			})
			c := b.Load8(b.Add(src, i.Get()), 0)
			i.Set(b.Add(i.Get(), b.Const(1)))
			b.IfElse(b.Eq(c, b.Const('=')), func() {
				b.If(b.LtU(cnt.Get(), b.Const(2)), func() { bd.Set(b.Const(b64BadChar)); l.Break() })
				skip()
				b.If(b.Eq(cnt.Get(), b.Const(2)), func() {
					b.If(b.Eq(i.Get(), n), func() {
						b.If(b.Eq(mode, b.Const(lastChunkLoose)), func() { bd.Set(b.Const(b64BadChar)) })
						b.If(b.Eq(mode, b.Const(lastChunkStrict)), func() { bd.Set(b.Const(b64Single)) })
						l.Break()
					})
					b.IfElse(b.Eq(b.Load8(b.Add(src, i.Get()), 0), b.Const('=')), func() {
						i.Set(b.Add(i.Get(), b.Const(1)))
						skip()
					}, func() { bd.Set(b.Const(b64BadChar)); l.Break() })
				})
				b.If(b.LtU(i.Get(), n), func() { bd.Set(b.Const(b64BadChar)); l.Break() })
				extra := b.Var(b.And(w.Get(), b.Const(3)))
				b.If(b.Eq(cnt.Get(), b.Const(2)), func() { extra.Set(b.And(w.Get(), b.Const(15))) })
				b.If(b.And2(b.Eq(mode, b.Const(lastChunkStrict)), b.NonZero(extra.Get())), func() { bd.Set(b.Const(b64PadBits)); l.Break() })
				b.If(b.NonZero(ovf.Get()), l.Break)
				emit(cnt.Get())
				rd.Set(n)
				l.Break()
			}, func() {
				v := base64Sextet(b, c, plus, slash)
				b.If(b.Eq(v, b.Const(255)), func() { bd.Set(b.Const(b64BadChar)); l.Break() })
				room := b.Sub(max, o.Get())
				b.If(b.Or2(b.Zero(room), b.And2(b.Eq(room, b.Const(1)), b.Eq(cnt.Get(), b.Const(2))), b.And2(b.Eq(room, b.Const(2)), b.Eq(cnt.Get(), b.Const(3)))), func() { ovf.Set(b.Const(1)) })
				w.Set(b.Or(b.Shl(w.Get(), 6), v))
				cnt.Set(b.Add(cnt.Get(), b.Const(1)))
				b.If(b.Eq(cnt.Get(), b.Const(4)), func() {
					b.If(b.NonZero(ovf.Get()), l.Break)
					emit(cnt.Get())
					w.Set(b.Const(0))
					cnt.Set(b.Const(0))
					rd.Set(i.Get())
				})
			})
		})
	})
	return rd.Get(), o.Get(), bd.Get()
}

// decodeHex is the specification's FromHex over the n ASCII bytes at src, at most max bytes of them
// decoded, written at dst when write; an odd n is an error before any byte.
func decodeHex(b *kbuild.B, src, n, dst, max kbuild.V, write bool) (read, out, bad kbuild.V) {
	rd, o, bd := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.And(n, b.Const(1)))
	isHex := func(c kbuild.V) kbuild.C {
		return b.Or2(b.LtU(b.Sub(c, b.Const('0')), b.Const(10)), b.LtU(b.Sub(b.Or(c, b.Const(0x20)), b.Const('a')), b.Const(6)))
	}
	// nibble is the value of a hexadecimal digit: its low four bits, 9 more for a letter (bit 6).
	nibble := func(c kbuild.V) kbuild.V {
		return b.Add(b.And(c, b.Const(15)), b.Mul(b.And(b.ShrU(c, 6), b.Const(1)), b.Const(9)))
	}
	b.If(b.Zero(bd.Get()), func() {
		b.Loop(func(l *kbuild.Loop) {
			b.Poll()
			pairs := b.Var(b.Sub(max, o.Get()))
			left := b.ShrU(b.Sub(n, rd.Get()), 1)
			b.If(b.GtU(pairs.Get(), left), func() { pairs.Set(left) })
			b.If(b.GtU(pairs.Get(), b.Const(1<<15)), func() { pairs.Set(b.Const(1 << 15)) })
			b.If(b.Zero(pairs.Get()), l.Break)
			ps, pd := b.Add(src, rd.Get()), b.Add(dst, o.Get())
			k := b.Var(b.Const(0))
			b.Loop(func(e *kbuild.Loop) {
				b.If(b.GeU(k.Get(), pairs.Get()), e.Break)
				p := b.Add(ps, b.Shl(k.Get(), 1))
				hi, lo := b.Load8(p, 0), b.Load8(p, 1)
				b.If(b.NotC(b.And2(isHex(hi), isHex(lo))), func() { bd.Set(b.Const(1)); e.Break() })
				if write {
					b.Store8(b.Add(pd, k.Get()), 0, b.Or(b.Shl(nibble(hi), 4), nibble(lo)))
				}
				k.Set(b.Add(k.Get(), b.Const(1)))
			})
			o.Set(b.Add(o.Get(), k.Get()))
			rd.Set(b.Add(rd.Get(), b.Shl(k.Get(), 1)))
			b.If(b.NonZero(bd.Get()), l.Break)
		})
	})
	return rd.Get(), o.Get(), bd.Get()
}

// u8Receiver is the view of this Uint8Array, on a buffer that is not shared; the checks that run before
// the arguments are read: not a Uint8Array, and for a write an immutable buffer.
func u8Receiver(b *kbuild.B, which uint64, method string, write bool) *taView {
	p := b.Recv()
	ta := internalCell(b, p.Kind, p.Payload, value.TagTypedArray)
	b.If(b.Zero(ta), func() { incompatibleReceiver(b, "Uint8Array.prototype."+method) })
	b.If(b.Ne(b.Load32(ta, cellBody+value.TAKindOff), b.Const(uint64(value.TAUint8))), func() {
		// sic: V8 prints a typed array of another kind as undefined
		b.Raise("TypeError", "Method Uint8Array.prototype."+method+" called on incompatible receiver undefined")
	})
	t := typedArrayView(b, ta, which)
	b.If(b.And2(b.NonZero(t.ab), b.NonZero(b.Const(btoi(write)))), func() {
		b.If(b.NonZero(b.And(b.Load32(t.ab, cellBody+value.ABFlagsOff), b.Const(uint64(value.ABImmutable)))), func() {
			b.Raise("TypeError", "Uint8Array.prototype."+method+" called on a Uint8Array backed by an immutable ArrayBuffer")
		})
	})
	return t
}

// u8Detached raises V8's TypeError for Uint8Array.prototype method on a view its buffer no longer holds.
func u8Detached(b *kbuild.B, method string) {
	b.Raise("TypeError", "Cannot perform Uint8Array.prototype."+method+" on a detached or out-of-bounds ArrayBuffer")
}

// The reasons decodeBase64 and decodeHex end on a SyntaxError, and V8's messages for them.
const (
	b64BadChar = 1 + iota
	b64Single
	b64PadBits
)

var u8DecodeMessages = [...]string{
	b64BadChar: "Found a character that cannot be part of a valid base64 string.",
	b64Single:  "The base64 input terminates with a single character, excluding padding (=).",
	b64PadBits: "The base64 input terminates with non-zero padding bits.",
}

// raiseDecodeError raises the SyntaxError for the reason bad, if any.
func raiseDecodeError(b *kbuild.B, bad kbuild.V, base64 bool) {
	if !base64 {
		b.If(b.NonZero(bad), func() { b.Raise("SyntaxError", "Input string must contain hex characters in even length") })
		return
	}
	for code := b64BadChar; code <= b64PadBits; code++ {
		b.If(b.Eq(bad, b.Const(uint64(code))), func() { b.Raise("SyntaxError", u8DecodeMessages[code]) })
	}
}

// u8String is the ASCII bytes of argument 0, a string, and their count; no string is a TypeError,
// and a string of other characters is all of builtin which in Go.
func u8String(b *kbuild.B, which uint64) (src, n kbuild.V) {
	notString := func() { b.Raise("TypeError", "input argument must be a string") }
	b.If(b.Zero(b.Argc()), notString)
	p := b.Arg(0)
	b.If(b.Ne(p.Kind, b.Const(value.KindString)), notString)
	s := jsStrCell(b, p, func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
	b.If(b.NotC(isASCII(b, s)), func() { whole(b, which) })
	return b.Add(s, b.Const(strBytes)), b.Load32(s, cellBody)
}

// u8Optioned is the state of a run that asked Go to read the options (CallU8Options).
const u8Optioned = 3

// u8Options is the alphabet (1 for the URL one), omitPadding and lastChunkHandling of the options at
// argument i: Go reads them, getters and all, unless there are none (CallU8Options), and the run
// that follows resumes with them.
func u8Options(b *kbuild.B, i int, decode bool) (url, omit, lastChunk kbuild.V) {
	st := b.Resume()
	packed := b.Var(b.Const(0))
	b.If(b.Eq(st, b.Const(u8Optioned)), func() { packed.Set(b.F2I(b.CallAnswer().Payload)) })
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		a := b.Arg(i)
		b.If(b.And2(b.Ne(a.Kind, b.Const(value.KindUndefined)), b.Ne(st, b.Const(u8Optioned))), func() {
			kind := uint64(0)
			if decode {
				kind = 1
			}
			b.Callback(coreout.CallU8Options, b.Const(u8Optioned), b.Const(0), a, kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.Const(kind)})
		})
	})
	return b.And(packed.Get(), b.Const(1)), b.And(b.ShrU(packed.Get(), 1), b.Const(1)), b.And(b.ShrU(packed.Get(), 2), b.Const(3))
}

// u8SetFrom is setFromHex(string) and setFromBase64(string, options): the
// bytes the string decodes to, as many as fit, written at the start of this Uint8Array before a
// SyntaxError is raised or the {read, written} object is made.
func u8SetFrom(b *kbuild.B, base64 bool) {
	name, which := "setFromHex", uint64(coreout.WholeUint8ArraySetFromHex)
	if base64 {
		name, which = "setFromBase64", uint64(coreout.WholeUint8ArraySetFromBase64)
	}
	wholeAnswer(b)
	t := u8Receiver(b, which, name, true)
	src, n := u8String(b, which)
	url, lastChunk := b.Const(0), b.Const(lastChunkLoose)
	if base64 {
		url, _, lastChunk = u8Options(b, 1, true)
	}
	b.If(b.NonZero(t.oob.Get()), func() { u8Detached(b, name) })
	b.Poll()
	dst := taElemAt(b, t, b.Const(0))
	var read, out, bad kbuild.V
	if base64 {
		read, out, bad = decodeBase64(b, src, n, dst, t.length.Get(), url, lastChunk, true)
	} else {
		read, out, bad = decodeHex(b, src, n, dst, t.length.Get(), true)
	}
	raiseDecodeError(b, bad, base64)
	num := func(x kbuild.V) kbuild.Pair { return kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(x)} }
	b.AnswerKind(value.KindObject, newResult(b, value.ResultReadWritten, num(read), num(out)))
}

// u8Decoded is the state of a run that asked Go for a Uint8Array too big for the kernel to make
// (CallUint8ArrayFromBase64), after the options were read.
const u8Decoded = 4

// u8From is Uint8Array.fromHex(string) and fromBase64(string, options): a
// new Uint8Array of the bytes the string decodes to, for base64 counted in a first pass that writes
// nothing; more than taNewMax bytes Go makes, from the options already read.
func u8From(b *kbuild.B, base64 bool) {
	which := uint64(coreout.WholeUint8ArrayFromHex)
	if base64 {
		which = uint64(coreout.WholeUint8ArrayFromBase64)
	}
	wholeAnswer(b)
	b.If(b.Eq(b.Resume(), b.Const(u8Decoded)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	src, n := u8String(b, which)
	url, lastChunk := b.Const(0), b.Const(lastChunkLoose)
	big := func() { whole(b, which) }
	if base64 {
		url, _, lastChunk = u8Options(b, 1, true)
		big = func() {
			word := b.Or(url, b.Shl(lastChunk, 2))
			b.Callback(coreout.CallUint8ArrayFromBase64, b.Const(u8Decoded), b.Const(0), b.Arg(0), kbuild.Pair{Kind: b.Const(value.KindNumber), Payload: b.I2F(word)})
		}
	}
	b.Poll()
	max := b.Const(noMaxBytes)
	count := b.Var(b.Const(0))
	pass := func(dst kbuild.V, write bool) {
		var out, bad kbuild.V
		if base64 {
			_, out, bad = decodeBase64(b, src, n, dst, max, url, lastChunk, write)
		} else {
			_, out, bad = decodeHex(b, src, n, dst, max, write)
		}
		raiseDecodeError(b, bad, base64)
		count.Set(out)
	}
	if base64 {
		pass(b.Const(0), false)
	} else {
		count.Set(b.ShrU(n, 1))
	}
	obj, dst := allocTypedArray(b, b.Const(uint64(value.TAUint8)), count.Get(), b.Const(1), big)
	pass(dst, true)
	b.AnswerKind(value.KindObject, obj)
}

const noMaxBytes = 1 << 53

func btoi(x bool) uint64 {
	if x {
		return 1
	}
	return 0
}
