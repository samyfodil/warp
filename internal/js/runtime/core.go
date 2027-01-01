//go:build amd64 || arm64

package runtime

import (
	"math"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// collectForRoom runs a full collection for a kernel the arena had no room for, as V8 collects and
// retries a failed allocation, when the kernel's builtin is the only host call holding collection
// off. No callback under the builtin collects (its host call holds collection off), so a run it
// resumes holds only what the driver roots (its operands, the callbacks' answers and first operand)
// and numbers in its state and aux words; its barriers are asked of the cell's flags, which the
// collection clears, not of its state. A kernel that keeps a reference in its state, or skips a
// barrier by state, makes this retry unsafe. Without it a large cell failed whenever the garbage
// that could make room had not yet been collected. The collection is forced, as the gc extension's is: nothing
// allocated since the last one, a minor one it may be, would skip it.
func (vm *VM) collectForRoom(operands []value.Value) bool {
	if vm.hostCallDepth != vm.hostLifted+1 || vm.gcHold != 0 {
		return false
	}
	held := vm.holdRoots(operands...)
	vm.forceCollect(gcForcedMajor)
	vm.closeRoots = vm.closeRoots[:held]
	return true
}

// core is a jitcore builtin's host function on an architecture jitcore has machine code for (docs/80):
// it runs kernel k on this and args and answers what the machine code answers. It throws what the
// machine code raises, and runs it again once it has made the room or converted the operand the
// machine code asks for. A converted operand is a root until the call returns: converting the next
// one runs script, which may collect. A builtin whose machine code declines has no path left in Go: that is a
// TypeError naming it.
func (vm *VM) core(k jitcore.HandKernel, this value.Value, args []value.Value) (value.Value, error) {
	g := jitcore.GenBuiltins[k-jitcore.NumHand]
	if w := g.Window; w > 0 && len(args) > w {
		acc, err := vm.core(k, this, args[:w])
		for rest := args[w:]; err == nil && len(rest) > 0; rest = rest[min(w-1, len(rest)):] {
			next := append([]value.Value{acc}, rest[:min(w-1, len(rest))]...)
			acc, err = vm.core(k, this, next)
		}
		return acc, err
	}
	if err := vm.ensureSweepMirror(); err != nil {
		return value.Undefined, err
	}
	pend := vm.takeCorePending(k)
	var buf [10]value.Value
	callee := value.Undefined // a construct's new.target, as an object where a compiled call has the function
	if nt := vm.hostNewTarget; nt.IsFunction() {
		callee = value.NewObject(nt.Ref())
	}
	region := append(buf[:0], this, callee)
	region = append(region, args...)
	held := -1
	defer func() {
		if held >= 0 {
			vm.closeRoots = vm.closeRoots[:held]
		}
	}()
	hold := func(v value.Value) {
		if held < 0 {
			held = len(vm.closeRoots)
		}
		vm.holdRoot(v)
	}
	// The latest answer and the latest first operand of an Array callback are roots, each replacing
	// the one before it: a builtin over a long array makes a callback for each index.
	last, firstRoot := -1, -1
	holdLast := func(v value.Value) {
		if last < 0 {
			hold(v)
			last = len(vm.closeRoots) - 1
			return
		}
		vm.closeRoots[last].v = v
	}
	holdFirst := func(v value.Value) {
		if firstRoot < 0 {
			hold(v)
			firstRoot = len(vm.closeRoots) - 1
			return
		}
		vm.closeRoots[firstRoot].v = v
	}
	var state, aux uint64
	var answer, first value.Value
	var room uintptr
	collect := value.Undefined
	if pend.set {
		state, aux, answer, first = pend.state, pend.aux, pend.answer, pend.first
		holdFirst(first)
		holdLast(answer)
	}
	for {
		vm.mem.WriteUint64(mem.HdrCoreResume, state)
		vm.mem.WriteUint64(mem.HdrCoreResumeAux, aux)
		vm.mem.WriteSlot(mem.HdrCoreCallX, answer.Pair())
		vm.mem.WriteSlot(mem.HdrCoreCallY, first.Pair())
		vm.mem.WriteUint64(mem.HdrCoreOut, uint64(coreout.InGo))
		argc := len(region) - 2
		if argc >= coreout.ArgcSaturated {
			vm.mem.WriteUint64(mem.HdrCoreArgc, uint64(argc))
			argc = coreout.ArgcSaturated
		}
		start := vm.mem.HeapNext()
		declined := jitcore.Call(k, vm.mem.Bytes(), region, argc)
		w := vm.mem.ReadUint64(mem.HdrCoreOut)
		vm.mem.WriteUint64(mem.HdrCoreOut, 0)
		vm.mem.CloseRoom()
		if !declined {
			return value.FromPair(vm.mem.ReadSlot(vm.mem.OutSlot(0))), nil
		}
		// RoomAgain doubles one request to the next, not across a run that got further.
		if coreout.Out(uint32(w)) != coreout.OutRoom {
			room = 0
		}
		switch coreout.Out(uint32(w)) {
		case coreout.OutRaise:
			rs := g.Raises[int(w>>32)]
			var a [coreout.MaxRaiseArgs]uint64
			for i := range a {
				a[i] = vm.mem.ReadUint64(mem.HdrCoreArgs + mem.Ref(8*i))
			}
			// %r prints an operand as V8's messages do (NoSideEffectsToString), %t names its type.
			msg := rs.Format(a, func(verb byte, i int) string {
				if i > 0 {
					i++
				}
				if verb == 'r' {
					return vm.NoSideEffectsToString(region[i])
				}
				return vm.typeName(region[i])
			}, func(kind, payload uint64) string { return vm.typeName(value.Value{Kind: kind, Payload: payload}) })
			return value.Undefined, &ThrownError{Value: mustError(vm, rs.Exc, msg)}
		case coreout.OutRoom:
			var err error
			room, err = vm.mem.RoomAgain(uintptr(vm.mem.ReadUint64(mem.HdrCoreArgs)), start, room)
			if err != nil && vm.collectForRoom(region) {
				err = vm.mem.Room(room)
			}
			if err != nil {
				return value.Undefined, err
			}
		case coreout.OutPoll:
			if err := vm.pollSlow(); err != nil {
				return value.Undefined, err
			}
			if w>>32 != 0 {
				state, aux = vm.mem.ReadUint64(mem.HdrCoreArgs), vm.mem.ReadUint64(mem.HdrCoreArgs+8)
			}
			if w>>32 == 2 {
				first = value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallX))
				holdFirst(first)
			}
		case coreout.OutTable:
			var err error
			switch coreout.Table(w >> 32) {
			case coreout.TableJSCase:
				err = unicodedb.PinJSTable(vm.mem)
			case coreout.TableJSNorm:
				err = unicodedb.PinJSNormTable(vm.mem)
			case coreout.TableMath:
				err = vm.mem.PinTable(value.TagHandlers, fdlibm.Table(), mem.HdrMathTab)
			default:
				err = vm.throwType(g.Name + " asked for an unknown table")
			}
			if err != nil {
				return value.Undefined, err
			}
		case coreout.OutCoerce:
			i := int(w >> 32)
			if i > 0 {
				i++
			}
			v, err := vm.coerce(coreout.Coerce(vm.mem.ReadUint64(mem.HdrCoreArgs)), g.JS[0].Name, region[i])
			if err != nil {
				return value.Undefined, err
			}
			region[i] = v
			hold(v)
		case coreout.OutCallJS:
			if !vm.kernelContTried {
				// Making the function runs script, past the stack top the call is laid out at: the run is
				// made again.
				vm.installKernelCont()
				if vm.kernelContTried {
					continue
				}
			}
			slot := func(i int) value.Value { return value.FromPair(vm.mem.ReadSlot(vm.mem.OutSlot(i))) }
			state, aux, first = slot(coreout.CallJSState).Payload, slot(coreout.CallJSAux).Payload, slot(coreout.CallJSFirst)
			holdFirst(first)
			// The call (this, the function, the arguments), copied off the out slots its frames take.
			call, mark := vm.argTake(2 + int(w>>32))
			for i := range call {
				call[i] = slot(coreout.CallJSThis + i)
			}
			vm.coreCalls++
			v, err := vm.Call(call[1], call[0], call[2:])
			vm.argRelease(mark)
			if err != nil {
				return value.Undefined, err
			}
			holdLast(v)
			answer = v
		case coreout.OutCall:
			x := value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallX))
			y := value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallY))
			vm.coreCalls++
			state, aux = vm.mem.ReadUint64(mem.HdrCoreArgs), vm.mem.ReadUint64(mem.HdrCoreArgs+8)
			if c := coreout.Call(w >> 32); c >= coreout.CallArrayLength && c <= coreout.CallArrayFlatGeneric || c >= coreout.CallTAEach && c <= coreout.CallTAFilterTail {
				holdFirst(x)
			}
			v, err := vm.coreCall(coreout.Call(w>>32), x, y, region, &collect)
			if err != nil {
				return value.Undefined, err
			}
			if c := coreout.Call(w >> 32); c >= coreout.CallArrayLength && c <= coreout.CallArrayFlatGeneric || c >= coreout.CallTAEach && c <= coreout.CallTAFilterTail {
				holdLast(v)
			} else {
				hold(v)
			}
			answer, first = v, x
		default:
			return value.Undefined, vm.throwType(g.Name + " declined a call it has no other path for")
		}
	}
}

