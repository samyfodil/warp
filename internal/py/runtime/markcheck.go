package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
)

// zzMarks copies the marks before a marking step, for zzMarkDiff, when the runtime checks its marks.
func (r *Runtime) zzMarks() (mem.Marks, []uint32) {
	if !r.zzMarkCheck {
		return mem.Marks{}, nil
	}
	return r.m.SaveMarks(), slices.Clone(r.tracer.Weak)
}

// zzMarkDiff is a test check after a marking step and its drain: from the marks before it (pre), it
// runs the step again with the tracer's kind rules off, so every Python value goes through Other,
// and panics if the two markings differ. It leaves the first marking in place.
func (r *Runtime) zzMarkDiff(pre mem.Marks, preWeak []uint32, step func()) {
	if !r.zzMarkCheck {
		return
	}
	fast, weak, rules := r.m.SaveMarks(), slices.Clone(r.tracer.Weak), r.tracer.KindRules()
	tab, other := r.tracer.TableEdges, r.tracer.OtherEdges
	r.m.RestoreMarks(pre)
	r.tracer.Weak = append(r.tracer.Weak[:0], preWeak...)
	var none [len(kindRules)]heap.KindRule
	r.tracer.SetKindRules(none)
	step()
	r.tracer.Drain()
	ref := r.m.SaveMarks()
	r.tracer.SetKindRules(rules)
	r.m.RestoreMarks(fast)
	r.tracer.Weak = weak
	r.tracer.TableEdges, r.tracer.OtherEdges = tab, other
	r.zzMarkChecks++
	if d := fast.Diff(ref); d != "" {
		panic("py: the kind rules marked differently from Other: " + d)
	}
}
