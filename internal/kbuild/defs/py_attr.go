package defs

import (
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	kbuild.Register(kbuild.Def{Name: "PyHasattr", Py: []kbuild.Binding{{Holder: "builtins", Name: "hasattr"}}, Build: func(b *kbuild.B) { pyAttrPlan(b, attrHas) }})
	kbuild.Register(kbuild.Def{Name: "PyGetattr", Py: []kbuild.Binding{{Holder: "builtins", Name: "getattr"}}, Build: func(b *kbuild.B) { pyAttrPlan(b, attrGet) }})
	kbuild.Register(kbuild.Def{Name: "PyObjectGetattribute", Py: []kbuild.Binding{{Holder: "object", Name: "__getattribute__"}},
		Build: func(b *kbuild.B) { pyAttrPlan(b, attrGeneric) }})
}

// The lookups the plan table answers.
const (
	attrHas = iota
	attrGet
	// attrGeneric is object.__getattribute__(x, name): the lookup no class's own __getattribute__ or
	// __getattr__ takes part in, of an instance.
	attrGeneric
)

// The attribute plan table's layout and answers (py/runtime attrplans.go); TestKernelLayout checks
// them against the runtime's own.
const (
	PyPlanEntrySize = 32
	PyPlanKeyOff    = 0
	PyPlanNameOff   = 8
	PyPlanVerOff    = 12
	PyPlanResultOff = 16
	PyPlanPropOff   = 24

	PyPlanAbsent  = 1
	PyPlanPresent = 2
	// PyPlanOwn: the name is an instance's own entry under the property key at PyPlanPropOff, and
	// the class has nothing under it; a receiver without the entry declines.
	PyPlanOwn = 3
	// PyPlanFuncAbsent: a function (a bound method's) without an attribute dict, the entry under
	// the property key at PyPlanPropOff, finds no attribute of the name.
	PyPlanFuncAbsent = 4
	// PyPlanMethod: an instance's class gives a function, its ref in the answer's high word, which no
	// own entry under the property key at PyPlanPropOff shadows; a receiver with the entry declines.
	PyPlanMethod = 5
	// PyPlanDictOwn: an instance that reads through its dict holds the name as a str key of it; a
	// receiver whose dict does not declines.
	PyPlanDictOwn = 6
	// PyPlanDequeLen: a truth plan's instance is true when its deque state holds an item (its
	// class's __len__ is deque's).
	PyPlanDequeLen = 7
	// PyPlanGeneric marks the key of a plan of attrGeneric's lookup.
	PyPlanGeneric = 1 << 63
	// PyPlanTruth marks the key of a truth plan: an instance's class gives neither __bool__ nor
	// __len__, so the instance is true. Its name is PyPlanFlagName, which no str cell's ref is.
	PyPlanTruth = 1 << 62
	// PyPlanIter marks the key of an iter plan: an instance's class gives no __iter__, so iter of the
	// instance is its builtin base's iterator owned by it.
	PyPlanIter = 1 << 61
	// PyPlanLen marks the key of a len plan: an instance of a str subclass whose class's __len__ is
	// str's has its str's length.
	PyPlanLen      = 1 << 60
	PyPlanFlagName = 1

	pyClsVersion = cellBody + value.PyClsVersionOff + 8
	cellSize     = 4
	plainCell    = (mem.CellHeaderSize + value.ObjBodySize + 7) &^ 7
	funcCell     = (mem.CellHeaderSize + value.FuncObjBodySize + 7) &^ 7
	exoCell      = (mem.CellHeaderSize + value.ExoObjBodySize + 7) &^ 7
)

// pyFuncAttrs are the attributes py/runtime's getAttr finds on every function, whatever its
// __dict__ holds: hasattr of one is True.
var pyFuncAttrs = []string{"__name__", "__qualname__", "__doc__", "__module__", "__dict__"}

