package defs

import (
	"fmt"
	"math"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

func init() {
	both := func(name string) []kbuild.Binding {
		return []kbuild.Binding{{Holder: "bytes", Name: name}, {Holder: "bytearray", Name: name}}
	}
	for _, f := range []struct {
		kernel, name string
		last, raises bool
	}{{"Find", "find", false, false}, {"RFind", "rfind", true, false}, {"Index", "index", false, true}, {"RIndex", "rindex", true, true}} {
		kbuild.Register(kbuild.Def{Name: "PyBytes" + f.kernel, Core: true, Py: both(f.name),
			Build: func(b *kbuild.B) { pyBytesFind(b, f.name, f.last, f.raises) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyBytesCount", Core: true, Py: both("count"), Build: pyBytesCount})
	kbuild.Register(kbuild.Def{Name: "PyBytesStartsWith", Core: true, Py: both("startswith"), Build: func(b *kbuild.B) { pyBytesAffix(b, false) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesEndsWith", Core: true, Py: both("endswith"), Build: func(b *kbuild.B) { pyBytesAffix(b, true) }})
	for _, f := range []struct {
		kernel, name string
		test         func(b *kbuild.B, c kbuild.V) kbuild.C
	}{
		{"IsDigit", "isdigit", func(b *kbuild.B, c kbuild.V) kbuild.C { return inRange(b, c, '0', 10) }},
		{"IsAlpha", "isalpha", pyBytesAlpha},
		{"IsAlnum", "isalnum", func(b *kbuild.B, c kbuild.V) kbuild.C { return b.Or2(pyBytesAlpha(b, c), inRange(b, c, '0', 10)) }},
		{"IsSpace", "isspace", pyBytesSpace},
	} {
		kbuild.Register(kbuild.Def{Name: "PyBytes" + f.kernel, Core: true, Py: both(f.name),
			Build: func(b *kbuild.B) { pyBytesAll(b, f.name, f.test) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyBytesIsLower", Core: true, Py: both("islower"), Build: func(b *kbuild.B) { pyBytesCased(b, "islower", 'a', 'A') }})
	kbuild.Register(kbuild.Def{Name: "PyBytesIsUpper", Core: true, Py: both("isupper"), Build: func(b *kbuild.B) { pyBytesCased(b, "isupper", 'A', 'a') }})
	for _, f := range []struct {
		kernel, name string
		cmap         func(b *kbuild.B, c kbuild.V) kbuild.V
	}{
		{"Upper", "upper", func(b *kbuild.B, c kbuild.V) kbuild.V { return pyBytesFlip(b, c, inRange(b, c, 'a', 26)) }},
		{"Lower", "lower", func(b *kbuild.B, c kbuild.V) kbuild.V { return pyBytesFlip(b, c, inRange(b, c, 'A', 26)) }},
		{"Swapcase", "swapcase", func(b *kbuild.B, c kbuild.V) kbuild.V { return pyBytesFlip(b, c, pyBytesAlpha(b, c)) }},
	} {
		kbuild.Register(kbuild.Def{Name: "PyBytes" + f.kernel, Core: true, Py: both(f.name),
			Build: func(b *kbuild.B) { pyBytesMap(b, f.name, f.cmap) }})
	}
	for _, f := range []struct {
		kernel, name string
		left, right  bool
	}{{"Strip", "strip", true, true}, {"LStrip", "lstrip", true, false}, {"RStrip", "rstrip", false, true}} {
		kbuild.Register(kbuild.Def{Name: "PyBytes" + f.kernel, Core: true, Py: both(f.name),
			Build: func(b *kbuild.B) { pyBytesStrip(b, f.name, f.left, f.right) }})
	}
	for _, f := range []struct {
		kernel, name string
		c            coreout.Coerce
		left         func(b *kbuild.B, pad, w kbuild.V) kbuild.V
	}{
		{"LJust", "ljust", coreout.CoerceLjust, func(b *kbuild.B, pad, w kbuild.V) kbuild.V { return b.Const(0) }},
		{"RJust", "rjust", coreout.CoerceRjust, func(b *kbuild.B, pad, w kbuild.V) kbuild.V { return pad }},
		{"Center", "center", coreout.CoerceCenter, func(b *kbuild.B, pad, w kbuild.V) kbuild.V {
			return b.Add(b.ShrU(pad, 1), b.And(b.And(pad, w), b.Const(1)))
		}},
	} {
		kbuild.Register(kbuild.Def{Name: "PyBytes" + f.kernel, Core: true, Py: both(f.name),
			Build: func(b *kbuild.B) { pyBytesJust(b, f.name, f.c, f.left) }})
	}
	kbuild.Register(kbuild.Def{Name: "PyBytesReplace", Core: true, Py: both("replace"), Build: pyBytesReplace})
	kbuild.Register(kbuild.Def{Name: "PyBytesZFill", Core: true, Py: both("zfill"), Build: pyBytesZFill})
	kbuild.Register(kbuild.Def{Name: "PyBytesRemovePrefix", Core: true, Py: both("removeprefix"), Build: func(b *kbuild.B) { pyBytesRemoveAffix(b, "removeprefix", false) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesRemoveSuffix", Core: true, Py: both("removesuffix"), Build: func(b *kbuild.B) { pyBytesRemoveAffix(b, "removesuffix", true) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesIsASCII", Core: true, Py: both("isascii"), Build: pyBytesIsASCII})
	kbuild.Register(kbuild.Def{Name: "PyBytesIsTitle", Core: true, Py: both("istitle"), Build: pyBytesIsTitle})
	kbuild.Register(kbuild.Def{Name: "PyBytesCapitalize", Core: true, Py: both("capitalize"), Build: pyBytesCapitalize})
	kbuild.Register(kbuild.Def{Name: "PyBytesTitle", Core: true, Py: both("title"), Build: pyBytesTitle})
	kbuild.Register(kbuild.Def{Name: "PyBytesTranslate", Core: true, Py: both("translate"), Build: pyBytesTranslate})
	array := func(name string) []kbuild.Binding { return []kbuild.Binding{{Holder: "bytearray", Name: name}} }
	for _, f := range []struct {
		kernel, name string
		build        func(b *kbuild.B)
	}{
		{"Append", "append", pyByteArrayAppend}, {"Pop", "pop", pyByteArrayPop}, {"Insert", "insert", pyByteArrayInsert},
		{"Remove", "remove", pyByteArrayRemove}, {"Clear", "clear", pyByteArrayClear}, {"Reverse", "reverse", pyByteArrayReverse},
		{"Copy", "copy", pyByteArrayCopy}, {"Extend", "extend", pyByteArrayExtend},
	} {
		d := kbuild.Def{Name: "PyByteArray" + f.kernel, Core: true, Py: array(f.name), Build: f.build}
		if f.name != "copy" {
			d = mutating(d, 0, model.KByteArray)
		}
		kbuild.Register(d)
	}
	kbuild.Register(kbuild.Def{Name: "PyBytesJoin", Core: true, Py: both("join"), Build: pyBytesJoin})
	kbuild.Register(kbuild.Def{Name: "PyBytesSplit", Core: true, Py: both("split"), Build: func(b *kbuild.B) { pyBytesSplit(b, false) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesDecode", Core: true, Py: both("decode"), Build: pyBytesDecode})
	kbuild.Register(kbuild.Def{Name: "PyBytesSplitLines", Core: true, Py: both("splitlines"), Build: pyBytesSplitLines})
	kbuild.Register(kbuild.Def{Name: "PyBytesExpandTabs", Core: true, Py: both("expandtabs"), Build: pyBytesExpandTabs})
	kbuild.Register(kbuild.Def{Name: "PyBytesPartition", Core: true, Py: both("partition"), Build: func(b *kbuild.B) { pyBytesPartition(b, false) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesRPartition", Core: true, Py: both("rpartition"), Build: func(b *kbuild.B) { pyBytesPartition(b, true) }})
	kbuild.Register(kbuild.Def{Name: "PyBytesRSplit", Core: true, Py: both("rsplit"), Build: func(b *kbuild.B) { pyBytesSplit(b, true) }})
}

// pyBytesTotal is the block bytes of n bytes take, as py/runtime newBytes allocates them.
func pyBytesTotal(b *kbuild.B, n kbuild.V) kbuild.V {
	return b.And(b.Add(n, b.Const(mem.CellPrefixSize+strBytes+7)), b.Const(^uint64(7)))
}

// pyBytesAt writes a bytes cell of n bytes in block p of total bytes (pyBytesTotal), count zero, its
// bytes the caller's, and is its ref.
func pyBytesAt(b *kbuild.B, p, total, n kbuild.V) kbuild.V {
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(cell, 0, b.Or(b.Shl(b.Sub(total, b.Const(mem.CellPrefixSize)), 32), b.Const(uint64(value.TagString))))
	b.Store64(cell, cellBody, b.Or(b.Shl(n, 32), n))
	return cell
}

// pyEmptyBytes is the one empty bytes object (py/runtime emptyBytes); it declines before there is one.
func pyEmptyBytes(b *kbuild.B) kbuild.V {
	eb := b.Load32(b.Load32(b.Const(0), int32(mem.HdrPyBuiltinKernels)), -PyKernelEmptyBytesOff)
	b.If(b.Zero(eb), b.Decline)
	return eb
}

// pyExactBytes is the cell of exact bytes p, of at most pyStrMax bytes; anything else declines.
func pyExactBytes(b *kbuild.B, p kbuild.Pair) kbuild.V {
	b.If(b.Ne(p.Kind, b.Const(model.KBytes)), b.Decline)
	s := b.And(p.Payload, b.Const(0xffffffff))
	b.If(b.GtU(b.Load32(s, cellBody), b.Const(pyStrMax)), b.Decline)
	return s
}

// pyBytesSpace is bytes' whitespace (py/runtime bytesSpace): \t \n \v \f \r and the space.
func pyBytesSpace(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Or2(inRange(b, c, '\t', 5), b.Eq(c, b.Const(' ')))
}

// pyBytesSplit is bytes.split or rsplit (and bytearray's) by a bytes-like separator or by whitespace
// (None, or none given), at most maxsplit splits: a list of the pieces, each empty piece of a bytes
// the empty bytes object. A keyword not given reaches it as an argument of kind 0 (an unbound one).
// A bytearray's pieces are made bytes first, then made bytearrays by coreout.CallArrays.
func pyBytesSplit(b *kbuild.B, last bool) {
	name := "split"
	if last {
		name = "rsplit"
	}
	pyBytesArity(b, name, 0, 2)
	pyBytesPiecesAnswered(b)
	self := b.Arg(0)
	hay, n := pyBuf(b, self, b.Decline)
	maxSplit := b.Var(b.Add(n, b.Const(1)))
	argc := b.Argc()
	b.If(b.GeU(argc, b.Const(3)), func() {
		b.If(b.Ne(b.Arg(2).Kind, b.Const(model.KUnbound)), func() {
			c := pySsize(b, 2)
			b.If(b.Ge(c, b.ConstI(0)), func() {
				b.If(b.LtU(c, maxSplit.Get()), func() { maxSplit.Set(c) })
			})
		})
	})
	ws := b.Var(b.Const(1))
	b.If(b.GeU(argc, b.Const(2)), func() {
		k := b.Arg(1).Kind
		b.If(b.And2(b.Ne(k, b.Const(model.KNone)), b.Ne(k, b.Const(model.KUnbound))), func() { ws.Set(b.Const(0)) })
	})
	array := b.Eq(self.Kind, b.Const(model.KByteArray))
	b.If(b.NonZero(ws.Get()), func() {
		pyBytesPieceList(b, hay, last, array, func(emit func(lo, hi kbuild.V)) {
			pySplitScan(b, hay, n, b.Const(0), b.Const(0), true, last, maxSplit.Get(), pyBytesSpace, emit)
		})
	})
	sep, m := pyBufArg(b, 1, coreout.CoerceBytes)
	b.If(b.Zero(m), func() { b.Raise("ValueError", "empty separator") })
	pyBytesPieceList(b, hay, last, array, func(emit func(lo, hi kbuild.V)) {
		pySplitScan(b, hay, n, sep, m, false, last, maxSplit.Get(), pyBytesSpace, emit)
	})
}

// pyBytesPiecesAnswered answers what coreout.CallArrays answered, when the run resumes after it.
func pyBytesPiecesAnswered(b *kbuild.B) {
	b.If(b.NonZero(b.Resume()), func() {
		a := b.CallAnswer()
		b.Answer(a.Kind, a.Payload)
	})
}

// pyBytesPiecesAnswer answers the container of bytes pieces, by a callback that makes them bytearrays
// when the receiver is one.
func pyBytesPiecesAnswer(b *kbuild.B, kind uint64, container kbuild.V, array kbuild.C) {
	b.If(array, func() {
		x := kbuild.Pair{Kind: b.Const(kind), Payload: container}
		b.Callback(coreout.CallArrays, b.Const(1), b.Const(0), x, x)
	})
	b.AnswerKind(kind, container)
}

// pyArrayPieces is the most pieces of a bytearray's split a run makes itself: each takes a birth in the
// births log (BirthLogCap cells), so a list of more, or one the log has no room for, is made of bytes
// and turned into bytearrays by coreout.CallArrays.
const pyArrayPieces = 128

// pyArrayTotal is the bytes a bytearray of ln bytes takes, its object cell and its buffer.
func pyArrayTotal(b *kbuild.B, ln kbuild.V) kbuild.V {
	room := b.Var(ln)
	b.If(b.LtU(ln, b.Const(8)), func() { room.Set(b.Const(8)) })
	return b.Add(b.Const(pyListObjTotal), b.And(b.Add(room.Get(), b.Const(pyABFixed+7)), b.Const(^uint64(7))))
}

// pyArrayAt writes a bytearray of the ln bytes at src in the block at p (pyArrayTotal bytes): its
// birth logged, one reference counted for the slot that holds it. It is the object's ref.
func pyArrayAt(b *kbuild.B, p, src, ln kbuild.V) kbuild.V {
	room := b.Var(ln)
	b.If(b.LtU(ln, b.Const(8)), func() { room.Set(b.Const(8)) })
	abTotal := b.And(b.Add(room.Get(), b.Const(pyABFixed+7)), b.Const(^uint64(7)))
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	obj := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32))
	b.Store64(obj, cellBody, b.Const(0))
	b.Store64(obj, cellBody+value.ObjNextOff, b.Const(0))
	ab := pyABCell(b, b.Add(p, b.Const(pyListObjTotal)), abTotal, ln, room.Get())
	b.Store64(obj, cellBody+value.ObjInternalOff, ab)
	pyLogBirth(b, obj)
	copyBytes(b, b.Add(ab, b.Const(cellBody+value.ABDataOff)), src, ln)
	pyIncRef(b, b.Const(model.KByteArray), obj)
	return obj
}

// pyBirthsFit is whether the births log has room for n more cells as it stands. A run does not ask
// for room for as many births as it may need, which the log may never have.
func pyBirthsFit(b *kbuild.B, n kbuild.V) kbuild.C {
	w := b.Load64(b.Const(0), int32(mem.HdrBirthLog))
	room := b.Load64(b.Zext32(w), mem.BirthLogRoom)
	return b.LeU(b.Add(b.ShrU(w, 32), n), room)
}

// pyBytesPieceList answers the pieces scan emits (lo, hi offsets into the bytes at hay, from the
// end when last) as a fresh list, as pySplitList answers a str's (bytes are not counted): one scan
// counts them and their cells' bytes, one writes them into a block taken with the list's. A
// bytearray's pieces are bytearrays, each with its birth logged, up to pyArrayPieces of them.
func pyBytesPieceList(b *kbuild.B, hay kbuild.V, last bool, array kbuild.C, scan func(emit func(lo, hi kbuild.V))) {
	eb := pyEmptyBytes(b)
	count, total, arrays := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	scan(func(lo, hi kbuild.V) {
		count.Set(b.Add(count.Get(), b.Const(1)))
		b.If(b.Ne(lo, hi), func() { total.Set(b.Add(total.Get(), pyBytesTotal(b, b.Sub(hi, lo)))) })
		arrays.Set(b.Add(arrays.Get(), pyArrayTotal(b, b.Sub(hi, lo))))
	})
	k := count.Get()
	inline := b.Var(b.Const(0))
	b.If(b.And2(array, b.LeU(k, b.Const(pyArrayPieces)), pyBirthsFit(b, b.Add(k, b.Const(1)))), func() { inline.Set(b.Const(1)) })
	t := b.Var(total.Get())
	b.If(b.NonZero(inline.Get()), func() { t.Set(arrays.Get()) })
	extraSize := t.Get()
	obj, extra := pyNewListWith(b, k, pyListCap(b, k), &extraSize)
	slots, _ := pyListSlots(b, obj)
	at, i := b.Var(extra), b.Var(b.Const(0))
	scan(func(lo, hi kbuild.V) {
		slot := b.Var(b.Add(slots, b.Shl(i.Get(), 4)))
		if last {
			slot.Set(b.Add(slots, b.Shl(b.Sub(b.Sub(k, i.Get()), b.Const(1)), 4)))
		}
		ln := b.Sub(hi, lo)
		b.IfElse(b.NonZero(inline.Get()), func() {
			o := pyArrayAt(b, at.Get(), b.Add(hay, lo), ln)
			b.Store64(slot.Get(), 0, b.Const(model.KByteArray))
			b.Store64(slot.Get(), 8, o)
			at.Set(b.Add(at.Get(), pyArrayTotal(b, ln)))
		}, func() {
			b.Store64(slot.Get(), 0, b.Const(model.KBytes))
			b.IfElse(b.Eq(lo, hi), func() { b.Store64(slot.Get(), 8, eb) }, func() {
				t := pyBytesTotal(b, ln)
				d := pyBytesAt(b, at.Get(), t, ln)
				copyBytes(b, pyStrBytes(b, d), b.Add(hay, lo), ln)
				b.Store64(slot.Get(), 8, d)
				at.Set(b.Add(at.Get(), t))
			})
		})
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyBytesPiecesAnswer(b, model.KList, obj, b.And2(array, b.Zero(inline.Get())))
}

// pyBytesPartition is partition or rpartition (last) at the first (last) occurrence of a bytes or
// bytearray separator: a tuple of the head, the separator object itself and the tail, the receiver
// and two empty bytes for no occurrence (the empty bytes and the receiver for rpartition). A
// separator of another type goes by coreout.CallPartition (CallRPartition), which keeps the object
// the caller passed, as does a receiver that is an instance of a subclass (the receiver itself is
// its head for no occurrence). A bytearray's three pieces are new bytearrays (coreout.CallPartition
// makes them when the births log has no room for four).
func pyBytesPartition(b *kbuild.B, last bool) {
	name, call := "partition", coreout.CallPartition
	if last {
		name, call = "rpartition", coreout.CallRPartition
	}
	pyBytesArity(b, name, 1, 1)
	pyBytesPiecesAnswered(b)
	self, sepArg := b.Arg(0), b.Arg(1)
	exact := func(p kbuild.Pair) kbuild.C {
		return b.Or2(b.Eq(p.Kind, b.Const(model.KBytes)), b.Eq(p.Kind, b.Const(model.KByteArray)))
	}
	b.If(b.NotC(b.And2(exact(self), exact(sepArg))), func() {
		b.Callback(call, b.Const(1), b.Const(0), self, sepArg)
	})
	hay, n := pyBuf(b, self, b.Decline)
	array := b.Eq(self.Kind, b.Const(model.KByteArray))
	sep, m := pyBuf(b, sepArg, b.Decline)
	b.If(b.Zero(m), func() { b.Raise("ValueError", "empty separator") })
	eb := pyEmptyBytes(b)
	at := findIn(b, hay, b.Const(0), n, sep, m, last, false)
	found := b.NotC(b.Eq(at, b.Const(notFound)))
	slot := func(t kbuild.V, i int, k, p kbuild.V) {
		b.Store64(t, pyElemSlots+int32(16*i), k)
		b.Store64(t, pyElemSlots+int32(16*i)+8, p)
	}
	tail := b.Add(at, m)
	headLen, tailLen := b.Var(b.Const(0)), b.Var(b.Const(0))
	headAt, tailAt := b.Var(hay), b.Var(hay)
	b.IfElse(found, func() {
		headLen.Set(at)
		tailLen.Set(b.Sub(n, tail))
		tailAt.Set(b.Add(hay, tail))
	}, func() {
		if last {
			tailLen.Set(n)
		} else {
			headLen.Set(n)
		}
	})
	b.If(b.And2(array, b.NotC(pyBirthsFit(b, b.Const(4)))), func() {
		b.Callback(call, b.Const(1), b.Const(0), self, sepArg)
	})
	b.If(array, func() {
		sepLen := b.Var(b.Const(0))
		b.If(found, func() { sepLen.Set(m) })
		extra := b.Add(b.Add(pyArrayTotal(b, headLen.Get()), pyArrayTotal(b, sepLen.Get())), pyArrayTotal(b, tailLen.Get()))
		t, block := pyNewTupleWith(b, b.Const(3), extra)
		h := pyArrayAt(b, block, headAt.Get(), headLen.Get())
		next := b.Add(block, pyArrayTotal(b, headLen.Get()))
		sp := pyArrayAt(b, next, sep, sepLen.Get())
		next = b.Add(next, pyArrayTotal(b, sepLen.Get()))
		tl := pyArrayAt(b, next, tailAt.Get(), tailLen.Get())
		slot(t, 0, b.Const(model.KByteArray), h)
		slot(t, 1, b.Const(model.KByteArray), sp)
		slot(t, 2, b.Const(model.KByteArray), tl)
		b.AnswerKind(model.KTuple, t)
	})
	b.If(b.NotC(found), func() {
		t := pyNewTuple(b, b.Const(3))
		first, third := self.Payload, eb
		if last {
			first, third = eb, self.Payload
		}
		slot(t, 0, b.Const(model.KBytes), first)
		slot(t, 1, b.Const(model.KBytes), eb)
		slot(t, 2, b.Const(model.KBytes), third)
		b.AnswerKind(model.KTuple, t)
	})
	need := func(ln kbuild.V) kbuild.V {
		out := b.Var(b.Const(0))
		b.If(b.NonZero(ln), func() { out.Set(pyBytesTotal(b, ln)) })
		return out.Get()
	}
	hs, ts := need(headLen.Get()), need(tailLen.Get())
	extra := b.Add(hs, ts)
	t, block := pyNewTupleWith(b, b.Const(3), extra)
	piece := func(from, ln, size, at kbuild.V) (kbuild.V, kbuild.V) {
		p := b.Var(eb)
		next := b.Var(at)
		b.If(b.NonZero(ln), func() {
			d := pyBytesAt(b, at, size, ln)
			copyBytes(b, pyStrBytes(b, d), b.Add(hay, from), ln)
			p.Set(d)
			next.Set(b.Add(at, size))
		})
		return p.Get(), next.Get()
	}
	head, next := piece(b.Const(0), headLen.Get(), hs, block)
	tl, _ := piece(tail, tailLen.Get(), ts, next)
	slot(t, 0, b.Const(model.KBytes), head)
	slot(t, 1, sepArg.Kind, sepArg.Payload)
	slot(t, 2, b.Const(model.KBytes), tl)
	pyIncRef(b, sepArg.Kind, b.And(sepArg.Payload, b.Const(0xffffffff)))
	b.AnswerKind(model.KTuple, t)
}

// pyBytesSplitLines is splitlines([keepends]) of a bytes or bytearray: the lines, ended by \n, \r or
// \r\n (kept with keepends), as a list. A keepends that is no int or None is converted by its truth.
func pyBytesSplitLines(b *kbuild.B) {
	pyBytesArity(b, "splitlines", 0, 1)
	pyBytesPiecesAnswered(b)
	self := b.Arg(0)
	hay, n := pyBuf(b, self, b.Decline)
	keep := b.Var(b.Const(0))
	pyGiven(b, 1, func() {
		k := b.Arg(1)
		b.IfElse(pyIsSmallKind(b, k.Kind), func() {
			b.If(b.NonZero(k.Payload), func() { keep.Set(b.Const(1)) })
		}, func() {
			b.If(b.Eq(k.Kind, b.Const(value.KindBigInt)), func() { keep.Set(b.Const(1)) })
			b.If(b.NotC(b.Or2(b.Eq(k.Kind, b.Const(model.KNone)), b.Eq(k.Kind, b.Const(value.KindBigInt)))), func() {
				b.Coerce(1, coreout.CoerceTruth)
			})
		})
	})
	array := b.Eq(self.Kind, b.Const(model.KByteArray))
	pyBytesPieceList(b, hay, false, array, func(emit func(lo, hi kbuild.V)) {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			j := b.Var(i.Get())
			b.Loop(func(w *kbuild.Loop) {
				b.If(b.GeU(j.Get(), n), w.Break)
				c := b.Load8(b.Add(hay, j.Get()), 0)
				b.If(b.Or2(b.Eq(c, b.Const('\n')), b.Eq(c, b.Const('\r'))), w.Break)
				j.Set(b.Add(j.Get(), b.Const(1)))
			})
			eol := j.Get()
			b.If(b.LtU(j.Get(), n), func() {
				crlf := b.And2(b.Eq(b.Load8(b.Add(hay, j.Get()), 0), b.Const('\r')), b.LtU(b.Add(j.Get(), b.Const(1)), n),
					b.Eq(b.Load8(b.Add(hay, j.Get()), 1), b.Const('\n')))
				b.IfElse(crlf, func() { j.Set(b.Add(j.Get(), b.Const(2))) }, func() { j.Set(b.Add(j.Get(), b.Const(1))) })
			})
			end := b.Var(eol)
			b.If(b.NonZero(keep.Get()), func() { end.Set(j.Get()) })
			emit(i.Get(), end.Get())
			i.Set(j.Get())
		})
	})
}

// pyDecodeCodecs are the spellings of the encodings pyBytesDecode decodes itself; any other name goes
// by coreout.CallDecode, which normalizes it as CPython does.
var pyDecodeCodecs = []struct {
	codec int
	names []string
}{
	{1, []string{"utf-8", "utf8", "UTF-8", "UTF8", "utf_8", "UTF_8"}},
	{2, []string{"ascii", "ASCII", "us-ascii", "US-ASCII"}},
	{3, []string{"latin-1", "latin1", "latin_1", "iso-8859-1", "ISO-8859-1", "iso8859-1", "ISO8859-1", "L1", "l1"}},
}

// pyBytesDecode is decode([encoding[, errors]]) of a bytes or bytearray into a str, for the encodings
// of pyDecodeCodecs (utf-8 by default) with errors 'strict' (the default) when the bytes are valid in
// them. Any other encoding or errors, and bytes that are not valid, go by coreout.CallDecode, which
// decodes them or raises what CPython raises. A keyword not given reaches it as an unbound argument.
func pyBytesDecode(b *kbuild.B) {
	pyBytesArity(b, "decode", 0, 2)
	pyBytesPiecesAnswered(b)
	self := b.Arg(0)
	hay, n := pyBuf(b, self, b.Decline)
	goes := func() { b.Callback(coreout.CallDecode, b.Const(1), b.Const(0), self, self) }
	given := func(i int, then func()) { pyGiven(b, i, then) }
	codec := b.Var(b.Const(1))
	given(1, func() {
		cell, _ := pyText(b, b.Arg(1), goes)
		codec.Set(b.Const(0))
		for _, c := range pyDecodeCodecs {
			for _, name := range c.names {
				pyIsLit(b, cell, name, func() { codec.Set(b.Const(uint64(c.codec))) })
			}
		}
		b.If(b.Zero(codec.Get()), goes)
	})
	given(2, func() {
		cell, _ := pyText(b, b.Arg(2), goes)
		strict := b.Var(b.Const(0))
		pyIsLit(b, cell, "strict", func() { strict.Set(b.Const(1)) })
		b.If(b.Zero(strict.Get()), goes)
	})
	or, high := b.Var(b.Const(0)), b.Var(b.Const(0))
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		or.Set(b.Or(or.Get(), b.Load8(b.Add(hay, i.Get()), 0)))
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	ascii := b.LtU(or.Get(), b.Const(0x80))
	size := b.Var(n)
	b.If(b.NotC(ascii), func() {
		b.If(b.Eq(codec.Get(), b.Const(2)), goes)
		b.IfElse(b.Eq(codec.Get(), b.Const(3)), func() {
			i.Set(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.GeU(i.Get(), n), l.Break)
				b.If(b.GeU(b.Load8(b.Add(hay, i.Get()), 0), b.Const(0x80)), func() { high.Set(b.Add(high.Get(), b.Const(1))) })
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
			size.Set(b.Add(n, high.Get()))
		}, func() { pyUTF8Check(b, hay, n, goes) })
	})
	b.If(b.GtU(size.Get(), b.Const(pyStrMax)), goes)
	aux := b.Var(b.Const(uint64(value.StrSlot)))
	b.If(ascii, func() { aux.Set(b.Const(uint64(value.StrSlot | value.StrAsciiYes))) })
	d := pyNewStr(b, size.Get(), aux.Get())
	out := pyStrBytes(b, d)
	b.IfElse(b.And2(b.NotC(ascii), b.Eq(codec.Get(), b.Const(3))), func() {
		w := b.Var(out)
		i.Set(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			c := b.Load8(b.Add(hay, i.Get()), 0)
			b.IfElse(b.LtU(c, b.Const(0x80)), func() {
				b.Store8(w.Get(), 0, c)
				w.Set(b.Add(w.Get(), b.Const(1)))
			}, func() {
				b.Store8(w.Get(), 0, b.Or(b.Const(0xc0), b.ShrU(c, 6)))
				b.Store8(w.Get(), 1, b.Or(b.Const(0x80), b.And(c, b.Const(0x3f))))
				w.Set(b.Add(w.Get(), b.Const(2)))
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}, func() { copyBytes(b, out, hay, n) })
	b.AnswerKind(value.KindString, d)
}

// pyUTF8Check runs bad unless the n bytes at hay are valid UTF-8 as CPython reads it: no overlong
// form, no surrogate, nothing past U+10FFFF.
func pyUTF8Check(b *kbuild.B, hay, n kbuild.V, bad func()) {
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.GeU(i.Get(), n), l.Break)
		c := b.Load8(b.Add(hay, i.Get()), 0)
		b.IfElse(b.LtU(c, b.Const(0x80)), func() { i.Set(b.Add(i.Get(), b.Const(1))) }, func() {
			need, lo, hi := b.Var(b.Const(0)), b.Var(b.Const(0x80)), b.Var(b.Const(0xbf))
			b.If(inRange(b, c, 0xc2, 0x1e), func() { need.Set(b.Const(1)) })
			b.If(inRange(b, c, 0xe0, 0x10), func() { need.Set(b.Const(2)) })
			b.If(inRange(b, c, 0xf0, 0x5), func() { need.Set(b.Const(3)) })
			b.If(b.Zero(need.Get()), bad)
			b.If(b.Eq(c, b.Const(0xe0)), func() { lo.Set(b.Const(0xa0)) })
			b.If(b.Eq(c, b.Const(0xed)), func() { hi.Set(b.Const(0x9f)) })
			b.If(b.Eq(c, b.Const(0xf0)), func() { lo.Set(b.Const(0x90)) })
			b.If(b.Eq(c, b.Const(0xf4)), func() { hi.Set(b.Const(0x8f)) })
			b.If(b.GtU(b.Add(b.Add(i.Get(), need.Get()), b.Const(1)), n), bad)
			second := b.Load8(b.Add(hay, i.Get()), 1)
			b.If(b.Or2(b.LtU(second, lo.Get()), b.GtU(second, hi.Get())), bad)
			k := b.Var(b.Const(2))
			b.Loop(func(m *kbuild.Loop) {
				b.If(b.GtU(k.Get(), need.Get()), m.Break)
				cc := b.Load8(b.Add(b.Add(hay, i.Get()), k.Get()), 0)
				b.If(b.NotC(inRange(b, cc, 0x80, 0x40)), bad)
				k.Set(b.Add(k.Get(), b.Const(1)))
			})
			i.Set(b.Add(b.Add(i.Get(), need.Get()), b.Const(1)))
		})
	})
}

// pyGiven runs then when argument i was passed and is not an unbound one (a keyword not given).
func pyGiven(b *kbuild.B, i int, then func()) {
	b.If(b.GtU(b.Argc(), b.Const(uint64(i))), func() {
		b.If(b.Ne(b.Arg(i).Kind, b.Const(model.KUnbound)), then)
	})
}

// pyCInt is argument i as a C int (_PyLong_AsInt): an int in 32 bits, anything else converted by
// __index__ first, an int past them an OverflowError.
func pyCInt(b *kbuild.B, i int) kbuild.V {
	x := b.Arg(i)
	overflow := func() { b.Raise("OverflowError", "Python int too large to convert to C int") }
	b.If(b.NotC(pyIsSmallKind(b, x.Kind)), func() {
		b.If(b.Eq(x.Kind, b.Const(value.KindBigInt)), overflow)
		b.Coerce(i, coreout.CoerceIndex)
	})
	b.If(b.Or2(b.Gt(x.Payload, b.ConstI(math.MaxInt32)), b.Lt(x.Payload, b.ConstI(math.MinInt32))), overflow)
	return x.Payload
}

// pyBytesExpandTabs is expandtabs([tabsize]) of a bytes or bytearray: each tab replaced by the
// spaces to the next multiple of tabsize in the line's column (none for a tabsize under 1), \n and
// \r starting a line.
func pyBytesExpandTabs(b *kbuild.B) {
	pyBytesArity(b, "expandtabs", 0, 1)
	self := b.Arg(0)
	hay, n := pyBuf(b, self, b.Decline)
	tab := b.Var(b.Const(8))
	pyGiven(b, 1, func() { tab.Set(pyCInt(b, 1)) })
	walk := func(char func(c kbuild.V), tabs func(k kbuild.V)) {
		i, rem := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), n), l.Break)
			c := b.Load8(b.Add(hay, i.Get()), 0)
			b.IfElse(b.Eq(c, b.Const('\t')), func() {
				b.If(b.Gt(tab.Get(), b.ConstI(0)), func() {
					tabs(b.Sub(tab.Get(), rem.Get()))
					rem.Set(b.Const(0))
				})
			}, func() {
				char(c)
				b.IfElse(b.Or2(b.Eq(c, b.Const('\n')), b.Eq(c, b.Const('\r'))), func() { rem.Set(b.Const(0)) }, func() {
					rem.Set(b.Add(rem.Get(), b.Const(1)))
					b.If(b.Eq(rem.Get(), tab.Get()), func() { rem.Set(b.Const(0)) })
				})
			})
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	}
	size := b.Var(b.Const(0))
	walk(func(kbuild.V) { size.Set(b.Add(size.Get(), b.Const(1))) }, func(k kbuild.V) { size.Set(b.Add(size.Get(), k)) })
	pyBytesAnswer(b, self, size.Get(), func(data kbuild.V) {
		w := b.Var(data)
		walk(func(c kbuild.V) {
			b.Store8(w.Get(), 0, c)
			w.Set(b.Add(w.Get(), b.Const(1)))
		}, func(k kbuild.V) {
			j := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(j.Get(), k), l.Break)
				b.Store8(w.Get(), 0, b.Const(' '))
				w.Set(b.Add(w.Get(), b.Const(1)))
				j.Set(b.Add(j.Get(), b.Const(1)))
			})
		})
	})
}

// pyScratchByte is the arena address a one-byte needle is written at: the third of the words a
// raise's arguments take, which a path that has gone on to search no longer needs.
const pyScratchByte = mem.HdrCoreArgs + 16

// pyBytesArity raises the TypeError of PyArg_ParseTuple's count message for method name taking lo to
// hi arguments (self not counted) and given argc-1.
func pyBytesArity(b *kbuild.B, name string, lo, hi int) {
	plural := func(n int) string {
		if n == 1 {
			return ""
		}
		return "s"
	}
	given := b.Sub(b.Argc(), b.Const(1))
	if lo == hi {
		b.If(b.Ne(given, b.Const(uint64(lo))), func() {
			b.Raise("TypeError", fmt.Sprintf("%s() takes exactly %d argument%s ", name, lo, plural(lo))+"(%d given)", given)
		})
		return
	}
	b.If(b.LtU(given, b.Const(uint64(lo))), func() {
		b.Raise("TypeError", fmt.Sprintf("%s() takes at least %d argument%s ", name, lo, plural(lo))+"(%d given)", given)
	})
	b.If(b.GtU(given, b.Const(uint64(hi))), func() {
		b.Raise("TypeError", fmt.Sprintf("%s() takes at most %d argument%s ", name, hi, plural(hi))+"(%d given)", given)
	})
}

// pyBuf is the address of the first byte and the length of bytes or bytearray x; any other kind runs
// other, which ends the path.
func pyBuf(b *kbuild.B, x kbuild.Pair, other func()) (kbuild.V, kbuild.V) {
	p, n := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(x.Kind, b.Const(model.KBytes)), func() {
		s := b.And(x.Payload, b.Const(0xffffffff))
		p.Set(pyStrBytes(b, s))
		n.Set(b.Load32(s, cellBody))
	}, func() {
		b.If(b.Ne(x.Kind, b.Const(model.KByteArray)), other)
		ab := b.Load32(b.And(x.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.NonZero(ab), func() {
			p.Set(b.Add(ab, b.Const(cellBody+value.ABDataOff)))
			n.Set(b.Load32(ab, cellBody+value.ABByteLenOff))
		})
	})
	return p.Get(), n.Get()
}

// pyBufArg is argument i as pyBuf reads it, asking for conversion c of any other kind.
func pyBufArg(b *kbuild.B, i int, c coreout.Coerce) (kbuild.V, kbuild.V) {
	return pyBuf(b, b.Arg(i), func() { b.Coerce(i, c) })
}

// pyNeedle is argument i as py/runtime subArg reads it: bytes-like, or an int as one byte.
func pyNeedle(b *kbuild.B, i int) (kbuild.V, kbuild.V) {
	x := b.Arg(i)
	p, m := b.Var(b.Const(0)), b.Var(b.Const(0))
	outOfRange := func() { b.Raise("ValueError", "byte must be in range(0, 256)") }
	b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool))), func() {
		b.If(b.GtU(x.Payload, b.Const(255)), outOfRange)
		b.Store8(b.Const(0), pyScratchByte, x.Payload)
		p.Set(b.Const(pyScratchByte))
		m.Set(b.Const(1))
	}, func() {
		b.If(b.Eq(x.Kind, b.Const(value.KindBigInt)), outOfRange)
		bp, bn := pyBufArg(b, i, coreout.CoerceNeedle)
		p.Set(bp)
		m.Set(bn)
	})
	return p.Get(), m.Get()
}

// pyBytesWindow is the bounds of the optional arguments i and i+1 of a method on n bytes, as py/runtime
// window reads them: None or absent for the whole, an int saturated to the int64 range, negative
// counting from the end.
func pyBytesWindow(b *kbuild.B, i int, n kbuild.V) (kbuild.V, kbuild.V) {
	argc := b.Argc()
	bound := func(j int, def kbuild.V) *kbuild.Var {
		out := b.Var(def)
		b.If(b.GtU(argc, b.Const(uint64(j))), func() {
			x := b.Arg(j)
			b.If(b.Ne(x.Kind, b.Const(model.KNone)), func() {
				b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool))),
					func() { out.Set(x.Payload) }, func() { b.Coerce(j, coreout.CoerceSliceBound) })
			})
		})
		return out
	}
	lo, hi := bound(i, b.Const(0)), bound(i+1, n)
	b.IfElse(b.Gt(hi.Get(), n), func() { hi.Set(n) }, func() {
		b.If(b.Lt(hi.Get(), b.ConstI(0)), func() {
			hi.Set(b.Add(hi.Get(), n))
			b.If(b.Lt(hi.Get(), b.ConstI(0)), func() { hi.Set(b.Const(0)) })
		})
	})
	b.If(b.Lt(lo.Get(), b.ConstI(0)), func() {
		lo.Set(b.Add(lo.Get(), n))
		b.If(b.Lt(lo.Get(), b.ConstI(0)), func() { lo.Set(b.Const(0)) })
	})
	return lo.Get(), hi.Get()
}

// pyBytesFind is find, rfind, index or rindex of a bytes or bytearray: the offset of the first (last)
// occurrence of the needle in the window, or -1; index and rindex raise ValueError for none.
func pyBytesFind(b *kbuild.B, name string, last, raises bool) {
	pyBytesArity(b, name, 1, 3)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	lo, hi := pyBytesWindow(b, 2, n)
	np, m := pyNeedle(b, 1)
	at := findIn(b, hp, lo, hi, np, m, last, false)
	if raises {
		b.If(b.Eq(at, b.Const(notFound)), func() { b.Raise("ValueError", "subsection not found") })
	}
	b.AnswerKind(model.KInt, at)
}

// pyBytesCount is count of a bytes or bytearray: the non-overlapping occurrences of the needle in
// the window; an empty needle counts the window's length and one.
func pyBytesCount(b *kbuild.B) {
	pyBytesArity(b, "count", 1, 3)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	lo, hi := pyBytesWindow(b, 2, n)
	np, m := pyNeedle(b, 1)
	b.If(b.Gt(lo, hi), func() { b.AnswerKind(model.KInt, b.Const(0)) })
	b.If(b.Zero(m), func() { b.AnswerKind(model.KInt, b.Add(b.Sub(hi, lo), b.Const(1))) })
	count, from := b.Var(b.Const(0)), b.Var(lo)
	b.Loop(func(l *kbuild.Loop) {
		at := findIn(b, hp, from.Get(), hi, np, m, false, false)
		b.If(b.Eq(at, b.Const(notFound)), l.Break)
		count.Set(b.Add(count.Get(), b.Const(1)))
		from.Set(b.Add(at, m))
	})
	b.AnswerKind(model.KInt, count.Get())
}

// pyBytesAffix is startswith or endswith of a bytes or bytearray: whether the window begins (ends)
// with a bytes-like object, or with one of a tuple of them, tried in order. An item that is no bytes
// or bytearray is converted when the scan reaches it.
func pyBytesAffix(b *kbuild.B, suffix bool) {
	name, c := "startswith", coreout.CoercePrefix
	if suffix {
		name, c = "endswith", coreout.CoerceSuffix
	}
	pyBytesArity(b, name, 1, 3)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	lo, hi := pyBytesWindow(b, 2, n)
	match := func(p, m kbuild.V) {
		b.If(b.And2(b.Le(lo, hi), b.GeU(b.Sub(hi, lo), m)), func() {
			off := lo
			if suffix {
				off = b.Sub(hi, m)
			}
			b.If(bytesEq(b, b.Add(hp, off), p, m), func() { answerBool(b, b.Const(1)) })
		})
	}
	x := b.Arg(1)
	b.If(b.Ne(x.Kind, b.Const(model.KTuple)), func() {
		p, m := pyBufArg(b, 1, c)
		match(p, m)
		answerBool(b, b.Const(0))
	})
	t := b.And(x.Payload, b.Const(0xffffffff))
	k := b.Load32(t, pyElemLen)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k), l.Break)
		e := b.Add(t, b.Shl(i.Get(), 4))
		p, m := pyBuf(b, kbuild.Pair{Kind: b.Load64(e, pyElemSlots), Payload: b.Load64(e, pyElemSlots+8)}, func() { b.Coerce(1, c) })
		match(p, m)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(0))
}

