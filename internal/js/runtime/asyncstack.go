package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Async stack frames, V8's CaptureAsyncStackTrace: a trace taken while a job runs goes on past the
// job's own frames along the promises waiting on it. Each await whose promise has exactly one reaction
// adds the awaiting function's frame ("at async f"), at the await it is parked on, and a Promise.all,
// allSettled or any element adds the combinator's ("at async Promise.all (index 1)"); the walk follows
// the promise each settles next, and ends at a promise that is settled, has any other number of
// reactions, or a reaction that leads to no promise.

// frameAsync marks an async frame: a parked async function or async generator, or a promise
// combinator (a host frame named for it, ip its element's index).
const frameAsync uint32 = 1 << 7

// jobInNative is vm.curJob while machine code runs the job queue (drainNative): the job is the one
// the innermost queue drain took.
const jobInNative = ^uint32(0)

// currentJob is the job running, V8's current microtask: the reaction record, or 0 outside a job. An
// async function's first step machine code runs (DrainState.Start) runs no job.
func (vm *VM) currentJob() uint32 {
	if vm.curJob != jobInNative {
		return vm.curJob
	}
	for i := len(vm.drains) - 1; i >= 0; i-- {
		if st := vm.drains[i]; st.Start == 0 {
			return uint32(st.React)
		}
	}
	return 0
}

// captureAsync reports the async frames of the running job to emit until it returns false.
func (vm *VM) captureAsync(emit func(traceFrame) bool) {
	job := vm.currentJob()
	if job == 0 {
		return
	}
	var prom uint32
	switch vm.readU32(job, value.ReactKindOff) {
	case value.ReactAsync:
		if gen := vm.readU32(job, value.ReactGenOff); gen != 0 && vm.readU32(gen, value.GenStateOff) == value.GenRunning && !vm.asyncModule(gen) {
			prom = vm.readU32(job, value.ReactDerivedOff)
		}
	case value.ReactAsyncGen:
		ag := vm.readU32(job, value.ReactDerivedOff)
		if gen := vm.objInternal(ag); gen != 0 && vm.readU32(gen, value.GenStateOff) == value.GenRunning {
			prom = vm.asyncGenRequestPromise(ag)
		}
	case value.ReactNormal:
		if vm.readU32(job, value.ReactCapOff) == 0 {
			prom = vm.readU32(job, value.ReactDerivedOff)
		}
	case value.ReactBoundOne:
		_, _, prom, _ = vm.hostAsync(vm.readU32(job, value.ReactGenOff))
	}
	for n := 0; prom != 0 && n < stackWalkMax; n++ {
		if vm.readU32(prom, value.PromStateOff) != value.PromisePending {
			return
		}
		r := vm.readU32(prom, value.PromReactHeadOff)
		if r == 0 || vm.readU32(r, value.ReactNextOff) != 0 {
			return
		}
		var f traceFrame
		var ok bool
		f, ok, prom = vm.asyncStep(r)
		if ok && !emit(f) {
			return
		}
	}
}