// coerce is v converted by c, as a kernel asks for it: method names the String or Array method whose
// receiver is converted.
func (vm *VM) coerce(c coreout.Coerce, method string, v value.Value) (value.Value, error) {
	switch c {
	case coreout.CoerceNumber:
		f, err := vm.toNumberErr(v)
		return value.Number(f), err
	case coreout.CoerceInteger:
		f, err := vm.toNumberErr(v)
		if math.IsNaN(f) || f == 0 {
			f = 0
		}
		return value.Number(math.Trunc(f)), err
	case coreout.CoerceSearchString:
		if err := vm.rejectRegExp(method, v); err != nil {
			return value.Undefined, err
		}
		return vm.coerce(coreout.CoerceString, method, v)
	case coreout.CoerceBigInt:
		return vm.toBigIntElement(v)
	case coreout.CoerceObject:
		if v == value.Undefined || v == value.Null {
			switch method { // the Array builtins V8 has name themselves; the rest say ToObject's message
			case "concat", "every", "filter", "find", "findIndex", "findLast", "findLastIndex", "forEach",
				"indexOf", "map", "reduce", "reduceRight", "some":
				return value.Undefined, vm.throwType("Array.prototype." + method + " called on null or undefined")
			}
		}
		return vm.toObject(v)
	case coreout.CoerceThisStringValue:
		s, ok := vm.thisStringValue(v)
		if !ok {
			return value.Undefined, vm.notGeneric("String.prototype."+method, "String")
		}
		return vm.coerce(coreout.CoerceString, method, s)
	case coreout.CoerceThisNumberValue:
		n, ok := vm.thisNumberValue(v)
		if !ok {
			return value.Undefined, vm.notGeneric("Number.prototype."+method, "Number")
		}
		return value.Number(n), nil
	case coreout.CoerceThisString:
		if v == value.Undefined || v == value.Null {
			switch method { // sic: V8 names these two by their Annex B aliases
			case "trimStart":
				method = "trimLeft"
			case "trimEnd":
				method = "trimRight"
			}
			return value.Undefined, wrapTypeError(vm, "String.prototype."+method+" called on null or undefined")
		}
		fallthrough
	case coreout.CoerceString:
		var s value.Value
		var err error
		if fullStringCoercion(method) {
			s, err = vm.toStringValue(v)
		} else {
			s, err = vm.toStringValueInline(v)
		}
		if err != nil {
			return value.Undefined, err
		}
		if s.IsStringConst() {
			if s, err = vm.AllocString(vm.art.Strings[s.StringConstIndex()]); err != nil {
				return value.Undefined, err
			}
		}
		flat, err := vm.flattenStr(s.Ref())
		if err != nil {
			return value.Undefined, err
		}
		vm.stringAsciiState(flat)
		return value.NewString(flat), nil
	}
	return value.Undefined, vm.throwType("no coercion")
}

