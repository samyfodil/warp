package runtime

// Embedding entry points for the public facade (github.com/samyfodil/warp/engine). Each one is a thin exported name for a
// mechanism the VM already runs internally; none adds behavior of its own.

import (
	"strings"
	"time"
	"unsafe"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// RunJobs drains the job queue the way Run does after a program's <main> returns (drainAfterMain):
// every queued promise reaction runs, including the ones those enqueue, and an outstanding
// Atomics.waitAsync is settled or waited on before it returns. A host event loop calls it after each
// macrotask it runs from Go (a timer callback, a Call from outside any host function), since only
// Run and module evaluation drain on their own. A returned error is an engine fault; a JS throw
// inside a reaction rejects that reaction's promise, as it does everywhere else.
func (vm *VM) RunJobs() error {
	if vm.Idle() {
		return nil
	}
	_, err := vm.drainAfterMain(value.Undefined, nil)
	return err
}

// SetForegroundTaskRunner installs post (nil: none), the embedder's foreground task runner, as V8's
// Platform::GetForegroundTaskRunner is the isolate's: post runs task on this VM's goroutine, at a
// point no call into JS is running, delay after it is posted (0: as soon as it can). An outstanding
// Atomics.waitAsync is then settled as V8 settles one: by a task posted when an agent notifies it,
// or by its timeout's delayed task, and no drain waits for one. post is called from any goroutine.
// Install it before the first wait.
func (vm *VM) SetForegroundTaskRunner(post func(task func() error, delay time.Duration)) {
	vm.taskRunner = post
}

// SetClassCallHook installs fn (nil: none), asked for the error a class constructor called without
// new throws, in the class's realm; a nil error leaves the TypeError the spec gives.
func (vm *VM) SetClassCallHook(fn func(class value.Value) error) { vm.classCallHook = fn }

// SetPromiseHooks installs the embedder's promise hooks (V8's Context::SetPromiseHooks); a
// non-function leaves that hook off.
func (vm *VM) SetPromiseHooks(init, before, after, resolve value.Value) {
	vm.promiseHooks = [4]value.Value{init, before, after, resolve}
	vm.updatePromiseHooks()
}

// PromiseHookType is V8's PromiseHookType: the event a promise hook is called for.
type PromiseHookType int

const (
	PromiseHookInit    PromiseHookType = iota // a promise is made
	PromiseHookResolve                        // it is resolved or rejected
	PromiseHookBefore                         // a reaction job of it is about to run
	PromiseHookAfter                          // the job has run
)

// SetPromiseHook installs hook (nil: none) as the isolate's promise hook (V8's
// Isolate::SetPromiseHook): after the context's hooks (SetPromiseHooks), each event calls it with
// the promise and, for an init, the promise it derives from (undefined for none).
func (vm *VM) SetPromiseHook(hook func(kind PromiseHookType, promise, parent value.Value)) {
	vm.promiseHook = hook
	vm.updatePromiseHooks()
}

// updatePromiseHooks has the promise paths that run no hook off while any hook is installed.
func (vm *VM) updatePromiseHooks() {
	vm.promiseHooksOn = vm.promiseHook != nil
	for _, fn := range vm.promiseHooks {
		vm.promiseHooksOn = vm.promiseHooksOn || fn.IsFunction()
	}
	vm.publishPromiseProto()
	vm.dropRealmPromiseProtos()
}

// TakePromiseHookErrors returns what the promise hooks and the promise reject callback threw since
// the last call.
func (vm *VM) TakePromiseHookErrors() []error {
	errs := vm.promiseHookErr
	vm.promiseHookErr = nil
	return errs
}

// RunNestedJobs is RunJobs from inside a call (a host function's): V8's microtask checkpoint, which
// node's runMicrotasks is. It does nothing while the job queue is already being drained further up
// the stack.
func (vm *VM) RunNestedJobs() error {
	if vm.runningJobs > 0 {
		return nil
	}
	return vm.RunJobs()
}

// Idle reports whether RunJobs has nothing to do: no job pending and no object kept for the job's end.
func (vm *VM) Idle() bool {
	return len(vm.keptObjects) == 0 && vm.mem.ReadUint32(mem.HdrJobHead) == 0 && !vm.waitsPending() && !vm.finRegPending
}

// JobsPending reports whether RunJobs has anything to do: a queued job, an outstanding
// Atomics.waitAsync, or a FinalizationRegistry cleanup.
func (vm *VM) JobsPending() bool {
	return vm.jobHead() != 0 || vm.waitsPending() || vm.finRegPending || vm.asyncGCPending()
}

// ContinuationData is the continuation-preserved data current now: what a promise reaction made
// now captures and runs with.
func (vm *VM) ContinuationData() value.Value {
	return value.Value{Kind: vm.mem.ReadUint64(mem.HdrContinuation), Payload: vm.mem.ReadUint64(mem.HdrContinuation + 8)}
}

// SetContinuationData replaces the current continuation-preserved data.
func (vm *VM) SetContinuationData(v value.Value) {
	vm.mem.WriteUint64(mem.HdrContinuation, v.Kind)
	vm.mem.WriteUint64(mem.HdrContinuation+8, v.Payload)
}

// NewContinuationFunction makes a host function that reads the continuation-preserved data, or with
// set one that replaces it with its first argument and answers undefined: V8's builtins for them.
func (vm *VM) NewContinuationFunction(set bool) (value.Value, error) {
	fn, k := hostContinuationGet, jitcore.HandContGet
	if set {
		fn, k = hostContinuationSet, jitcore.HandContSet
	}
	f, err := vm.DefineHostFunc(fn)
	if err == nil {
		vm.setNativeKernel(f, k)
	}
	return f, err
}

// NewContinuationExchange makes a host function that replaces the continuation-preserved data with
// its first argument and answers the data it replaced, a native builtin as the getter and setter are.
func (vm *VM) NewContinuationExchange() (value.Value, error) {
	f, err := vm.DefineHostFunc(hostContinuationExchange)
	if err == nil {
		vm.setNativeKernel(f, jitcore.HandContExchange)
	}
	return f, err
}

// NewSlotAccessor makes the getter and setter of an accessor whose value lives in a box both close
// over (their upvalue 0), native builtins (HandSlotGet, HandSlotSet) as V8 inlines an accessor's
// getter: the getter answers the box's value, with no call where a property or global read calls it,
// and the setter replaces it and answers undefined. With load a function the box starts empty, and a
// read of it answers load's result, which the box keeps unless it is undefined or null (node's
// defineReplaceableLazyAttribute); a set fills it.
func (vm *VM) NewSlotAccessor(v, load value.Value) (get, set value.Value, err error) {
	refs := []uint32{0}
	if load.IsFunction() {
		refs = append(refs, 0)
	}
	for i := range refs {
		box, err := vm.mem.Alloc(value.TagValueBox, value.BoxBodySize)
		if err != nil {
			return value.Undefined, value.Undefined, err
		}
		refs[i] = uint32(box)
	}
	if load.IsFunction() {
		vm.writeBox(refs[0], value.Missing(0))
		vm.writeBox(refs[1], load)
	} else {
		vm.writeBox(refs[0], v)
	}
	up, err := vm.allocUpvals(refs)
	if err != nil {
		return value.Undefined, value.Undefined, err
	}
	if get, err = vm.DefineHostFunc(hostSlotGet); err != nil {
		return value.Undefined, value.Undefined, err
	}
	if set, err = vm.DefineHostFunc(hostSlotSet); err != nil {
		return value.Undefined, value.Undefined, err
	}
	vm.writeU32(vm.objInternal(get.Ref()), value.FuncUpvalsOff, up)
	vm.writeU32(vm.objInternal(set.Ref()), value.FuncUpvalsOff, up)
	vm.setNativeKernel(get, jitcore.HandSlotGet)
	vm.setNativeKernel(set, jitcore.HandSlotSet)
	return get, set, nil
}

// hostSlotGet is HandSlotGet's Go function: its box's value, or, the box empty, its loader's result,
// kept unless nullish.
func hostSlotGet(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	up := vm.readU32(vm.runningHostCell(), value.FuncUpvalsOff)
	if v := vm.readBox(vm.upvalBoxAt(up, 0)); !v.IsMissing() {
		return v, nil
	}
	v, err := vm.Call(vm.readBox(vm.upvalBoxAt(up, 1)), value.Undefined, nil)
	if err != nil {
		return value.Undefined, err
	}
	if v.Kind != value.KindUndefined && v.Kind != value.KindNull {
		vm.writeBox(vm.upvalBoxAt(up, 0), v)
	}
	return v, nil
}

// hostSlotSet is HandSlotSet's Go function.
func hostSlotSet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	vm.writeBox(vm.upvalBoxAt(vm.readU32(vm.runningHostCell(), value.FuncUpvalsOff), 0), arg(args, 0))
	return value.Undefined, nil
}