// asyncStep is what the one reaction r on a pending promise adds to an async trace, if anything
// (ok), and the promise the walk goes on with (0 to end it).
func (vm *VM) asyncStep(r uint32) (f traceFrame, ok bool, next uint32) {
	switch vm.readU32(r, value.ReactKindOff) {
	case value.ReactAsync:
		gen := vm.readU32(r, value.ReactGenOff)
		if gen == 0 {
			return f, false, 0
		}
		if vm.asyncModule(gen) {
			return vm.asyncFrame(gen), true, 0
		}
		return vm.asyncFrame(gen), true, vm.readU32(r, value.ReactDerivedOff)
	case value.ReactAsyncGen:
		ag := vm.readU32(r, value.ReactDerivedOff)
		gen := vm.objInternal(ag)
		if gen == 0 {
			return f, false, 0
		}
		return vm.asyncFrame(gen), true, vm.asyncGenRequestPromise(ag)
	case value.ReactAggElement:
		idx := vm.readCellValue(r, value.ReactFulfillOff)
		return vm.combinatorFrame("all", idx), true, vm.resolvingPromise(vm.readCellValue(r, value.ReactRejectOff))
	case value.ReactBoundOne:
		site, this, prom, ok := vm.hostAsync(vm.readU32(r, value.ReactGenOff))
		if !ok {
			return f, false, 0
		}
		return traceFrame{fn: site, ip: -1, recv: this, fnObj: value.Undefined, flags: frameAsync | frameHostCall}, true, prom
	case value.ReactNormal:
	default:
		return f, false, 0
	}
	onF, onR := vm.readCellValue(r, value.ReactFulfillOff), vm.readCellValue(r, value.ReactRejectOff)
	if args := vm.boundArgsOf(onF, hostTraitAggElement); args != 0 && vm.readU32(args, value.ElemLengthOff) >= 3 {
		state := vm.elemAt(args, 0)
		if !state.IsObjectLike() {
			return f, false, 0
		}
		if _, keyed := vm.ownDataValue(state.Ref(), "keys"); keyed {
			return f, false, 0 // Promise.allKeyed, which V8 does not have
		}
		name := "all"
		if k, _ := intValue(vm.elemAt(args, 2)); k != aggValue {
			name = "allSettled"
		}
		resolve, _ := vm.ownDataValue(state.Ref(), "resolve")
		return vm.combinatorFrame(name, vm.elemAt(args, 1)), true, vm.resolvingPromise(resolve)
	}
	if args := vm.boundArgsOf(onR, hostTraitAnyElement); args != 0 && vm.readU32(args, value.ElemLengthOff) >= 2 {
		return vm.combinatorFrame("any", vm.elemAt(args, 1)), true, vm.resolvingPromise(onF)
	}
	if p := vm.resolvingPromise(onF); p != 0 {
		return f, false, p
	}
	if vm.readU32(r, value.ReactCapOff) != 0 {
		return f, false, 0
	}
	return f, false, vm.readU32(r, value.ReactDerivedOff)
}

// hostAsyncKey is the private slot of a host async function's state (SetHostAsync): an Array of its
// site's hostFrameMods index, its receiver and its promise.
const hostAsyncKey = "\x00HostAsync.frame"

// SetHostAsync marks obj as the state of a host function that implements an async function of the
// host's JS library, parked at site (HostSite) with receiver this, its promise promise. A trace that
// meets a reaction bound to obj alone (PromiseReact) shows the function's async frame there and goes
// on along promise's reactions, as V8's does at an async function's await; one taken in such a
// reaction's job goes on from promise, as from a resumed async function's. Site 0 unmarks obj.
func (vm *VM) SetHostAsync(obj value.Value, site uint32, this, promise value.Value) error {
	if !obj.IsObjectLike() {
		return nil
	}
	rec := vm.slotGet(obj, hostAsyncKey)
	if site == 0 {
		if rec.IsObjectLike() {
			elems := vm.arrayElements(rec.Ref())
			vm.setElemAt(elems, 0, value.Undefined)
			vm.setElemAt(elems, 1, value.Undefined)
			vm.setElemAt(elems, 2, value.Undefined)
		}
		return nil
	}
	if !rec.IsObjectLike() {
		arr, err := vm.newArray(3)
		if err != nil {
			return err
		}
		if err := vm.slotSet(obj, hostAsyncKey, arr); err != nil {
			return err
		}
		rec = arr
	}
	elems := vm.arrayElements(rec.Ref())
	vm.setElemAt(elems, 0, value.Smi(int32(site&^hostFrameBit)))
	vm.setElemAt(elems, 1, this)
	vm.setElemAt(elems, 2, promise)
	return nil
}

// hostAsync is what SetHostAsync recorded on the object ref: the site, the receiver and the promise's
// cell; ok is false for an object it did not mark.
func (vm *VM) hostAsync(ref uint32) (site uint32, this value.Value, prom uint32, ok bool) {
	if ref == 0 {
		return 0, value.Undefined, 0, false
	}
	rec := vm.slotGet(value.NewObject(ref), hostAsyncKey)
	if !rec.IsObjectLike() {
		return 0, value.Undefined, 0, false
	}
	elems := vm.arrayElements(rec.Ref())
	idx, ok := intValue(vm.elemAt(elems, 0))
	if !ok {
		return 0, value.Undefined, 0, false
	}
	return hostFrameBit | uint32(idx), vm.elemAt(elems, 1), vm.promiseCellOf(vm.elemAt(elems, 2)), true
}