func pyBytesAlpha(b *kbuild.B, c kbuild.V) kbuild.C {
	return b.Or2(inRange(b, c, 'a', 26), inRange(b, c, 'A', 26))
}

// pyBytesAll is a predicate of a bytes or bytearray: whether it is not empty and every byte passes
// test.
func pyBytesAll(b *kbuild.B, name string, test func(b *kbuild.B, c kbuild.V) kbuild.C) {
	pyBytesArity(b, name, 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	b.If(b.Zero(n), func() { answerBool(b, b.Const(0)) })
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		b.If(b.NotC(test(b, b.Load8(b.Add(hp, i.Get()), 0))), func() { answerBool(b, b.Const(0)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(1))
}

// pyBytesCased is islower (want 'a', other 'A') or isupper of a bytes or bytearray: no letter of the
// other case and one of its own.
func pyBytesCased(b *kbuild.B, name string, want, other uint64) {
	pyBytesArity(b, name, 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	seen, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		c := b.Load8(b.Add(hp, i.Get()), 0)
		b.If(inRange(b, c, other, 26), func() { answerBool(b, b.Const(0)) })
		b.If(inRange(b, c, want, 26), func() { seen.Set(b.Const(1)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, seen.Get())
}

// pyBytesMax is the most bytes a result of these builtins holds before they raise MemoryError.
const pyBytesMax = 1 << 31

// pyNewByteArray is a fresh bytearray of n bytes for the caller to write, and the address of its
// first byte: an object cell of count zero, its birth logged, holding a resizable array buffer cell of
// room for at least eight bytes that nothing counts or logs (py/runtime newByteArray, baStore). It
// asks for room before any write.
func pyNewByteArray(b *kbuild.B, n kbuild.V) (kbuild.V, kbuild.V) {
	b.If(b.GtU(n, b.Const(pyBytesMax)), func() { b.Raise("MemoryError", "") })
	room := b.Var(n)
	b.If(b.LtU(n, b.Const(8)), func() { room.Set(b.Const(8)) })
	pyBirthRoom(b, 1)
	total := b.And(b.Add(room.Get(), b.Const(pyABFixed+7)), b.Const(^uint64(7)))
	blocks := pyBlocks(b, b.Const(pyListObjTotal), total)
	b.Store64(blocks[0], 0, b.Const(uint64(mem.TagPrefix)))
	obj := b.Add(blocks[0], b.Const(mem.CellPrefixSize))
	b.Store64(obj, 0, b.Const(uint64(value.TagObject)|uint64(pyListObjTotal-mem.CellPrefixSize)<<32))
	b.Store64(obj, cellBody, b.Const(0))
	b.Store64(obj, cellBody+value.ObjNextOff, b.Const(0))
	ab := pyABCell(b, blocks[1], total, n, room.Get())
	b.Store64(obj, cellBody+value.ObjInternalOff, ab)
	pyLogBirth(b, obj)
	return obj, b.Add(ab, b.Const(cellBody+value.ABDataOff))
}

// pyABFixed is a resizable array buffer cell's bytes but its data, its prefix included.
const pyABFixed = mem.CellPrefixSize + mem.CellHeaderSize + value.ABDataOff

// pyABCell writes a resizable array buffer cell of length n and room bytes in block p of total
// bytes, of count zero, its data the caller's, and is its ref.
func pyABCell(b *kbuild.B, p, total, n, room kbuild.V) kbuild.V {
	b.Store64(p, 0, b.Const(uint64(mem.TagPrefix)))
	cell := b.Add(p, b.Const(mem.CellPrefixSize))
	b.Store64(cell, 0, b.Or(b.Shl(b.Sub(total, b.Const(mem.CellPrefixSize)), 32), b.Const(uint64(value.TagArrayBuffer))))
	b.Store64(cell, cellBody+value.ABByteLenOff, b.Or(n, b.Const(uint64(value.ABResizable)<<32)))
	b.Store32(cell, cellBody+value.ABMaxByteLenOff, room)
	return cell
}

// pyBytesAnswer answers a fresh bytes of n bytes, or a fresh bytearray when self is one, after fill
// has written them at the address it is given. An empty bytes is the one empty bytes object.
func pyBytesAnswer(b *kbuild.B, self kbuild.Pair, n kbuild.V, fill func(data kbuild.V)) {
	b.If(b.Eq(self.Kind, b.Const(model.KBytes)), func() {
		b.If(b.Zero(n), func() { b.AnswerKind(model.KBytes, pyEmptyBytes(b)) })
		b.If(b.GtU(n, b.Const(pyBytesMax)), func() { b.Raise("MemoryError", "") })
		total := pyBytesTotal(b, n)
		d := pyBytesAt(b, pyBlocks(b, total)[0], total, n)
		fill(pyStrBytes(b, d))
		b.AnswerKind(model.KBytes, d)
	})
	obj, data := pyNewByteArray(b, n)
	fill(data)
	b.AnswerKind(model.KByteArray, obj)
}

// pyBytesFlip is byte c with its case bit flipped when is holds.
func pyBytesFlip(b *kbuild.B, c kbuild.V, is kbuild.C) kbuild.V {
	out := b.Var(c)
	b.If(is, func() { out.Set(b.Xor(c, b.Const(0x20))) })
	return out.Get()
}

// pyBytesMap is upper, lower or swapcase of a bytes or bytearray: a fresh one of the same kind.
func pyBytesMap(b *kbuild.B, name string, cmap func(b *kbuild.B, c kbuild.V) kbuild.V) {
	pyBytesArity(b, name, 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	pyBytesAnswer(b, b.Arg(0), n, func(data kbuild.V) {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			b.Store8(b.Add(data, i.Get()), 0, cmap(b, b.Load8(b.Add(hp, i.Get()), 0)))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
}

// pyBytesStrip is strip, lstrip or rstrip of a bytes or bytearray, of whitespace or of the bytes of a
// bytes-like object: a fresh one of the same kind.
func pyBytesStrip(b *kbuild.B, name string, left, right bool) {
	pyBytesArity(b, name, 0, 1)
	argc := b.Argc()
	chars, cn := b.Var(b.Const(0)), b.Var(b.Const(0))
	ws := b.Var(b.Const(1))
	b.If(b.Eq(argc, b.Const(2)), func() {
		b.If(b.Ne(b.Arg(1).Kind, b.Const(model.KNone)), func() {
			cp, m := pyBufArg(b, 1, coreout.CoerceBytes)
			chars.Set(cp)
			cn.Set(m)
			ws.Set(b.Const(0))
		})
	})
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	cut := func(c kbuild.V) kbuild.V {
		yes := b.Var(b.Const(0))
		b.IfElse(b.NonZero(ws.Get()), func() {
			b.If(pyBytesSpace(b, c), func() { yes.Set(b.Const(1)) })
		}, func() {
			j := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(j.Get(), cn.Get()), l.Break)
				b.If(b.Eq(b.Load8(b.Add(chars.Get(), j.Get()), 0), c), func() {
					yes.Set(b.Const(1))
					l.Break()
				})
				j.Set(b.Add(j.Get(), b.Const(1)))
			})
		})
		return yes.Get()
	}
	lo, hi := b.Var(b.Const(0)), b.Var(n)
	if left {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(lo.Get(), hi.Get()), l.Break)
			b.If(b.Zero(cut(b.Load8(b.Add(hp, lo.Get()), 0))), l.Break)
			lo.Set(b.Add(lo.Get(), b.Const(1)))
		})
	}
	if right {
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(hi.Get(), lo.Get()), l.Break)
			b.If(b.Zero(cut(b.Load8(b.Add(hp, hi.Get()), -1))), l.Break)
			hi.Set(b.Sub(hi.Get(), b.Const(1)))
		})
	}
	m := b.Sub(hi.Get(), lo.Get())
	pyBytesAnswer(b, b.Arg(0), m, func(data kbuild.V) { copyBytes(b, data, b.Add(hp, lo.Get()), m) })
}