func hostContinuationExchange(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	prior := vm.ContinuationData()
	vm.SetContinuationData(arg(args, 0))
	return prior, nil
}

func hostContinuationGet(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return vm.ContinuationData(), nil
}

func hostContinuationSet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	vm.SetContinuationData(arg(args, 0))
	return value.Undefined, nil
}

// The events a promise reject callback is told of, V8's v8::PromiseRejectEvent.
const (
	// PromiseRejectWithNoHandler: HostPromiseRejectionTracker(promise, "reject"); the value is the
	// reason.
	PromiseRejectWithNoHandler = iota
	// PromiseHandlerAddedAfterReject: HostPromiseRejectionTracker(promise, "handle"); the value is
	// undefined.
	PromiseHandlerAddedAfterReject
	// PromiseRejectAfterResolved: a promise's reject function called once it was resolved; the value
	// is the reason.
	PromiseRejectAfterResolved
	// PromiseResolveAfterResolved: its resolve function called once it was resolved; the value is the
	// resolution.
	PromiseResolveAfterResolved
)

// SetPromiseRejectCallback installs fn (a non-function: none), the embedder's promise reject
// callback (V8's Isolate::SetPromiseRejectCallback): fn(event, promise, value) is called at once,
// from inside the operation that reports it, with no collection while it runs. What it throws is
// kept with the promise hooks' (TakePromiseHookErrors).
func (vm *VM) SetPromiseRejectCallback(fn value.Value) {
	vm.rejectCallback = fn
	var on uint8
	if fn.IsFunction() {
		on = 1
	}
	vm.mem.WriteUint8(mem.HdrRejectCallback, on)
}

