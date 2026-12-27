package runtime

import (
	"math"
	"math/bits"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Slices, in-place operators and the iterator variants are docs/56 §7.2.

// sliceBound converts one slice bound as _PyEval_SliceIndex does: None is absent, an int or an
// __index__ beyond int64 clamps as CPython clamps to Py_ssize_t.
func (r *Runtime) sliceBound(v Value) (int64, bool, error) {
	if v.Kind == model.KNone {
		return 0, false, nil
	}
	if !r.indexable(v) {
		return 0, false, raise("TypeError", "slice indices must be integers or None or have an __index__ method")
	}
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, false, err
	}
	if iv.Kind == model.KInt {
		return int64(iv.Payload), true, nil
	}
	if r.bigOf(iv).Sign() < 0 {
		return math.MinInt64, true, nil
	}
	return math.MaxInt64, true, nil
}

// sliceIndices resolves bounds against a sequence of length n as PySlice_Unpack and
// PySlice_AdjustIndices do: the first index, the stop, the step and how many items the slice has.
func (r *Runtime) sliceIndices(lo, hi, st Value, n int) (start, stop, step int64, length int, err error) {
	b, err := r.sliceUnpack(lo, hi, st)
	if err != nil {
		return 0, 0, 0, 0, err
	}
	start, stop, step, length = b.adjust(n)
	return start, stop, step, length, nil
}

// sliceBounds are a slice's bounds as PySlice_Unpack gives them. Their __index__ can run Python, which
// can change a list, so its length is read after them (adjust).
type sliceBounds struct {
	start, stop, step int64
	hasStart, hasStop bool
}

func (r *Runtime) sliceUnpack(lo, hi, st Value) (sliceBounds, error) {
	var b sliceBounds
	step, ok, err := r.sliceBound(st)
	if err != nil {
		return b, err
	}
	switch {
	case !ok:
		step = 1
	case step == 0:
		return b, raise("ValueError", "slice step cannot be zero")
	case step < -math.MaxInt64:
		step = -math.MaxInt64
	}
	b.step = step
	if b.start, b.hasStart, err = r.sliceBound(lo); err != nil {
		return b, err
	}
	b.stop, b.hasStop, err = r.sliceBound(hi)
	return b, err
}

// adjust is PySlice_AdjustIndices: the bounds against a sequence of length n.
func (b sliceBounds) adjust(n int) (start, stop, step int64, length int) {
	ln, step := int64(n), b.step
	clamp := func(x int64, ok bool, def int64) int64 {
		if !ok {
			return def
		}
		switch {
		case x < 0:
			if x += ln; x < 0 {
				x = 0
				if step < 0 {
					x = -1
				}
			}
		case x >= ln:
			x = ln
			if step < 0 {
				x = ln - 1
			}
		}
		return x
	}
	defStart, defStop := int64(0), ln
	if step < 0 {
		defStart, defStop = ln-1, -1
	}
	start, stop = clamp(b.start, b.hasStart, defStart), clamp(b.stop, b.hasStop, defStop)
	switch {
	case step > 0 && start < stop:
		length = int((stop-start-1)/step + 1)
	case step < 0 && stop < start:
		length = int((start-stop-1)/-step + 1)
	}
	return start, stop, step, length
}