// pyBytesJust is ljust, rjust or center of a bytes or bytearray to width w with a pad byte: a fresh
// one of the same kind, with left pad bytes (of pad in all, to width w) before it and the rest after.
// A width a result cannot take raises MemoryError.
func pyBytesJust(b *kbuild.B, name string, c coreout.Coerce, left func(b *kbuild.B, pad, w kbuild.V) kbuild.V) {
	pyBytesArity(b, name, 1, 2)
	w := pySsize(b, 1)
	fill := b.Var(b.Const(' '))
	b.If(b.Eq(b.Argc(), b.Const(3)), func() {
		x := b.Arg(2)
		b.If(b.Eq(x.Kind, b.Const(model.KNone)), func() {
			b.Raise("TypeError", name+"() argument 2 must be a byte string of length 1, not None")
		})
		b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KBytes)), b.Eq(x.Kind, b.Const(model.KByteArray)))), func() {
			b.If(b.Eq(x.Kind, b.Const(model.KObj)), func() { b.Coerce(2, c) })
			b.Raise("TypeError", name+"() argument 2 must be a byte string of length 1, not %t", b.Const(2))
		})
		p, m := pyBuf(b, x, b.Decline)
		b.If(b.Ne(m, b.Const(1)), func() {
			b.Raise("TypeError", name+"() argument 2 must be a byte string of length 1, not %t", b.Const(2))
		})
		fill.Set(b.Load8(p, 0))
	})
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	size := b.Var(n)
	b.If(b.Gt(w, b.ConstI(0)), func() {
		b.If(b.Gt(w, n), func() { size.Set(w) })
	})
	pad := b.Sub(size.Get(), n)
	lead := left(b, pad, size.Get())
	pyBytesAnswer(b, b.Arg(0), size.Get(), func(data kbuild.V) {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), lead), l.Break)
			b.Store8(b.Add(data, i.Get()), 0, fill.Get())
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		copyBytes(b, b.Add(data, lead), hp, n)
		i.Set(b.Add(lead, n))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), size.Get()), l.Break)
			b.Store8(b.Add(data, i.Get()), 0, fill.Get())
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
}