// asyncModule reports whether gen runs a module body with top-level await. V8 settles such a module's
// evaluation through CallAsyncModuleFulfilled and CallAsyncModuleRejected, a reaction that leads to no
// promise, so an async trace ends at the module's frame, whatever awaits the evaluation.
func (vm *VM) asyncModule(gen uint32) bool {
	return vm.fnRefIdx(vm.readU32(gen, value.GenFuncOff)) == 0
}

// asyncFrame is the frame of the parked async function or async generator gen, at the await or
// yield it is parked on, or at its entry before it starts: its first instruction, whose position
// is V8's start_position.
func (vm *VM) asyncFrame(gen uint32) traceFrame {
	fn := vm.readU32(gen, value.GenFuncOff)
	ip := (int32(vm.readU32(gen, value.GenPcOff))-int32(vm.protoRef(fn).Entry))/bytecode.InstrSize - 1
	if vm.readU32(gen, value.GenStateOff) == value.GenStart {
		ip = 0
	}
	f := vm.traceFrameOf(mem.Ref(vm.readU32(gen, value.GenFrameOff)), fn, max(ip, -1), false)
	f.flags |= frameAsync
	return f
}

// combinatorFrame is the async frame of the element idx of Promise[name]: V8's promise combinator
// frame, whose receiver is %Promise%.
func (vm *VM) combinatorFrame(name string, idx value.Value) traceFrame {
	i, ok := intValue(idx)
	if !ok {
		i = -1
	}
	return traceFrame{fn: hostFrameBit | vm.hostFrameModule(name, ""), ip: i, recv: vm.promiseCtor, fnObj: value.Undefined, flags: frameAsync}
}

// intValue is the Number v as an int32 (ok false for any other value).
func intValue(v value.Value) (int32, bool) {
	if v.IsSmi() {
		v = v.SmiToNumber()
	}
	if !v.IsNumber() {
		return 0, false
	}
	return int32(v.Number()), true
}

// combinatorName is the combinator a promise combinator frame stands for ("all", "allSettled",
// "any"), or "" for any other frame.
func (vm *VM) combinatorName(f traceFrame) string {
	if f.flags&frameAsync == 0 || f.fn&hostFrameBit == 0 || f.flags&frameHostCall != 0 {
		return ""
	}
	m, idx := vm.frameProto(f)
	return m.art.Funcs[idx].Name
}

// asyncGenRequestPromise is the promise of the front request of the async generator object ag, which
// its body's completion settles, or 0 when its queue is empty.
func (vm *VM) asyncGenRequestPromise(ag uint32) uint32 {
	front := vm.slotGet(value.NewObject(ag), agQHeadKey)
	if !front.IsObjectLike() {
		return 0
	}
	return vm.promiseCellOf(vm.slotGet(front, agReqPromKey))
}

// resolvingPromise is the promise fn resolves or rejects when fn is one of its resolving functions
// (V8's PromiseCapabilityDefaultResolve, and the reject a capability pairs with it), else 0.
func (vm *VM) resolvingPromise(fn value.Value) uint32 {
	args := vm.boundArgsOf(fn, hostTraitResolveCapability)
	if args == 0 {
		args = vm.boundArgsOf(fn, hostTraitRejectCapability)
	}
	if args == 0 || vm.readU32(args, value.ElemLengthOff) == 0 {
		return 0
	}
	return vm.promiseCellOf(vm.elemAt(args, 0))
}

// boundArgsOf is the bound arguments' elements of fn when fn is a function bound over a host function
// of trait, else 0.
func (vm *VM) boundArgsOf(fn value.Value, trait uint8) uint32 {
	if !fn.IsFunction() {
		return 0
	}
	b := vm.objInternal(fn.Ref())
	if b == 0 || vm.mem.Cell(mem.Ref(b)).Tag != value.TagBound {
		return 0
	}
	if vm.hostTrait(value.NewFunction(vm.readU32(b, value.BoundTargetOff))) != trait {
		return 0
	}
	return vm.readU32(b, value.BoundArgsOff)
}