func (r *Runtime) getSlice(obj, lo, hi, st Value) (Value, error) {
	if obj.Kind == model.KMemView {
		key, err := r.newSlice(lo, hi, st)
		if err != nil {
			return Value{}, err
		}
		return r.mvGetItem(obj, key)
	}
	if fn, ok := r.userItem(obj, "__getitem__"); ok {
		s, err := r.newSlice(lo, hi, st)
		if err != nil {
			return Value{}, err
		}
		return r.callSpecial(fn, obj, s)
	}
	obj = r.unwrap(obj)
	if isBytesLike(obj) {
		return r.bytesSlice(obj, lo, hi, st)
	}
	switch obj.Kind {
	case model.KList, model.KTuple, model.KRange, value.KindString:
	default:
		return Value{}, raise("TypeError", "'%s' object is not subscriptable", r.typeName(obj))
	}
	b, err := r.sliceUnpack(lo, hi, st)
	if err != nil {
		return Value{}, err
	}
	var n int
	if obj.Kind == value.KindString {
		n = r.strTextOf(mem.Ref(obj.Payload)).len()
	} else {
		n, _ = r.length(obj)
	}
	start, stop, step, length := b.adjust(n)
	whole := step == 1 && start == 0 && length == n
	switch obj.Kind {
	case model.KRange:
		if r.isBigRange(obj) {
			return r.rangeSlice(obj, lo, hi, st)
		}
		rs, _, rstep, _ := r.rangeOf(obj)
		if mh, ml := bits.Mul64(uint64(abs(rstep)), uint64(abs(step))); mh != 0 || ml > model.MaxSmall {
			return Value{}, raise("OverflowError", "Python int too large to convert to C ssize_t")
		}
		return r.newRange(rs+start*rstep, rs+stop*rstep, rstep*step)
	case value.KindString:
		if whole {
			return obj, nil
		}
		t := r.strTextOf(mem.Ref(obj.Payload))
		out := make([]byte, 0, length)
		if t.ascii {
			b := t.bytes(r)
			if step == 1 {
				return r.newStr(string(b[start : start+int64(length)]))
			}
			for i := range length {
				out = append(out, b[start+int64(i)*step])
			}
		} else {
			rs := t.runes(r)
			for i := range length {
				out = appendRune(out, rs[start+int64(i)*step])
			}
		}
		return r.newStr(string(out))
	case model.KTuple:
		if whole {
			return obj, nil
		}
	}
	xs := make([]Value, length)
	for i := range xs {
		xs[i], _ = r.getItem(obj, Int(start+int64(i)*step))
	}
	if obj.Kind == model.KTuple {
		return r.newTuple(xs)
	}
	return r.newList(xs)
}

func ascii(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// setSlice assigns to a list slice: a step-1 slice is replaced by any number of items, an extended
// one by exactly as many as it has.
func (r *Runtime) setSlice(obj, lo, hi, st, val Value) error {
	if obj.Kind == model.KMemView {
		key, err := r.newSlice(lo, hi, st)
		if err != nil {
			return err
		}
		return r.mvSetItem(obj, key, val)
	}
	if fn, ok := r.userItem(obj, "__setitem__"); ok {
		s, err := r.newSlice(lo, hi, st)
		if err != nil {
			return err
		}
		_, err = r.callSpecial(fn, obj, s, val)
		return err
	}
	obj = r.unwrap(obj)
	if obj.Kind == model.KByteArray {
		return r.baSetSlice(obj, lo, hi, st, val)
	}
	if obj.Kind != model.KList {
		return raise("TypeError", "'%s' object does not support item assignment", r.typeName(obj))
	}
	ref := mem.Ref(obj.Payload)
	b, err := r.sliceUnpack(lo, hi, st)
	if err != nil {
		return err
	}
	start, stop, step, length := b.adjust(r.listLen(ref))
	msg := "can only assign an iterable"
	if step != 1 {
		msg = "must assign iterable to extended slice"
	}
	xs, err := r.items(val)
	if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" && !r.iterable(val) {
		return raise("TypeError", "%s", msg)
	}
	if err != nil {
		return err
	}
	// Iterating val ran Python, which can have changed the list: a step-1 slice is clamped to its
	// length as list_ass_slice does, and an extended one that no longer fits is measured again.
	n := r.listLen(ref)
	if step != 1 {
		mismatch := func() error {
			return raise("ValueError", "attempt to assign sequence of size %d to extended slice of size %d", len(xs), length)
		}
		if len(xs) != length {
			return mismatch()
		}
		if last := start + int64(length-1)*step; length > 0 && max(start, last) >= int64(n) {
			if start, _, step, length = b.adjust(n); len(xs) != length {
				return mismatch()
			}
		}
		// list_ass_subscript lets go of the old items after the store, from the first.
		e := r.listItems(ref)
		old := make([]Value, len(xs))
		for i, x := range xs {
			at := int(start + int64(i)*step)
			old[i] = r.elemAt(e, at)
			r.setElemFresh(e, at, x)
		}
		for _, v := range old {
			r.decRef(v)
		}
		return nil
	}
	lo64 := min(start, int64(n))
	hi64 := min(max(stop, lo64), int64(n))
	if err := r.listReserve(ref, max(len(xs)-int(hi64-lo64), 0)); err != nil {
		return err
	}
	e := r.listItems(ref)
	// list_ass_slice lets go of the old items after the store, from the last.
	old := make([]Value, 0, hi64-lo64)
	for i := lo64; i < hi64; i++ {
		old = append(old, r.elemAt(e, int(i)))
	}
	defer func() {
		for _, v := range slices.Backward(old) {
			r.decRef(v)
		}
	}()
	body := r.elemSlots(e)
	tail := body[mem.SlotSize*hi64 : mem.SlotSize*n]
	copy(body[mem.SlotSize*(lo64+int64(len(xs))):], tail)
	for i, x := range xs {
		r.setElemFresh(e, int(lo64)+i, x)
	}
	m := n - int(hi64-lo64) + len(xs)
	for i := m; i < n; i++ {
		r.setElemWeak(e, i, value.Hole) // what the move left behind
	}
	r.m.WriteU32(e, value.ElemLengthOff, uint32(m))
	return nil
}

