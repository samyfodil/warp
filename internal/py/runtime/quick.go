package runtime

import (
	"sync"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// quickOps are the ops quickOps finishes.
var quickOps = func() (t [bytecode.OpMask + 1]bool) {
	for _, op := range []bytecode.Op{
		bytecode.OpNop, bytecode.OpLoadConst, bytecode.OpPyLoadConstW, bytecode.OpMov,
		bytecode.OpPyAdd, bytecode.OpPySub,
		bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt, bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe,
		bytecode.OpPyJumpIfFalse, bytecode.OpPyJumpIfTrue, bytecode.OpJump, bytecode.OpPyIs, bytecode.OpPyCheckBound,
		bytecode.OpPyGetGlobal, bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod,
		bytecode.OpPyNot, bytecode.OpPyGetItem, bytecode.OpPySetAttr, bytecode.OpPyContains, bytecode.OpPySetGlobal, bytecode.OpPySetItem,
	} {
		t[op] = true
	}
	return
}()

// minQuick is the quick instructions in a row worth entering quickOps: a shorter run costs more
// to enter than it saves, and exec's own cases take it.
const minQuick = 4

// quickLoop marks an instruction of a loop made of quick instructions alone.
const quickLoop = 255

// quickRuns is, for each instruction of u, the quick ones (quickOps) in a row from it, at most 254,
// and quickLoop for one in a loop whose instructions are all quick.
func (u *codeUnit) quickRuns() []uint8 {
	if u.qruns != nil {
		return u.qruns
	}
	ws := u.codeWords()
	runs := make([]uint8, len(ws)+1)
	for i := len(ws) - 1; i >= 0; i-- {
		if quickOps[bytecode.WordOp(ws[i])] {
			runs[i] = min(runs[i+1], 253) + 1
		}
	}
	for _, f := range u.art.Funcs {
		// Targets count from the function's first instruction.
		e := int(f.Entry) / bytecode.InstrSize
		for j := e; j < e+int(f.Length)/bytecode.InstrSize; j++ {
			if bytecode.WordOp(ws[j]) != bytecode.OpJump {
				continue
			}
			if t := e + bytecode.WordTarget(ws[j]); t <= j && int(runs[t]) > j-t {
				for i := t; i <= j; i++ {
					runs[i] = quickLoop
				}
			}
		}
	}
	u.qruns = runs[:len(ws)]
	return u.qruns
}

// quickOps runs function instructions (words, unit u, dying temporaries dws) in frame from pc on
// while each is one whose whole effect it has: moves and constants, small-int sums and compares,
// branches on and negations of a builtin's truth, jumps whose back edge finds its safe point idle,
// identity tests, cached loads of globals, attributes and methods, cached attribute stores, list
// and dict items. A count it changes stays above zero and no object it counts is dead, so nothing
// reaches the zero table, and no code runs: between two such instructions the interpreter's
// prologue has nothing to do but release the temporaries dying after the first, which quickOps
// does too when none of them is the last reference. It stops before an instruction it cannot
// finish this way and returns it, next, and owed, the instruction run last whose deaths it left to
// the prologue (-1 for none).
//
// It is a small loop on its own so that its state stays in registers.
func (r *Runtime) quickOps(u *codeUnit, words []uint64, dws []uint64, frame mem.Ref, pc int, ic *icSites, g, builtins mem.Ref, named bool) (next, owed int) {
	buf := r.m.Bytes()
	win := unsafe.Pointer(&buf[int(frame)+mem.FrameHeaderSize])
	consts := unsafe.Pointer(&buf[int(u.consts)+mem.CellHeaderSize])
	kinds := u.art.Constants
	reg := func(i uint16) *Value { return (*Value)(unsafe.Add(win, uintptr(i)<<4)) }
	for {
		at := pc
		w := words[pc]
		op, a, b, c := bytecode.WordOp(w), uint16(w>>16), uint16(w>>32), uint16(w>>48)
		pc++
		r.Stats.Dispatched++
		if r.quickNative {
			r.Stats.DispatchedNative++
		}
		switch op {
		case bytecode.OpNop:
		case bytecode.OpLoadConst, bytecode.OpPyLoadConstW:
			k := int(b)
			if op == bytecode.OpPyLoadConstW {
				k |= int(c) << 16
			}
			if kinds[k].Kind == model.KFunc {
				return at, -1
			}
			if p, v := reg(a), *(*Value)(unsafe.Add(consts, uintptr(k)<<4)); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpMov:
			if p, v := reg(a), *reg(b); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyAdd, bytecode.OpPySub:
			x, y := reg(b), reg(c)
			if x.Kind != model.KInt || y.Kind != model.KInt {
				return at, -1
			}
			s := int64(x.Payload) + int64(y.Payload)
			if op == bytecode.OpPySub {
				s = int64(x.Payload) - int64(y.Payload)
			}
			if !model.IsSmall(s) {
				return at, -1
			}
			if p, v := reg(a), Int(s); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt, bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe:
			x, y := reg(b), reg(c)
			if x.Kind != model.KInt || y.Kind != model.KInt {
				return at, -1
			}
			i, j := int64(x.Payload), int64(y.Payload)
			var res bool
			switch op {
			case bytecode.OpPyLt:
				res = i < j
			case bytecode.OpPyLe:
				res = i <= j
			case bytecode.OpPyGt:
				res = i > j
			case bytecode.OpPyGe:
				res = i >= j
			case bytecode.OpPyEq:
				res = i == j
			default:
				res = i != j
			}
			if p, v := reg(a), Bool(res); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyJumpIfFalse, bytecode.OpPyJumpIfTrue:
			t, ok := r.quickTruth(*reg(b))
			if !ok {
				return at, -1
			}
			if t == (op == bytecode.OpPyJumpIfTrue) {
				pc = bytecode.WordTarget(w)
			}
		case bytecode.OpPyNot:
			t, ok := r.quickTruth(*reg(b))
			if !ok {
				return at, -1
			}
			if p, v := reg(a), Bool(!t); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPySetAttr:
			e := ic.entry(at)
			if e < 0 {
				return at, -1
			}
			cell, slot, ok := r.storeFast(ic, e, *reg(a))
			if !ok {
				return at, -1
			}
			r.barrier(mem.Ref(cell), *reg(c))
			if p, v := r.slotPtr(slot), *reg(c); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyGetItem:
			v, ok := r.quickItem(*reg(b), *reg(c))
			if !ok {
				return at, -1
			}
			if p := reg(a); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyContains:
			coll, item := *reg(c), *reg(b)
			if coll.Kind != model.KDict || item.Kind != value.KindString && item.Kind != model.KInt {
				return at, -1
			}
			_, i, _, settled := r.dictProbe(mem.Ref(coll.Payload), item)
			if !settled {
				return at, -1
			}
			if p, v := reg(a), Bool(i >= 0); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpJump:
			t := bytecode.WordTarget(w)
			if t <= at && (r.m.InterruptRequested() || r.gil.drop.Load() || !r.opts.NoNative || r.gcDue()) {
				return at, -1 // the back edge's safe point has work: the interpreter takes it
			}
			pc = t
		case bytecode.OpPyIs:
			if p, v := reg(a), Bool(*reg(b) == *reg(c)); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyCheckBound:
			if reg(a).Kind == model.KUnbound {
				return at, -1
			}
		case bytecode.OpPyGetGlobal:
			// A cached hit in a module's globals or its builtins; a frame with a locals mapping
			// looks there first.
			e := ic.entry(at)
			if e < 0 || named && c == 0 {
				return at, -1
			}
			v, ok := r.globalFast(ic, e, u, g, builtins, int(b))
			if !ok {
				return at, -1
			}
			if p := reg(a); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPySetGlobal:
			e := ic.entry(at)
			if e < 0 || named {
				return at, -1
			}
			cell, slot, ok := r.globalSlot(ic, e, g)
			if !ok {
				return at, -1
			}
			r.barrier(mem.Ref(cell), *reg(b))
			if p, v := r.slotPtr(slot), *reg(b); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPySetItem:
			o := *reg(a)
			if o.Kind != model.KDict || !r.quickDictSet(mem.Ref(o.Payload), *reg(b), *reg(c)) {
				return at, -1
			}
		case bytecode.OpPyGetAttr:
			e := ic.entry(at)
			if e < 0 {
				return at, -1
			}
			v, ok := r.attrFast(ic, e, *reg(b))
			if !ok {
				return at, -1
			}
			if p := reg(a); uncounted2(v.Kind, p.Kind) {
				*p = v
			} else if !r.quickStore(p, v) {
				return at, -1
			}
		case bytecode.OpPyCall:
			if !r.quickCallAt(win, a, b, c) {
				return at, -1
			}
		case bytecode.OpPyLoadMethod:
			e := ic.entry(at)
			if e < 0 {
				return at, -1
			}
			fn, self, ok := r.methodFast(ic, e, *reg(b))
			// The receiver's register is usually A+1 itself.
			p, q := reg(a), reg(a+1)
			if !ok || mayCount(p.Kind) || *q != self && mayCount(q.Kind) {
				return at, -1
			}
			old := *p
			if !r.quickStore(p, fn) {
				return at, -1
			}
			if !r.quickStore(q, self) {
				quickDec(r.m, fn)
				*p = old
				return at, -1
			}
		default:
			return at, -1
		}
		for d := dws[at]; d != 0; d >>= 16 {
			if d&0xFFFF == 0xFFFF {
				return pc, at
			}
			p := reg(uint16(d) - 1)
			if !mayCount(p.Kind) {
				*p = Value{}
				continue
			}
			if !quickDec(r.m, *p) {
				return pc, at
			}
			*p = Value{}
		}
	}
}

// quickTruth is truth for a value whose truth no code decides: an exact builtin's, by its kind and
// length.
func (r *Runtime) quickTruth(v Value) (t, ok bool) {
	switch v.Kind {
	case model.KNone, model.KUnbound:
		return false, true
	case model.KBool, model.KInt:
		return v.Payload != 0, true
	case value.KindString:
		return r.m.ViewString(mem.Ref(v.Payload)) != "", true
	case model.KList:
		return r.listLen(mem.Ref(v.Payload)) != 0, true
	case model.KTuple:
		return r.tupleLen(mem.Ref(v.Payload)) != 0, true
	case model.KDict:
		return r.dictLen(mem.Ref(v.Payload)) != 0, true
	}
	return false, false
}

// quickItem is getItem's hit for obj[key] when no code runs: a list's item at an int index in range,
// a dict's value under a str key. It reports false for anything else, a missing key or an index out
// of range included, which the interpreter raises.
func (r *Runtime) quickItem(obj, key Value) (Value, bool) {
	switch {
	case obj.Kind == model.KList && key.Kind == model.KInt:
		ref := mem.Ref(obj.Payload)
		n, i := int64(r.listLen(ref)), int64(key.Payload)
		if i < 0 {
			i += n
		}
		if i < 0 || i >= n {
			return Value{}, false
		}
		return r.listAt(ref, int(i)), true
	case obj.Kind == model.KTuple && key.Kind == model.KInt:
		ref := mem.Ref(obj.Payload)
		n, i := int64(r.tupleLen(ref)), int64(key.Payload)
		if i < 0 {
			i += n
		}
		if i < 0 || i >= n {
			return Value{}, false
		}
		return r.tupleAt(ref, int(i)), true
	case obj.Kind == model.KDict && key.Kind == value.KindString:
		return r.dictStrGet(mem.Ref(obj.Payload), key)
	case obj.Kind == model.KDict && key.Kind == model.KInt:
		st, i, _, _ := r.dictProbe(mem.Ref(obj.Payload), key)
		if i < 0 {
			return Value{}, false
		}
		return r.recVal(st, i), true
	}
	return Value{}, false
}

// dictStrGet is dictGet's hit for a str key, found without comparing it to a key of another kind
// (whose __eq__ could run): false when absent or when such a key shares its hash.
func (r *Runtime) dictStrGet(ref mem.Ref, key Value) (Value, bool) {
	st := r.dictEntries(ref)
	if !r.isTable(st) {
		i, err := r.entryFind(ref, key, 0)
		if err != nil || i < 0 {
			return Value{}, false
		}
		return r.recVal(st, i), true
	}
	h := r.strCellHash(mem.Ref(key.Payload))
	if h == ^uint64(0) {
		h--
	}
	s := r.m.ViewString(mem.Ref(key.Payload))
	g := r.heap.HtGeometry(uint32(st))
	for i := r.heap.HtBucket(g.Ref, uint32(h)&(g.BucketCount-1)); i != value.HTEmpty; i = r.heap.HtChain(g.Ref, g.ChainsBase, i) {
		if r.heap.HtHash(g, i) != h {
			continue
		}
		k := r.heap.HtKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		kp := k
		if kp.Kind != value.KindString {
			return Value{}, false
		}
		if kp == key || r.m.ViewString(mem.Ref(kp.Payload)) == s {
			return r.recVal(st, int(i)), true
		}
	}
	return Value{}, false
}

// dictProbe looks key, a str or int, up in a dict: its storage and the entry's index there, -1 on a
// miss, and whether the answer is settled (a miss is when no key of another kind shares the hash).
func (r *Runtime) dictProbe(ref mem.Ref, key Value) (st mem.Ref, at int, h uint64, settled bool) {
	st = r.dictEntries(ref)
	var s string
	switch {
	case key.Kind == model.KInt:
		if !r.isTable(st) {
			return st, -1, h, true
		}
		h = intHash(int64(key.Payload))
	case !r.isTable(st):
		i, err := r.entryFind(ref, key, 0)
		return st, i, h, err == nil
	default:
		if h = r.strCellHash(mem.Ref(key.Payload)); h == ^uint64(0) {
			h--
		}
		s = r.m.ViewString(mem.Ref(key.Payload))
	}
	g := r.heap.HtGeometry(uint32(st))
	for i := r.heap.HtBucket(g.Ref, uint32(h)&(g.BucketCount-1)); i != value.HTEmpty; i = r.heap.HtChain(g.Ref, g.ChainsBase, i) {
		if r.heap.HtHash(g, i) != h {
			continue
		}
		k := r.heap.HtKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		kp := k
		if kp.Kind != key.Kind {
			return st, -1, h, false
		}
		if kp == key || key.Kind == value.KindString && r.m.ViewString(mem.Ref(kp.Payload)) == s {
			return st, int(i), h, true
		}
	}
	return st, -1, h, true
}

// quickDictSet stores val under key, a str or int, in a dict whose table is a plain one, as dictSet
// does, when that changes no count to or from zero and needs no resize; false, having changed
// nothing, when it cannot.
func (r *Runtime) quickDictSet(ref mem.Ref, key, val Value) bool {
	if key.Kind != value.KindString && key.Kind != model.KInt || r.isClassCell(ref) {
		return false
	}
	st, i, h, settled := r.dictProbe(ref, key)
	if !settled || !r.isTable(st) {
		return false
	}
	m := r.keysMeta(st)
	empty := m&value.PyKeysEmpty != 0
	if !empty && m&value.PyKeysGeneral == 0 && key.Kind != value.KindString {
		return false
	}
	g := r.heap.HtGeometry(uint32(st))
	if i >= 0 {
		r.barrier(st, val)
		return r.quickStore(r.slotPtr(st+mem.CellHeaderSize+mem.Ref(g.DataBase+uint32(i)*g.Stride+16)), val)
	}
	used := r.m.ReadU32(st, value.HTUsedOff)
	if !empty && r.keysUsable(st) <= 0 {
		return false
	}
	r.barrier(st, key)
	r.barrier(st, val)
	at := st + mem.CellHeaderSize + mem.Ref(g.DataBase+used*g.Stride)
	kp, vp := r.slotPtr(at), r.slotPtr(at+16)
	if _, ok := counted(*kp); ok {
		return false
	}
	if _, ok := counted(*vp); ok {
		return false
	}
	if c, ok := counted(val); ok {
		w := r.m.CellPrefixWord(c)
		if *w&rcDead != 0 {
			return false
		}
		if *w&rcImmortal == 0 {
			*w += rcOne
		}
	}
	if empty {
		r.setKeysMeta(st, generalBit(key.Kind != value.KindString))
	}
	*kp, *vp = key, val
	r.heap.HtSetHash(g, used, h)
	r.heap.HtLink(g, used, uint32(h))
	r.m.WriteU32(st, value.HTUsedOff, used+1)
	r.m.WriteU32(st, value.HTSizeOff, r.m.ReadU32(st, value.HTSizeOff)+1)
	r.dictGrew(ref)
	return true
}

// uncounted2 reports that neither kind a nor b holds a counted reference.
func uncounted2(a, b uint64) bool {
	return a|b < 0x80 && (model.CountedLow>>(a&63)|model.CountedLow>>(b&63))&1 == 0
}

// quickStore is set when it changes no count to or from zero: v's object, if counted, is alive, and
// what the register held, if counted, keeps a reference. It reports false, having stored nothing,
// when it cannot.
func (r *Runtime) quickStore(p *Value, v Value) bool {
	old := *p
	if old == v {
		return true
	}
	if mayCount(old.Kind) {
		if c, ok := counted(old); ok {
			if w := r.m.CellPrefixWord(c); *w&rcImmortal == 0 && *w < 2*rcOne {
				return false
			}
		}
	}
	if mayCount(v.Kind) {
		if c, ok := counted(v); ok {
			w := r.m.CellPrefixWord(c)
			switch {
			case *w&rcImmortal != 0:
			case *w&rcDead != 0:
				return false
			default:
				*w += rcOne
			}
		}
	}
	*p = v
	if mayCount(old.Kind) {
		if c, ok := counted(old); ok {
			if w := r.m.CellPrefixWord(c); *w&rcImmortal == 0 {
				*w -= rcOne
			}
		}
	}
	return true
}

// quickDec is decRef when the count stays above zero; false, changing nothing, when it would not.
func quickDec(m *mem.Memory, v Value) bool {
	c, ok := counted(v)
	if !ok {
		return true
	}
	w := m.CellPrefixWord(c)
	if *w&rcImmortal != 0 {
		return true
	}
	if *w < 2*rcOne {
		return false
	}
	*w -= rcOne
	return true
}

// quickInc counts one more reference to v's object again after quickDec counted one fewer.
func quickInc(m *mem.Memory, v Value) {
	if c, ok := counted(v); ok {
		if w := m.CellPrefixWord(c); *w&rcImmortal == 0 {
			*w += rcOne
		}
	}
}

// quickBuiltinIDs are the builtin ids of len, isinstance, issubclass and callable, the calls
// quickCall answers.
var quickBuiltinIDs = sync.OnceValue(func() [4]uint64 {
	var ids [4]uint64
	for i, name := range []string{"len", "isinstance", "issubclass", "callable"} {
		ids[i] = uint64(globalBuiltins[name])
	}
	return ids
})

// quickCall is the call of callee with the n arguments x and y when its answer runs no Python code,
// allocates nothing and raises nothing, as CPython's CALL_NO_KW_LEN, CALL_NO_KW_ISINSTANCE,
// CALL_NO_KW_TYPE_1 and CALL_NO_KW_STR_1 specializations: len of a list, a tuple, a dict, a set or an
// ASCII str; isinstance (quickInstance) of a class or of a tuple of them; issubclass of a class
// against a class of type's own; callable; type of anything; str of a str. It reports false for any
// other call.
func (r *Runtime) quickCall(callee, x, y Value, n int) (Value, bool) {
	if callee.Kind == model.KType {
		switch {
		case n != 1:
		case callee.Payload == tyType:
			return r.classOf(x), true
		case callee.Payload == tyStr && x.Kind == value.KindString:
			return x, true
		}
		return Value{}, false
	}
	if callee.Kind != model.KBuiltin {
		return Value{}, false
	}
	ids := quickBuiltinIDs()
	switch {
	case callee.Payload == ids[3] && n == 1:
		return Bool(r.isCallable(x)), true
	case callee.Payload == ids[2] && n == 2:
		if isClass(x) && r.plainTypeClass(y) {
			return Bool(x == y || r.isSubclass(x, y)), true
		}
	case callee.Payload == ids[0] && n == 1:
		switch x.Kind {
		case model.KList:
			return Int(int64(r.listLen(mem.Ref(x.Payload)))), true
		case model.KTuple:
			return Int(int64(r.tupleLen(mem.Ref(x.Payload)))), true
		case model.KDict:
			return Int(int64(r.dictLen(mem.Ref(x.Payload)))), true
		case model.KSet, model.KFrozenSet:
			return Int(int64(r.setUsed(mem.Ref(x.Payload)))), true
		case value.KindString:
			if x.Payload == 0 || r.heap.StrASCIIState(uint32(x.Payload)) == value.StrAsciiYes {
				return Int(int64(len(r.m.ViewString(mem.Ref(x.Payload))))), true
			}
		}
	case callee.Payload == ids[1] && n == 2:
		if y.Kind != model.KTuple {
			if is, ok := r.quickInstance(x, y); ok {
				return Bool(is), true
			}
			break
		}
		t := mem.Ref(y.Payload)
		for i := range r.tupleLen(t) {
			is, ok := r.quickInstance(x, r.tupleAt(t, i))
			if !ok {
				return Value{}, false
			}
			if is {
				return Bool(true), true
			}
		}
		return Bool(false), true
	}
	return Value{}, false
}

// quickInstance is isinstance(x, c) when no code decides it and ok: true of a value whose class is
// c (CPython's exact-type test, before any __instancecheck__), the subtype test of a builtin type's
// own value against a builtin type, and against a class of type's own (whose __instancecheck__ is
// type's) realIsInstance's answer: the MRO test, false then for a value other than an instance, or
// for an instance whose __class__ is its class without running code (no __getattribute__ or
// __class__ of its class's own).
func (r *Runtime) quickInstance(x, c Value) (is, ok bool) {
	k := r.classOf(x)
	if k == c {
		return true, true
	}
	if k.Kind == model.KType && c.Kind == model.KType && plainBuiltinKind(x.Kind) {
		return isSubtype(int(k.Payload), int(c.Payload)), true
	}
	if !isClass(k) || !r.plainTypeClass(c) {
		return false, false
	}
	if r.isSubclass(k, c) {
		return true, true
	}
	if x.Kind != model.KObj {
		return false, true
	}
	if _, custom := r.userGetattribute(x); custom || r.classOverrides(k, "__class__") {
		return false, false
	}
	return false, true
}

// plainTypeClass reports whether c is a class whose class is type itself: its __instancecheck__ and
// __subclasscheck__ are type's, which run no Python code.
func (r *Runtime) plainTypeClass(c Value) bool {
	return isClass(c) && r.classOf(c) == typeValue(tyType)
}

// plainBuiltinKind reports whether a value of kind k is a builtin type's own value whose __class__
// is its type, so that isinstance against a builtin type is its type's subtype test alone.
func plainBuiltinKind(k uint64) bool {
	switch k {
	case model.KNone, model.KBool, model.KInt, model.KFloat, value.KindString, model.KBytes,
		model.KList, model.KTuple, model.KDict, model.KSet, model.KFrozenSet:
		return true
	}
	return false
}

// quickCallRegs is quickCall of OpPyCall's callee in frame's register b with the c arguments after
// it, false when a thread or an interrupt waits, which a call's entry takes.
func (r *Runtime) quickCallRegs(frame mem.Ref, b, c uint16) (Value, bool) {
	if c == 0 || c > 2 || r.gil.drop.Load() || r.m.InterruptRequested() {
		return Value{}, false
	}
	var y Value
	if c == 2 {
		y = r.get(frame, int(b)+2)
	}
	return r.quickCall(r.get(frame, int(b)), r.get(frame, int(b)+1), y, int(c))
}

// quickCallAt is OpPyCall a, b, c (the callee in register b, c arguments after it, the result into
// a) when quickCall answers it and letting go of the call's registers, as clearRegs does, and of a's
// old value changes no count to zero; it changes nothing and reports false when it cannot.
func (r *Runtime) quickCallAt(win unsafe.Pointer, a, b, c uint16) bool {
	if c == 0 || c > 2 {
		return false
	}
	reg := func(i uint16) *Value { return (*Value)(unsafe.Add(win, uintptr(i)<<4)) }
	callee := *reg(b)
	if callee.Kind != model.KBuiltin && callee.Kind != model.KType || r.gil.drop.Load() || r.m.InterruptRequested() {
		return false
	}
	var y Value
	if c == 2 {
		y = *reg(b + 2)
	}
	v, ok := r.quickCall(callee, *reg(b + 1), y, int(c))
	return ok && r.quickCallDone(win, a, b, c, v)
}

// quickCallDone finishes quickCallAt with quickCall's answer v: it lets go of the call's registers
// and stores v in a when that changes no count to zero, and changes nothing and reports false when
// it cannot.
func (r *Runtime) quickCallDone(win unsafe.Pointer, a, b, c uint16, v Value) bool {
	reg := func(i uint16) *Value { return (*Value)(unsafe.Add(win, uintptr(i)<<4)) }
	var held [3]Value
	undo := func(n int) {
		for i := range n {
			*reg(b + uint16(i)) = held[i]
			if mayCount(held[i].Kind) {
				quickInc(r.m, held[i])
			}
		}
	}
	for i := range int(c) + 1 {
		p := reg(b + uint16(i))
		held[i] = *p
		if mayCount(p.Kind) && !quickDec(r.m, *p) {
			undo(i)
			return false
		}
		*p = Value{}
	}
	if p := reg(a); uncounted2(v.Kind, p.Kind) {
		*p = v
	} else if !r.quickStore(p, v) {
		undo(int(c) + 1)
		return false
	}
	return true
}