// pyAttrPlan is hasattr(x, name), getattr(x, name[, default]) or object.__getattribute__(x, name)
// (mode) of a str name answered by the attribute plan table: the entry for x's key and the name's
// cell, taken while x's class (an instance's or a class's own) keeps the version tag the entry holds.
// hasattr answers whether the name is found; getattr answers its default when it is absent; getattr
// and object.__getattribute__ answer an instance's own entry's value or its dict's under the name
// (one that reads through a dict), and a bound method of its class's function. An unseen pair, a stale entry, a found value of another sort, a missing own entry and
// one that shadows the class's function decline. hasattr of a function and one of pyFuncAttrs is True.
func pyAttrPlan(b *kbuild.B, mode int) {
	argc := b.Argc()
	if mode == attrGet {
		b.If(b.Or2(b.LtU(argc, b.Const(2)), b.GtU(argc, b.Const(3))), b.Decline)
	} else {
		b.If(b.Ne(argc, b.Const(2)), b.Decline)
	}
	x, name := b.Arg(0), b.Arg(1)
	b.If(b.Ne(name.Kind, b.Const(value.KindString)), b.Decline)
	nameRef := b.And(name.Payload, b.Const(0xffffffff))
	if mode == attrHas {
		b.If(b.Eq(x.Kind, b.Const(value.KindFunction)), func() {
			s := flatString(b, nameRef)
			for _, n := range pyFuncAttrs {
				pyIsLit(b, s, n, func() { answerBool(b, b.Const(1)) })
			}
		})
	}

	owner := b.Var(b.Const(0))
	ver := b.Var(b.Const(0))
	instance := func() {
		b.If(b.Ne(b.Load64(x.Payload, pyInstClass), b.Const(model.KClass)), b.Decline)
		owner.Set(b.Load32(x.Payload, pyInstClass+8))
		ver.Set(b.Load32(owner.Get(), pyClsVersion))
		b.If(b.Zero(ver.Get()), b.Decline)
	}
	if mode == attrGeneric {
		b.If(b.Ne(x.Kind, b.Const(model.KObj)), b.Decline)
		instance()
	} else {
		b.IfElse(b.Eq(x.Kind, b.Const(model.KObj)), instance, func() {
			b.IfElse(b.Eq(x.Kind, b.Const(model.KClass)), func() {
				owner.Set(b.And(x.Payload, b.Const(0xffffffff)))
				ver.Set(b.Load32(owner.Get(), pyClsVersion))
				b.If(b.Zero(ver.Get()), b.Decline)
			}, func() {
				b.If(b.Eq(x.Kind, b.Const(model.KType)), func() { owner.Set(x.Payload) })
			})
		})
	}
	key := b.Or(b.Shl(x.Kind, 32), owner.Get())
	if mode == attrGeneric {
		key = b.Or(key, b.Const(PyPlanGeneric))
	}

	e := b.Var(pyPlanEntry(b, key, nameRef, ver.Get()))
	res := b.Load64(e.Get(), PyPlanResultOff)

	if mode != attrGeneric {
		absent := func() {
			if mode == attrGet {
				b.If(b.Ne(b.Argc(), b.Const(3)), b.Decline)
				d := b.Arg(2)
				b.Answer(d.Kind, d.Payload)
			} else {
				answerBool(b, b.Const(0))
			}
		}
		b.If(b.Eq(res, b.Const(PyPlanAbsent)), absent)
		b.If(b.Eq(res, b.Const(PyPlanFuncAbsent)), func() {
			fn := b.Var(b.Arg(0).Payload)
			b.If(b.Eq(b.Arg(0).Kind, b.Const(model.KMeth)), func() {
				m := b.And(b.Arg(0).Payload, b.Const(0xffffffff))
				b.If(b.Ne(b.Load64(m, pyElemSlots+value.ElemSlotSize), b.Const(value.KindFunction)), b.Decline)
				fn.Set(b.Load64(m, pyElemSlots+value.ElemSlotSize+8))
			})
			b.If(b.NotC(b.Or2(b.Eq(b.Arg(0).Kind, b.Const(model.KMeth)), b.Eq(b.Arg(0).Kind, b.Const(value.KindFunction)))), b.Decline)
			pyOwnEntry(b, b.And(fn.Get(), b.Const(0xffffffff)), b.Load32(e.Get(), PyPlanPropOff), 0, func(kbuild.V) { b.Decline() })
			absent()
		})
	}
	if mode == attrHas {
		b.If(b.Eq(res, b.Const(PyPlanPresent)), func() { answerBool(b, b.Const(1)) })
		b.If(b.Eq(b.And(res, b.Const(0xffffffff)), b.Const(PyPlanMethod)), func() { answerBool(b, b.Const(1)) })
	}
	b.If(b.Eq(res, b.Const(PyPlanOwn)), func() {
		cell := b.And(b.Arg(0).Payload, b.Const(0xffffffff))
		b.If(b.NonZero(b.Load32(cell, cellBody+value.ObjInternalOff)), b.Decline)
		pyOwnEntry(b, cell, b.Load32(e.Get(), PyPlanPropOff), value.PropPrivate, func(at kbuild.V) {
			b.If(b.NonZero(b.And(b.Load32(at, value.PropFlagsOff), b.Const(value.PropAccessor))), b.Decline)
			k := b.Load64(at, value.PropValueOff)
			b.If(b.Eq(k, b.Const(value.KindBox)), b.Decline)
			if mode == attrHas {
				answerBool(b, b.Const(1))
			} else {
				b.Answer(k, b.Load64(at, value.PropValueOff+8))
			}
		})
		b.Decline()
	})
	b.If(b.Eq(res, b.Const(PyPlanDictOwn)), func() {
		d := b.Load32(b.And(b.Arg(0).Payload, b.Const(0xffffffff)), objCell)
		b.If(b.Zero(d), b.Decline)
		b.If(b.Ne(b.Load8(d, 0), b.Const(uint64(value.TagObject))), b.Decline)
		t := pyDictTable(b, kbuild.Pair{Kind: b.Const(model.KDict), Payload: d})
		pyTableFind(b, t, name.Kind, name.Payload, pyItemHash(b, name.Kind, name.Payload), b.Const(uint64(value.HTEmpty)), func(ent kbuild.V) {
			if mode == attrHas {
				answerBool(b, b.Const(1))
			} else {
				b.Answer(b.Load64(ent, 16), b.Load64(ent, 24))
			}
		})
		b.Decline()
	})
	if mode != attrHas {
		b.If(b.Eq(b.And(res, b.Const(0xffffffff)), b.Const(PyPlanMethod)), func() {
			cell := b.And(b.Arg(0).Payload, b.Const(0xffffffff))
			b.If(b.NonZero(b.Load32(cell, cellBody+value.ObjInternalOff)), b.Decline)
			pyOwnEntry(b, cell, b.Load32(e.Get(), PyPlanPropOff), 0, func(kbuild.V) { b.Decline() })
			fn := b.ShrU(b.Load64(e.Get(), PyPlanResultOff), 32)
			m := pyNewTuple(b, b.Const(3))
			b.Store64(m, pyElemSlots, b.Const(model.KInt))
			b.Store64(m, pyElemSlots+8, b.Const(uint64(model.RecMethod)))
			b.Store64(m, pyElemSlots+16, b.Const(value.KindFunction))
			b.Store64(m, pyElemSlots+24, fn)
			self := b.Arg(0)
			b.Store64(m, pyElemSlots+32, self.Kind)
			b.Store64(m, pyElemSlots+40, self.Payload)
			pyIncRef(b, b.Const(value.KindFunction), fn)
			pyIncRef(b, self.Kind, b.And(self.Payload, b.Const(0xffffffff)))
			b.AnswerKind(model.KMeth, m)
		})
	}
	b.Decline()
}