func (r *Runtime) iterable(v Value) bool {
	switch v.Kind {
	case model.KList, model.KTuple, value.KindString, model.KDict, model.KRange, model.KIter, model.KSet, model.KFrozenSet, model.KGen, model.KBytes, model.KByteArray:
		return true
	}
	return false
}

// inPlace is an augmented operator: a list extends or repeats in place, a set or dict updates in
// place, and each is its own result; anything else takes the binary operator.
// inPlaceBinary and inPlaceNames are PyInPlaceBinary and inPlaceDunders indexed by op.
var inPlaceBinary, inPlaceNames = func() (b [bytecode.OpMask + 1]bytecode.Op, n [bytecode.OpMask + 1]string) {
	for op, bop := range bytecode.PyInPlaceBinary {
		b[op] = bop
	}
	for op, name := range inPlaceDunders {
		n[op] = name
	}
	return
}()

func (r *Runtime) inPlace(op bytecode.Op, a, b Value) (Value, error) {
	bop := inPlaceBinary[op]
	if fn, ok := r.special(a, inPlaceNames[op]); ok && isSeqSlot(fn) {
		// sq_inplace_concat and sq_inplace_repeat come after both operands' numeric methods.
		names := binDunders[bop]
		fwd, hasFwd := r.special(a, names[0])
		rev, hasRev := r.special(b, names[1])
		if v, ok, err := r.objNumeric(a, b, fwd, hasFwd && !isSeqSlot(fwd), rev, hasRev && !isSeqSlot(rev), names[1]); ok {
			return v, err
		}
		v, _, err := r.seqSlotCall(bop, fn, a, b)
		return v, err
	} else if ok {
		if v, err := r.callSpecial(fn, a, b); err != nil || v.Kind != model.KNotImplemented {
			return v, err
		}
	}
	switch {
	case a.Kind == model.KByteArray && (op == bytecode.OpPyInPlaceAdd || op == bytecode.OpPyInPlaceMul):
		v, _, err := r.bytesBinary(bop, a, b)
		if err != nil || v.Kind != model.KByteArray {
			return v, err
		}
		return a, r.baStore(mem.Ref(a.Payload), r.bytesOf(v))
	case a.Kind == model.KList && op == bytecode.OpPyInPlaceAdd && (b.Kind == model.KList || b.Kind == model.KTuple):
		ref, src := mem.Ref(a.Payload), mem.Ref(b.Payload)
		n := r.tupleLen(src)
		if b.Kind == model.KList {
			n = r.listLen(src)
		}
		if err := r.listReserve(ref, n); err != nil {
			return Value{}, err
		}
		for i := range n {
			if b.Kind == model.KList {
				r.listAppend(ref, r.listAt(src, i))
			} else {
				r.listAppend(ref, r.tupleAt(src, i))
			}
		}
		return a, nil
	case a.Kind == model.KList && op == bytecode.OpPyInPlaceAdd:
		ref := mem.Ref(a.Payload)
		xs, err := r.items(b)
		if err != nil {
			return Value{}, err
		}
		if err := r.listReserve(ref, len(xs)); err != nil {
			return Value{}, err
		}
		for _, x := range xs {
			r.listAppend(ref, x)
		}
		return a, nil
	case a.Kind == model.KList && op == bytecode.OpPyInPlaceMul && (b.Kind == model.KInt || b.Kind == model.KBool):
		return a, r.listRepeat(mem.Ref(a.Payload), max(int64(b.Payload), 0))
	case a.Kind == model.KSet && isAnySet(b) && op != bytecode.OpPyInPlaceAdd && op != bytecode.OpPyInPlaceMul:
		return r.setBinary(binNames[bop], a, b, true)
	case a.Kind == model.KDict && op == bytecode.OpPyInPlaceOr:
		return a, r.update(mem.Ref(a.Payload), b)
	case a.Kind == model.KGlobals && op == bytecode.OpPyInPlaceOr && (b.Kind == model.KDict || b.Kind == model.KGlobals):
		fn, self, err := r.loadMethod(a, "update")
		if err != nil {
			return Value{}, err
		}
		_, err = r.call(fn, []Value{self, b})
		return a, err
	}
	v, err := r.binary(bop, a, b)
	if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
		if prefix := "unsupported operand type(s) for " + binNames[bop] + ":"; strings.HasPrefix(pe.Msg, prefix) {
			return Value{}, raise("TypeError", "unsupported operand type(s) for %s=:%s", binNames[bop], pe.Msg[len(prefix):])
		}
	}
	return v, err
}

