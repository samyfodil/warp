package defs

import (
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyContextVarGet", Py: []kbuild.Binding{{Holder: "_contextvars.ContextVar", Name: "get"}}, Build: pyContextVarGet})
}

const (
	// PyIOContextVar is a ContextVar's IO kind; its record's fields are the name and the default.
	PyIOContextVar = 16
	pyCvDefault    = 3

	// PyKernelContextOff is how far before the builtin kernel table's entries the running thread's
	// context's mapping, a dict, is (0 when it has no context yet).
	PyKernelContextOff = 88
)

// pyContextVarGet is ContextVar.get([default]) (py/runtime ctxvars.go): the value the running
// thread's context maps the variable to, else the default given, else the variable's own; a variable
// with neither (LookupError) declines. The mapping is keyed by the variables themselves, hashed by
// identity (ContextVar is final and defines no __hash__).
func pyContextVarGet(b *kbuild.B) {
	argc := b.Argc()
	b.If(b.Or2(b.LtU(argc, b.Const(1)), b.GtU(argc, b.Const(2))), b.Decline)
	cv := b.Arg(0)
	s := pyIOState(b, cv, PyIOContextVar)
	vars := b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelContextOff)
	b.If(b.NonZero(vars), func() {
		t := pyDictTable(b, kbuild.Pair{Kind: b.Const(model.KDict), Payload: vars})
		p := b.Zext32(cv.Payload)
		h := b.Xor(b.Shl(cv.Kind, 32), p)
		pyTableFind(b, t, cv.Kind, p, h, b.Const(uint64(value.HTEmpty)), func(ent kbuild.V) {
			b.Answer(b.Load64(ent, 16), b.Load64(ent, 24))
		})
	})
	b.If(b.Eq(argc, b.Const(2)), func() {
		d := b.Arg(1)
		b.Answer(d.Kind, d.Payload)
	})
	d := b.Load64(s, pySlot(pyCvDefault))
	b.If(b.NonZero(d), func() { b.Answer(d, b.Load64(s, pySlot(pyCvDefault)+8)) })
	b.Decline()
}
