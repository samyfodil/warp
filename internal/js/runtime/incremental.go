package runtime

import (
	"fmt"
	"slices"
)

// Incremental marking (docs/83): a full collection's mark runs in steps at the safe points where a
// collection could run, between which the program runs, and the collection itself is left a final
// pause: the roots and the remembered cells again, what the steps left, and the sweep.

// WithIncrementalMarking makes full collections mark in steps (docs/83).
func WithIncrementalMarking() Option {
	return func(vm *VM) { vm.mem.SetIncremental(true) }
}

// incForTest and incVerifyForTest are the incremental setting of the VMs made from now on (tests):
// WithIncrementalMarking, and with every final pause checked (verifyMarking) and the sweep poisoning
// what it frees.
var incForTest, incVerifyForTest bool

// SetIncrementalForTest sets incForTest and incVerifyForTest, and returns the restore func.
func SetIncrementalForTest(on, verify bool) (restore func()) {
	oldOn, oldVerify := incForTest, incVerifyForTest
	incForTest, incVerifyForTest = on, verify
	return func() { incForTest, incVerifyForTest = oldOn, oldVerify }
}

// beginMarking starts an incremental mark at a safe point: the roots and what the sealed prefix's
// remembered cells hold are marked and scheduled, and the program runs on. Like a collection, it
// defers (false) while a parked lowered activation cannot be walked.
func (vm *VM) beginMarking() bool {
	vm.flushHost()
	vm.gcLowered = nil
	if vm.loweredDepth > 0 {
		ls, ok := vm.nat.ScanParked()
		if !ok {
			return false
		}
		vm.gcLowered = &ls
	}
	if vm.gcPrologue != nil {
		vm.gcPrologue()
	}
	// The observer hears the start of the mark as V8's hears its incremental marking start: a
	// collection of its own, around the roots' marking. The final pause is a full collection.
	if vm.gcObserver != nil {
		vm.gcObserver(true, GCIncrementalMarking)
		defer vm.gcObserver(false, GCIncrementalMarking)
	}
	// The censuses describe this mark's live set: the steps add to them, the final pause reconciles.
	vm.beginCensuses()
	vm.beginRealmMark(true)
	vm.mem.BeginMarking()
	vm.mem.BeginStep()
	vm.tracer.SetStepping(true)
	vm.markRootSet()
	vm.markRemembered()
	vm.tracer.EndStep()
	vm.tracer.SetStepping(false)
	vm.mem.EndStep()
	vm.gcLowered = nil
	vm.incMarks++
	return true
}

// markStep scans a step's budget of the mark's work at a safe point and reports whether none is left.
func (vm *VM) markStep() bool {
	budget := vm.mem.StepBudget()
	vm.mem.BeginStep()
	vm.tracer.SetStepping(true)
	done := vm.tracer.Step(budget)
	vm.tracer.EndStep()
	vm.tracer.SetStepping(false)
	vm.mem.EndStep()
	vm.incSteps++
	return done
}

// dropMarking abandons the mark in progress for a collection that marks afresh.
func (vm *VM) dropMarking() {
	vm.mem.DropMarking()
	vm.tracer.DropWork()
	vm.beginCensuses()
	vm.beginRealmMark(false)
}

// beginCensuses empties what a mark gathers as it goes: the SharedArrayBuffer and external buffer
// censuses and the weak tables it reached.
func (vm *VM) beginCensuses() {
	vm.sabCensusBegin()
	clear(vm.extCensus)
	vm.tracer.Weak = vm.tracer.Weak[:0]
}

// driven reports whether genCell's frame is being driven (genRoots, or a resume machine code made).
func (vm *VM) driven(genCell uint32) bool {
	return slices.Contains(vm.genRoots, genCell) || vm.genCallDriven(genCell)
}

// verifyMarking checks an incremental mark at its final pause (tests, incVerifyForTest), before the
// weak passes and the sweep: every cell a fresh marking from the roots reaches must be marked or
// pinned. A miss is a store into a cell a step scanned that skipped the barrier, or a root the
// final pause does not mark again.
func (vm *VM) verifyMarking() {
	c, bad := vm.tracer.VerifyMinor(vm.markRoots)
	if !bad {
		return
	}
	h := vm.mem.Cell(c)
	msg := fmt.Sprintf("js: incremental mark %d would free cell %d (tag %d, size %d), which the roots reach; marked holders:",
		vm.gcCycles, c, h.Tag, h.Size)
	for _, o := range vm.tracer.Holders(c, 4) {
		oh := vm.mem.Cell(o)
		msg += fmt.Sprintf(" %d (tag %d, flags %#x)", o, oh.Tag, oh.GCFlags)
	}
	panic(msg)
}