// listRepeat is list *= k: the items k times over, in place.
func (r *Runtime) listRepeat(ref mem.Ref, k int64) error {
	l := int64(r.listLen(ref))
	if l > 0 && k > int64(r.opts.MemCap)/(l*mem.SlotSize) {
		return raise("MemoryError", "")
	}
	if k > 1 {
		if err := r.listReserve(ref, int(k*l-l)); err != nil {
			return err
		}
	}
	e := r.listItems(ref)
	body := r.elemSlots(e)
	for i := int64(1); i < k; i++ {
		copy(body[mem.SlotSize*i*l:], body[:mem.SlotSize*l])
		for j := range l {
			r.incRef(r.elemAt(e, int(i*l+j)))
		}
	}
	if k*l > l {
		r.m.WriteU32(r.listItems(ref), value.ElemLengthOff, uint32(k*l))
	} else {
		r.setListLen(ref, int(max(k*l, 0)))
	}
	return nil
}

// The iterator variants share KIter; the record's variant says which.

func (r *Runtime) newIter(variant uint8, seq Value, pos uint64) (Value, error) {
	ref, err := r.newRecord(variant, seq, rawInt(int64(pos)))
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
}

func (r *Runtime) reversed(v Value) (Value, error) {
	if fn, ok := r.special(v, "__reversed__"); ok {
		return r.callSpecial(fn, v)
	}
	it, err := r.reversedSeq(v)
	if err != nil || r.unwrap(v) == v {
		return it, err
	}
	return r.ownedIter(it, v)
}

// reversedSeq is reversed(v) past v's own __reversed__: the reverse iterator a builtin sequence's
// __reversed__ makes.
func (r *Runtime) reversedSeq(v Value) (Value, error) {
	v = r.unwrap(v)
	if v.Kind == model.KRange && r.isBigRange(v) {
		rv, err := r.reversedRange(v)
		if err != nil {
			return Value{}, err
		}
		return r.getIter(rv)
	}
	var pos int
	switch v.Kind {
	case model.KList, model.KTuple, model.KRange:
		pos, _ = r.length(v)
	case value.KindString:
		pos = len(r.m.ReadString(mem.Ref(v.Payload)))
	case model.KBytes, model.KByteArray:
		pos = len(r.bytesOf(v))
	case model.KDict, model.KDictView:
		return r.dictIter(model.RecRevIter, v, r.dictUsed(r.iterDict(v)))
	case model.KGlobals:
		d, err := r.globalsDict()
		if err != nil {
			return Value{}, err
		}
		return r.reversedSeq(d)
	default:
		_, hasLen := r.special(v, "__len__")
		_, hasItem := r.special(v, "__getitem__")
		if !hasLen || !hasItem {
			return Value{}, raise("TypeError", "'%s' object is not reversible", r.typeName(v))
		}
		var err error
		if pos, err = r.length(v); err != nil {
			return Value{}, err
		}
	}
	return r.newIter(model.RecRevIter, v, uint64(pos))
}

