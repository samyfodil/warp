package runtime

// Atomics namespace. Atomics operate on shared AND non-shared integer typed arrays
// (Int8/Uint8/Int16/Uint16/Int32/Uint32/BigInt64/BigUint64 — NOT Uint8Clamped or the float kinds);
// wait/notify additionally restrict to Int32Array/BigInt64Array, and wait requires a SharedArrayBuffer.
//
// ON A SHARED BUFFER EVERY ACCESS BELOW IS A REAL HARDWARE ATOMIC. The bytes live off-arena
// (sabstore.go) precisely so a second agent — another VM on another goroutine — can hold them, so a
// plain read-modify-write here is a Go data race: not merely a lost update but undefined behaviour,
// and the race detector says so. Non-shared buffers keep the plain path: no other agent can reach
// them, nothing can observe a torn access, and a lock prefix would slow the common case for nothing.

import (
	"math"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/value"
)

type atomicOp int

const (
	aoAdd atomicOp = iota
	aoSub
	aoAnd
	aoOr
	aoXor
	aoExchange
)

var atomicOpNames = [...]string{aoAdd: "Atomics.add", aoSub: "Atomics.sub", aoAnd: "Atomics.and", aoOr: "Atomics.or",
	aoXor: "Atomics.xor", aoExchange: "Atomics.exchange"}

// toIntegerOrInfinity implements ToIntegerOrInfinity on an already-ToNumber'd value: NaN→0, ±∞ kept,
// else truncate toward zero. (Atomics value coercion is ToIntegerOrInfinity, unlike a typed-array store.)
func toIntegerOrInfinity(f float64) float64 {
	switch {
	case math.IsNaN(f):
		return 0
	case math.IsInf(f, 0):
		return f
	default:
		t := math.Trunc(f)
		if t == 0 { // ToIntegerOrInfinity normalizes -0 to +0 (e.g. Atomics.store(ta,i,-0) returns +0)
			return 0
		}
		return t
	}
}

// atomicIntegerKind reports whether kind is a valid (unclamped-integer or bigint) Atomics element type.
func atomicIntegerKind(kind uint32) bool {
	switch kind {
	case value.TAInt8, value.TAUint8, value.TAInt16, value.TAUint16, value.TAInt32, value.TAUint32,
		value.TABigInt64, value.TABigUint64:
		return true
	}
	return false
}

// validateAtomicTA brand-checks v as an integer typed array that is not detached/out of bounds.
// waitable restricts it to Int32Array / BigInt64Array (Atomics.wait/notify). write is ValidateTypedArray's
// accessMode: ~write~ additionally refuses an immutable backing buffer, and does so BEFORE the index and
// value coercions so no user valueOf runs on a doomed call.
func (vm *VM) validateAtomicTA(v value.Value, method string, waitable, write bool) (taCell, kind uint32, err error) {
	notInteger := func() error {
		if waitable {
			return vm.throwType(vm.NoSideEffectsToString(v) + " is not an int32 or BigInt64 typed array.")
		}
		return vm.throwType(vm.NoSideEffectsToString(v) + " is not an integer typed array.")
	}
	if !v.IsObjectLike() || vm.typedArrayParts(v.Ref()) == 0 {
		return 0, 0, notInteger()
	}
	taCell = vm.typedArrayParts(v.Ref())
	if vm.taOutOfBounds(taCell) {
		return 0, 0, vm.detachedOperation(method)
	}
	if write && vm.taImmutable(taCell) {
		return 0, 0, vm.throwType("Atomics operation on a TypedArray backed by an immutable ArrayBuffer")
	}
	kind = vm.readU32(taCell, value.TAKindOff)
	if waitable && kind != value.TAInt32 && kind != value.TABigInt64 || !waitable && !atomicIntegerKind(kind) {
		return 0, 0, notInteger()
	}
	return taCell, kind, nil
}

// atomicIndex implements ValidateAtomicAccess: ToIndex(indexArg), range-checked against the length
// captured BEFORE the conversion (ToIndex may run user code that resizes the buffer).
func (vm *VM) atomicIndex(ta uint32, indexArg value.Value) (uint32, error) {
	length := vm.taLength(ta)
	n, err := vm.toIndexOr(indexArg, vm.rangeFail("Invalid atomic access index"))
	if err != nil {
		return 0, err
	}
	if n >= int64(length) {
		return 0, vm.throwRange("Invalid atomic access index")
	}
	return uint32(n), nil
}