// pyByteArg is argument i as py/runtime byteValue reads it: an int in range(0, 256); an out of range
// int raises ValueError, and any other object asks for its __index__.
func pyByteArg(b *kbuild.B, i int) kbuild.V {
	x := b.Arg(i)
	outOfRange := func() { b.Raise("ValueError", "byte must be in range(0, 256)") }
	b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KInt)), b.Eq(x.Kind, b.Const(model.KBool))), func() {
		b.If(b.GtU(x.Payload, b.Const(255)), outOfRange)
	}, func() {
		b.If(b.Eq(x.Kind, b.Const(value.KindBigInt)), outOfRange)
		b.Coerce(i, coreout.CoerceIndex)
	})
	return x.Payload
}

// pyByteArray is the bytearray receiver's object cell, its array buffer (zero when it has none) and
// its length.
func pyByteArray(b *kbuild.B) (kbuild.V, *kbuild.Var, kbuild.V) {
	x := b.Arg(0)
	b.If(b.Ne(x.Kind, b.Const(model.KByteArray)), b.Decline)
	obj := b.And(x.Payload, b.Const(0xffffffff))
	ab := b.Var(b.Load32(obj, objCell))
	n := b.Var(b.Const(0))
	b.If(b.NonZero(ab.Get()), func() { n.Set(b.Load32(ab.Get(), cellBody+value.ABByteLenOff)) })
	return obj, ab, n.Get()
}