// coreCall makes callback c on x and y for a kernel whose operands are region. collect is what a
// CallCollect has collected.
func (vm *VM) coreCall(c coreout.Call, x, y value.Value, region []value.Value, collect *value.Value) (value.Value, error) {
	switch c {
	case coreout.CallReplace, coreout.CallCollect:
		r, err := vm.call3(x, value.Undefined, region[2], y, region[0])
		if err != nil {
			return value.Undefined, err
		}
		if r, err = vm.coerce(coreout.CoerceString, "", r); err != nil || c == coreout.CallReplace {
			return r, err
		}
		return vm.collectString(collect, r)
	case coreout.CallLocaleCompare:
		a, err := vm.toStringErr(x)
		if err != nil {
			return value.Undefined, err
		}
		b, err := vm.toStringErr(y)
		if err != nil {
			return value.Undefined, err
		}
		return vm.localeCompare(a, b, arg(region[2:], 1), arg(region[2:], 2))
	case coreout.CallLocaleUpper, coreout.CallLocaleLower:
		toString := vm.toStringErr
		if c == coreout.CallLocaleLower {
			toString = vm.toStringInline
		}
		s, err := toString(x)
		if err != nil {
			return value.Undefined, err
		}
		return vm.localeCase(s, y, c == coreout.CallLocaleUpper)
	case coreout.CallBigIntText:
		text, err := vm.bigText(vm.bigIntOf(x), int(y.Payload))
		if err != nil {
			return value.Undefined, err
		}
		return vm.AllocString(text)
	case coreout.CallRawObject:
		cooked, err := vm.toObject(x)
		if err != nil {
			return value.Undefined, err
		}
		raw, err := vm.getMember(cooked.Ref(), "raw")
		if err != nil {
			return value.Undefined, err
		}
		return vm.toObject(raw)
	case coreout.CallRawBatch:
		elems := vm.arrayElements(x.Ref())
		if elems == 0 {
			return value.Hole, nil
		}
		n := vm.readU32(elems, value.ElemLengthOff)
		if n == 0 {
			return value.Hole, nil
		}
		flat := !vm.stride8(elems)
		for i := range n {
			s := vm.rawSlot(elems, i)
			if s.IsElemDesc() {
				s = vm.descValue(s.Ref()) // a data property: an accessor on an index is a named entry
			}
			if s.IsMissing() || !s.IsString() && !s.IsStringConst() {
				return value.Hole, nil
			}
			flat = flat && s.IsString() && !arenastr.IsCons(vm.mem, s.Ref())
		}
		if flat {
			return x, nil
		}
		for i := range n {
			seg, err := vm.coerce(coreout.CoerceString, "raw", vm.elemAt(elems, i))
			if err != nil {
				return value.Undefined, err
			}
			if _, err := vm.collectString(collect, seg); err != nil {
				return value.Undefined, err
			}
		}
		return *collect, nil
	case coreout.CallRawLength:
		lv, err := vm.getMember(x.Ref(), "length")
		if err != nil {
			return value.Undefined, err
		}
		n, err := vm.toLengthErr(lv)
		return value.Number(float64(n)), err
	case coreout.CallRawSegment:
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		seg, err := vm.idxGet(x.Ref(), int64(y.Number()))
		if err != nil {
			return value.Undefined, err
		}
		if seg, err = vm.coerce(coreout.CoerceString, "raw", seg); err != nil {
			return value.Undefined, err
		}
		return vm.collectString(collect, seg)
	case coreout.CallAtSymbol:
		var key uint32
		switch coreout.Sym(y.Payload) {
		case coreout.SymSplit:
			key = vm.symSplit
		case coreout.SymReplace:
			key = vm.symReplace
			if _, ok := vm.rePristine(x, 1<<reGuardReplace); ok {
				return hostRegExpReplace(vm, x, []value.Value{region[0], arg(region[2:], 1)})
			}
		case coreout.SymReplaceAll:
			key = vm.symReplace
			if err := vm.requireGlobal(x); err != nil {
				return value.Undefined, err
			}
		default:
			return value.Undefined, vm.throwType("no symbol " + strconv.FormatUint(y.Payload, 10))
		}
		if _, ok := vm.rePristine(x, 1<<reGuardSplit); ok && key == vm.symSplit {
			return hostRegExpSplit(vm, x, []value.Value{region[0], arg(region[2:], 1)})
		}
		m, err := vm.getMethod(x, key)
		if err != nil || m == value.Undefined {
			return value.Hole, err
		}
		return vm.call2(m, x, region[0], arg(region[2:], 1))
	case coreout.CallArrayLength:
		_, n, err := vm.seqLen(region[0])
		return value.Number(float64(n)), err
	case coreout.CallArrayHas:
		has, err := vm.idxHas(region[0].Ref(), int64(y.Payload))
		return value.Bool(has), err
	case coreout.CallArrayGet:
		return vm.idxGet(region[0].Ref(), int64(y.Payload))
	case coreout.CallFromGet:
		return vm.idxGet(region[2].Ref(), int64(y.Payload))
	case coreout.CallStrictEq:
		return value.Bool(vm.strictEquals(x, y)), nil
	case coreout.CallSameValueZero:
		return value.Bool(vm.sameValueZero(x, y)), nil
	case coreout.CallArraySet:
		return value.Undefined, vm.idxSetThrow(region[0].Ref(), int64(y.Payload), x)
	case coreout.CallArrayDelete:
		return value.Undefined, vm.idxDeleteThrow(region[0].Ref(), int64(y.Payload))
	case coreout.CallArraySetLength:
		return value.Undefined, vm.setSeqLengthThrow(region[0].Ref(), int64(y.Payload))
	case coreout.CallBarrier:
		vm.mem.Barrier(mem.Ref(y.Payload))
		return value.Undefined, nil
	case coreout.CallArrayMove:
		return value.Undefined, vm.arrayMove(region[0].Ref(), int64(y.Payload), int64(y.Kind))
	case coreout.CallArraySwap:
		return value.Undefined, vm.arraySwap(region[0].Ref(), int64(y.Payload), int64(y.Kind))
	case coreout.CallArraySpecies:
		vm.armArray()
		return value.Bool(vm.plainArraySpecies(region[0].Ref())), nil
	case coreout.CallArraySliceGeneric:
		return vm.arraySliceGeneric(region[0].Ref(), int64(y.Payload), int64(y.Kind))
	case coreout.CallConcatPlain:
		return value.Bool(vm.concatPlain(region[0].Ref())), nil
	case coreout.CallArraySpeciesNew:
		return vm.arraySpeciesCreate(region[0], int64(y.Payload))
	case coreout.CallConcatItem:
		item := region[0]
		if y.Payload > 0 {
			item = region[y.Payload+1]
		}
		n, err := vm.concatItem(x, item, int64(y.Kind))
		return value.Number(float64(n)), err
	case coreout.CallArraySetLengthOf:
		if y.Kind == 1 {
			return value.Undefined, vm.setSeqLengthThrow(x.Ref(), int64(y.Payload))
		}
		return value.Undefined, vm.setSeqLength(x.Ref(), int64(y.Payload))
	case coreout.CallArrayJoin:
		sep := ","
		if x.Kind == value.KindString {
			sep = strings.Clone(vm.mem.ViewString(mem.Ref(x.Payload)))
		}
		return vm.arrayJoin(region[0].Ref(), int64(y.Payload), sep)
	case coreout.CallArrayOfCreate:
		return vm.arrayCreateFromCtor(region[0], int64(y.Payload), true)
	case coreout.CallArrayCreateData:
		return value.Undefined, vm.idxCreateDataThrow(x.Ref(), int64(y.Payload), region[y.Payload+2])
	case coreout.CallWhole:
		return vm.whole(y.Payload, region[0], region[2:])
	case coreout.CallU8Options:
		return vm.base64OptionsWord(x, y.Payload != 0)
	case coreout.CallUint8ArrayFromBase64:
		return vm.u8FromBase64Word(x, int(y.Number()))
	case coreout.CallTAEach, coreout.CallTAPred, coreout.CallTAFilter, coreout.CallTAReduce, coreout.CallTANumeric, coreout.CallTAFilterTail:
		return vm.coreTACall(c, x, y, region)
	case coreout.CallFlatten:
		_, err := vm.flattenStr(x.Ref())
		return value.Undefined, err
	case coreout.CallArrayFlatGeneric:
		return vm.arrayFlatGeneric(region[0], int64(y.Kind), int64(y.Payload))
	case coreout.CallArrayOf:
		return vm.coreArrayOf(x, y)
	case coreout.CallTableGrow:
		_, err := vm.htGrow(x.Ref(), vm.objInternal(x.Ref()))
		return value.Undefined, err
	}
	return value.Undefined, vm.throwType("no callback " + strconv.FormatUint(uint64(c), 10))
}