// revalidateAtomic re-checks bounds after a value conversion that may have detached/resized the buffer.
func (vm *VM) revalidateAtomic(ta, idx uint32, method string) error {
	if vm.taOutOfBounds(ta) {
		return vm.detachedOperation(method)
	}
	if idx >= vm.taLength(ta) {
		return vm.throwRange("Invalid atomic access index")
	}
	return nil
}

// atomicRef addresses ONE element for an atomic access. A 4- or 8-byte element maps straight onto
// atomic.*Uint32/Uint64: a typed array's byteOffset is a multiple of its element size and the store's
// base is 8-aligned (a []uint64), so such an element is naturally aligned and IS the machine word. A
// 1- or 2-byte element is a FIELD inside a word — Int8Array/Uint8Array/Int16Array/Uint16Array views may
// start at any byte offset the element size allows — so its read-modify-write is a CAS loop on the
// containing 4-byte word with the field shifted and masked in place. Little-endian: the field at byte
// offset o occupies bits [(o&3)*8, (o&3)*8 + width*8).
//
// The two arms are exclusive: store != nil is the shared (atomic) arm, plain != nil the non-shared one.
type atomicRef struct {
	store *sabStore // non-nil ⇒ SHARED: atomic word access at byte offset off
	plain []byte    // non-nil ⇒ NON-SHARED: the element's own inline bytes, accessed plainly
	off   uint32
	width uint32
}

// atomicRefAt resolves element idx of taCell. Like taElemBytes it is derived fresh from the buffer
// each call and must never be cached across an Alloc or a user-code call. Caller guarantees the
// element is in bounds and the buffer is not detached.
func (vm *VM) atomicRefAt(taCell, idx, width uint32) atomicRef {
	ab := vm.objInternal(vm.readU32(taCell, value.TABufferOff))
	if vm.readU32(ab, value.ABFlagsOff)&value.ABShared != 0 {
		return atomicRef{
			store: vm.sabStoreOf(ab),
			off:   vm.readU32(taCell, value.TAOffsetOff) + idx*width,
			width: width,
		}
	}
	return atomicRef{plain: vm.taElemBytes(taCell, idx, width), width: width}
}

func fieldMask(width uint32) uint64 {
	if width >= 8 {
		return ^uint64(0)
	}
	return 1<<(width*8) - 1
}

// load reads the element's raw bits — a sequentially consistent load on the shared arm.
func (r atomicRef) load() uint64 {
	switch {
	case r.store == nil:
		return readBits(r.plain, r.width, true)
	case r.width == 8:
		return atomic.LoadUint64(r.store.u64Ptr(r.off))
	case r.width == 4:
		return uint64(atomic.LoadUint32(r.store.u32Ptr(r.off)))
	default:
		shift := (r.off & 3) * 8
		return uint64(atomic.LoadUint32(r.store.u32Ptr(r.off&^3))>>shift) & fieldMask(r.width)
	}
}

// update replaces the element with f(old) as ONE indivisible read-modify-write and returns the old
// bits. On the shared arm f may run more than once (a CAS retry loses to another agent and the whole
// modify is redone against the new value), so it must be a pure function of old and must not allocate.
func (r atomicRef) update(f func(old uint64) uint64) uint64 {
	switch {
	case r.store == nil:
		old := readBits(r.plain, r.width, true)
		writeBits(r.plain, r.width, true, f(old))
		return old
	case r.width == 8:
		p := r.store.u64Ptr(r.off)
		for {
			old := atomic.LoadUint64(p)
			if atomic.CompareAndSwapUint64(p, old, f(old)) {
				return old
			}
		}
	case r.width == 4:
		p := r.store.u32Ptr(r.off)
		for {
			old := atomic.LoadUint32(p)
			if atomic.CompareAndSwapUint32(p, old, uint32(f(uint64(old)))) {
				return uint64(old)
			}
		}
	default:
		p := r.store.u32Ptr(r.off &^ 3)
		shift := (r.off & 3) * 8
		mask := uint32(fieldMask(r.width)) << shift
		for {
			word := atomic.LoadUint32(p)
			old := uint64(word>>shift) & fieldMask(r.width)
			next := word&^mask | uint32(f(old))<<shift&mask
			if atomic.CompareAndSwapUint32(p, word, next) {
				return old
			}
		}
	}
}