// pyByteArrayData is the address of a bytearray's first byte.
func pyByteArrayData(b *kbuild.B, ab kbuild.V) kbuild.V {
	return b.Add(ab, b.Const(cellBody+value.ABDataOff))
}

// pyByteArraySetLen sets the length of a bytearray whose array buffer is ab.
func pyByteArraySetLen(b *kbuild.B, ab, n kbuild.V) { b.Store32(ab, cellBody+value.ABByteLenOff, n) }

// pyByteArrayResizing asks for the exports of a bytearray's buffer to be let go of (py/runtime
// resizeCheck) when it has any, before its length changes.
func pyByteArrayResizing(b *kbuild.B, ab kbuild.V) {
	b.If(b.NonZero(ab), func() {
		b.If(b.NonZero(b.ShrU(b.Load32(ab, cellBody+value.ABFlagsOff), value.ABExportShift)), func() {
			b.Coerce(0, coreout.CoerceResize)
		})
	})
}

// pyByteArrayGrow makes room in a bytearray's buffer ab (of n bytes) for need bytes: the buffer
// replaced as py/runtime baStore replaces it, by one of the greatest of need, twice its room and
// eight, the old one left to the collector. Nothing may decline after it.
func pyByteArrayGrow(b *kbuild.B, obj kbuild.V, ab *kbuild.Var, n, need kbuild.V) {
	room := b.Var(b.Const(0))
	b.If(b.NonZero(ab.Get()), func() { room.Set(b.Load32(ab.Get(), cellBody+value.ABMaxByteLenOff)) })
	b.If(b.GtU(need, room.Get()), func() {
		b.If(b.GtU(need, b.Const(pyBytesMax)), func() { b.Raise("MemoryError", "") })
		nr := b.Var(need)
		b.If(b.GtU(b.Shl(room.Get(), 1), nr.Get()), func() { nr.Set(b.Shl(room.Get(), 1)) })
		b.If(b.LtU(nr.Get(), b.Const(8)), func() { nr.Set(b.Const(8)) })
		total := b.And(b.Add(nr.Get(), b.Const(pyABFixed+7)), b.Const(^uint64(7)))
		grown := pyABCell(b, pyBlocks(b, total)[0], total, n, nr.Get())
		b.If(b.NonZero(n), func() { copyBytes(b, pyByteArrayData(b, grown), pyByteArrayData(b, ab.Get()), n) })
		b.Store32(obj, objCell, grown)
		ab.Set(grown)
	})
}