// coreArrayOf is CallArrayOf: the array of the y.Payload strings laid end to end from x.Payload. Its
// defer is kept out of coreCall, whose every return would otherwise run deferreturn.
func (vm *VM) coreArrayOf(x, y value.Value) (value.Value, error) {
	vals := make([]value.Value, y.Payload)
	at := mem.Ref(x.Payload)
	for i := range vals {
		vals[i] = value.NewString(uint32(at))
		at += mem.Ref(vm.mem.ReadUint64(at) >> 32)
	}
	defer vm.releaseRoots(vm.holdRoots(vals...))
	return vm.reArrayOf(vals)
}

// collectString appends string r to the chunked array *collect (made when it is not yet), a chunk
// holding collectChunk strings, and answers the array.
func (vm *VM) collectString(collect *value.Value, r value.Value) (value.Value, error) {
	defer vm.releaseRoots(vm.holdRoots(r))
	var err error
	if *collect == value.Undefined {
		if *collect, err = vm.newArrayLen(0); err != nil {
			return value.Undefined, err
		}
	}
	chunks := vm.readU32(vm.arrayElements(collect.Ref()), value.ElemLengthOff)
	var last value.Value
	if chunks > 0 {
		last = vm.elemAt(vm.arrayElements(collect.Ref()), chunks-1)
	}
	if chunks == 0 || vm.readU32(vm.arrayElements(last.Ref()), value.ElemLengthOff) == collectChunk {
		if last, err = vm.newArrayLen(0); err != nil {
			return value.Undefined, err
		}
		if err := vm.listAppendFast(*collect, last); err != nil {
			return value.Undefined, err
		}
	}
	return *collect, vm.listAppendFast(last, r)
}