// storeBits writes the element — a sequentially consistent store on the shared arm. A 1- or 2-byte
// element goes through the CAS loop rather than a plain byte write: the neighbouring bytes of its word
// belong to other elements another agent may be updating, and only the CAS leaves them alone.
func (r atomicRef) storeBits(bits uint64) {
	switch {
	case r.store == nil:
		writeBits(r.plain, r.width, true, bits)
	case r.width == 8:
		atomic.StoreUint64(r.store.u64Ptr(r.off), bits)
	case r.width == 4:
		atomic.StoreUint32(r.store.u32Ptr(r.off), uint32(bits))
	default:
		r.update(func(uint64) uint64 { return bits })
	}
}

// compareExchange writes replace only if the element still holds expect, returning the value found.
// Expressed as an update so every width shares the one CAS loop: when old ≠ expect the swap is
// old → old, which no agent can observe (it stores the identical bits) but keeps the compare and the
// exchange indivisible.
func (r atomicRef) compareExchange(expect, replace uint64) uint64 {
	return r.update(func(old uint64) uint64 {
		if old == expect {
			return replace
		}
		return old
	})
}

// atomicRMWInt performs a read-modify-write on a non-BigInt integer element, returning the old value.
// add/sub/exchange follow Number arithmetic then NumericToRawBytes (taEncode); the bitwise ops follow
// Number::bitwise* (ToInt32 both operands, op, the int32 result re-wrapped to the element type).
func (vm *VM) atomicRMWInt(ta, idx, kind uint32, op atomicOp, vFloat float64) value.Value {
	var oldFloat float64
	if op == aoAdd || op == aoSub { // the operand is the element its bytes would hold (NumericToRawBytes)
		y, _ := vm.decodeElem(kind, taEncode(kind, vFloat))
		vFloat = y.Number()
	}
	// decodeElem never allocates for a non-BigInt kind, so the whole modify is retry-safe.
	vm.atomicRefAt(ta, idx, taCodecs[kind].width).update(func(oldBits uint64) uint64 {
		oldV, _ := vm.decodeElem(kind, oldBits)
		oldFloat = oldV.Number()
		var newFloat float64
		switch op {
		case aoAdd:
			newFloat = oldFloat + vFloat
		case aoSub:
			newFloat = oldFloat - vFloat
		case aoExchange:
			newFloat = vFloat
		default: // aoAnd / aoOr / aoXor
			a, c := int32(toUintN(oldFloat, 32)), int32(toUintN(vFloat, 32))
			switch op {
			case aoAnd:
				newFloat = float64(a & c)
			case aoOr:
				newFloat = float64(a | c)
			case aoXor:
				newFloat = float64(a ^ c)
			}
		}
		return taEncode(kind, newFloat)
	})
	return value.Number(oldFloat)
}

// atomicRMWBig performs a read-modify-write on a BigInt64/BigUint64 element (uint64 modular arithmetic
// on the low 64 bits — two's-complement add/sub and bitwise are bit-identical), returning the old value.
func (vm *VM) atomicRMWBig(ta, idx, kind uint32, op atomicOp, vBits uint64) (value.Value, error) {
	// Pure bit math inside the loop; the BigInt cell for the result is allocated after it wins.
	oldBits := vm.atomicRefAt(ta, idx, 8).update(func(old uint64) uint64 {
		switch op {
		case aoAdd:
			return old + vBits
		case aoSub:
			return old - vBits
		case aoAnd:
			return old & vBits
		case aoOr:
			return old | vBits
		case aoXor:
			return old ^ vBits
		default: // aoExchange
			return vBits
		}
	})
	return vm.decodeElem(kind, oldBits)
}

func hostAtomicsAdd(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoAdd, args)
}

func hostAtomicsSub(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoSub, args)
}

func hostAtomicsAnd(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoAnd, args)
}

func hostAtomicsOr(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoOr, args)
}

func hostAtomicsXor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoXor, args)
}

func hostAtomicsExchange(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.atomicsRMW(aoExchange, args)
}

// atomicsRMW is a read-modify-write operation (add/sub/and/or/xor/exchange) over args.
func (vm *VM) atomicsRMW(op atomicOp, args []value.Value) (value.Value, error) {
	method := atomicOpNames[op]
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), method, false, true)
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	if taCodecs[kind].bigint {
		bv, err := vm.toBigIntElement(arg(args, 2))
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.revalidateAtomic(ta, idx, method); err != nil {
			return value.Undefined, err
		}
		return vm.atomicRMWBig(ta, idx, kind, op, bigIntLow64(vm.bigIntOf(bv)))
	}
	f, err := vm.toNumberErr(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.revalidateAtomic(ta, idx, method); err != nil {
		return value.Undefined, err
	}
	return vm.atomicRMWInt(ta, idx, kind, op, toIntegerOrInfinity(f)), nil
}