// nextReversed yields item pos-1 of the sequence and counts down; a list that shrank below it ends
// the iteration, as CPython's does.
func (r *Runtime) nextReversed(ref mem.Ref) (Value, bool, error) {
	seq, pos := r.field(ref, 0), int(r.intField(ref, 1))
	if pos <= 0 {
		r.setIntField(ref, 1, iterDone)
		r.releaseIterSeq(ref, seq)
		return Value{}, false, nil
	}
	advance := func(p int) { r.setIntField(ref, 1, int64(p)) }
	switch seq.Kind {
	case model.KObj, model.KExc:
		advance(pos - 1)
		v, err := r.getItem(seq, Int(int64(pos-1)))
		if pe, ok := err.(*PyError); ok && (pe.Type == "IndexError" || pe.Type == "StopIteration") {
			r.setIntField(ref, 1, iterDone)
			r.releaseIterSeq(ref, seq)
			return Value{}, false, nil
		}
		return v, err == nil, err
	case model.KBytes, model.KByteArray:
		s := r.bytesOf(seq)
		if pos > len(s) {
			return Value{}, false, nil
		}
		advance(pos - 1)
		return Int(int64(s[pos-1])), true, nil
	case value.KindString:
		c, n := decodeLastRune(r.m.ReadString(mem.Ref(seq.Payload))[:pos])
		advance(pos - n)
		v, err := r.newStr(string(c))
		return v, err == nil, err
	case model.KDictView:
		if err := r.dictIterSized(ref, seq); err != nil {
			return Value{}, false, err
		}
		return r.nextViewReversed(seq, pos, advance, func() error { return r.dictIterTook(ref, true) })
	case model.KDict:
		if err := r.dictIterSized(ref, seq); err != nil {
			return Value{}, false, err
		}
		d := mem.Ref(seq.Payload)
		for pos = min(pos, r.dictUsed(d)); pos > 0; pos-- {
			if k := r.recKey(r.dictEntries(d), pos-1); k.Kind != 0 {
				r.dictIterTook(ref, true)
				advance(pos - 1)
				return k, true, nil
			}
		}
		advance(0)
		r.releaseIterSeq(ref, seq)
		return Value{}, false, nil
	}
	if n, _ := r.length(seq); pos > n {
		advance(0)
		r.releaseIterSeq(ref, seq)
		return Value{}, false, nil
	}
	advance(pos - 1)
	v, err := r.getItem(seq, Int(int64(pos-1)))
	return v, err == nil, err
}

func (r *Runtime) enumerate(v, start Value) (Value, error) {
	start, err := r.toIndex(start)
	if err != nil {
		return Value{}, err
	}
	r.hold(start) // across the iterable's __iter__
	it, err := r.getIter(v)
	if err != nil {
		return Value{}, err
	}
	ref, err := r.newRecord(model.RecEnumerate, it, start)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
}

func (r *Runtime) nextEnumerate(ref mem.Ref) (Value, bool, error) {
	x, ok, err := r.next(r.field(ref, 0))
	if !ok || err != nil {
		return Value{}, false, err
	}
	count := r.field(ref, 1)
	succ, err := r.binary(bytecode.OpPyAdd, count, Int(1))
	if err != nil {
		return Value{}, false, err
	}
	r.setField(ref, 1, succ)
	t, err := r.newTuple([]Value{count, x})
	return t, err == nil, err
}

func (r *Runtime) zip(args []Value, strict bool) (Value, error) {
	its := make([]Value, len(args)+1)
	its[0] = rawInt(int64(b2i(strict)))
	for i, a := range args {
		it, err := r.getIter(a)
		if err != nil {
			if pe, ok := err.(*PyError); ok && pe.Type == "TypeError" {
				return Value{}, raise("TypeError", "zip argument #%d must support iteration", i+1)
			}
			return Value{}, err
		}
		its[i+1] = it
	}
	ref, err := r.newRecord(model.RecZip, its...)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KIter, Payload: uint64(ref)}), nil
}

// nextZip is zip_next: with strict, an argument that ends before or after the others raises.
func (r *Runtime) nextZip(ref mem.Ref) (Value, bool, error) {
	n := r.nfields(ref) - 1
	if n == 0 {
		return Value{}, false, nil
	}
	strict := r.intField(ref, 0) != 0
	xs := make([]Value, n)
	mark := len(r.roots)
	for i := range xs {
		x, ok, err := r.next(r.field(ref, 1+i))
		if err != nil || !ok {
			r.dropRoots(mark)
		}
		if err != nil {
			return Value{}, false, err
		}
		if !ok {
			if !strict {
				return Value{}, false, nil
			}
			if i > 0 {
				plural := " "
				if i > 1 {
					plural = "s 1-"
				}
				return Value{}, false, raise("ValueError", "zip() argument %d is shorter than argument%s%d", i+1, plural, i)
			}
			for j := 1; j < n; j++ {
				_, ok, err := r.next(r.field(ref, 1+j))
				if err != nil {
					return Value{}, false, err
				}
				if ok {
					plural := " "
					if j > 1 {
						plural = "s 1-"
					}
					return Value{}, false, raise("ValueError", "zip() argument %d is longer than argument%s%d", j+1, plural, j)
				}
			}
			return Value{}, false, nil
		}
		if i < n-1 {
			r.hold(x) // across the next iterator's __next__, until the tuple holds it
		}
		xs[i] = x
	}
	t, err := r.newTuple(xs)
	if err != nil {
		return Value{}, false, err
	}
	r.keepRoots(mark, t)
	return t, true, nil
}