// reportReject calls the promise reject callback with event, promise and v. The collection is held
// for it: the operation reporting it may hold cells no root reaches yet.
func (vm *VM) reportReject(event int, promise, v value.Value) {
	vm.gcHold++
	_, err := vm.Call(vm.rejectCallback, value.Undefined, []value.Value{value.Number(float64(event)), promise, v})
	vm.gcHold--
	if err != nil {
		vm.promiseHookErr = append(vm.promiseHookErr, err)
	}
}

// PromiseResult returns a settled promise's fulfillment value or rejection reason (undefined while
// it is pending, or for a value that is not a promise).
func (vm *VM) PromiseResult(p value.Value) value.Value {
	c := vm.promiseCellOf(p)
	if c == 0 {
		return value.Undefined
	}
	return vm.readCellValue(c, value.PromResultOff)
}

// BufferBytes returns the bytes a TypedArray or DataView views, or the whole of an ArrayBuffer / SharedArrayBuffer,
// as a slice ALIASING the backing store: a write through it is a write to the buffer. ok is false for
// any other value, and for a detached or out-of-bounds view.
//
// The slice is only valid until the next allocation or JS call (abData's rule: the window is reloaded
// on every use, never cached across either). Writing through it bypasses an immutable buffer's check;
// the caller owns that.
func (vm *VM) BufferBytes(v value.Value) (b []byte, ok bool) {
	if !v.IsObjectLike() {
		return nil, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 {
		return nil, false
	}
	switch vm.mem.Cell(mem.Ref(cell)).Tag {
	case value.TagTypedArray:
		ab, detached := vm.taBufferCell(cell)
		if detached {
			return nil, false
		}
		off, bufLen := vm.readU32(cell, value.TAOffsetOff), vm.abByteLen(ab)
		width := taCodecs[vm.readU32(cell, value.TAKindOff)].width
		var n uint32
		if vm.readU32(cell, value.TAFlagsOff)&value.TALengthTracking != 0 {
			if off > bufLen {
				return nil, false
			}
			n = (bufLen - off) / width * width
		} else if n = vm.readU32(cell, value.TALengthOff) * width; off+n > bufLen {
			return nil, false
		}
		return vm.abData(ab)[off : off+n], true
	case value.TagArrayBuffer:
		if vm.readU32(cell, value.ABFlagsOff)&value.ABDetached != 0 {
			return nil, false
		}
		return vm.abData(cell)[:vm.abByteLen(cell)], true
	case value.TagDataView:
		n, oob := vm.dvByteLength(cell)
		if oob {
			return nil, false
		}
		ab, _ := vm.dvBufferCell(cell)
		off := vm.readU32(cell, value.DVOffsetOff)
		return vm.abData(ab)[off : off+n], true
	}
	return nil, false
}

// FixedView is where the bytes of a typed array are, for a view the host keeps (V8's
// BackingStore::Data()): the arena offsets of its buffer's flags and of the bytes, and their length.
// ok is false unless v is a typed array that does not track its buffer's length, over an ArrayBuffer
// of the arena's own (not shared, external or resizable): bytes that stay where they are in the
// arena while the buffer lives.
func (vm *VM) FixedView(v value.Value) (flagsAt, base, n uint32, ok bool) {
	if !v.IsObjectLike() {
		return 0, 0, 0, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagTypedArray ||
		vm.readU32(cell, value.TAFlagsOff)&value.TALengthTracking != 0 {
		return 0, 0, 0, false
	}
	ab, detached := vm.taBufferCell(cell)
	if detached || vm.readU32(ab, value.ABFlagsOff)&(value.ABShared|value.ABExternal|value.ABResizable) != 0 {
		return 0, 0, 0, false
	}
	off := vm.readU32(cell, value.TAOffsetOff)
	n = vm.readU32(cell, value.TALengthOff) * taCodecs[vm.readU32(cell, value.TAKindOff)].width
	if off+n > vm.abByteLen(ab) {
		return 0, 0, 0, false
	}
	base = uint32(len(vm.mem.Bytes())-len(vm.abData(ab))) + off
	return ab + mem.CellHeaderSize + value.ABFlagsOff, base, n, true
}

// ViewBytes is the bytes a FixedView found, nil once their buffer is detached: BufferBytes with
// nothing to look up, small enough to inline into the host's read. abData's rule holds for the slice.
func (vm *VM) ViewBytes(flagsAt, base, n uint32) []byte {
	m := vm.mem.Bytes()
	if *(*uint32)(unsafe.Pointer(&m[flagsAt]))&value.ABDetached != 0 { // the flags word, in place
		return nil
	}
	return m[base : base+n : base+n]
}

// ErrorStackFrames returns the frames of an Error's stack, rendered as its default `stack` renders
// them after the "Name: message" line ("\n    at f (file:1:2)" per frame; "" for none): those
// Error.captureStackTrace last took for it, as V8 replaces an error's frames, else those it recorded
// when it was created. ok is false for a value that is not an Error, or one created with a
// non-Number Error.stackTraceLimit. A host uses it to put its own header on the same frames.
func (vm *VM) ErrorStackFrames(v value.Value) (frames string, ok bool) {
	if !v.IsObjectLike() {
		return "", false
	}
	data, _, found := vm.privateSlot(v.Ref(), errorDataKey)
	if !found {
		return "", false
	}
	if t, _, ok := vm.privateSlot(v.Ref(), capturedTraceKey); ok {
		data = t
	}
	if !data.IsObjectLike() {
		return "", false
	}
	return vm.renderFrames(vm.traceFrames(data)), true
}

// SetPrepareStackTrace installs the host's stack formatting callback: an error's stack, when first
// read, is fn(global, error, callSites) (V8's PrepareStackTraceCallback, which node sets). A
// non-function removes it.
func (vm *VM) SetPrepareStackTrace(fn value.Value) { vm.prepareStackTrace = fn }

// PromiseState returns a promise's [[PromiseState]] (value.PromisePending, PromiseFulfilled or
// PromiseRejected) and [[PromiseResult]] (undefined while pending). ok is false for a value that is
// not a promise. It reads the slots; it neither awaits nor marks a rejection handled.
func (vm *VM) PromiseState(p value.Value) (state uint32, result value.Value, ok bool) {
	c := vm.promiseCellOf(p)
	if c == 0 {
		return 0, value.Undefined, false
	}
	return vm.readU32(c, value.PromStateOff), vm.readCellValue(c, value.PromResultOff), true
}

// ProxyParts returns a Proxy's [[ProxyTarget]] and [[ProxyHandler]] without running any trap; both
// are null for a revoked proxy. ok is false for a value that is not a Proxy.
func (vm *VM) ProxyParts(v value.Value) (target, handler value.Value, ok bool) {
	if !v.IsObjectLike() {
		return value.Undefined, value.Undefined, false
	}
	t, h, isProxy := vm.proxyParts(v.Ref())
	if !isProxy || vm.interceptorOf(h) != nil {
		return value.Undefined, value.Undefined, false
	}
	if h == 0 || t == 0 {
		return value.Null, value.Null, true
	}
	return vm.refValue(t), vm.refValue(h), true
}

// IsArgumentsObject reports whether v is an Arguments exotic object.
func (vm *VM) IsArgumentsObject(v value.Value) bool {
	return v.IsObjectLike() && vm.isArgumentsObject(v.Ref())
}

// IsModuleNamespace reports whether v is a Module Namespace exotic object.
func (vm *VM) IsModuleNamespace(v value.Value) bool {
	return v.IsObjectLike() && vm.isNamespace(v.Ref())
}

// internalTagClasses names the objects whose internal state is an internal cell, by its tag.
var internalTagClasses = map[uint8]string{
	value.TagGenerator: "Generator", value.TagPromise: "Promise", value.TagProxy: "Proxy",
	value.TagDate: "Date", value.TagRegExp: "RegExp", value.TagArrayBuffer: "ArrayBuffer",
	value.TagTypedArray: "TypedArray", value.TagDataView: "DataView", value.TagMapTable: "Map",
	value.TagSetTable: "Set", value.TagWeakMapTable: "WeakMap", value.TagWeakSetTable: "WeakSet",
	value.TagArguments: "Arguments", value.TagFinRegistry: "FinalizationRegistry",
	value.TagDisposeStack: "DisposableStack", value.TagPrimitive: "PrimitiveWrapper",
	value.TagTemporalDuration: "Temporal.Duration", value.TagTemporalTime: "Temporal.PlainTime",
	value.TagTemporalDate: "Temporal.PlainDate", value.TagTemporalDateTime: "Temporal.PlainDateTime",
	value.TagTemporalYearMonth: "Temporal.PlainYearMonth", value.TagTemporalMonthDay: "Temporal.PlainMonthDay",
	value.TagTemporalInstant: "Temporal.Instant", value.TagTemporalZonedDateTime: "Temporal.ZonedDateTime",
}

// InternalClass names the internal state an object carries, as V8's instance type tells its kinds
// of object apart: "Function" for a callable, the kind of its internal cell, else the class of an
// internal slot the VM keeps as a private entry ("\x00ArrayIterator.index" is an "ArrayIterator").
// It is "" for an ordinary object, whatever its prototype or its class's own private fields.
func (vm *VM) InternalClass(v value.Value) string {
	if !v.IsObjectLike() {
		return ""
	}
	if v.IsFunction() {
		return "Function"
	}
	slot := ""
	vm.forEachEntry(v.Ref(), func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropPrivate == 0 || vm.isSymbolKey(nameRef) {
			return true // not an internal slot: a property, or a private symbol's element
		}
		name := vm.strContentBE(nameRef)
		if len(name) < 2 || name[0] != 0 || name[1] < 'A' || name[1] > 'Z' { // a class's own #x is "\x00#n\x00x"
			return true
		}
		slot = name[1:]
		if i := strings.IndexByte(slot, '.'); i >= 0 {
			slot = slot[:i]
		}
		return false
	})
	if slot == "WeakRefTarget" { // a WeakRef's internal cell is a one-record registry's
		return "WeakRef"
	}
	if c := vm.objInternal(v.Ref()); c != 0 {
		if class, ok := internalTagClasses[vm.mem.Cell(mem.Ref(c)).Tag]; ok {
			if class == "Generator" && slot == "AsyncGen" {
				return "AsyncGenerator"
			}
			return class
		}
	}
	switch {
	case vm.isArgumentsObject(v.Ref()):
		return "Arguments"
	case vm.isNamespace(v.Ref()):
		return "ModuleNamespace"
	}
	return slot
}

// Collection kinds CollectionEntries reports.
const (
	CollNone = iota
	CollMap
	CollSet
	CollWeakMap
	CollWeakSet
	CollMapIterator
	CollSetIterator
)

// CollectionEntries reads a keyed collection's live entries in insertion order without running any
// JS and without advancing anything: a Map's or WeakMap's as key, value pairs flattened into one list
// (pairs true), a Set's or WeakSet's values; for a Map or Set Iterator, the entries it has yet to
// yield, shaped by its kind (pairs true for an entries iterator, whose Set pairs are [v, v]). kind is
// one of the Coll* constants, CollNone (and no entries) for any other value.
func (vm *VM) CollectionEntries(v value.Value) (entries []value.Value, pairs bool, kind int) {
	if !v.IsObjectLike() {
		return nil, false, CollNone
	}
	obj, from, iterKind := v.Ref(), uint32(0), uint32(iterEntries)
	// A Map or Set Iterator is branded by its own slot triple (see collIterSlots), not by its prototype.
	for _, it := range []struct {
		slots collIterSlots
		kind  int
	}{{mapIterSlots, CollMapIterator}, {setIterSlots, CollSetIterator}} {
		tBox, ok1 := vm.privateEntry(obj, vm.mustKey(it.slots.target))
		iBox, ok2 := vm.privateEntry(obj, vm.mustKey(it.slots.index))
		kBox, ok3 := vm.privateEntry(obj, vm.mustKey(it.slots.kind))
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		kind = it.kind
		target := vm.readBox(tBox)
		if !target.IsObjectLike() { // exhausted: the iterator released its collection
			return nil, uint32(vm.readBox(kBox).Number()) == iterEntries, kind
		}
		obj, from, iterKind = target.Ref(), uint32(vm.readBox(iBox).Number()), uint32(vm.readBox(kBox).Number())
		break
	}
	table := vm.objInternal(obj)
	if table == 0 {
		return nil, false, kind
	}
	isMap := false
	switch vm.mem.Cell(mem.Ref(table)).Tag {
	case value.TagMapTable:
		isMap = true
		if kind == CollNone {
			kind = CollMap
		}
	case value.TagWeakMapTable:
		isMap = true
		if kind == CollNone {
			kind = CollWeakMap
		}
	case value.TagSetTable:
		if kind == CollNone {
			kind = CollSet
		}
	case value.TagWeakSetTable:
		if kind == CollNone {
			kind = CollWeakSet
		}
	default:
		return nil, false, CollNone
	}
	iterating := kind == CollMapIterator || kind == CollSetIterator
	pairs = iterKind == iterEntries && (isMap || iterating)
	g := vm.geometry(table)
	used := vm.readU32(g.Ref, value.HTUsedOff)
	for i := from; i < used; i++ {
		k := vm.htKey(g.Ref, g.DataBase, g.Stride, i)
		if k.IsMissing() {
			continue
		}
		val := k
		if isMap {
			val = vm.htValue(g.Ref, g.DataBase, g.Stride, i)
		}
		switch {
		case pairs:
			entries = append(entries, k, val)
		case iterKind == iterValues:
			entries = append(entries, val)
		default:
			entries = append(entries, k)
		}
	}
	return entries, pairs, kind
}

// CollectIfPressured runs a collection when the heap is under pressure and nothing on the stack
// holds an unrooted value (no host builtin, no lowered activation) -- the bytecode safe point's own
// condition. The collector is otherwise triggered only by running JS, so a host that builds values
// from Go without running any (an embedding facade converting Go data) calls this to keep
// unreachable cells from filling the arena.
func (vm *VM) CollectIfPressured() {
	if vm.hostCallDepth == vm.hostLifted && vm.mem.HeapPressure() {
		vm.collect() // self-defers under unmapped lowered activations
	}
}

// Collecting reports whether a collection is under way between the program's safe points: an
// incremental mark (docs/83) or the lazy sweep after one. The heap then still holds what it has yet
// to free.
func (vm *VM) Collecting() bool { return vm.mem.Marking() || vm.mem.Sweeping() }

// ReduceMemory runs a collection whose sweep gives back to the system the whole pages of every free
// run (mem.SetReduceMemory), when one can run now.
func (vm *VM) ReduceMemory() {
	if !vm.canCollect() {
		return
	}
	vm.mem.SetReduceMemory(true)
	vm.collect()
	vm.mem.SetReduceMemory(false)
}

// MemoryReducer runs the memory reducer's timer (mem.ReducerTimer), collecting as ReduceMemory does
// if it says to, and returns how long until the timer is next due, false while it waits for a
// collection.
func (vm *VM) MemoryReducer() (time.Duration, bool) {
	if vm.mem.ReducerTimer(vm.canCollect()) {
		vm.ReduceMemory()
	}
	return vm.mem.ReducerNext()
}

// canCollect reports whether a collection asked for now runs rather than defers: the bytecode safe
// point's own condition, as CollectIfPressured's, no HoldCollection, and no lowered activation.
func (vm *VM) canCollect() bool {
	return vm.hostCallDepth == vm.hostLifted && vm.gcHold == 0 && vm.loweredDepth == 0
}

// A GoEntry is what an outermost call from Go into the VM finds of it that is not its idle state
// (MarkEntry), for UnwindEntry to put back after a panic the call did not recover left it: the panic
// skipped every end of the calls it unwound, the hold on collection theirs among them.
type GoEntry struct {
	// Four fields in four words, which the compiler keeps in registers on the call from Go.
	hold     int
	sp       uint64
	handlers struct{ stack, grows uint32 }
	running  struct{ global, mid uint32 } // the running realm's global and module
}

func (vm *VM) MarkEntry() (e GoEntry) {
	e.hold, e.sp = vm.gcHold, vm.mem.ReadUint64(mem.HdrStackSP)
	e.handlers.stack, e.handlers.grows = vm.handlerStack(), vm.handlerGrows
	e.running.global, e.running.mid = vm.globalObj, uint32(vm.curMid)
	return e
}

// UnwindEntry puts the VM back as MarkEntry found it: idle, the calls, steps, frames and native exits
// the panic left begun ended.
func (vm *VM) UnwindEntry(e GoEntry) {
	vm.unwindHost(&hostEntry{depth: -1, hostFound: hostFound{hstack: e.handlers.stack, grows: e.handlers.grows, global: e.running.global, sp: e.sp}})
	vm.hostCallDepth, vm.gcHold = 0, e.hold
	// A pending host call left unmade would have the next call into JS make the bookkeeping of a frame
	// that is gone, and root it by its exit.
	vm.pendHost.set, vm.fast.live, vm.fastOuter, vm.fastCatchAt = false, false, vm.fastOuter[:0], 0
	vm.hostSaves, vm.hostCell, vm.hostFrameMark, vm.hostNewTarget = vm.hostSaves[:0], 0, 0, value.Undefined
	vm.stackSegs, vm.deoptFrames = vm.stackSegs[:0], vm.deoptFrames[:0]
	vm.goArgs = vm.goArgs[:0]
	if vm.nat.ExitStack != 0 {
		vm.nat.PopExit(shared.ExitHdrSize)
	}
	vm.mem.WriteUint64(mem.HdrStackSP, e.sp)
	if mid := int(e.running.mid); vm.curMid != mid {
		vm.useModule(mid)
	}
}

// HoldCollection defers every collection until the matching ReleaseCollection, so a host may hold
// raw, unrooted values across calls that run JS (a getter, a helper function) while it builds or
// reads a structure. A collection the pressure asks for meanwhile is not lost: the pressure persists
// and the next safe point after the release collects. Holds nest. (A pair rather than a returned
// release func: a closure would allocate on every host call.)
func (vm *VM) HoldCollection() { vm.gcHold++ }

// ReleaseCollection ends a HoldCollection.
func (vm *VM) ReleaseCollection() { vm.gcHold-- }

// NewArrayBuffer returns a new zero-filled %ArrayBuffer% of n bytes. Unlike the JS constructor, an
// allocation failure returns the allocator's error rather than a RangeError.
func (vm *VM) NewArrayBuffer(n uint32) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayBufferProto)
	cell, err := vm.allocArrayBufferCell(n, n, false, false)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(obj.Ref(), cell)
	return obj, nil
}

