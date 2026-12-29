package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// A Go function that recovers a panic out of the Python it called, or a recover around a facade
// call, skips the ends of the frames the panic unwound. The end of a call of a Go function puts the
// thread back where the call found it when that panic left it elsewhere.
//
// A call of a Go function takes only a HostMark: nothing of the thread's Python state can differ at
// its end unless it entered Python, and the rest of what it found is recorded before it first does
// (Reentered). pyThread.hostDepth is even while the innermost such call has not, odd once it has, and
// 0 with none under way.

// HostMark is what a call of a Go function takes at its start: the depth it found, and the lengths a
// Go function it calls directly can leave long with no Python entered.
type HostMark struct{ depth, roots, args int }

// hostFound is what a call of a Go function at depth found, recorded by its first entry into Python.
type hostFound struct {
	depth, frames, kwn, cells, cDepth, tracing, imports, pend int
	sp                                                        mem.Ref
}

// deeper is the depth of a call of a Go function made at depth d.
func deeper(d int) int { return (d | 1) + 1 }

// markHost is the start of a call of a Go function.
func (r *Runtime) markHost() HostMark {
	t := r.cur
	m := HostMark{t.hostDepth, len(r.roots), len(t.args)}
	t.hostDepth = deeper(m.depth)
	return m
}

// hostReturned is the end of the call m marked, but for the roots it held.
func (r *Runtime) hostReturned(m HostMark) {
	t := r.cur
	if t.hostDepth != deeper(m.depth) {
		r.hostEnded(t, m)
	}
	t.hostDepth = m.depth
}

// Reentered is called before Go code that a Go function's call runs enters Python.
func (r *Runtime) Reentered() {
	if t := r.cur; t.hostDepth != 0 && t.hostDepth&1 == 0 {
		r.recordFound(t)
	}
}

func (r *Runtime) recordFound(t *pyThread) {
	n := len(t.found)
	if n == cap(t.found) {
		t.found = slices.Grow(t.found, 1)
	}
	t.found = t.found[:n+1]
	// Field by field: an appended literal is built aside and copied, on every callback.
	f := &t.found[n]
	f.depth, f.frames, f.kwn, f.cells = t.hostDepth, len(r.frames), len(t.kwn), len(r.cells)
	f.cDepth, f.tracing, f.imports, f.pend = t.cDepth, t.tracing, len(t.imports), len(r.pend)
	f.sp = mem.Ref(r.m.ReadUint64(mem.HdrStackSP))
	t.hostDepth++
}

// hostEnded is hostReturned of a call that entered Python, or under which a panic skipped the ends of
// deeper calls. The lowest record at or past its depth is what it found: whichever call made it, no
// Python ran in between that did not return.
func (r *Runtime) hostEnded(t *pyThread, m HostMark) {
	d := deeper(m.depth)
	n := len(t.found)
	for n > 0 && t.found[n-1].depth >= d {
		n--
	}
	// A call that entered Python and saw it all return has nothing to put back.
	returned := t.hostDepth == d+1
	t.hostDepth = m.depth
	if n < len(t.found) {
		f := t.found[n]
		t.found = t.found[:n]
		// A panic no deeper call's end tells of, as one out of a writer, leaves only frames.
		if returned && len(r.frames) <= f.frames {
			return
		}
		r.cutArgs(t, m.args)
		r.unwindHost(t, f, d)
	} else {
		r.cutArgs(t, m.args)
	}
}

func (r *Runtime) cutArgs(t *pyThread, n int) {
	if len(t.args) > n {
		clear(t.args[n:])
		t.args = t.args[:n]
	}
}

// unwindHost ends what a panic skipped past the call at depth d that found f: the frames, the
// generator steps they ran and what the calls under way kept on the thread.
func (r *Runtime) unwindHost(t *pyThread, f hostFound, d int) {
	for len(r.frames) > f.frames {
		r.unwindFrame(t)
	}
	// Go's entries into machine code push a frame with no record.
	if mem.Ref(r.m.ReadUint64(mem.HdrStackSP)) > f.sp {
		r.m.PopFrame(f.sp)
	}
	t.kwn, r.cells = t.kwn[:min(len(t.kwn), f.kwn)], r.cells[:min(len(r.cells), f.cells)]
	t.cDepth, t.tracing = f.cDepth, f.tracing
	// The snapshots of the errors the unwound frames were raising.
	r.dropPending(f.pend)
	// Those the unwound calls held: other threads' and outer calls' stay.
	r.flying = slices.DeleteFunc(r.flying, func(fl flight) bool { return fl.t == t && fl.depth >= d })
	// Last: letting a module lock go runs Python.
	for len(t.imports) > f.imports {
		r.leaveImport(len(t.imports) - 1)
	}
}

// unwindFrame ends the top frame as one an exception leaves does: a generator it runs is finished.
func (r *Runtime) unwindFrame(t *pyThread) {
	top := len(r.frames) - 1
	f := r.frames[top]
	if f.jumping {
		delete(r.jumpHS, top)
	}
	if f.inGen {
		// A level runParked parked: the registers are the generator's own.
		l := t.parked[len(t.parked)-1]
		t.parked = t.parked[:len(t.parked)-1]
		r.endGen(l.ref, l.regs)
		r.releaseRecord(&r.frames[top])
		r.frames = r.frames[:top]
		for i := range int(r.fn(l.fi).NumRegs) {
			r.set(l.regs, i, Value{})
		}
		return
	}
	for i := len(r.genLive) - 1; i >= 0; i-- {
		if l := r.genLive[i]; l.frame == f.frame {
			if l.ag != 0 {
				r.setAgFlag(Value{Kind: model.KAsyncGen, Payload: uint64(l.ag)}, agRunning, false)
			}
			r.endGen(l.cell, f.frame)
			break
		}
	}
	r.popFrame(f.frame)
}

// endGen ends the step of generator ref running in frame, finishing it.
func (r *Runtime) endGen(ref, frame mem.Ref) {
	r.genStopped(ref, frame)
	r.setGenState(ref, genDone)
}

// unwindIdle is unwindHost for a panic that left the facade call: the thread goes back to idle.
func (r *Runtime) unwindIdle(t *pyThread) {
	t.hostDepth, t.found = 0, t.found[:0]
	r.cutArgs(t, 0)
	r.unwindHost(t, hostFound{sp: r.entrySP}, 0)
}

// Alone reports that no thread but the one running exists.
func (r *Runtime) Alone() bool { return len(r.threads) == 1 }