// pyPlanEntry is the attribute plan table's entry for key and name, recorded at version ver; an
// unseen pair and a stale entry decline.
func pyPlanEntry(b *kbuild.B, key, name, ver kbuild.V) kbuild.V {
	h := b.Mul(b.Xor(b.Mul(key, b.Const(jitcore.PyPlanHash)), name), b.Const(jitcore.PyPlanHash))
	slot := b.Shl(b.ShrU(h, 64-jitcore.PyPlanBits), 5)
	base := b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -16)
	b.If(b.Zero(base), b.Decline)
	e := b.Var(b.Add(base, slot))
	b.If(b.NotC(b.And2(b.Eq(b.Load64(e.Get(), PyPlanKeyOff), key), b.Eq(b.Load32(e.Get(), PyPlanNameOff), name))), func() {
		e.Set(b.Add(base, b.Xor(slot, b.Const(PyPlanEntrySize))))
		b.If(b.Ne(b.Load64(e.Get(), PyPlanKeyOff), key), b.Decline)
		b.If(b.Ne(b.Load32(e.Get(), PyPlanNameOff), name), b.Decline)
	})
	b.If(b.Ne(b.Load32(e.Get(), PyPlanVerOff), ver), b.Decline)
	return e.Get()
}

// pyOwnEntry runs found with the address of object cell's entry named by property key k that is
// neither deleted nor of a flag in skip (heap.OwnEntry's walk), and falls through when there is none.
// An object with a property hash index is probed through it (heap.ObjHashLookup).
func pyOwnEntry(b *kbuild.B, cell, k kbuild.V, skip uint32, found func(at kbuild.V)) {
	count := b.Load32(cell, cellBody+value.ObjCountOff)
	next := b.Load32(cell, cellBody+value.ObjNextOff)
	per := b.Var(count)
	hashed := b.Var(b.Const(0))
	b.If(b.NonZero(next), func() {
		b.If(b.NonZero(b.Load32(next, cellBody+value.ExtHashOff)), func() {
			pyHashedEntry(b, b.Load32(next, cellBody+value.ExtHashOff), k, skip, found)
			hashed.Set(b.Const(1))
		})
	})
	b.If(b.Zero(hashed.Get()), func() { pyWalkEntries(b, cell, count, next, per, k, skip, found) })
}