// collectChunk is the strings in each chunk a CallCollect fills (the kernel's chunk).
const collectChunk = 1 << 20

// whole is the Go builtin a CallWhole names, run over the call.
func (vm *VM) whole(which uint64, this value.Value, args []value.Value) (value.Value, error) {
	if vm.census != nil {
		vm.census["Whole "+strconv.FormatUint(which, 10)]++
	}
	if k := which - coreout.WholeDataViewGet; k < uint64(value.TAKindCount) {
		return vm.dvGet(uint32(k), this, args)
	}
	if k := which - coreout.WholeDataViewSet; k < uint64(value.TAKindCount) {
		return vm.dvSet(uint32(k), this, args)
	}
	if k := which - coreout.WholeTypedArrayNew; k < uint64(value.TAKindCount) {
		return vm.taConstruct(uint32(k), args)
	}
	if k := which - coreout.WholeRegExpFlag; k < uint64(len(regExpFlags)) {
		return vm.regExpFlag(this, k)
	}
	switch which {
	case coreout.WholeTypedArrayOf:
		return hostTAof(vm, this, args)
	case coreout.WholeArrayToReversed:
		return hostArrayToReversed(vm, this, args)
	case coreout.WholeArrayFrom:
		return hostArrayFrom(vm, this, args)
	case coreout.WholeArrayWith:
		return hostArrayWith(vm, this, args)
	case coreout.WholeArrayCopyWithin:
		return hostArrayCopyWithin(vm, this, args)
	case coreout.WholeArrayToSpliced:
		return hostArrayToSpliced(vm, this, args)
	case coreout.WholeArraySplice:
		return hostArraySplice(vm, this, args)
	case coreout.WholeTypedArrayLength:
		return hostTAlength(vm, this, args)
	case coreout.WholeTypedArrayByteLength:
		return hostTAbyteLength(vm, this, args)
	case coreout.WholeTypedArrayByteOffset:
		return hostTAbyteOffset(vm, this, args)
	case coreout.WholeTypedArrayAt:
		return hostTAat(vm, this, args)
	case coreout.WholeTypedArrayIncludes:
		return hostTAincludes(vm, this, args)
	case coreout.WholeTypedArrayIndexOf:
		return hostTAindexOf(vm, this, args)
	case coreout.WholeTypedArrayLastIndexOf:
		return hostTAlastIndexOf(vm, this, args)
	case coreout.WholeTypedArrayFill:
		return hostTAfill(vm, this, args)
	case coreout.WholeTypedArrayReverse:
		return hostTAreverse(vm, this, args)
	case coreout.WholeBigIntAsIntN:
		return hostBigIntAsIntN(vm, this, args)
	case coreout.WholeBigIntAsUintN:
		return hostBigIntAsUintN(vm, this, args)
	case coreout.WholeTypedArraySet:
		return hostTAset(vm, this, args)
	case coreout.WholeTypedArrayCopyWithin:
		return hostTAcopyWithin(vm, this, args)
	case coreout.WholeUint8ArrayToHex:
		return hostU8ToHex(vm, this, args)
	case coreout.WholeUint8ArrayToBase64:
		return hostU8ToBase64(vm, this, args)
	case coreout.WholeAtomicsIsLockFree:
		return hostAtomicsIsLockFree(vm, this, args)
	case coreout.WholeTypedArrayJoin:
		return hostTAjoin(vm, this, args)
	case coreout.WholeTypedArraySlice:
		return hostTAslice(vm, this, args)
	case coreout.WholeTypedArrayToReversed:
		return hostTAtoReversed(vm, this, args)
	case coreout.WholeUint8ArrayFromHex:
		return hostU8FromHex(vm, this, args)
	case coreout.WholeUint8ArrayFromBase64:
		return hostU8FromBase64(vm, this, args)
	case coreout.WholeUint8ArraySetFromHex:
		return hostU8SetFromHex(vm, this, args)
	case coreout.WholeUint8ArraySetFromBase64:
		return hostU8SetFromBase64(vm, this, args)
	case coreout.WholeTypedArrayWith:
		return hostTAwith(vm, this, args)
	case coreout.WholeTypedArraySubarray:
		return hostTAsubarray(vm, this, args)
	case coreout.WholeTypedArrayMap:
		return hostTAmap(vm, this, args)
	case coreout.WholeTypedArrayFilter:
		return hostTAfilter(vm, this, args)
	case coreout.WholeTypedArrayForEach:
		return hostTAforEach(vm, this, args)
	case coreout.WholeTypedArraySome:
		return hostTAsome(vm, this, args)
	case coreout.WholeTypedArrayEvery:
		return hostTAevery(vm, this, args)
	case coreout.WholeTypedArrayFind:
		return hostTAfind(vm, this, args)
	case coreout.WholeTypedArrayFindIndex:
		return hostTAfindIndex(vm, this, args)
	case coreout.WholeTypedArrayFindLast:
		return hostTAfindLast(vm, this, args)
	case coreout.WholeTypedArrayFindLastIndex:
		return hostTAfindLastIndex(vm, this, args)
	case coreout.WholeTypedArrayReduce:
		return hostTAreduce(vm, this, args)
	case coreout.WholeTypedArrayReduceRight:
		return hostTAreduceRight(vm, this, args)
	case coreout.WholeDataViewByteLength:
		return hostDVbyteLength(vm, this, args)
	case coreout.WholeDataViewByteOffset:
		return hostDVbyteOffset(vm, this, args)
	case coreout.WholeDateUTC:
		return hostDateUTC(vm, this, args)
	case coreout.WholeDateSetTime:
		return hostDateSetTime(vm, this, args)
	case coreout.WholeDateSetUTCMilliseconds:
		return vm.dateSetTimeFields("Date.prototype.setUTCMilliseconds", this, args, 3, false)
	case coreout.WholeDateSetUTCSeconds:
		return vm.dateSetTimeFields("Date.prototype.setUTCSeconds", this, args, 2, false)
	case coreout.WholeDateSetUTCMinutes:
		return vm.dateSetTimeFields("Date.prototype.setUTCMinutes", this, args, 1, false)
	case coreout.WholeDateSetUTCHours:
		return vm.dateSetTimeFields("Date.prototype.setUTCHours", this, args, 0, false)
	case coreout.WholeDateSetUTCDate:
		return vm.dateSetDateFields("Date.prototype.setUTCDate", this, args, 2, false)
	case coreout.WholeDateSetUTCMonth:
		return vm.dateSetDateFields("Date.prototype.setUTCMonth", this, args, 1, false)
	case coreout.WholeDateSetUTCFullYear:
		return vm.dateSetDateFields("Date.prototype.setUTCFullYear", this, args, 0, false)
	case coreout.WholeObjectGetOwnPropertyDescriptor:
		return hostGetOwnPropertyDescriptor(vm, this, args)
	case coreout.WholeReflectGetOwnPropertyDescriptor:
		return hostReflectGetOwnPropertyDescriptor(vm, this, args)
	case coreout.WholeObjectIsExtensible:
		return hostObjectIsExtensible(vm, this, args)
	case coreout.WholeReflectIsExtensible:
		return hostReflectIsExtensible(vm, this, args)
	case coreout.WholeObjectIsSealed:
		return hostObjectIsSealed(vm, this, args)
	case coreout.WholeObjectIsFrozen:
		return hostObjectIsFrozen(vm, this, args)
	case coreout.WholeReflectGetPrototypeOf:
		return hostReflectGetPrototypeOf(vm, this, args)
	case coreout.WholeObjectPrototypeValueOf:
		return hostObjValueOf(vm, this, args)
	case coreout.WholeObjectPrototypeIsPrototypeOf:
		return hostIsPrototypeOf(vm, this, args)
	case coreout.WholeObjectPrototypePropertyIsEnumerable:
		return hostPropertyIsEnumerable(vm, this, args)
	case coreout.WholeObjectPrototypeLookupGetter:
		return hostLookupGetter(vm, this, args)
	case coreout.WholeObjectPrototypeLookupSetter:
		return hostLookupSetter(vm, this, args)
	case coreout.WholeReflectHas:
		return hostReflectHas(vm, this, args)
	case coreout.WholeReflectGet:
		return hostReflectGet(vm, this, args)
	case coreout.WholeObjectPrototypeGetProto:
		return hostProtoGet(vm, this, args)
	case coreout.WholeFunctionPrototypeHasInstance:
		return hostFunctionHasInstance(vm, this, args)
	case coreout.WholeObjectPrototypeToString:
		return hostObjToString(vm, this, args)
	case coreout.WholeErrorPrototypeToString:
		return hostErrorToString(vm, this, args)
	case coreout.WholeObjectValues:
		return hostObjectValues(vm, this, args)
	case coreout.WholeObjectEntries:
		return hostObjectEntries(vm, this, args)
	case coreout.WholeObjectPreventExtensions:
		return hostObjectPreventExtensions(vm, this, args)
	case coreout.WholeObjectSeal:
		return hostObjectSeal(vm, this, args)
	case coreout.WholeObjectFreeze:
		return hostObjectFreeze(vm, this, args)
	case coreout.WholeObjectGetOwnPropertyNames:
		return hostGetOwnPropertyNames(vm, this, args)
	case coreout.WholeObjectGetOwnPropertySymbols:
		return hostGetOwnPropertySymbols(vm, this, args)
	case coreout.WholeReflectOwnKeys:
		return hostReflectOwnKeys(vm, this, args)
	case coreout.WholeReflectPreventExtensions:
		return hostReflectPreventExtensions(vm, this, args)
	case coreout.WholeSymbolFor:
		return hostSymbolFor(vm, this, args)
	case coreout.WholeSymbolKeyFor:
		return hostSymbolKeyFor(vm, this, args)
	case coreout.WholeFunctionPrototypeBind:
		return hostFuncBind(vm, this, args)
	case coreout.WholeArrayIteratorNext:
		return arrayIteratorNext(vm, this, args)
	case coreout.WholeArrayValues:
		return hostArrayValues(vm, this, args)
	case coreout.WholeArrayKeys:
		return hostArrayKeys(vm, this, args)
	case coreout.WholeArrayEntries:
		return hostArrayEntries(vm, this, args)
	case coreout.WholeTypedArrayValues:
		return hostTAValues(vm, this, args)
	case coreout.WholeTypedArrayKeys:
		return hostTAKeys(vm, this, args)
	case coreout.WholeTypedArrayEntries:
		return hostTAEntries(vm, this, args)
	case coreout.WholeMapIteratorNext:
		return mapIteratorNext(vm, this, args)
	case coreout.WholeSetIteratorNext:
		return setIteratorNext(vm, this, args)
	case coreout.WholeStringIterator:
		return hostStringValues(vm, this, args)
	case coreout.WholeStringIteratorNext:
		return stringIteratorNext(vm, this, args)
	case coreout.WholeSharedArrayBufferMaxByteLength:
		return hostSABmaxByteLength(vm, this, args)
	case coreout.WholeObjectAssign:
		return hostObjectAssign(vm, this, args)
	case coreout.WholeTypedArraySort:
		return hostTAsort(vm, this, args)
	case coreout.WholeTypedArrayToSorted:
		return hostTAtoSorted(vm, this, args)
	case coreout.WholeObjectDefineProperty:
		return hostObjectDefineProperty(vm, this, args)
	case coreout.WholeReflectDefineProperty:
		return hostReflectDefineProperty(vm, this, args)
	case coreout.WholeObjectPrototypeDefineGetter:
		return hostDefineGetter(vm, this, args)
	case coreout.WholeObjectPrototypeDefineSetter:
		return hostDefineSetter(vm, this, args)
	case coreout.WholeObjectCreate:
		return hostObjectCreate(vm, this, args)
	case coreout.WholeObjectDefineProperties:
		return hostObjectDefineProperties(vm, this, args)
	case coreout.WholeObjectGetOwnPropertyDescriptors:
		return hostObjectGetOwnPropertyDescriptors(vm, this, args)
	case coreout.WholeArrayBufferResize:
		return hostArrayBufferResize(vm, this, args)
	case coreout.WholeArrayBufferTransfer:
		return hostArrayBufferTransfer(vm, this, args)
	case coreout.WholeArrayBufferTransferToFixedLength:
		return hostArrayBufferTransferToFixedLength(vm, this, args)
	case coreout.WholeArrayBufferTransferToImmutable:
		return hostArrayBufferTransferToImmutable(vm, this, args)
	case coreout.WholeArrayBufferSlice:
		return hostArrayBufferSlice(vm, this, args)
	case coreout.WholeArrayBufferSliceToImmutable:
		return hostArrayBufferSliceToImmutable(vm, this, args)
	case coreout.WholeRegExpSource:
		return hostRegExpSource(vm, this, args)
	case coreout.WholeRegExpTest:
		return hostRegExpTest(vm, this, args)
	case coreout.WholeAtomics:
		return hostAtomicsLoad(vm, this, args)
	case coreout.WholeAtomics + 1:
		return hostAtomicsStore(vm, this, args)
	case coreout.WholeAtomics + 2:
		return vm.atomicsRMW(aoAdd, args)
	case coreout.WholeAtomics + 3:
		return vm.atomicsRMW(aoSub, args)
	case coreout.WholeAtomics + 4:
		return vm.atomicsRMW(aoAnd, args)
	case coreout.WholeAtomics + 5:
		return vm.atomicsRMW(aoOr, args)
	case coreout.WholeAtomics + 6:
		return vm.atomicsRMW(aoXor, args)
	case coreout.WholeAtomics + 7:
		return vm.atomicsRMW(aoExchange, args)
	case coreout.WholeAtomics + 8:
		return hostAtomicsCompareExchange(vm, this, args)
	}
	return value.Undefined, vm.throwType("no array builtin " + strconv.FormatUint(which, 10))
}

// corePending is where a builtin call goes on in Go when the run machine code made again past one
// of its kernel's CallJS declined (mem.HdrCorePending, docs/94): that run's state, aux, answer and
// first operand, which the Go entry runs the kernel with, as the next run of its loop.
type corePending struct {
	set           bool
	state, aux    uint64
	answer, first value.Value
}

// takeCorePending takes the pending run of kernel k, if any: the header words the run machine code
// made read, as it found them.
func (vm *VM) takeCorePending(k jitcore.HandKernel) corePending {
	if vm.mem.ReadUint32(mem.HdrCorePending) != uint32(k)+1 {
		return corePending{}
	}
	vm.mem.WriteUint32(mem.HdrCorePending, 0)
	return corePending{set: true, state: vm.mem.ReadUint64(mem.HdrCoreResume), aux: vm.mem.ReadUint64(mem.HdrCoreResumeAux),
		answer: value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallX)), first: value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallY))}
}