// releaseIterSeq drops an ended iterator's instance sequence, and the instance it holds (iterOwner), as
// CPython's seqiter and reversed clear theirs; the builtin kinds stay, as the iterator's type name
// reads them.
func (r *Runtime) releaseIterSeq(ref mem.Ref, seq Value) {
	if o := r.iterOwner(ref); o >= 0 {
		r.setField(ref, o, None)
	}
	if seq.Kind == model.KObj || seq.Kind == model.KExc {
		r.setField(ref, 0, None)
	}
}

// iterName is an iterator's type name, as CPython's type(it).__name__ prints it.
func (r *Runtime) iterName(ref mem.Ref) string {
	seq := r.field(ref, 0)
	switch r.variant(ref) {
	case model.RecEnumerate:
		return "enumerate"
	case model.RecZip:
		return "zip"
	case model.RecMap:
		return "map"
	case model.RecFilter:
		return "filter"
	case model.RecTool:
		return toolNames[r.intField(ref, 0)]
	case model.RecRevIter:
		switch seq.Kind {
		case model.KList:
			return "list_reverseiterator"
		case model.KRange:
			if !r.rangeIterFast(seq, true) {
				return "longrange_iterator"
			}
			return "range_iterator"
		case model.KDict:
			return "dict_reversekeyiterator"
		case model.KDictView:
			return viewRevIterNames[r.viewMode(seq)]
		}
		return "reversed"
	}
	if seq.Kind == model.KDictView {
		return viewIterNames[r.viewMode(seq)]
	}
	switch seq.Kind {
	case value.KindString:
		if ascii(r.m.ReadString(mem.Ref(seq.Payload))) {
			return "str_ascii_iterator"
		}
		return "str_iterator"
	case model.KDict:
		return "dict_keyiterator"
	case model.KBytes:
		return "bytes_iterator"
	case model.KByteArray:
		return "bytearray_iterator"
	case model.KRange:
		if !r.rangeIterFast(seq, false) {
			return "longrange_iterator"
		}
	case model.KMemView:
		return "memory_iterator"
	case model.KNone:
		return "iterator"
	}
	return kindName(seq) + "_iterator"
}

// delItem is del obj[key]: a list index, a dict key, or __delitem__.
func (r *Runtime) delItem(obj, key Value) error {
	if key.Kind == model.KSlice && obj.Kind != model.KObj {
		lo, hi, st := r.sliceParts(key)
		return r.delSlice(obj, lo, hi, st)
	}
	switch obj.Kind {
	case model.KProxy:
		return raise("TypeError", "'mappingproxy' object does not support item deletion")
	case model.KGlobals:
		return r.globalsDelItem(key)
	case model.KByteArray:
		return r.baDelItem(obj, key)
	case model.KList:
		ref := mem.Ref(obj.Payload)
		i, err := r.seqIndex(key, r.listLen(ref), "list")
		if err != nil {
			if pe, ok := err.(*PyError); ok && pe.Type == "IndexError" {
				return raise("IndexError", "list assignment index out of range")
			}
			return err
		}
		return r.listDelete(ref, i, i+1)
	case model.KDict:
		ok, err := r.dictDelete(mem.Ref(obj.Payload), key)
		if err == nil && !ok {
			err = r.keyError(key)
		}
		return err
	case model.KObj, model.KExc:
		if fn, ok := r.special(obj, "__delitem__"); ok {
			_, err := r.callSpecial(fn, obj, key)
			return err
		}
	}
	return raise("TypeError", "'%s' object does not support item deletion", r.typeName(obj))
}