// pyHashedEntry is pyOwnEntry's probe of the property hash index hash (value.TagPropHash): from the
// name's bucket (heap's phHash) to an empty one or around the table, the entries of the buckets of k
// checked live.
func pyHashedEntry(b *kbuild.B, hash, k kbuild.V, skip uint32, found func(at kbuild.V)) {
	capn := b.Load32(hash, cellBody+value.PHCapOff)
	mask := b.Sub(capn, b.Const(1))
	i := b.Var(b.And(b.Mul(k, b.Const(2654435761)), mask))
	probes := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(probes.Get(), capn), l.Break)
		probes.Set(b.Add(probes.Get(), b.Const(1)))
		bk := b.Add(hash, b.Add(b.Mul(i.Get(), b.Const(value.PHBucketSize)), b.Const(cellBody+value.PHBucketsOff)))
		name := b.Load32(bk, value.PHNameOff)
		b.If(b.Zero(name), l.Break)
		b.If(b.Eq(name, k), func() {
			p := b.Add(b.Add(b.Load32(bk, value.PHCellOff), b.Load32(bk, value.PHEOff)), b.Const(cellBody))
			b.If(b.Eq(b.Load32(p, value.PropNameOff), k), func() {
				b.If(b.Zero(b.And(b.Load32(p, value.PropFlagsOff), b.Const(uint64(value.PropDeleted|skip)))), func() { found(p) })
			})
		})
		i.Set(b.And(b.Add(i.Get(), b.Const(1)), mask))
	})
}

// pyDirectCap is heap.DirectCap of an object cell of total size: the entries its own block holds.
func pyDirectCap(b *kbuild.B, size kbuild.V) kbuild.V {
	c := b.Var(b.Const(0))
	b.IfElse(b.Eq(size, b.Const(plainCell)), func() { c.Set(b.Const(value.DirectProps)) }, func() {
		b.IfElse(b.Eq(size, b.Const(funcCell)), func() { c.Set(b.Const(value.FuncDirectProps)) }, func() {
			b.IfElse(b.Eq(size, b.Const(exoCell)), func() { c.Set(b.Const(value.ExoDirectProps)) }, func() {
				// (size - header - entries offset) / PropEntrySize, a subtraction per entry.
				rest := b.Var(b.Const(0))
				b.If(b.GeU(size, b.Const(mem.CellHeaderSize+value.ObjEntriesOff)), func() {
					rest.Set(b.Sub(size, b.Const(mem.CellHeaderSize+value.ObjEntriesOff)))
				})
				b.Loop(func(l *kbuild.Loop) {
					b.If(b.LtU(rest.Get(), b.Const(value.PropEntrySize)), l.Break)
					rest.Set(b.Sub(rest.Get(), b.Const(value.PropEntrySize)))
					c.Set(b.Add(c.Get(), b.Const(1)))
				})
			})
		})
	})
	return c.Get()
}

// pyWalkEntries is pyOwnEntry's walk of an object without a hash index: its direct block, then its
// extension cells.
func pyWalkEntries(b *kbuild.B, cell, count, next kbuild.V, per *kbuild.Var, k kbuild.V, skip uint32, found func(at kbuild.V)) {
	b.If(b.NonZero(next), func() {
		per.Set(b.Const(value.DirectProps))
		b.If(b.GtU(count, b.Const(value.MinDirectProps)), func() { per.Set(pyDirectCap(b, b.Load32(cell, cellSize))) })
	})
	at := b.Var(b.Add(cell, b.Const(cellBody+value.ObjEntriesOff)))
	blk := b.Var(cell)
	left := b.Var(count)
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Zero(left.Get()), l.Break)
		n := b.Var(per.Get())
		b.If(b.LtU(left.Get(), per.Get()), func() { n.Set(left.Get()) })
		left.Set(b.Sub(left.Get(), n.Get()))
		end := b.Add(at.Get(), b.Mul(n.Get(), b.Const(value.PropEntrySize)))
		b.Loop(func(m *kbuild.Loop) {
			b.If(b.Eq(at.Get(), end), m.Break)
			p := at.Get()
			b.If(b.Eq(b.Load32(p, value.PropNameOff), k), func() {
				b.If(b.Zero(b.And(b.Load32(p, value.PropFlagsOff), b.Const(uint64(value.PropDeleted|skip)))), func() { found(p) })
			})
			at.Set(b.Add(p, b.Const(value.PropEntrySize)))
		})
		b.If(b.Zero(left.Get()), l.Break)
		nb := b.Var(next)
		b.If(b.Ne(blk.Get(), cell), func() { nb.Set(b.Load32(blk.Get(), cellBody+value.ExtNextOff)) })
		b.If(b.Zero(nb.Get()), b.Decline)
		blk.Set(nb.Get())
		per.Set(b.Const(value.ExtProps))
		at.Set(b.Add(nb.Get(), b.Const(cellBody+value.ExtEntriesOff)))
	})
}