// hostAtomicsLoad reads the element with seq-cst ordering (typedArrayGet's plain read would be a race
// against another agent's Atomics.store on a shared buffer).
func hostAtomicsLoad(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), "Atomics.load", false, false)
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	return vm.decodeElem(kind, vm.atomicRefAt(ta, idx, taCodecs[kind].width).load())
}

// hostAtomicsStore stores value at index and returns the CONVERTED value (the integer/bigint, not the
// wrapped read-back): Atomics.store(new Int8Array(1), 0, 256) stores 0 but returns 256.
func hostAtomicsStore(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	const method = "Atomics.store"
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), method, false, true)
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	if taCodecs[kind].bigint {
		bv, err := vm.toBigIntElement(arg(args, 2))
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.revalidateAtomic(ta, idx, method); err != nil {
			return value.Undefined, err
		}
		vm.atomicRefAt(ta, idx, 8).storeBits(bigIntLow64(vm.bigIntOf(bv)))
		return bv, nil
	}
	f, err := vm.toNumberErr(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	iof := toIntegerOrInfinity(f)
	if err := vm.revalidateAtomic(ta, idx, method); err != nil {
		return value.Undefined, err
	}
	vm.atomicRefAt(ta, idx, taCodecs[kind].width).storeBits(taEncode(kind, iof))
	return value.Number(iof), nil
}

func hostAtomicsCompareExchange(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	const method = "Atomics.compareExchange"
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), method, false, true)
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	width := taCodecs[kind].width
	if taCodecs[kind].bigint {
		ev, err := vm.toBigIntElement(arg(args, 2))
		if err != nil {
			return value.Undefined, err
		}
		rv, err := vm.toBigIntElement(arg(args, 3))
		if err != nil {
			return value.Undefined, err
		}
		if err := vm.revalidateAtomic(ta, idx, method); err != nil {
			return value.Undefined, err
		}
		oldBits := vm.atomicRefAt(ta, idx, 8).compareExchange(bigIntLow64(vm.bigIntOf(ev)), bigIntLow64(vm.bigIntOf(rv)))
		return vm.decodeElem(kind, oldBits)
	}
	ef, err := vm.toNumberErr(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	rf, err := vm.toNumberErr(arg(args, 3))
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.revalidateAtomic(ta, idx, method); err != nil {
		return value.Undefined, err
	}
	oldBits := vm.atomicRefAt(ta, idx, width).compareExchange(
		taEncode(kind, toIntegerOrInfinity(ef)), taEncode(kind, toIntegerOrInfinity(rf)))
	return vm.decodeElem(kind, oldBits)
}