// listInsert puts v before item i of a list (0 <= i <= len).
func (r *Runtime) listInsert(ref mem.Ref, i int, v Value) error {
	n := r.listLen(ref)
	if err := r.listAppend(ref, None); err != nil {
		return err
	}
	e := r.listItems(ref)
	body := r.elemSlots(e)
	copy(body[mem.SlotSize*(i+1):], body[mem.SlotSize*i:mem.SlotSize*n])
	r.setElemFresh(e, i, v) // the slot's old value moved one up
	return nil
}

// listDelete removes items [lo, hi) of a list, then lets go of them from the last, as CPython's
// list_ass_slice does: a finalizer their deaths run finds the list without them.
func (r *Runtime) listDelete(ref mem.Ref, lo, hi int) error {
	n, e := r.listLen(ref), r.listItems(ref)
	var buf [8]Value
	gone := buf[:0]
	for i := lo; i < hi; i++ {
		gone = append(gone, r.elemAt(e, i))
	}
	body := r.elemSlots(e)
	copy(body[mem.SlotSize*lo:], body[mem.SlotSize*hi:mem.SlotSize*n])
	for i := n - (hi - lo); i < n; i++ {
		r.setElemWeak(e, i, value.Hole) // what the move left behind
	}
	r.m.WriteU32(e, value.ElemLengthOff, uint32(n-(hi-lo)))
	for i := len(gone) - 1; i >= 0; i-- {
		r.decRef(gone[i])
	}
	return nil
}

// delSlice is del lst[lo:hi:step].
func (r *Runtime) delSlice(obj, lo, hi, st Value) error {
	if fn, ok := r.userItem(obj, "__delitem__"); ok {
		s, err := r.newSlice(lo, hi, st)
		if err != nil {
			return err
		}
		_, err = r.callSpecial(fn, obj, s)
		return err
	}
	obj = r.unwrap(obj)
	if obj.Kind == model.KByteArray {
		return r.baDelSlice(obj, lo, hi, st)
	}
	if obj.Kind != model.KList {
		return raise("TypeError", "'%s' object does not support item deletion", r.typeName(obj))
	}
	ref := mem.Ref(obj.Payload)
	b, err := r.sliceUnpack(lo, hi, st)
	if err != nil {
		return err
	}
	start, _, step, length := b.adjust(r.listLen(ref))
	if length == 0 {
		return nil
	}
	if step == 1 {
		return r.listDelete(ref, int(start), int(start)+length)
	}
	gone := map[int]bool{}
	for i := 0; i < length; i++ {
		gone[int(start+int64(i)*step)] = true
	}
	keep := make([]Value, 0, r.listLen(ref)-length)
	for i := 0; i < r.listLen(ref); i++ {
		if !gone[i] {
			keep = append(keep, r.listAt(ref, i))
		}
	}
	for i, v := range keep {
		r.listSet(ref, i, v)
	}
	r.setListLen(ref, len(keep))
	return nil
}

// delAttr is del obj.name, from an instance's or a class's dict.
func (r *Runtime) delAttr(obj Value, name string) error {
	if fn, ok := r.metaSpecial(obj, "__delattr__"); ok && !r.isTypeMethod(fn, tyType, "__delattr__") {
		s, err := r.attrNameStr(name)
		if err != nil {
			return err
		}
		_, err = r.callSpecial(fn, obj, s)
		return err
	}
	if isInstance(obj) {
		if fn, ok := r.special(obj, "__delattr__"); ok && !r.isTypeMethod(fn, tyObject, "__delattr__") {
			s, err := r.attrNameStr(name)
			if err != nil {
				return err
			}
			_, err = r.callSpecial(fn, obj, s)
			return err
		}
	}
	return r.delAttrPlain(obj, name)
}