// NewArrayFromValues is CreateArrayFromList: a fresh array of vals, built in Go (no JS runs, nothing
// collects, no Array.prototype setter is consulted).
func (vm *VM) NewArrayFromValues(vals []value.Value) (value.Value, error) {
	return vm.arrayFromValues(vals)
}

// NewArrayLength is new %Array%(n) for a number n: an array of length n with no elements, a short
// one born with its holes backed as the constructor makes it; a RangeError unless n is an array
// length.
func (vm *VM) NewArrayLength(n float64) (value.Value, error) {
	args := [1]value.Value{value.Number(n)}
	return vm.arrayCtorBody(args[:])
}

// CreateDataProperty defines obj[name] = v as an own enumerable, writable, configurable data property
// (the spec's CreateDataProperty): unlike SetProperty it never runs an inherited setter.
func (vm *VM) CreateDataProperty(obj value.Value, name string, v value.Value) error {
	_, err := vm.createDataProperty(obj.Ref(), vm.mustKey(name), name, v)
	return err
}

// HasProperty is `name in obj` ([[HasProperty]], Proxy has traps included).
func (vm *VM) HasProperty(obj value.Value, name string) (bool, error) {
	return vm.hasPropertyRef(obj.Ref(), vm.mustKey(name), name)
}

// ObjectKeys is Object.keys(obj) as Go strings.
func (vm *VM) ObjectKeys(obj value.Value) ([]string, error) {
	arr, err := hostObjectKeys(vm, value.Undefined, []value.Value{obj})
	if err != nil {
		return nil, err
	}
	ln, err := vm.GetProperty(arr, "length")
	if err != nil {
		return nil, err
	}
	keys := make([]string, int(vm.toNumber(ln)))
	for i := range keys {
		k, err := vm.GetProperty(arr, itoa(uint32(i)))
		if err != nil {
			return nil, err
		}
		keys[i] = vm.toString(k)
	}
	return keys, nil
}