// pyByteArrayShift moves the bytes of data from index from to index end down (up, ending at from)
// by one place.
func pyByteArrayShift(b *kbuild.B, data, from, end kbuild.V, down bool) {
	j := b.Var(from)
	if !down {
		j.Set(end)
	}
	b.Loop(func(l *kbuild.Loop) {
		if down {
			b.If(b.GeU(j.Get(), end), l.Break)
			b.Store8(b.Add(data, j.Get()), 0, b.Load8(b.Add(data, j.Get()), 1))
			j.Set(b.Add(j.Get(), b.Const(1)))
			return
		}
		b.If(b.LeU(j.Get(), from), l.Break)
		b.Store8(b.Add(data, j.Get()), 0, b.Load8(b.Add(data, j.Get()), -1))
		j.Set(b.Sub(j.Get(), b.Const(1)))
	})
}

func pyNone(b *kbuild.B) { b.AnswerKind(model.KNone, b.Const(0)) }

// pyByteArrayAppend is bytearray.append(x) of an int in range(0, 256).
func pyByteArrayAppend(b *kbuild.B) {
	pyBytesArity(b, "append", 1, 1)
	c := pyByteArg(b, 1)
	obj, ab, n := pyByteArray(b)
	pyByteArrayResizing(b, ab.Get())
	pyByteArrayGrow(b, obj, ab, n, b.Add(n, b.Const(1)))
	b.Store8(b.Add(pyByteArrayData(b, ab.Get()), n), 0, c)
	pyByteArraySetLen(b, ab.Get(), b.Add(n, b.Const(1)))
	pyNone(b)
}

// pyByteArrayPop is bytearray.pop([i]): the byte at i (the last by default, a negative i counting from
// the end), the bytes past it moved down.
func pyByteArrayPop(b *kbuild.B) {
	pyBytesArity(b, "pop", 0, 1)
	i := b.Var(b.ConstI(-1))
	b.If(b.Eq(b.Argc(), b.Const(2)), func() { i.Set(pySsize(b, 1)) })
	_, ab, n := pyByteArray(b)
	b.If(b.Zero(n), func() { b.Raise("IndexError", "pop from empty bytearray") })
	b.If(b.Lt(i.Get(), b.ConstI(0)), func() { i.Set(b.Add(i.Get(), n)) })
	b.If(b.Or2(b.Lt(i.Get(), b.ConstI(0)), b.Ge(i.Get(), n)), func() { b.Raise("IndexError", "pop index out of range") })
	pyByteArrayResizing(b, ab.Get())
	data := pyByteArrayData(b, ab.Get())
	c := b.Load8(b.Add(data, i.Get()), 0)
	pyByteArrayShift(b, data, i.Get(), b.Sub(n, b.Const(1)), true)
	pyByteArraySetLen(b, ab.Get(), b.Sub(n, b.Const(1)))
	b.AnswerKind(model.KInt, c)
}