// hostAtomicsIsLockFree reports whether an N-byte atomic access is lock-free: true for 1/2/4/8.
func hostAtomicsIsLockFree(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	f, err := vm.toNumberErr(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	switch toIntegerOrInfinity(f) {
	case 1, 2, 4, 8:
		return value.True, nil
	}
	return value.False, nil
}

// waitOutcome builds DoWait's return value for an outcome that is known immediately: the bare string
// for a sync wait, the { async: false, value: <string> } record for an async one.
func (vm *VM) waitOutcome(async bool, outcome string) (value.Value, error) {
	s, err := vm.AllocString(outcome)
	if err != nil {
		return value.Undefined, err
	}
	if !async {
		return s, nil
	}
	return vm.atomicsWaitResult(false, s)
}

// doWait implements DoWait(mode, typedArray, index, value, timeout) — the shared body of Atomics.wait
// (mode sync) and Atomics.waitAsync (mode async). Both need a shared Int32Array/BigInt64Array; they
// differ only in whether the agent suspends or a promise is handed back.
func (vm *VM) doWait(args []value.Value, async bool) (value.Value, error) {
	name := "Atomics.wait"
	if async {
		name = "Atomics.waitAsync"
	}
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), name, true, false)
	if err != nil {
		return value.Undefined, err
	}
	ab, _ := vm.taBufferCell(ta)
	if vm.readU32(ab, value.ABFlagsOff)&value.ABShared == 0 {
		return value.Undefined, vm.throwType(name + " requires a SharedArrayBuffer")
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// The expected value and the timeout are converted (either may run user code) BEFORE the element is
	// read — a valueOf that stores into the array must be seen by the comparison, not raced with it.
	var expected uint64
	if kind == value.TABigInt64 {
		ev, err := vm.toBigIntElement(arg(args, 2))
		if err != nil {
			return value.Undefined, err
		}
		expected = bigIntLow64(vm.bigIntOf(ev))
	} else {
		ef, err := vm.toNumberErr(arg(args, 2))
		if err != nil {
			return value.Undefined, err
		}
		expected = uint64(uint32(value.ToInt32(ef)))
	}
	tf, err := vm.toNumberErr(arg(args, 3))
	if err != nil {
		return value.Undefined, err
	}
	t := tf // NaN (which is what an omitted timeout converts to) means +∞; anything below 0 means 0
	switch {
	case math.IsNaN(tf):
		t = math.Inf(1)
	case tf < 0:
		t = 0
	}
	// A sync wait needs an agent that can be suspended, and the spec checks that BEFORE it looks at the
	// element or the timeout: on a [[CanBlock]]:false agent even Atomics.wait(ta, 0, 0, 0) — a wait that
	// would have returned "timed-out" without suspending anything — is a TypeError.
	if !async && vm.cannotBlock {
		return value.Undefined, vm.throwType(name + " cannot suspend this agent")
	}
	store := vm.sabStoreOf(ab)
	width := taCodecs[kind].width
	key := waiterKey{handle: store.handle, byteOff: vm.readU32(ta, value.TAOffsetOff) + idx*width}

	// The promise (and so the whole result object) exists before the critical section, per spec order.
	// On the not-equal / immediate-timeout paths it is simply dropped, as it is there.
	var prom value.Value
	var promCell uint32
	if async {
		if prom, promCell, err = vm.newPromise(); err != nil {
			return value.Undefined, err
		}
	}

	// ── the critical section ──
	// Reading the element and joining the WaiterList must be indivisible with respect to a notify: a
	// notify that landed between them would find an empty list, and this agent would then sleep on a
	// value that has already changed and a wake-up that has already happened.
	ref := vm.atomicRefAt(ta, idx, width)
	waiterTab.mu.Lock()
	if ref.load() != expected {
		waiterTab.mu.Unlock()
		return vm.waitOutcome(async, "not-equal")
	}
	// A zero timeout is special-cased for async ONLY, to avoid a promise job that can only ever resolve
	// to "timed-out". A sync wait with t = 0 still joins the list and still runs the suspend, which is
	// what makes it observable to a notify that is already in flight.
	if async && t == 0 {
		waiterTab.mu.Unlock()
		return vm.waitOutcome(async, "timed-out")
	}
	w := &waiterRecord{key: key, owner: vm, result: "ok", async: async}
	if async {
		w.promCell = promCell
		w.wake = vm.asyncWakeChan()
		w.setTimeoutTime(t)
		if d, finite := waitDuration(t); finite && vm.taskRunner != nil {
			vm.taskRunner(func() error { return vm.timeOut(w) }, d)
		}
	} else {
		w.wake = make(chan struct{}, 1)
	}
	waiterAdd(w)
	waiterTab.mu.Unlock()

	if !async {
		if err := vm.waiterSuspend(w, t); err != nil {
			return value.Undefined, err
		}
		return vm.AllocString(w.result)
	}
	// Outstanding until it is notified or times out. This list is what keeps the promise cell rooted
	// (markRoots) and what stops Run from returning while a wait is still live.
	vm.asyncWaits = append(vm.asyncWaits, w)
	return vm.atomicsWaitResult(true, prom)
}

// hostAtomicsWait implements Atomics.wait: it suspends this agent on the buffer's WaiterList until
// another agent notifies that address, the timeout expires, or the VM's deadline passes.
func hostAtomicsWait(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.doWait(args, false)
}

// atomicsWaitResult builds the { async, value } record Atomics.waitAsync returns.
func (vm *VM) atomicsWaitResult(async bool, val value.Value) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.SetProperty(obj, "async", value.Bool(async)); err != nil {
		return value.Undefined, err
	}
	if err := vm.SetProperty(obj, "value", val); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// hostAtomicsWaitAsync implements Atomics.waitAsync: like wait, but the agent never suspends. The
