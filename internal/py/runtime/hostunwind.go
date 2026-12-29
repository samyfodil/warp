package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// A Go function that recovers a panic out of the Python it called, or a recover around a facade
// call, skips the ends of the frames the panic unwound. Each call of a Go function marks where it
// found the running thread, and its end puts the thread back there when the mark is not met: a
// deeper Go function's call never ended, or frames are left.

// HostMark is where a call of a Go function found the running thread.
type HostMark struct {
	t                    *pyThread
	depth, roots, frames int
	// 32-bit: every call of a Go function writes a mark.
	args, kwn, cells, cDepth, tracing, imports, pend int32
	sp                                               mem.Ref
}

// markHost is the start of a call of a Go function.
func (r *Runtime) markHost(m *HostMark) {
	t := r.cur
	t.hostDepth++
	m.t, m.depth, m.roots, m.frames = t, t.hostDepth, len(r.roots), len(r.frames)
	m.args, m.kwn, m.cells = int32(len(t.args)), int32(len(t.kwn)), int32(len(r.cells))
	m.cDepth, m.tracing, m.imports = int32(t.cDepth), int32(t.tracing), int32(len(t.imports))
	m.pend, m.sp = int32(len(r.pend)), mem.Ref(r.m.ReadUint64(mem.HdrStackSP))
}

// hostReturned is the end of the call m marked, but for the roots it held.
func (r *Runtime) hostReturned(m *HostMark) {
	if m.t.hostDepth != m.depth || len(r.frames) != m.frames {
		r.unwindHost(m)
	} else {
		m.t.hostDepth--
	}
}

// unwindHost ends what a panic skipped past m: the frames, the generator steps they ran and what
// the calls under way kept on the thread.
func (r *Runtime) unwindHost(m *HostMark) {
	t := m.t
	t.hostDepth = m.depth - 1
	for len(r.frames) > m.frames {
		r.unwindFrame(t)
	}
	// Go's entries into machine code push a frame with no record.
	if mem.Ref(r.m.ReadUint64(mem.HdrStackSP)) > m.sp {
		r.m.PopFrame(m.sp)
	}
	if len(t.args) > int(m.args) {
		clear(t.args[m.args:])
		t.args = t.args[:m.args]
	}
	t.kwn, r.cells = t.kwn[:m.kwn], r.cells[:m.cells]
	t.cDepth, t.tracing = int(m.cDepth), int(m.tracing)
	// The snapshots of the errors the unwound frames were raising.
	r.dropPending(int(m.pend))
	// Those the unwound calls held: other threads' and outer calls' stay.
	r.flying = slices.DeleteFunc(r.flying, func(fl flight) bool { return fl.t == t && fl.depth >= m.depth })
	// Last: letting a module lock go runs Python.
	for len(t.imports) > int(m.imports) {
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
	r.unwindHost(&HostMark{t: t, sp: r.entrySP})
	t.hostDepth = 0
}

// Alone reports that no thread but the one running exists.
func (r *Runtime) Alone() bool { return len(r.threads) == 1 }