// pyByteArrayInsert is bytearray.insert(i, x): x at i, clamped to the bytearray as a slice bound (a
// negative i counting from the end), the bytes from i moved up.
func pyByteArrayInsert(b *kbuild.B) {
	pyBytesArity(b, "insert", 2, 2)
	at := pySsize(b, 1)
	c := pyByteArg(b, 2)
	obj, ab, n := pyByteArray(b)
	i := b.Var(at)
	b.If(b.Lt(at, b.ConstI(0)), func() {
		i.Set(b.Add(at, n))
		b.If(b.Lt(i.Get(), b.ConstI(0)), func() { i.Set(b.Const(0)) })
	})
	b.If(b.Gt(i.Get(), n), func() { i.Set(n) })
	pyByteArrayResizing(b, ab.Get())
	pyByteArrayGrow(b, obj, ab, n, b.Add(n, b.Const(1)))
	data := pyByteArrayData(b, ab.Get())
	pyByteArrayShift(b, data, i.Get(), n, false)
	b.Store8(b.Add(data, i.Get()), 0, c)
	pyByteArraySetLen(b, ab.Get(), b.Add(n, b.Const(1)))
	pyNone(b)
}

// pyByteArrayRemove is bytearray.remove(x): the first byte equal to x, the bytes past it moved down.
func pyByteArrayRemove(b *kbuild.B) {
	pyBytesArity(b, "remove", 1, 1)
	c := pyByteArg(b, 1)
	_, ab, n := pyByteArray(b)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), func() { b.Raise("ValueError", "value not found in bytearray") })
		b.If(b.Eq(b.Load8(b.Add(pyByteArrayData(b, ab.Get()), i.Get()), 0), c), l.Break)
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyByteArrayResizing(b, ab.Get())
	pyByteArrayShift(b, pyByteArrayData(b, ab.Get()), i.Get(), b.Sub(n, b.Const(1)), true)
	pyByteArraySetLen(b, ab.Get(), b.Sub(n, b.Const(1)))
	pyNone(b)
}

// pyByteArrayClear is bytearray.clear().
func pyByteArrayClear(b *kbuild.B) {
	pyBytesArity(b, "clear", 0, 0)
	_, ab, n := pyByteArray(b)
	b.If(b.NonZero(n), func() {
		pyByteArrayResizing(b, ab.Get())
		pyByteArraySetLen(b, ab.Get(), b.Const(0))
	})
	pyNone(b)
}

// pyByteArrayReverse is bytearray.reverse(), in place.
func pyByteArrayReverse(b *kbuild.B) {
	pyBytesArity(b, "reverse", 0, 0)
	_, ab, n := pyByteArray(b)
	b.If(b.NonZero(n), func() {
		data := pyByteArrayData(b, ab.Get())
		i, j := b.Var(b.Const(0)), b.Var(b.Sub(n, b.Const(1)))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(i.Get(), j.Get()), l.Break)
			x, y := b.Load8(b.Add(data, i.Get()), 0), b.Load8(b.Add(data, j.Get()), 0)
			b.Store8(b.Add(data, i.Get()), 0, y)
			b.Store8(b.Add(data, j.Get()), 0, x)
			i.Set(b.Add(i.Get(), b.Const(1)))
			j.Set(b.Sub(j.Get(), b.Const(1)))
		})
	})
	pyNone(b)
}

// pyByteArrayCopy is bytearray.copy(): a fresh bytearray of its bytes.
func pyByteArrayCopy(b *kbuild.B) {
	pyBytesArity(b, "copy", 0, 0)
	_, ab, n := pyByteArray(b)
	obj, data := pyNewByteArray(b, n)
	b.If(b.NonZero(n), func() { copyBytes(b, data, pyByteArrayData(b, ab.Get()), n) })
	b.AnswerKind(model.KByteArray, obj)
}

// pyByteArrayExtend is bytearray.extend(x) of a bytes-like object, or of a list or a tuple of ints in
// range(0, 256); a bytearray extended by itself takes its bytes as they were. Any other object asks for
// the bytes extend appends from it (coreout.CoerceExtend).
func pyByteArrayExtend(b *kbuild.B) {
	pyBytesArity(b, "extend", 1, 1)
	x := b.Arg(1)
	obj, ab, n := pyByteArray(b)
	slots, k, items := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Or2(b.Eq(x.Kind, b.Const(model.KBytes)), b.Eq(x.Kind, b.Const(model.KByteArray))), func() {
		_, m := pyBuf(b, x, b.Decline)
		k.Set(m)
	}, func() {
		b.If(b.NotC(b.Or2(b.Eq(x.Kind, b.Const(model.KList)), b.Eq(x.Kind, b.Const(model.KTuple)))), func() {
			b.Coerce(1, coreout.CoerceExtend)
		})
		store := b.Var(b.And(x.Payload, b.Const(0xffffffff)))
		b.If(b.Eq(x.Kind, b.Const(model.KList)), func() { store.Set(b.Load32(store.Get(), objCell)) })
		b.If(b.NonZero(store.Get()), func() {
			k.Set(b.Load32(store.Get(), pyElemLen))
			slots.Set(b.Add(store.Get(), b.Const(pyElemSlots)))
		})
		items.Set(b.Const(1))
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), k.Get()), l.Break)
			e := b.Add(slots.Get(), b.Shl(i.Get(), 4))
			ek := b.Load64(e, 0)
			b.If(b.NotC(b.Or2(b.Eq(ek, b.Const(model.KInt)), b.Eq(ek, b.Const(model.KBool)))), func() { b.Coerce(1, coreout.CoerceExtend) })
			b.If(b.GtU(b.Load64(e, 8), b.Const(255)), func() { b.Coerce(1, coreout.CoerceExtend) })
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	b.If(b.Zero(k.Get()), func() { pyNone(b) })
	pyByteArrayResizing(b, ab.Get())
	pyByteArrayGrow(b, obj, ab, n, b.Add(n, k.Get()))
	to := b.Add(pyByteArrayData(b, ab.Get()), n)
	b.IfElse(b.Zero(items.Get()), func() {
		p, _ := pyBuf(b, b.Arg(1), b.Decline)
		copyBytes(b, to, p, k.Get())
	}, func() {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), k.Get()), l.Break)
			b.Store8(b.Add(to, i.Get()), 0, b.Load64(b.Add(slots.Get(), b.Shl(i.Get(), 4)), 8))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
	pyByteArraySetLen(b, ab.Get(), b.Add(n, k.Get()))
	pyNone(b)
}

// pyBytesJoin is join of a bytes or bytearray over a list or a tuple of bytes and bytearrays: a fresh
// one of the receiver's kind. Any other iterable, or an item of another kind, asks for the items as a
// tuple of bytes (coreout.CoerceJoin).
func pyBytesJoin(b *kbuild.B) {
	pyBytesArity(b, "join", 1, 1)
	sp, sn := pyBuf(b, b.Arg(0), b.Decline)
	seq := b.Arg(1)
	slots, k := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.IfElse(b.Eq(seq.Kind, b.Const(model.KTuple)), func() {
		t := b.And(seq.Payload, b.Const(0xffffffff))
		slots.Set(b.Add(t, b.Const(pyElemSlots)))
		k.Set(b.Load32(t, pyElemLen))
	}, func() {
		b.If(b.Ne(seq.Kind, b.Const(model.KList)), func() { b.Coerce(1, coreout.CoerceJoin) })
		store := b.Load32(b.And(seq.Payload, b.Const(0xffffffff)), objCell)
		b.If(b.NonZero(store), func() {
			slots.Set(b.Add(store, b.Const(pyElemSlots)))
			k.Set(b.Load32(store, pyElemLen))
		})
	})
	item := func(i kbuild.V) (kbuild.V, kbuild.V) {
		e := b.Add(slots.Get(), b.Shl(i, 4))
		return pyBuf(b, kbuild.Pair{Kind: b.Load64(e, 0), Payload: b.Load64(e, 8)}, func() { b.Coerce(1, coreout.CoerceJoin) })
	}
	total, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), k.Get()), l.Break)
		_, n := item(i.Get())
		total.Set(b.Add(total.Get(), n))
		b.If(b.NonZero(i.Get()), func() { total.Set(b.Add(total.Get(), sn)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyBytesAnswer(b, b.Arg(0), total.Get(), func(data kbuild.V) {
		w, j := b.Var(data), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(j.Get(), k.Get()), l.Break)
			b.If(b.NonZero(j.Get()), func() {
				copyBytes(b, w.Get(), sp, sn)
				w.Set(b.Add(w.Get(), sn))
			})
			p, n := item(j.Get())
			copyBytes(b, w.Get(), p, n)
			w.Set(b.Add(w.Get(), n))
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
}

// pyBytesReplace is replace(old, new[, count]) of a bytes or bytearray: a fresh one of the receiver's
// kind with the first count (all when negative) non-overlapping occurrences of old replaced; an empty
// old matches before every byte and after the last.
func pyBytesReplace(b *kbuild.B) {
	pyBytesArity(b, "replace", 2, 3)
	op, on := pyBufArg(b, 1, coreout.CoerceBytes)
	np, nn := pyBufArg(b, 2, coreout.CoerceBytes)
	limit := b.Var(b.Const(1 << 62))
	b.If(b.Eq(b.Argc(), b.Const(4)), func() {
		c := pySsize(b, 3)
		b.If(b.Ge(c, b.ConstI(0)), func() { limit.Set(c) })
	})
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	cnt := b.Var(b.Const(0))
	b.IfElse(b.Zero(on), func() {
		cnt.Set(b.Add(n, b.Const(1)))
		b.If(b.GtU(cnt.Get(), limit.Get()), func() { cnt.Set(limit.Get()) })
	}, func() {
		from := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.GeU(cnt.Get(), limit.Get()), l.Break)
			at := findIn(b, hp, from.Get(), n, op, on, false, false)
			b.If(b.Eq(at, b.Const(notFound)), l.Break)
			cnt.Set(b.Add(cnt.Get(), b.Const(1)))
			from.Set(b.Add(at, on))
		})
	})
	size := b.Add(b.Sub(n, b.Mul(cnt.Get(), on)), b.Mul(cnt.Get(), nn))
	pyBytesAnswer(b, b.Arg(0), size, func(data kbuild.V) {
		w := b.Var(data)
		put := func(p, m kbuild.V) {
			copyBytes(b, w.Get(), p, m)
			w.Set(b.Add(w.Get(), m))
		}
		i := b.Var(b.Const(0))
		b.IfElse(b.Zero(on), func() {
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.LtU(i.Get(), cnt.Get()), func() { put(np, nn) })
				b.If(b.Eq(i.Get(), n), l.Break)
				put(b.Add(hp, i.Get()), b.Const(1))
				i.Set(b.Add(i.Get(), b.Const(1)))
			})
		}, func() {
			j := b.Var(b.Const(0))
			b.Loop(func(l *kbuild.Loop) {
				b.If(b.Eq(j.Get(), cnt.Get()), l.Break)
				at := findIn(b, hp, i.Get(), n, op, on, false, false)
				put(b.Add(hp, i.Get()), b.Sub(at, i.Get()))
				put(np, nn)
				i.Set(b.Add(at, on))
				j.Set(b.Add(j.Get(), b.Const(1)))
			})
			put(b.Add(hp, i.Get()), b.Sub(n, i.Get()))
		})
	})
}