// HeapUsed is the arena's live heap plus stack bytes (mem.Memory.Used).
// GCType is a collection's kind, by V8's GCType value.
type GCType int

const (
	GCMinorMarkSweep     GCType = 2 // a young-generation collection
	GCMarkSweepCompact   GCType = 4 // a full collection, an incremental mark's final pause too
	GCIncrementalMarking GCType = 8 // the start of an incremental mark
)

// SetGCObserver installs fn to hear each collection begin (start true) and end, with its type; nil
// removes it. fn runs inside the collection and must not run JS or allocate in the arena.
func (vm *VM) SetGCObserver(fn func(start bool, typ GCType)) { vm.gcObserver = fn }

// SetGCPrologue installs fn to run at the start of each collection, before anything is marked
// (V8's GC prologue callback): a host drops the roots it no longer needs there. fn may write
// existing properties but must not allocate. nil removes it.
func (vm *VM) SetGCPrologue(fn func()) { vm.gcPrologue = fn }

// HeapSpaces are the arena's regions (mem.Spaces).
func (vm *VM) HeapSpaces() []mem.Space { return vm.mem.Spaces() }

// ExternalMemory is the bytes this VM holds outside the arena: its SharedArrayBuffer stores and the
// embedder's bytes its external buffers name.
func (vm *VM) ExternalMemory() uintptr {
	var n uintptr
	for _, s := range vm.sabAdopted {
		n += uintptr(len(s.bytes()))
	}
	for _, b := range vm.extStores {
		n += uintptr(len(b))
	}
	return n
}

