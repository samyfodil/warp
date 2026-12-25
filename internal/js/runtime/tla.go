package runtime

// Top-level await (TLA). When a module body awaits at the top level, the compiler compiles its <main>
// as an async function (FuncProto.IsAsync, an OpGenStart after the declaration-instantiation prologue).
// Run drives it like any async call: a parked heap frame whose body can suspend at an await, with module
// evaluation modeled as a promise that the microtask loop drives to settlement. The settled value is the
// module's namespace (fulfilled) or the failure (rejected → a ThrownError, so the runner/host sees it
// exactly like a synchronous module throw).

import (
	"fmt"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// startAsyncMain begins evaluating the async entry function target (a module <main> with top-level
// await) without draining: it builds the parked frame, runs the declaration-instantiation prologue (an
// abrupt completion there rejects the evaluation promise, per async-function semantics), then advances to
// the first top-level await (which may suspend) or to completion. It returns the module's EVALUATION
// PROMISE — fulfilled with the namespace once the body completes, rejected on an uncaught throw — and the
// caller decides whether to block on it (runAsyncMain) or chain it (a dynamic import of an async module).
func (vm *VM) startAsyncMain(target uint32) (value.Value, uint32, error) {
	genCell, err := vm.suspendMainFrame(target)
	if err != nil {
		return value.Undefined, 0, err
	}
	prom, promCell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, 0, err
	}
	// A module's evaluation promise is the engine's own ([[TopLevelCapability]] / the async
	// evaluation's capability): every rejection of it is taken up by the engine — rethrown to an
	// importer, adopted by an import() promise, or returned to the host — so it is no rejection the
	// host's rejection tracker may hear of. Born handled, like performPromiseThen's derived promise.
	// Its body's return fulfills it as it is: an exported then is no thenable's.
	vm.mem.Cell(mem.Ref(promCell)).Aux |= value.PromHandledAux | value.PromPlainAux
	// Until advanceAsync's first reaction names it (ReactDerived) — or the caller stores it — this
	// promise lives ONLY in these Go locals, and runEntry + the body's synchronous first segment run
	// full JS below (the import prologue evaluates whole dependency graphs). Root it across that
	// window; same pattern and reason as makeAsync's livePromCells guard.
	vm.livePromCells = append(vm.livePromCells, promCell)
	defer func() { vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1] }()
	if eerr := vm.runEntry(genCell); eerr != nil {
		te, ok := eerr.(*ThrownError)
		if !ok {
			return value.Undefined, 0, eerr // engine fault
		}
		vm.rejectPromise(promCell, te.Value)
		return prom, promCell, nil
	}
	if aerr := vm.advanceAsync(genCell, promCell, value.Undefined, false, 0); aerr != nil {
		return value.Undefined, 0, aerr // engine fault
	}
	return prom, promCell, nil
}

// runAsyncMain evaluates a top-level-await module's <main> (the program entry) as an async function and
// blocks — draining the microtask queue — until its evaluation promise settles. Returns the fulfillment
// value (the namespace) or a *ThrownError carrying the rejection reason.
func (vm *VM) runAsyncMain() (value.Value, error) {
	_, promCell, err := vm.startAsyncMain(vm.fnRef(vm.curMid, 0))
	if err != nil {
		return value.Undefined, err
	}
	// Drive the event loop until the evaluation promise (and everything it awaited) settles. An empty
	// job queue is not the end of the loop: a module that awaits an Atomics.waitAsync has work pending
	// on the waiter table that nothing here can see, so the same alternation Run's drainAfterMain uses
	// applies — settle what is ready, and block on the table when nothing is. See drainAfterMain.
	for {
		if derr := vm.drainMicrotasks(); derr != nil {
			return value.Undefined, derr
		}
		if vm.readU32(promCell, value.PromStateOff) != value.PromisePending {
			break
		}
		n, serr := vm.settleReadyWaits()
		if serr != nil {
			return value.Undefined, serr
		}
		if n > 0 {
			continue
		}
		more, werr := vm.awaitAsyncWaits()
		if werr != nil {
			return value.Undefined, werr
		}
		if !more {
			break
		}
	}
	switch vm.readU32(promCell, value.PromStateOff) {
	case value.PromiseFulfilled:
		return vm.readCellValue(promCell, value.PromResultOff), nil
	case value.PromiseRejected:
		return value.Undefined, &ThrownError{Value: vm.readCellValue(promCell, value.PromResultOff)}
	default:
		// Pending after a full drain: the module awaited something that never settles (e.g. an unresolved
		// thenable) — a deadlock the spec leaves the module forever-pending; surface it as an engine error.
		return value.Undefined, fmt.Errorf("vm: top-level-await module never settled")
	}
}

// evaluateModuleAsync kicks off an imported async (top-level-await) module's evaluation and returns its
// evaluation PROMISE without draining — the importer's promise adopts it (resolvePromise), so the import
// settles only when the dependency's top-level awaits have all settled. The actual resumptions run on the
// caller's microtask drain; the dispatch loop restores the importer's module context (it saves/restores
// curMid and useModules from each frame's funcRef), so bouncing between importer and dependency is safe.
func (vm *VM) evaluateModuleAsync(mid int) (value.Value, error) {
	prom, _, err := vm.startAsyncMain(vm.fnRef(mid, 0))
	return prom, err
}

// suspendMainFrame builds the parked heap frame + generator cell for the entry function <main> (the async
// module main), the way suspendFrame does for an async call — but the entry takes no arguments, has no
// function value to capture, and binds `this` to undefined (module top-level this).
func (vm *VM) suspendMainFrame(target uint32) (uint32, error) {
	callee := vm.protoRef(target)
	frameCell, err := vm.mem.Alloc(value.TagFrame, frameSlots(callee)*uint32(mem.SlotSize))
	if err != nil {
		return 0, err
	}
	vm.writeThis(frameCell, callee.NumRegs, value.Undefined)                                                  // module top-level `this` is undefined
	if e := vm.installModuleFrameEnv(frameCell, callee, callee.NumRegs, int(vm.fnRefMid(target))); e != nil { // publish bindings to module.envRef
		return 0, e
	}
	vm.writeCallRecord(frameCell, callee.NumRegs, 0, 0, 0, 0)
	genCell, err := vm.mem.Alloc(value.TagGenerator, value.GenBodySize)
	if err != nil {
		return 0, err
	}
	vm.writeU32(genCell, value.GenStateOff, value.GenStart)
	vm.writeU32(genCell, value.GenPcOff, callee.Entry)
	vm.writeU32(genCell, value.GenFuncOff, target)
	vm.writeU32(genCell, value.GenFrameOff, uint32(frameCell))
	return genCell, nil
}
