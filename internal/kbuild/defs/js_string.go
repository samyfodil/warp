package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{
		Name:  "StringToLowerCase",
		Core:  true,
		JS:    []kbuild.Binding{{Holder: "String.prototype", Name: "toLowerCase"}},
		Build: func(b *kbuild.B) { stringCase(b, caseLower, false) },
	})
	kbuild.Register(kbuild.Def{
		Name:  "StringToUpperCase",
		Core:  true,
		JS:    []kbuild.Binding{{Holder: "String.prototype", Name: "toUpperCase"}},
		Build: func(b *kbuild.B) { stringCase(b, caseUpper, false) },
	})
	kbuild.Register(kbuild.Def{
		Name:  "StringToLocaleLowerCase",
		Core:  true,
		JS:    []kbuild.Binding{{Holder: "String.prototype", Name: "toLocaleLowerCase"}},
		Build: func(b *kbuild.B) { stringCase(b, caseLower, true) },
	})
	kbuild.Register(kbuild.Def{
		Name:  "StringToLocaleUpperCase",
		Core:  true,
		JS:    []kbuild.Binding{{Holder: "String.prototype", Name: "toLocaleUpperCase"}},
		Build: func(b *kbuild.B) { stringCase(b, caseUpper, true) },
	})
	kbuild.Register(kbuild.Def{
		Name:  "StringLocaleCompare",
		Core:  true,
		JS:    []kbuild.Binding{{Holder: "String.prototype", Name: "localeCompare"}},
		Build: stringLocaleCompare,
	})
	kbuild.Register(kbuild.Def{
		Name:  "JSONStringifyString",
		JS:    []kbuild.Binding{{Holder: "JSON", Name: "stringify"}},
		Build: jsonStringifyString,
	})
}

// stringCase is String.prototype.toLowerCase (caseLower) or toUpperCase (caseUpper): an ASCII string
// flips its letters a word at a time, polling after each, itself when it has none; any other takes
// the full mapping (caseMapFull), a RangeError past the longest string. The words reach into the
// cells' padding, whose bytes nothing reads: a letter there only costs a copy. toLocaleLowerCase and
// toLocaleUpperCase (locale) are the same unless the first argument is not undefined: the locales then
// go to Go with the string (CallLocaleLower, CallLocaleUpper: CanonicalizeLocaleList, then the mapping
// of the first locale's language).
func stringCase(b *kbuild.B, mode caseMode, locale bool) {
	from := uint64('A')
	if mode == caseUpper {
		from = 'a'
	}
	s := jsThisStr(b)
	if locale {
		call := coreout.CallLocaleLower
		if mode == caseUpper {
			call = coreout.CallLocaleUpper
		}
		b.If(b.Eq(b.Resume(), b.Const(1)), func() {
			a := b.CallAnswer()
			b.Answer(a.Kind, a.Payload)
		})
		b.If(b.NonZero(b.Argc()), func() {
			l := b.Arg(0)
			b.If(b.Ne(l.Kind, b.Const(value.KindUndefined)), func() {
				b.Callback(call, b.Const(1), b.Const(0), b.Recv(), l)
			})
		})
	}
	n := b.Load32(s, cellBody)
	b.If(b.Eq(asciiState(b, s), b.Const(uint64(value.StrAsciiYes))), func() {
		at := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(at.Get(), n), func() {
				this := b.Recv()
				b.Answer(this.Kind, this.Payload)
			})
			b.If(b.NonZero(asciiFlips(b, b.Load64(b.Add(s, at.Get()), strBytes), from)), l.Break)
			at.Set(b.Add(at.Get(), b.Const(8)))
			b.Poll()
		})
		d := allocASCII(b, n)
		k := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(k.Get(), n), l.Break)
			x := b.Load64(b.Add(s, k.Get()), strBytes)
			b.Store64(b.Add(d, k.Get()), strBytes, b.Xor(x, asciiFlips(b, x, from)))
			k.Set(b.Add(k.Get(), b.Const(8)))
			b.Poll()
		})
		b.AnswerKind(value.KindString, d)
	})
	// A code unit takes at most three bytes: more than three times the longest string's units is
	// too long, fewer bytes than its units is not.
	out := caseMapFull(b, s, coreout.TableJSCase, mode, true, func(w, ascii kbuild.V) kbuild.V {
		b.If(b.GtU(w, b.Const(3*value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
		d := allocStr(b, w, b.NonZero(ascii))
		b.If(b.Zero(ascii), func() { markASCII(b, d, value.StrAsciiNo) })
		return d
	})
	b.If(b.GtU(b.Load32(out, cellBody), b.Const(value.MaxStringLength)), func() {
		b.If(b.GtU(unitLen(b, out), b.Const(value.MaxStringLength)), func() { b.Raise("RangeError", "Invalid string length") })
	})
	b.AnswerKind(value.KindString, out)
}

// jsonStringifyString is JSON.stringify(value) of a string value with no replacer and no space a
// wrapper object (whose unwrapping is observable): QuoteJSONString(value) when no character needs an
// escape. Any other call declines.
func jsonStringifyString(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Zero(argc), b.Decline)
	b.If(b.GeU(argc, b.Const(2)), func() {
		b.If(isObjectKind(b, b.Arg(1).Kind), b.Decline)
		b.If(b.GeU(b.Argc(), b.Const(3)), func() {
			b.If(isObjectKind(b, b.Arg(2).Kind), b.Decline)
		})
	})
	jsonQuote(b, stringArg(b, b.Arg(0)))
}

// An array object and its elements cell, as handNewArray makes them.
const (
	exoObjTotal  = (mem.CellHeaderSize + value.ExoObjBodySize + 7) &^ 7
	exoObjHeader = uint64(value.TagObject) | exoObjTotal<<32
	elemCellBase = mem.CellHeaderSize + value.ElemSlotsOff
)

// asciiFlips is 0x20 in each byte of word x of ASCII bytes that is in [from, from+26), else 0: the
// high bit of x+(0x80-from) in each lane is set from from on, that of x+(0x80-from-26) past the
// range, and no lane carries into the next.
func asciiFlips(b *kbuild.B, x kbuild.V, from uint64) kbuild.V {
	ge := b.Add(x, b.Const((0x80-from)*lanes))
	past := b.Add(x, b.Const((0x80-from-26)*lanes))
	return b.ShrU(b.And(b.And(ge, b.Not(past)), b.Const(0x80*lanes)), 2)
}

// stringLocaleCompare is localeCompare(that, locales, options): this and that converted to strings
// (that is "undefined" when missing), then Go constructs the Collator for locales and options and
// compares (CallLocaleCompare), as the Intl.Collator the specification ties it to does.
func stringLocaleCompare(b *kbuild.B) {
	jsThisStr(b)
	b.If(b.Eq(b.Resume(), b.Const(1)), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
	that := kbuild.Pair{Kind: b.Const(value.KindUndefined), Payload: b.Const(0)}
	kind, payload := b.Var(that.Kind), b.Var(that.Payload)
	b.If(b.NonZero(b.Argc()), func() {
		a := b.Arg(0)
		b.If(b.Ne(a.Kind, b.Const(value.KindUndefined)), func() {
			c := jsStrCell(b, a, func() { b.JSCoerceArg(b.Const(0), coreout.CoerceString) })
			kind.Set(b.Const(value.KindString))
			payload.Set(c)
		})
	})
	b.Callback(coreout.CallLocaleCompare, b.Const(1), b.Const(0), b.Recv(), kbuild.Pair{Kind: kind.Get(), Payload: payload.Get()})
}