// CodeStatistics is the code this VM holds: its installed machine code, the bytecode of every
// unit it loaded, and those units' source text.
func (vm *VM) CodeStatistics() (machine, bytecode, source int) {
	for _, m := range vm.modules {
		if m.art != nil {
			bytecode += len(m.art.Code)
			source += len(m.art.Source)
		}
	}
	return vm.nat.CodeBytes(), bytecode, source
}

// Realms is how many realms this VM runs (V8's native contexts): the main one and every live one
// CreateRealm made. The main realm joins realmsByGlobal with the first of those.
func (vm *VM) Realms() int { return max(1, len(vm.realmsByGlobal)) }

func (vm *VM) HeapUsed() uintptr { return vm.mem.Used() }

// HeapSize is the extent the arena has laid out, live or free (mem.Memory.HeapSize).
func (vm *VM) HeapSize() uintptr { return vm.mem.HeapSize() }

// HeapPressure reports whether the arena has passed its collection trigger.
func (vm *VM) HeapPressure() bool { return vm.mem.HeapPressure() }

// PrivateKey is host private key `key` as GetPrivate and SetPrivate take it: interned once, as V8
// makes a Private once per isolate.
func (vm *VM) PrivateKey(key string) (uint32, error) {
	return vm.internPropKey(hostPrivatePrefix + key)
}