// pyBytesZFill is zfill(width) of a bytes or bytearray: zeros before its digits, after a sign.
func pyBytesZFill(b *kbuild.B) {
	pyBytesArity(b, "zfill", 1, 1)
	w := pySsize(b, 1)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	size := b.Var(n)
	b.If(b.Gt(w, b.ConstI(0)), func() {
		b.If(b.Gt(w, n), func() { size.Set(w) })
	})
	pad := b.Sub(size.Get(), n)
	signed := b.Var(b.Const(0))
	b.If(b.And2(b.NonZero(pad), b.NonZero(n)), func() {
		c := b.Load8(hp, 0)
		b.If(b.Or2(b.Eq(c, b.Const('+')), b.Eq(c, b.Const('-'))), func() { signed.Set(b.Const(1)) })
	})
	pyBytesAnswer(b, b.Arg(0), size.Get(), func(data kbuild.V) {
		copyBytes(b, data, hp, signed.Get())
		i := b.Var(signed.Get())
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), b.Add(signed.Get(), pad)), l.Break)
			b.Store8(b.Add(data, i.Get()), 0, b.Const('0'))
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
		copyBytes(b, b.Add(b.Add(data, signed.Get()), pad), b.Add(hp, signed.Get()), b.Sub(n, signed.Get()))
	})
}

// pyBytesRemoveAffix is removeprefix or removesuffix of a bytes or bytearray: a fresh one of the
// receiver's kind without the prefix (suffix) it has.
func pyBytesRemoveAffix(b *kbuild.B, name string, suffix bool) {
	pyBytesArity(b, name, 1, 1)
	pp, m := pyBufArg(b, 1, coreout.CoerceBytes)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	lo, hi := b.Var(b.Const(0)), b.Var(n)
	b.If(b.And2(b.NonZero(m), b.LeU(m, n)), func() {
		off := b.Const(0)
		if suffix {
			off = b.Sub(n, m)
		}
		b.If(bytesEq(b, b.Add(hp, off), pp, m), func() {
			if suffix {
				hi.Set(off)
			} else {
				lo.Set(m)
			}
		})
	})
	size := b.Sub(hi.Get(), lo.Get())
	pyBytesAnswer(b, b.Arg(0), size, func(data kbuild.V) { copyBytes(b, data, b.Add(hp, lo.Get()), size) })
}

// pyBytesIsASCII is isascii of a bytes or bytearray.
func pyBytesIsASCII(b *kbuild.B) {
	pyBytesArity(b, "isascii", 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	i := b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		b.If(nonASCII(b, b.Load8(b.Add(hp, i.Get()), 0)), func() { answerBool(b, b.Const(0)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, b.Const(1))
}

// pyBytesIsTitle is istitle of a bytes or bytearray: upper case letters only after uncased bytes,
// lower case only after cased ones, and at least one cased byte.
func pyBytesIsTitle(b *kbuild.B) {
	pyBytesArity(b, "istitle", 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	cased, prev, i := b.Var(b.Const(0)), b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		c := b.Load8(b.Add(hp, i.Get()), 0)
		upper, lower := inRange(b, c, 'A', 26), inRange(b, c, 'a', 26)
		b.If(upper, func() {
			b.If(b.NonZero(prev.Get()), func() { answerBool(b, b.Const(0)) })
		})
		b.If(b.And2(b.NotC(upper), lower), func() {
			b.If(b.Zero(prev.Get()), func() { answerBool(b, b.Const(0)) })
		})
		b.IfElse(pyBytesAlpha(b, c), func() {
			prev.Set(b.Const(1))
			cased.Set(b.Const(1))
		}, func() { prev.Set(b.Const(0)) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	answerBool(b, cased.Get())
}

// pyBytesCapitalize is capitalize of a bytes or bytearray: the first byte upper case, the others
// lower.
func pyBytesCapitalize(b *kbuild.B) {
	pyBytesArity(b, "capitalize", 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	pyBytesAnswer(b, b.Arg(0), n, func(data kbuild.V) {
		i := b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			c := b.Load8(b.Add(hp, i.Get()), 0)
			out := b.Var(c)
			b.IfElse(b.Zero(i.Get()), func() {
				b.If(inRange(b, c, 'a', 26), func() { out.Set(b.Xor(c, b.Const(0x20))) })
			}, func() {
				b.If(inRange(b, c, 'A', 26), func() { out.Set(b.Xor(c, b.Const(0x20))) })
			})
			b.Store8(b.Add(data, i.Get()), 0, out.Get())
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
}

// pyBytesTitle is title of a bytes or bytearray: upper case after uncased bytes, lower case after
// cased ones.
func pyBytesTitle(b *kbuild.B) {
	pyBytesArity(b, "title", 0, 0)
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	pyBytesAnswer(b, b.Arg(0), n, func(data kbuild.V) {
		prev, i := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(i.Get(), n), l.Break)
			c := b.Load8(b.Add(hp, i.Get()), 0)
			out := b.Var(c)
			b.If(inRange(b, c, 'a', 26), func() {
				b.If(b.Zero(prev.Get()), func() { out.Set(b.Xor(c, b.Const(0x20))) })
			})
			b.If(inRange(b, c, 'A', 26), func() {
				b.If(b.NonZero(prev.Get()), func() { out.Set(b.Xor(c, b.Const(0x20))) })
			})
			prev.Set(b.Const(0))
			b.If(pyBytesAlpha(b, c), func() { prev.Set(b.Const(1)) })
			b.Store8(b.Add(data, i.Get()), 0, out.Get())
			i.Set(b.Add(i.Get(), b.Const(1)))
		})
	})
}

// pyBytesTranslate is translate(table, delete=b”) of a bytes or bytearray: the bytes not in delete,
// each mapped through a table of 256 bytes (None for none): a fresh one of the receiver's kind.
func pyBytesTranslate(b *kbuild.B) {
	pyBytesArity(b, "translate", 1, 2)
	tp, hasTable := b.Var(b.Const(0)), b.Var(b.Const(0))
	t := b.Arg(1)
	b.If(b.Ne(t.Kind, b.Const(model.KNone)), func() {
		p, m := pyBufArg(b, 1, coreout.CoerceBytes)
		b.If(b.Ne(m, b.Const(256)), func() { b.Raise("ValueError", "translation table must be 256 characters long") })
		tp.Set(p)
		hasTable.Set(b.Const(1))
	})
	dp, dn := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.If(b.Eq(b.Argc(), b.Const(3)), func() {
		p, m := pyBufArg(b, 2, coreout.CoerceBytes)
		dp.Set(p)
		dn.Set(m)
	})
	hp, n := pyBuf(b, b.Arg(0), b.Decline)
	deleted := func(c kbuild.V) kbuild.V {
		yes, j := b.Var(b.Const(0)), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(j.Get(), dn.Get()), l.Break)
			b.If(b.Eq(b.Load8(b.Add(dp.Get(), j.Get()), 0), c), func() {
				yes.Set(b.Const(1))
				l.Break()
			})
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
		return yes.Get()
	}
	kept, i := b.Var(b.Const(0)), b.Var(b.Const(0))
	b.Loop(func(l *kbuild.Loop) {
		b.If(b.Eq(i.Get(), n), l.Break)
		b.If(b.Zero(deleted(b.Load8(b.Add(hp, i.Get()), 0))), func() { kept.Set(b.Add(kept.Get(), b.Const(1))) })
		i.Set(b.Add(i.Get(), b.Const(1)))
	})
	pyBytesAnswer(b, b.Arg(0), kept.Get(), func(data kbuild.V) {
		w, j := b.Var(data), b.Var(b.Const(0))
		b.Loop(func(l *kbuild.Loop) {
			b.If(b.Eq(j.Get(), n), l.Break)
			c := b.Var(b.Load8(b.Add(hp, j.Get()), 0))
			b.If(b.Zero(deleted(c.Get())), func() {
				b.If(b.NonZero(hasTable.Get()), func() { c.Set(b.Load8(b.Add(tp.Get(), c.Get()), 0)) })
				b.Store8(w.Get(), 0, c.Get())
				w.Set(b.Add(w.Get(), b.Const(1)))
			})
			j.Set(b.Add(j.Get(), b.Const(1)))
		})
	})
}