// immediate outcomes come back as { async:false, value:"not-equal"|"timed-out" }; a real wait yields
// { async:true, value:<promise> } and the promise resolves to "ok" or "timed-out" later, from the
// event loop (drainAfterMain) or — for a notify by this same agent — inside that notify.
func hostAtomicsWaitAsync(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	return vm.doWait(args, true)
}

// hostAtomicsNotify implements Atomics.notify(typedArray, index, count): it wakes the first `count`
// agents waiting on that address, in the order they began waiting, and returns how many it woke. count
// defaults to +∞ (wake them all) and is clamped at 0, so a negative or NaN count wakes nobody. A
// non-shared buffer has no waiter list at all and returns 0 without throwing.
func hostAtomicsNotify(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ta, kind, err := vm.validateAtomicTA(arg(args, 0), "Atomics.notify", true, false)
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.atomicIndex(ta, arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	count := math.Inf(1)
	if a := arg(args, 2); a != value.Undefined {
		f, err := vm.toNumberErr(a)
		if err != nil {
			return value.Undefined, err
		}
		count = math.Max(toIntegerOrInfinity(f), 0)
	}
	ab, _ := vm.taBufferCell(ta)
	if vm.readU32(ab, value.ABFlagsOff)&value.ABShared == 0 {
		return value.Number(0), nil
	}
	key := waiterKey{
		handle:  vm.sabStoreOf(ab).handle,
		byteOff: vm.readU32(ta, value.TAOffsetOff) + idx*taCodecs[kind].width,
	}
	woken := waiterNotify(key, count)
	// NotifyWaiter step 2: a waitAsync belonging to THIS agent resolves right here, synchronously
	// inside the notify — that is what makes waitAsync-then-notify in one agent settle in the same
	// turn. Another agent's record is left marked for its own event loop to pick up (step 3); this
	// agent may not touch another VM's arena, and a promise cell lives in exactly one arena.
	// With a foreground task runner every agent's record, this one's too, is settled by a task posted
	// to its owner's runner, as V8's FutexEmulation resolves async waiters.
	for _, w := range woken {
		switch {
		case !w.async:
		case w.owner.taskRunner != nil:
			w.owner.postSettle()
		case w.owner == vm:
			if err := vm.settleAsyncWait(w); err != nil {
				return value.Undefined, err
			}
		}
	}
	return value.Number(float64(len(woken))), nil
}

// hostAtomicsPause implements Atomics.pause(N?): a no-op micro-architectural hint. The optional argument
// must be undefined or a non-negative integral Number (no coercion — a non-integer throws).
func hostAtomicsPause(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if a := arg(args, 0); a != value.Undefined {
		n := a.Number()
		// Must be an integral Number: Infinity is NOT integral (Trunc(Inf)==Inf slips the equality check),
		// so guard non-finite explicitly. No coercion — a non-Number or non-integer throws TypeError.
		if !a.IsNumber() || math.IsNaN(n) || math.IsInf(n, 0) || n != math.Trunc(n) {
			return value.Undefined, vm.throwType("Atomics.pause argument must be undefined or an integer")
		}
	}
	return value.Undefined, nil
}

// installAtomics builds the Atomics namespace object and binds it as the global `Atomics`.
func (vm *VM) installAtomics() error {
	obj, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(obj, map[string]HostFunc{
		"load": atomicsLoadFn, "store": atomicsStoreFn,
		"add": atomicsAddFn, "sub": atomicsSubFn,
		"and": atomicsAndFn, "or": atomicsOrFn, "xor": atomicsXorFn,
		"exchange": atomicsExchangeFn, "compareExchange": atomicsCompareExchangeFn,
		"isLockFree": atomicsIsLockFreeFn, "wait": hostAtomicsWait, "notify": hostAtomicsNotify,
		"waitAsync": hostAtomicsWaitAsync, "pause": atomicsPauseFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(obj.Ref(), map[string]int{
		"load": 2, "store": 3, "add": 3, "sub": 3, "and": 3, "or": 3, "xor": 3,
		"exchange": 3, "compareExchange": 4, "isLockFree": 1, "wait": 4, "notify": 3,
		"waitAsync": 4, "pause": 0,
	}); err != nil {
		return err
	}
	if vm.symToStringTag != 0 {
		tag, err := vm.AllocString("Atomics")
		if err != nil {
			return err
		}
		if err := vm.appendProp(obj.Ref(), vm.symToStringTag, tag, value.PropConfigurable); err != nil {
			return err
		}
	}
	return vm.DefineGlobal("Atomics", obj)
}