// GetPrivate reads v's private key k (V8's Object::GetPrivate): a private element no script can name,
// reflect on or reach through a proxy, traced like any property. ok is false when v has none.
func (vm *VM) GetPrivate(v value.Value, k uint32) (value.Value, bool) {
	if !v.IsObjectLike() {
		return value.Undefined, false
	}
	box, ok := vm.privateEntry(v.Ref(), k)
	if !ok {
		return value.Undefined, false
	}
	return vm.readBox(box), true
}

// GetPrivateAt is GetPrivate through at, the entry indexes k was found at last (privateEntryAt).
func (vm *VM) GetPrivateAt(v value.Value, k uint32, at *[2]uint32) (value.Value, bool) {
	if !v.IsObjectLike() {
		return value.Undefined, false
	}
	box, ok := vm.privateEntryAt(v.Ref(), k, at)
	if !ok {
		return value.Undefined, false
	}
	return vm.readBox(box), true
}

// SetPrivateAt is SetPrivate through at, whose first way an add points at the new entry.
func (vm *VM) SetPrivateAt(v value.Value, k uint32, x value.Value, at *[2]uint32) error {
	if !v.IsObjectLike() {
		return vm.throwType("private key on a primitive")
	}
	if box, ok := vm.privateEntryAt(v.Ref(), k, at); ok {
		vm.writeBox(box, x)
		return nil
	}
	at[0], at[1] = vm.readU32(v.Ref(), value.ObjCountOff), at[0]
	return vm.addPrivate(v.Ref(), k, x)
}

