//go:build amd64 || arm64

package runtime

import (
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// core is a jitcore builtin's Go entry on an architecture jitcore has machine code for (docs/80): it
// runs kernel k on args (a method's self first) and answers what the machine code answers, held as
// what a Go builtin makes is (a reference the kernel passed to its answer dies with the roots). It
// raises what the machine code raises, and runs it again once it has made the room or converted the
// argument the machine code asks for, and makes the callbacks it asks for, running it again to
// resume after each. Machine code that declines a run from here is a SystemError.
func (r *Runtime) core(k jitcore.HandKernel, args []Value) (res Value, err error) {
	var buf [10]value.Value
	region := buf[:0]
	if len(args)+2 > len(buf) {
		region = make([]value.Value, 0, len(args)+2)
	}
	gen := r.m.Generational()
	if !gen && k >= jitcore.NumHand && jitcore.GenBuiltins[k-jitcore.NumHand].Mutates && len(args) > 0 {
		r.rememberReceiver(args[0])
	}
	region = append(region, value.Value{}, value.Value{})
	for _, a := range args {
		region = append(region, a)
	}
	var state, aux uint64
	// A callback's answer and first operand, counted while the run after it may read them, and the
	// operands of the callback running, which a panic out of it leaves counted.
	var answer, first Value
	var running [2]Value
	var run coreRun
	var room uintptr
	defer func() {
		r.decRef(answer)
		r.decRef(first)
		r.decRef(running[0])
		r.decRef(running[1])
		run.abort(r, err)
	}()
	for {
		r.m.WriteUint64(mem.HdrCoreResume, state)
		r.m.WriteUint64(mem.HdrCoreResumeAux, aux)
		r.m.WriteSlot(mem.HdrCoreCallX, answer.Pair())
		r.m.WriteSlot(mem.HdrCoreCallY, first.Pair())
		r.m.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		argc := len(args)
		if argc >= coreout.ArgcSaturated {
			r.m.WriteUint64(mem.HdrCoreArgc, uint64(argc))
			argc = coreout.ArgcSaturated
		}
		start := r.m.HeapNext()
		declined := jitcore.Call(k, r.m.Bytes(), region, argc)
		if gen {
			// Before the callback the run may ask for, which may collect, as may the next safe point.
			r.rememberRun(k, args)
		}
		w := r.m.ReadUint64(mem.HdrCoreOut)
		r.m.WriteUint64(mem.HdrCoreOut, 0)
		r.m.CloseRoom()
		var ans, x, y Value
		var words [coreout.MaxRaiseArgs]uint64
		if declined {
			// Read before the owed log goes: a death's finalizer may run a builtin that writes them.
			for i := range words {
				words[i] = r.m.ReadUint64(mem.HdrCoreArgs + mem.Ref(8*i))
			}
			if coreout.Out(uint32(w)) == coreout.OutCall {
				x, y = value.FromPair(r.m.ReadSlot(mem.HdrCoreCallX)), value.FromPair(r.m.ReadSlot(mem.HdrCoreCallY))
				r.incRef(x)
				r.incRef(y)
			}
		} else {
			ans = r.held(value.FromPair(r.m.ReadSlot(r.m.OutSlot(0))))
		}
		r.coreOwed()
		if !declined {
			return ans, nil
		}
		// RoomAgain doubles one request to the next, not across a run that got further.
		if coreout.Out(uint32(w)) != coreout.OutRoom {
			room = 0
		}
		switch coreout.Out(uint32(w)) {
		case coreout.OutRaise:
			return Value{}, r.coreRaise(k, int(w>>32), words, region)
		case coreout.OutRoom:
			var err error
			if room, err = r.m.RoomAgain(uintptr(words[0]), start, room); err != nil {
				return Value{}, err
			}
		case coreout.OutCoerce:
			i := 2 + int(w>>32)
			v, err := r.coerce(coreout.Coerce(words[0]), region[i])
			if err != nil {
				return Value{}, err
			}
			region[i] = r.held(v)
		case coreout.OutTable:
			if err := r.coreTable(coreout.Table(w >> 32)); err != nil {
				return Value{}, err
			}
		case coreout.OutOwe:
			if err := r.coreOwedLog(int(words[0])); err != nil {
				return Value{}, err
			}
		case coreout.OutPoll:
			if r.m.InterruptRequested() {
				return Value{}, ErrInterrupted
			}
			if w>>32 != 0 {
				state, aux = words[0], words[1]
			}
			if w>>32 == 2 {
				x := value.FromPair(r.m.ReadSlot(mem.HdrCoreCallX))
				r.incRef(x)
				r.decRef(first)
				first = x
			}
		case coreout.OutCall:
			// The run that read the last answer has ended: what it kept is counted (coreOwed), so the
			// answer and first operand go before this callback, which may be the one ending a sort
			// that a compared key's death changes.
			r.decRef(answer)
			r.decRef(first)
			answer, first = Value{}, Value{}
			n := len(r.cells)
			r.keepStorage(args)
			running = [2]Value{x, y}
			v, err := r.coreCall(coreout.Call(w>>32), x, y, region, words[1], args, &run)
			running = [2]Value{}
			r.cells = r.cells[:n]
			r.decRef(y)
			if err != nil {
				r.decRef(x)
				return Value{}, err
			}
			r.incRef(v)
			state, aux, answer, first = words[0], words[1], v, x
		default:
			return Value{}, raise("SystemError", "%s declined a call it has no other path for", jitcore.GenBuiltins[k-jitcore.NumHand].Name)
		}
	}
}

// keepStorage keeps the storage cells of the containers among a kernel's operands while its callback
// runs (cells): the run after compares the ref of the table it read with the container's, which an
// __eq__ that replaced the table must change, and a collection meanwhile could give the new table the
// freed old one's ref.
func (r *Runtime) keepStorage(args []Value) {
	for _, a := range args {
		switch a.Kind {
		case model.KDict, model.KSet, model.KFrozenSet, model.KList, model.KObj:
			if c := r.heap.ObjInternal(uint32(a.Payload)); c != 0 {
				r.cells = append(r.cells, c)
			}
		}
	}
}

// coreRaise is kernel k's raise id, its arguments' type names the operand region's.
func (r *Runtime) coreRaise(k jitcore.HandKernel, id int, args [coreout.MaxRaiseArgs]uint64, region []value.Value) error {
	rs := jitcore.GenBuiltins[k-jitcore.NumHand].Raises[id]
	return &PyError{Type: rs.Exc, Msg: rs.Format(args, func(verb byte, arg int) string {
		v := region[2+arg]
		if verb == 'r' {
			return r.repr(v)
		}
		return r.typeName(v)
	}, func(kind, payload uint64) string { return r.typeName(Value{Kind: kind, Payload: payload}) })}
}

// coreCall makes callback c on x and y, which the caller counts for the call as CPython counts a
// list's item it compares. The caller counts the answer, and x, while the runs after may read them.
func (r *Runtime) coreCall(c coreout.Call, x, y Value, region []value.Value, aux uint64, args []Value, run *coreRun) (Value, error) {
	switch c {
	case coreout.CallEq:
		eq, err := r.equal(x, y)
		return Bool(eq), err
	case coreout.CallLt:
		lt, err := r.less(x, y)
		return Bool(lt), err
	case coreout.CallHash:
		h, err := r.hash(x)
		return Int(int64(h)), err
	case coreout.CallGt:
		gt, err := r.compare(bytecode.OpPyGt, x, y)
		return Bool(gt), err
	case coreout.CallAbs:
		return r.absOf(x)
	case coreout.CallDivmod:
		return r.divmod(x, y)
	case coreout.CallRound:
		return r.round(x, y)
	case coreout.CallPow:
		return r.powValue(x, y, None)
	case coreout.CallPow3:
		return r.powValue(x, y, region[4])
	case coreout.CallDecode:
		args := make([]Value, len(region)-2)
		for i := range args {
			args[i] = region[2+i]
		}
		return r.decodeBytes(args)
	case coreout.CallPartition:
		return r.bytesPartition(x, y, false)
	case coreout.CallRPartition:
		return r.bytesPartition(x, y, true)
	case coreout.CallArrays:
		return x, r.arrayPieces(x)
	case coreout.CallSumRest:
		xs, err := r.items(region[2])
		if err != nil {
			return Value{}, err
		}
		return r.sumFrom(x, xs, int(y.Payload), math.Float64frombits(aux))
	case coreout.CallCall:
		return r.call(x, []Value{y})
	case coreout.CallIter:
		return r.getIter(x)
	case coreout.CallNext:
		v, ok, err := r.next(x)
		if err != nil || !ok {
			return value.Hole, err
		}
		return v, nil
	case coreout.CallDictGet:
		v, ok, err := r.dictGet(mem.Ref(x.Payload), y)
		if err != nil || !ok {
			return value.Hole, err
		}
		return v, nil
	case coreout.CallDictPop:
		v, ok, err := r.dictTake(mem.Ref(x.Payload), y)
		if err != nil || !ok {
			return value.Hole, err
		}
		return v, nil
	case coreout.CallDictSetdefault:
		return r.dictSetdefault(mem.Ref(x.Payload), y, args[2:])
	case coreout.CallDictInsert, coreout.CallDictInsertLooked:
		v := None
		if len(args) == 3 {
			v = args[2]
		}
		if c == coreout.CallDictInsert {
			return v, r.dictInsertMissed(mem.Ref(x.Payload), y, v, aux)
		}
		return v, r.dictStore(mem.Ref(x.Payload), y, v, r.dictEntries(mem.Ref(x.Payload)), -1, aux)
	case coreout.CallKeyError:
		return Value{}, r.keyError(x)
	case coreout.CallSortBegin:
		return r.sortBegin(run, x, y.Payload == 1)
	case coreout.CallSortEnd:
		return r.sortEnd(run, len(args) == 3 && args[2].Payload != 0)
	case coreout.CallSetResize:
		return None, r.setGrow(mem.Ref(x.Payload), int(y.Payload))
	case coreout.CallMath:
		r.Stats.MathWhole[aux]++
		return mathBodies[coreout.MathFn(aux)](r, args)
	}
	return Value{}, raise("SystemError", "no callback %d", int(c))
}

// coreOwed lets go of what the run left on the owed log (mem.HdrCoreOwed), in order.
func (r *Runtime) coreOwed() {
	w := r.m.ReadUint64(mem.HdrCoreOwed)
	n := int(w >> 32)
	if n == 0 {
		return
	}
	r.m.WriteUint64(mem.HdrCoreOwed, uint64(uint32(w)))
	body := mem.Ref(uint32(w))
	for i := range n {
		r.decRef(value.FromPair(r.m.ReadSlot(body + mem.Ref(16*i))))
	}
}

// coreOwedLog makes the owed log hold n entries at least: a pinned cell the collector finds no
// references in, the one before it left to the collector.
func (r *Runtime) coreOwedLog(n int) error {
	c := max(n, 2*int(r.m.ReadUint64(mem.HdrCoreOwedCap)), 256)
	ref, err := r.m.Alloc(value.TagHandlers, uint32(16*c))
	if err != nil {
		return err
	}
	r.m.Pin(ref)
	if old := r.m.ReadUint64(mem.HdrCoreOwed); old != 0 {
		r.m.Unpin(mem.Ref(uint32(old)) - mem.CellHeaderSize)
	}
	r.m.WriteUint64(mem.HdrCoreOwed, uint64(ref)+mem.CellHeaderSize)
	r.m.WriteUint64(mem.HdrCoreOwedCap, uint64(c))
	return nil
}

// coreTable makes table t.
func (r *Runtime) coreTable(t coreout.Table) error {
	switch t {
	case coreout.TableUnicode:
		return unicodedb.PinTable(r.m)
	case coreout.TableMath:
		return r.m.PinTable(value.TagHandlers, fdlibm.Table(), mem.HdrMathTab)
	}
	return raise("SystemError", "no table %d", int(t))
}

// coerce is v converted by c, as a kernel asks for it.
func (r *Runtime) coerce(c coreout.Coerce, v Value) (Value, error) {
	switch c {
	case coreout.CoerceIndex:
		return r.toIndex(v)
	case coreout.CoerceSliceIndex:
		if !r.indexable(v) {
			return Value{}, raise("TypeError", "slice indices must be integers or have an __index__ method")
		}
		return r.toIndex(v)
	case coreout.CoerceSliceBound:
		return r.coerceSlice(v)
	case coreout.CoerceSeq:
		return r.joinSeq(v)
	case coreout.CoerceBytes:
		return r.coerceBytes(v, r.bytesArg)
	case coreout.CoerceNeedle:
		return r.coerceBytes(v, r.subArg)
	case coreout.CoerceLjust:
		return r.coerceFill(v, "ljust")
	case coreout.CoerceRjust:
		return r.coerceFill(v, "rjust")
	case coreout.CoerceCenter:
		return r.coerceFill(v, "center")
	case coreout.CoerceResize:
		return v, r.resizeCheck(v)
	case coreout.CoerceExtend:
		b, err := r.extendFrom(v)
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(b)
	case coreout.CoerceJoin:
		return r.coerceJoin(v)
	case coreout.CoerceItems:
		xs, err := r.items(v)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple(xs)
	case coreout.CoerceTruth:
		t, err := r.truth(v)
		return Bool(t), err
	case coreout.CoercePrefix:
		return r.coerceAffix(v, "startswith")
	case coreout.CoerceSuffix:
		return r.coerceAffix(v, "endswith")
	}
	return Value{}, raise("SystemError", "no coercion %d", int(c))
}

// arrayPieces makes each bytes of list or tuple c a bytearray of the same bytes, in place.
func (r *Runtime) arrayPieces(c Value) error {
	e := mem.Ref(c.Payload)
	var n int
	if c.Kind == model.KTuple {
		n = r.tupleLen(e)
	} else {
		n = r.listLen(e)
		e = r.listItems(e)
	}
	for i := range n {
		a, err := r.newBytesKind(model.KByteArray, r.bytesOf(r.elemAt(e, i)))
		if err != nil {
			return err
		}
		r.hold(a)
		r.setElem(e, i, a)
	}
	return nil
}
