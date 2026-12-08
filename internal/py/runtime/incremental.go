package runtime

import "fmt"

// Incremental marking (docs/83): a full collection's mark runs in steps at the safe points where the
// heap's pressure asks for a collection, between which the program runs, and the collection itself is
// left a final pause: what the steps left, the roots and the remembered cells the mark reached
// again, the counts' marks and the sweep. The old generation's marks stay what the program reads
// between steps (mem's spare bitmap), and the generations' collections by counts (collectYoung) run
// between them as before: a count's death frees a cell with its marks. A counted object stored into a
// cell a step scanned skips the barrier, as into any old cell; its count keeps it at the final pause
// (collectCycles, markCounted).

// incForTest and incVerifyForTest are the incremental setting of the runtimes made from now on
// (tests): Options.IncrementalMarking, and with every final pause checked (verifyMarking).
var incForTest, incVerifyForTest bool

// incStepBudgetForTest, when not 0, is every step's budget in cell bytes.
var incStepBudgetForTest uintptr

// SetIncrementalForTest sets incForTest, incVerifyForTest and incStepBudgetForTest, and returns the
// restore func.
func SetIncrementalForTest(on, verify bool, stepBudget uintptr) (restore func()) {
	oldOn, oldVerify, oldBudget := incForTest, incVerifyForTest, incStepBudgetForTest
	incForTest, incVerifyForTest, incStepBudgetForTest = on, verify, stepBudget
	return func() { incForTest, incVerifyForTest, incStepBudgetForTest = oldOn, oldVerify, oldBudget }
}

// beginMarking starts an incremental mark at a safe point: the roots are marked and scheduled, and
// the program runs on. Whether the mark has a unit pass is decided here: its roots leave the added
// units' pools to it.
func (r *Runtime) beginMarking() {
	r.incUnitPass = r.unitPassDue()
	r.m.BeginMarking()
	r.m.BeginStep()
	r.tracer.SetStepping(true)
	r.tracer.Other = r.markValue
	r.markRoots(r.incUnitPass)
	r.tracer.EndStep()
	r.tracer.SetStepping(false)
	r.m.EndStep()
	r.incMarks++
}

// markStep scans a step's budget of the mark's work and reports whether none is left.
func (r *Runtime) markStep() bool {
	budget := incStepBudgetForTest
	if budget == 0 {
		budget = r.m.StepBudget()
	}
	r.m.BeginStep()
	r.tracer.SetStepping(true)
	r.tracer.Other = r.markValue
	done := r.tracer.Step(budget)
	r.tracer.EndStep()
	r.tracer.SetStepping(false)
	r.m.EndStep()
	r.incSteps++
	return done
}

// dropMarking abandons the mark in progress for a collection that marks afresh.
func (r *Runtime) dropMarking() {
	r.m.DropMarking()
	r.tracer.DropWork()
}

// verifyMarking checks an incremental mark at its final pause (tests, incVerifyForTest), after the
// counts' marks and before the sweep: every cell a fresh marking from the roots reaches must be
// marked or pinned. A miss is a store into a cell a step scanned that skipped the barrier, or a root
// the final pause does not mark again.
func (r *Runtime) verifyMarking(roots func()) {
	if c, ok := r.tracer.VerifyMinor(roots); ok {
		panic(fmt.Sprintf("py: incremental mark %d would free cell %d (tag %d) the roots reach, held by%s",
			r.incMarks, c, r.m.Cell(c).Tag, r.youngHolders(c)))
	}
}
