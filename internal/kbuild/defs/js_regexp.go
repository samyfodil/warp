package defs

import (
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/value"
)

// regExpFlags are RegExp.prototype's flag getters, in the order of their whole ids
// (coreout.WholeRegExpFlag), with the bits they read.
var regExpFlags = [...]struct {
	name string
	bit  uint32
}{
	{"global", value.ReGlobal}, {"ignoreCase", value.ReIgnoreCase}, {"multiline", value.ReMultiline},
	{"dotAll", value.ReDotAll}, {"unicode", value.ReUnicode}, {"sticky", value.ReSticky},
	{"hasIndices", value.ReHasIndices}, {"unicodeSets", value.ReUnicodeSets},
}

func init() {
	for i, f := range regExpFlags {
		which := uint64(coreout.WholeRegExpFlag + i)
		kbuild.Register(kbuild.Def{Name: "RegExp" + string(f.name[0]-'a'+'A') + f.name[1:], Core: true,
			JS: []kbuild.Binding{{Holder: "RegExp.prototype", Name: "get " + f.name}},
			Build: func(b *kbuild.B) {
				re := thisRegExp(b, which)
				answerBool(b, b.ShrU(b.And(b.Load32(re, cellBody+value.ReFlagsOff), b.Const(uint64(f.bit))), uint8(bitIndex(f.bit))))
			}})
	}
	kbuild.Register(kbuild.Def{Name: "RegExpSource", Core: true, JS: []kbuild.Binding{{Holder: "RegExp.prototype", Name: "get source"}},
		Build: regExpSource})
}

// thisRegExp is the TagRegExp cell of this RegExp object; any other receiver, %RegExp.prototype%
// among them, is all of builtin which in Go.
func thisRegExp(b *kbuild.B, which uint64) kbuild.V {
	wholeAnswer(b)
	t := b.Recv()
	re := internalCell(b, t.Kind, t.Payload, value.TagRegExp)
	b.If(b.Zero(re), func() { whole(b, which) })
	return re
}

// regExpSource is the source getter of a RegExp whose pattern EscapeRegExpPattern leaves as it is:
// not empty, and holding no "/", no line terminator, and no byte that starts U+2028 or U+2029. The
// answer is the pattern itself. Any other is the Go builtin's.
func regExpSource(b *kbuild.B) {
	which := uint64(coreout.WholeRegExpSource)
	re := thisRegExp(b, which)
	src := b.Load32(re, cellBody+value.ReSourceOff)
	n := b.Load32(src, cellBody)
	b.If(b.Zero(n), func() { whole(b, which) })
	at := b.Add(src, b.Const(strBytes))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		c := b.Load8(b.Add(at, i.Get()), 0)
		b.If(b.Or2(b.Or2(b.Eq(c, b.Const('/')), b.Eq(c, b.Const('\n'))), b.Or2(b.Eq(c, b.Const('\r')), b.Eq(c, b.Const(0xe2)))), func() { whole(b, which) })
		i.Set(b.Add(i.Get(), b.Const(1)))
		b.Poll()
	})
	b.AnswerKind(value.KindString, src)
}
