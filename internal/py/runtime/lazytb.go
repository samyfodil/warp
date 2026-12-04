package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Lazy tracebacks. An exception caught in the frame that raised it, its traceback that frame's one
// entry, gets no traceback or frame object until something reads its __traceback__ (excField): its
// traceback field holds a mark naming the entry, kept in lazyTBs. The frame makes them before it
// stops running (popFrame) or suspends, so its frame object sees its locals as CPython's does, and
// the exception's death drops the entry.

const lazyTBMark = 1 << 62

// A lazy traceback may also have one callee entry, a function that raised and returned to the
// catching frame: its snapshot of locals moves out of the thread's pending ones into vals, which
// keep counted references until the traceback is made or the exception dies.
type lazyTB struct {
	exc    mem.Ref
	e      tbEntry
	callee tbEntry
	vals   []Value
}

func isLazyTB(v Value) bool { return v.Kind == model.KInt && v.Payload&lazyTBMark != 0 }

// lazyCatch is caught's path for an exception whose traceback can wait; false leaves it to
// materialize.
func (r *Runtime) lazyCatch(pe *PyError, exc Value) bool {
	top := len(r.frames) - 1
	if len(pe.TB) < 1 || len(pe.TB) > 2 || top < 0 || r.tracers != 0 {
		return false
	}
	e, f := pe.TB[len(pe.TB)-1], &r.frames[top]
	var callee tbEntry
	if len(pe.TB) == 2 {
		callee = pe.TB[0]
		if callee.code.Kind != 0 || callee.fobj.Kind != 0 || r.pendOf(callee) == nil || r.activationOf(callee.regs, callee.fi) >= 0 {
			return false
		}
	}
	if e.code.Kind != 0 || e.fobj.Kind != 0 || e.snap != 0 || e.regs == 0 || e.regs != f.frame || e.fi != f.fi || f.fobj.Kind != 0 {
		return false
	}
	ref := mem.Ref(exc.Payload)
	if r.heap.ReadCellValue(uint32(ref), leadOff(excTracebackF)).Pair()[0] != model.KNone {
		return false
	}
	r.implicitContext(pe, exc)
	i := len(r.lazyTBs)
	if n := len(r.lazyFree); n > 0 {
		i, r.lazyFree = r.lazyFree[n-1], r.lazyFree[:n-1]
	} else {
		r.lazyTBs = append(r.lazyTBs, lazyTB{})
	}
	l := &r.lazyTBs[i]
	l.exc, l.e, l.callee = ref, e, callee
	if callee.snap != 0 {
		l.vals = r.detachPend(callee, l.vals[:0])
	}
	f.lazyTB++
	r.heap.WriteCellValue(uint32(ref), leadOff(excTracebackF), Value{Kind: model.KInt, Payload: lazyTBMark | uint64(i)})
	pe.TB = nil
	return true
}

// dropLazy forgets lazy entry i.
func (r *Runtime) dropLazy(i int) {
	l := &r.lazyTBs[i]
	e := l.e
	for _, v := range l.vals {
		r.decRef(v)
	}
	*l = lazyTB{vals: l.vals[:0]}
	r.lazyFree = append(r.lazyFree, i)
	if j := r.activationOf(e.regs, e.fi); j >= 0 {
		r.frames[j].lazyTB--
	}
}

// forceTB makes the traceback exc's field marks (mark), and returns it.
func (r *Runtime) forceTB(ref mem.Ref, mark Value) Value {
	i := int(mark.Payload &^ lazyTBMark)
	l := &r.lazyTBs[i]
	e, callee := l.e, l.callee
	tb := []tbEntry{e}
	if callee.snap != 0 {
		callee.regs = 0
		r.attachPend(&callee, l.vals)
		l.vals = l.vals[:0]
		tb = []tbEntry{callee, e}
		e = tb[1]
	}
	r.dropLazy(i)
	r.heap.WriteCellValue(uint32(ref), leadOff(excTracebackF), None)
	if j := r.activationOf(e.regs, e.fi); j >= 0 && r.frames[j].fobj.Kind != 0 {
		tb[len(tb)-1].fobj = r.frames[j].fobj
	}
	held := len(r.roots)
	if err := r.materializeTB(&PyError{TB: tb}, ref); err != nil {
		r.dropRoots(held)
		return None
	}
	r.dropRoots(held)
	return r.heap.ReadCellValue(uint32(ref), leadOff(excTracebackF))
}

// forceLazyAt makes the tracebacks still waiting on stack entry top, which stops running.
func (r *Runtime) forceLazyAt(top int) {
	f := r.frames[top]
	for i := range r.lazyTBs {
		l := r.lazyTBs[i]
		if l.exc == 0 || l.e.regs != f.frame || l.e.fi != f.fi {
			continue
		}
		// The entry's exception is the cell whose field still marks it.
		if r.m.Cell(l.exc).Tag != value.TagObject {
			continue
		}
		if v := r.heap.ReadCellValue(uint32(l.exc), leadOff(excTracebackF)); isLazyTB(v) && int(v.Payload&^lazyTBMark) == i {
			r.forceTB(l.exc, v)
		}
	}
}

// excDied drops the lazy traceback of exception ref, which dies.
func (r *Runtime) excDied(ref mem.Ref) {
	if v := r.heap.ReadCellValue(uint32(ref), leadOff(excTracebackF)); isLazyTB(v) {
		r.dropLazy(int(v.Payload &^ lazyTBMark))
	}
}

// activationOf is the stack entry running function fi in registers regs, -1 when none does.
func (r *Runtime) activationOf(regs mem.Ref, fi int) int {
	for j := len(r.frames) - 1; j >= 0; j-- {
		if r.frames[j].frame == regs && r.frames[j].fi == fi {
			return j
		}
	}
	return -1
}

// detachPend moves callee's snapshot out of the thread's pending ones, appending its values to dst.
func (r *Runtime) detachPend(callee tbEntry, dst []Value) []Value {
	p := &r.pend[callee.snap-1]
	vs := r.pendVals[p.off : p.off+p.n]
	dst = append(dst, vs...)
	clear(vs)
	p.dead = true
	r.trimPend()
	return dst
}

// attachPend makes vals a pending snapshot of the thread again, entry e's.
func (r *Runtime) attachPend(e *tbEntry, vals []Value) {
	off := len(r.pendVals)
	r.pendVals = append(r.pendVals, vals...)
	r.pendNext++
	r.pend = append(r.pend, pendLocals{id: r.pendNext, off: off, n: len(vals)})
	e.snap, e.snapID = len(r.pend), r.pendNext
}
