package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "SymbolFor", Core: true, JS: []kbuild.Binding{{Holder: "Symbol", Name: "for"}}, Build: symbolFor})
	kbuild.Register(kbuild.Def{Name: "SymbolKeyFor", Core: true, JS: []kbuild.Binding{{Holder: "Symbol", Name: "keyFor"}}, Build: symbolKeyFor})
}

// symbolFor is Symbol.for(key) of a string the registry (mem.HdrSymbolRegistry) holds: the symbol
// registered under it. A key not yet registered, and any other key, are the Go builtin's. The
// registry is made with %Symbol%, before this can run, and holds nothing but symbols.
func symbolFor(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeSymbolFor)) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	k := b.Arg(0)
	b.If(b.Ne(k.Kind, b.Const(value.KindString)), other)
	key := internedRef(b, k.Payload, other, other)
	pyOwnEntry(b, b.Load32(b.Const(0), mem.HdrSymbolRegistry), key, value.PropPrivate, func(e kbuild.V) {
		b.AnswerKind(value.KindSymbol, b.Load64(e, value.PropValueOff+8))
	})
	other()
}

// symbolKeyFor is Symbol.keyFor(sym) of a symbol: its description when Symbol.for made it
// (value.SymRegisteredAux), which is the key it is registered under, else undefined. Any other
// value is the Go builtin's.
func symbolKeyFor(b *kbuild.B) {
	other := func() { whole(b, uint64(coreout.WholeSymbolKeyFor)) }
	wholeAnswer(b)
	b.If(b.Zero(b.Argc()), other)
	s := b.Arg(0)
	b.If(b.Ne(s.Kind, b.Const(value.KindSymbol)), other)
	sym := objRef(b, s.Payload)
	b.If(b.Zero(b.And(b.Load16(sym, strAux), b.Const(uint64(value.SymRegisteredAux)))), func() {
		b.AnswerKind(value.KindUndefined, b.Const(0))
	})
	b.AnswerKind(value.KindString, b.Load32(sym, cellBody+value.SymDescOff))
}