func (r *Runtime) delAttrPlain(obj Value, name string) error {
	var d mem.Ref
	if name == "__class__" && obj.Kind != model.KObj && obj.Kind != model.KExc && obj.Kind != model.KType && obj.Kind != model.KClass {
		return raise("TypeError", "can't delete __class__ attribute")
	}
	switch obj.Kind {
	case model.KPartial:
		return r.partialSetAttr(obj, name, nil)
	case model.KGen, model.KCoro, model.KAsyncGen:
		if name == "__name__" || name == "__qualname__" {
			return raise("TypeError", "%s must be set to a string object", name) // gen_set_name of NULL
		}
	case value.KindBox:
		if name == "cell_contents" {
			r.boxSet(uint32(obj.Payload), Value{})
			return nil
		}
	case model.KObj, model.KExc:
		if (name == "message" || name == "exceptions") && r.isGroup(obj) {
			return raise("AttributeError", "readonly attribute")
		}
		if done, err := r.partialInstWrite(obj, name, true); done {
			return err
		}
		if obj.Kind == model.KExc {
			switch name {
			case "args", "__traceback__", "__context__", "__cause__":
				return raise("TypeError", "%s may not be deleted", name)
			}
			if ok, err := r.setNameAttr(obj, name, None); ok {
				return err
			}
		}
		if c := r.classOf(obj); c.Kind == model.KClass {
			if dv, ok := r.lookup(c, name); ok && r.isMember(dv) {
				return r.memberDelete(dv, obj)
			} else if ok && r.isNativeAttr(dv) {
				return r.nativeAttrSet(dv, obj, None, true)
			} else if ok && r.isProperty(dv) {
				fdel := r.descFn(dv, 2)
				if fdel.Kind == model.KNone {
					return r.propMissing(dv, obj, "deleter")
				}
				_, err := r.call(fdel, []Value{obj})
				return err
			} else if ok && isInstance(dv) {
				if del, ok := r.special(dv, "__delete__"); ok {
					_, err := r.call(del, []Value{dv, obj})
					return err
				}
				if _, ok := r.special(dv, "__set__"); ok {
					return raise("AttributeError", "__delete__")
				}
			}
		}
		if name == "__class__" {
			return raise("TypeError", "can't delete __class__ attribute")
		}
		dict, ok, _ := r.instDict(obj, false)
		if !ok {
			return raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
		}
		d = dict
	case model.KClass:
		if err := r.immutableClass(obj, name); err != nil {
			return err
		}
		if name == "__class__" {
			return raise("TypeError", "can't delete __class__ attribute")
		}
		d = r.clsDict(mem.Ref(obj.Payload))
		if name == "__abstractmethods__" {
			if err := r.setAbstract(obj, false); err != nil {
				return err
			}
		}
	case model.KModule:
		if isMainModule(r, obj) {
			k, err := r.newStr(name)
			if err != nil {
				return err
			}
			if err := r.globalsDelItem(k); err != nil {
				return raise("AttributeError", "'module' object has no attribute '%s'", name)
			}
			return nil
		}
		d = r.moduleDict(obj)
	case value.KindFunction:
		switch name {
		case "__defaults__", "__kwdefaults__", "__doc__", "__module__", "__annotations__":
			return r.setFnProp(obj, map[string]string{"__defaults__": pkDefaults, "__kwdefaults__": pkKwDefaults,
				"__doc__": fnAttrProps["__doc__"], "__module__": fnAttrProps["__module__"], "__annotations__": pkAnnotations}[name], None)
		case "__dict__":
			return raise("TypeError", "cannot delete __dict__")
		}
		if handled, err := r.setFuncAttr(obj, name, None); handled {
			return err
		}
		fd, ok := r.fnProp(obj, pkDict)
		if !ok {
			return raise("AttributeError", "'function' object has no attribute '%s'", name)
		}
		d = mem.Ref(fd.Payload)
	case model.KType:
		return raise("TypeError", "cannot set '%s' attribute of immutable type '%s'", name, types[obj.Payload].name)
	default:
		return raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
	}
	key, err := r.newStr(name)
	if err != nil {
		return err
	}
	ok, err := r.dictDelete(d, key)
	if err == nil && !ok {
		err = raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
	}
	return err
}

// Slice objects: slice(start, stop, step), which a[s] indexes with and which a class's __getitem__
// receives for a[i:j:k].

func (r *Runtime) newSlice(lo, hi, st Value) (Value, error) {
	ref, err := r.newRecord(model.RecSlice, lo, hi, st)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KSlice, Payload: uint64(ref)}), nil
}

func (r *Runtime) sliceParts(s Value) (Value, Value, Value) {
	ref := mem.Ref(s.Payload)
	return r.field(ref, 0), r.field(ref, 1), r.field(ref, 2)
}

// userItem reports whether obj's class overrides op (__getitem__ and kin) with its own method.
func (r *Runtime) userItem(obj Value, name string) (Value, bool) {
	fn, ok := r.special(obj, name)
	if !ok || fn.Kind != model.KBuiltin {
		return fn, ok
	}
	// A builtin's own method runs on its fast path; a native class's (deque's) is the only one.
	_, based := r.baseOf(obj)
	return fn, isInstance(obj) && !based
}