// SetPrivate sets v's private key k (V8's Object::SetPrivate).
func (vm *VM) SetPrivate(v value.Value, k uint32, x value.Value) error {
	if !v.IsObjectLike() {
		return vm.throwType("private key on a primitive")
	}
	return vm.setPrivateRef(v.Ref(), k, x)
}

const hostPrivatePrefix = "\x00api."

// BindHost returns a fresh anonymous function of the given length (name "", not a constructor) that
// calls target with state ahead of its own arguments. The state is held as bound arguments, which
// the collector traces, so a host keeps per-instance JS state there rather than in a Go closure.
func (vm *VM) BindHost(target value.Value, length int, state []value.Value) (value.Value, error) {
	return vm.newAnonBoundFnLen(target, state, length)
}

// NewPendingPromise returns a pending %Promise%.
func (vm *VM) NewPendingPromise() (value.Value, error) {
	p, _, err := vm.newPromise()
	return p, err
}

// SettlePromise resolves (or, with reject, rejects) the promise p as its resolving functions would:
// nothing happens when p is already settled. ok is false when p is not a promise.
func (vm *VM) SettlePromise(p, v value.Value, reject bool) (ok bool, err error) {
	c := vm.promiseCellOf(p)
	if c == 0 {
		return false, nil
	}
	if reject {
		if vm.readU32(c, value.PromStateOff) == value.PromisePending {
			vm.rejectPromise(c, v)
		}
		return true, nil
	}
	return true, vm.resolvePromise(c, v)
}

// PromiseThen is %Promise.prototype.then% called on p (V8's Promise::Then): the derived promise.
func (vm *VM) PromiseThen(p, onFulfilled, onRejected value.Value) (value.Value, error) {
	return hostPromiseThen(vm, p, []value.Value{onFulfilled, onRejected})
}

// PromiseReact is WebIDL's "react to" p (a ReactBound reaction): when p settles, onFulfilled or
// onRejected is called with bound's values and then the settled value, and no result promise is made
// unless promise hooks are on. ok is false when p is not a promise.
func (vm *VM) PromiseReact(p, onFulfilled, onRejected value.Value, bound []value.Value) (ok bool, err error) {
	promCell := vm.promiseCellOf(p)
	if promCell == 0 {
		return false, nil
	}
	var derived uint32
	if vm.promiseHooksOn {
		if _, derived, err = vm.newPromiseFrom(p); err != nil {
			return true, err
		}
		vm.markHandled(derived)
	}
	return true, vm.addBoundReaction(promCell, derived, onFulfilled, onRejected, bound)
}

// addBoundReaction registers a ReactBound reaction on promCell with bound's values: one object is
// held as itself (ReactBoundOne), more or other values in an Array.
func (vm *VM) addBoundReaction(promCell, derived uint32, onFulfilled, onRejected value.Value, bound []value.Value) error {
	kind, args := value.ReactBound, uint32(0)
	if len(bound) == 1 && bound[0].IsObject() {
		kind, args = value.ReactBoundOne, bound[0].Ref()
	} else if len(bound) > 0 {
		arr, err := vm.newArray(uint32(len(bound)))
		if err != nil {
			return err
		}
		elems := vm.arrayElements(arr.Ref())
		for i, a := range bound {
			vm.setElemAt(elems, uint32(i), a)
		}
		args = arr.Ref()
	}
	react, err := vm.newReaction(kind, promCell, derived, args, onFulfilled, onRejected)
	if err != nil {
		return err
	}
	vm.addReaction(promCell, react)
	return nil
}

// PromiseThenBound is PromiseReact with a result: the derived promise the reaction settles with
// what the handler returns or throws, or as p settled when the handler for its outcome is undefined
// (V8's Promise::Then with handlers made by Function::New with data). ok is false when p is not a
// promise.
func (vm *VM) PromiseThenBound(p, onFulfilled, onRejected value.Value, bound []value.Value) (derived value.Value, ok bool, err error) {
	promCell := vm.promiseCellOf(p)
	if promCell == 0 {
		return value.Undefined, false, nil
	}
	derived, derivedCell, err := vm.newPromiseFrom(p)
	if err != nil {
		return value.Undefined, true, err
	}
	return derived, true, vm.addBoundReaction(promCell, derivedCell, onFulfilled, onRejected, bound)
}

// MarkPromiseHandled sets p's [[PromiseIsHandled]], so its rejection is never reported unhandled.
func (vm *VM) MarkPromiseHandled(p value.Value) {
	if c := vm.promiseCellOf(p); c != 0 {
		vm.markHandled(c)
	}
}
