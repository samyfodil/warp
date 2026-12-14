package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// collectCycles is the cycle collector's part of a collection, between its marking and its sweep, at
// a safe point where Python can run (docs/65 §5.1). Of the counted objects the marking left (U), the
// garbage is what nothing outside references: its weak references clear, its finalizers run, what a
// finalizer took back stays, a function among the rest is cleared as func_clear does, and the rest
// die together. Everything that still has a count is marked at the end. It reports whether Python
// code ran.
func (r *Runtime) collectCycles() bool {
	u, pinned, total := r.unreachable()
	// A minor collection counts the young objects alone: the long-lived total stays the last full one's.
	full := !r.m.Minor()
	if full {
		r.gcs.longTotal = total
	}
	if len(u) == 0 {
		return false
	}
	defer r.markLive(u, pinned)
	// CPython's unreachable set is what no reference from outside reaches, by counts. The rest of
	// U is referenced by what the marking cannot see; it lives, as do its weak references.
	g := r.garbageOf(u, false)
	if len(g) < len(u) {
		in := make(map[mem.Ref]bool, len(g))
		for _, c := range g {
			in[c] = true
		}
		outside := func() {
			for _, c := range u {
				if !in[c] {
					r.markCell(c)
				}
			}
		}
		pre, preWeak := r.zzMarks()
		outside()
		r.tracer.Drain()
		r.zzMarkDiff(pre, preWeak, outside)
	}
	if len(g) == 0 {
		return false
	}
	// What Python code could take out of the garbage uncounted lives through this sweep.
	markText := func(v value.Value) {
		switch v.Kind {
		case value.KindString, model.KBytes, value.KindBigInt:
			r.m.Mark(mem.Ref(v.Payload))
		}
	}
	for _, c := range g {
		r.forChildrenV(c, markText)
	}
	r.m.SetAllocBlack(true)
	defer r.m.SetAllocBlack(false)
	r.weakPass()
	r.collectGarbage(g)
	if full {
		r.gcs.longTotal = total - r.gcFound
	}
	return true
}

// collectGarbage is what the collector does with garbage g once its weak references are cleared:
// the callbacks of those that live run, then g's finalizers, then what they did not resurrect is
// cleared and dies. gcFound is what died.
func (r *Runtime) collectGarbage(g []mem.Ref) {
	r.weakCallbacks()
	for _, v := range r.unreachableFinalizers(g) {
		w := r.m.CellPrefixWord(mem.Ref(v.Payload))
		if *w&(rcFinalizer|rcFinalized|rcDead) != rcFinalizer {
			continue // an earlier finalizer let go of it, and it was finalized as it died
		}
		*w = *w&^rcFinalizer | rcFinalized
		if !r.weakListRemove(&r.delFinList, v) {
			r.weakListRemove(&r.agFinList, v)
		}
		r.callDel(v)
	}
	r.deaths()
	all := g
	g = r.garbageOf(g, true)
	// What a finalizer resurrected is not collected (CPython 3.12's final_unreachable).
	r.gcFound = len(g)
	if zzCycleTrace != nil {
		zzCycleTrace(r, "garbage after finalizers", g)
	}
	if r.gcs.debug&gcDebugSaveAll != 0 && r.gcs.garbage.Kind != 0 {
		kinds := map[mem.Ref]uint64{}
		r.kindsWithin(all, kinds)
		for _, c := range g {
			if k, ok := kinds[c]; ok && r.listAppend(mem.Ref(r.gcs.garbage.Payload), Value{Kind: k, Payload: uint64(c)}) != nil {
				break
			}
		}
		return
	}
	for _, c := range g {
		if r.isFuncObject(c) && *r.m.CellPrefixWord(c)&rcDead == 0 {
			if zzCycleTrace != nil {
				zzCycleTrace(r, "clearing function", []mem.Ref{c})
			}
			fn := Value{Kind: value.KindFunction, Payload: uint64(c)}
			// Held, as delete_garbage holds what it clears, until the deaths its clearing causes ran.
			r.incRef(fn)
			r.funcClear(fn)
			r.deaths()
			r.decRef(fn)
			r.deaths()
		}
	}
	r.killGroup(r.garbageOf(g, true))
	r.deaths()
	r.weakCallbacks()
}

// markCell marks the object at c and what it reaches.
func (r *Runtime) markCell(c mem.Ref) {
	switch r.m.Cell(c).Tag {
	case value.TagObject:
		r.tracer.MarkPush(value.NewObject(uint32(c)))
	case value.TagValueBox:
		r.tracer.MarkPush(value.NewBox(uint32(c)))
	default:
		r.tracer.MarkCell(uint32(c))
	}
}

// zzCycleTrace is a test hook: it sees the steps of collectCycles.
var zzCycleTrace func(r *Runtime, step string, cells []mem.Ref)

// unreachable is U: every counted object the marking left that has not died, in heap order; the
// pinned ones it left; and how many counted objects live in all. A minor collection's are the young
// ones' (mem.WalkCollected): an old object is marked.
func (r *Runtime) unreachable() (u, pinned []mem.Ref, total int) {
	return r.m.CountPrefixed(rcDead|rcImmortal, rcZero|rcWeak|rcFinalizer, rcOne, nil, nil)
}

// markLive is markCounted(false) at the end of a cycle collection, without a walk of the heap: what
// the marking left unmarked with a count, a place in the zero table, a weak reference or a finalizer
// is U or pinned, and nothing else gains one meanwhile (nothing counted or rooted reaches the rest,
// and what the collection allocates is born marked).
func (r *Runtime) markLive(u, pinned []mem.Ref) {
	mark := func() {
		for _, set := range [][]mem.Ref{u, pinned} {
			for _, c := range set {
				if w := *r.m.CellPrefixWord(c); !r.m.IsMarked(c) && w&rcDead == 0 &&
					(w >= rcOne || w&(rcZero|rcWeak|rcFinalizer|rcFrozen) != 0) {
					r.markCell(c)
				}
			}
		}
	}
	pre, preWeak := r.zzMarks()
	mark()
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, mark)
}

// liveCounted says whether prefix word w is a counted object's that has not died: one with a count,
// a place in the zero table, a weak reference or a finalizer.
func liveCounted(w uint64) bool {
	return w&(rcDead|rcImmortal) == 0 && (w >= rcOne || w&(rcZero|rcWeak|rcFinalizer) != 0)
}

// unreachableFinalizers is the objects of U with a finalizer that has not run, in heap order. Their
// values come from the finalizer lists, which it reads only when U holds one.
func (r *Runtime) unreachableFinalizers(u []mem.Ref) []Value {
	due := r.finDue[:0]
	for _, c := range u {
		if *r.m.CellPrefixWord(c)&(rcFinalizer|rcFinalized|rcDead) == rcFinalizer {
			due = append(due, c)
		}
	}
	r.finDue = due
	if len(due) == 0 {
		return nil
	}
	if !slices.IsSorted(due) {
		slices.Sort(due)
	}
	out := make([]Value, len(due))
	for _, l := range []weakList{r.delFinList, r.agFinList} {
		if l.cell == 0 {
			continue
		}
		for i := range l.n {
			o := r.elemAt(l.cell, i)
			if o.IsMissing() {
				continue
			}
			if j, ok := slices.BinarySearch(due, mem.Ref(o.Payload)); ok {
				out[j] = o
			}
		}
	}
	return slices.DeleteFunc(out, func(v Value) bool { return v.Payload == 0 })
}

// garbageOf is what of set nothing outside it references, by counts: a member whose count exceeds
// the references the other members hold is referenced from outside, and so is what it reaches, as
// is a member the exception being raised holds and, with pending, one whose
// finalizer has not run. Members that died are left out.
//
// While it runs, as CPython keeps gc_refs in the object header, each member's prefix word holds its
// index and rcInSet; the words are put back before it returns, and nothing it calls reads them.
func (r *Runtime) garbageOf(set []mem.Ref, pending bool) []mem.Ref {
	held := r.heldRefs()
	b := &r.gcScratch
	b.live, b.saved, b.ext, b.reached, b.work = b.live[:0], b.saved[:0], b.ext[:0], b.reached[:0], b.work[:0]
	for _, c := range set {
		if *r.m.CellPrefixWord(c)&rcDead == 0 {
			b.live = append(b.live, c)
		}
	}
	for i, c := range b.live {
		w := r.m.CellPrefixWord(c)
		b.saved = append(b.saved, *w)
		b.ext = append(b.ext, int(*w/rcOne))
		b.reached = append(b.reached, false)
		*w = uint64(i)<<16 | rcInSet | uint64(mem.TagPrefix)
	}
	member := func(v Value) (int, bool) {
		k, ok := counted(v)
		if !ok {
			return 0, false
		}
		if w := *r.m.CellPrefixWord(k); w&rcInSet != 0 {
			return int(w >> 16), true
		}
		return 0, false
	}
	external := func(v value.Value) {
		if j, in := member(v); in {
			b.ext[j]--
		}
	}
	for _, c := range b.live {
		r.forChildrenV(c, external)
	}
	reach := func(j int) {
		if !b.reached[j] {
			b.reached[j] = true
			b.work = append(b.work, j)
		}
	}
	for i := range b.live {
		if b.ext[i] > 0 || pending && b.saved[i]&rcFinalizer != 0 {
			reach(i)
		}
	}
	for _, h := range held {
		if w := *r.m.CellPrefixWord(h); w&rcInSet != 0 {
			reach(int(w >> 16))
		}
	}
	reachChild := func(v value.Value) {
		if j, in := member(v); in {
			reach(j)
		}
	}
	for len(b.work) > 0 {
		i := b.work[len(b.work)-1]
		b.work = b.work[:len(b.work)-1]
		r.forChildrenV(b.live[i], reachChild)
	}
	var g []mem.Ref
	for i, c := range b.live {
		*r.m.CellPrefixWord(c) = b.saved[i]
		if !b.reached[i] {
			g = append(g, c)
		}
	}
	return g
}

// gcScratch is garbageOf's buffers, kept from one collection to the next.
type gcScratch struct {
	live    []mem.Ref
	saved   []uint64
	ext     []int
	reached []bool
	work    []int
}

// killGroup is the death of objects that only reference each other: each dies, its weak references
// clear, and each lets go of what it references outside the group.
func (r *Runtime) killGroup(g []mem.Ref) {
	gm := r.takeGroupMaps()
	defer r.putGroupMaps(gm)
	in := gm.in
	for _, c := range g {
		in[c] = true
	}
	// A view among them releases its export first, as memory_dealloc does; a member is a view when
	// the others hold it as one.
	r.kindsWithin(g, gm.kinds)
	r.zeroKinds(in, gm.kinds)
	for c, k := range gm.kinds {
		switch {
		case !in[c]:
		case k == model.KMemView:
			r.mvRelease(Value{Kind: model.KMemView, Payload: uint64(c)})
		case k == model.KGen || k == model.KCoro || k == model.KAsyncGen:
			r.genDied(Value{Kind: k, Payload: uint64(c)})
		case k == model.KExc:
			r.excDied(c)
		case k == model.KObj:
			r.hostHeldDied(c)
		}
		// A dict that outlives its instance takes its attributes; one among them dies with it.
		if in[c] && (k == model.KObj || k == model.KExc) {
			if d, ok := r.dictView(c); ok && !in[d] {
				r.dictOwnerDied(c)
			}
		}
	}
	for _, c := range g {
		w := r.m.CellPrefixWord(c)
		if *w&rcWeak != 0 {
			r.clearWeak(c)
		}
		*w = *w&^rcZero | rcDead
		r.gcs.died++
		if r.subclasses != nil || r.ctors != nil {
			r.dropSubclasses(Value{Kind: model.KClass, Payload: uint64(c)})
		}
	}
	var owner mem.Ref
	release := func(x value.Value) {
		v := x
		if k, ok := counted(v); ok && !in[k] {
			r.releaseChild(owner, v)
		}
	}
	for _, owner = range g {
		r.forChildrenV(owner, release)
	}
}

// groupMaps are a dying group's members and the kinds they are referenced by (killGroup), kept on
// the Runtime for the next group.
type groupMaps struct {
	in    map[mem.Ref]bool
	kinds map[mem.Ref]uint64
}

// groupMapsKeep is the most members of a group whose maps are kept: clearing a map costs its size.
const groupMapsKeep = 1 << 12

func (r *Runtime) takeGroupMaps() *groupMaps {
	if n := len(r.groupFree); n > 0 {
		gm := r.groupFree[n-1]
		r.groupFree = r.groupFree[:n-1]
		return gm
	}
	return &groupMaps{in: map[mem.Ref]bool{}, kinds: map[mem.Ref]uint64{}}
}

func (r *Runtime) putGroupMaps(gm *groupMaps) {
	if len(gm.in) > groupMapsKeep || len(gm.kinds) > groupMapsKeep {
		return
	}
	clear(gm.in)
	clear(gm.kinds)
	r.groupFree = append(r.groupFree, gm)
}

// kindsWithin puts in kinds the kind each member of set is referenced by from the others.
func (r *Runtime) kindsWithin(set []mem.Ref, kinds map[mem.Ref]uint64) {
	note := func(x value.Value) {
		if k, ok := counted(x); ok {
			kinds[k] = x.Kind
		}
	}
	for _, c := range set {
		r.forChildrenV(c, note)
	}
}

// zeroKinds adds the kinds of the members of in that no other member references: such a member has
// a count of zero and waits in a zero table, whose entry is the value it dies as. Without its kind,
// killGroup would skip its death (an exception's lazy traceback would outlive it).
func (r *Runtime) zeroKinds(in map[mem.Ref]bool, kinds map[mem.Ref]uint64) {
	note := func(vs []Value) {
		for _, v := range vs {
			if c, ok := counted(v); ok && in[c] {
				if _, known := kinds[c]; !known {
					kinds[c] = v.Kind
				}
			}
		}
	}
	note(r.zero)
	note(r.zeroOrphans)
	for _, t := range r.threads {
		if t != r.cur {
			note(t.zero)
		}
	}
}

// isFuncObject says whether the cell at c is a function object: an object whose internal cell is a
// function cell.
func (r *Runtime) isFuncObject(c mem.Ref) bool {
	if r.m.Cell(c).Tag != value.TagObject {
		return false
	}
	in := r.heap.ObjInternal(uint32(c))
	return in != 0 && r.m.Cell(mem.Ref(in)).Tag == value.TagFuncCell
}

// funcClear is Objects/funcobject.c's func_clear for the collector: the function lets go of its
// module, doc, defaults, attributes, annotations and type parameters, and its name and qualname
// become empty. Its code, globals, builtins and closure stay, so a call of it stays safe.
func (r *Runtime) funcClear(fn Value) {
	empty, err := r.newStr("")
	if err != nil {
		return
	}
	for _, p := range []struct {
		name string
		v    Value
	}{{fnAttrProps["__name__"], empty}, {fnAttrProps["__qualname__"], empty}, {fnAttrProps["__module__"], None},
		{fnAttrProps["__doc__"], None}, {pkDefaults, None}, {pkKwDefaults, None}, {pkAnnotations, None}} {
		if r.setFnProp(fn, p.name, p.v) != nil {
			return
		}
	}
	if _, ok := r.fnProp(fn, pkDict); ok {
		d, err := r.newDict()
		if err != nil || r.setFnProp(fn, pkDict, d) != nil {
			return
		}
	}
	if _, ok := r.fnProp(fn, pkTypeParams); ok {
		t, err := r.newTuple(nil)
		if err != nil {
			return
		}
		r.setFnProp(fn, pkTypeParams, t)
	}
}

// markCounted marks every object that still has a count, a place in the zero table, a weak reference
// or a finalizer, with what it reaches; with frozenOnly, the objects gc.freeze() keeps.
func (r *Runtime) markCounted(frozenOnly bool) {
	mark := func() {
		r.m.WalkCollected(func(ref mem.Ref, h *mem.CellHeader) bool {
			if h.Tag == mem.TagFree || r.m.IsMarked(ref) {
				return true
			}
			w := *r.m.CellPrefixWord(ref)
			if frozenOnly && w&rcFrozen == 0 {
				return true
			}
			if w&rcDead == 0 && (w >= rcOne || w&(rcZero|rcWeak|rcFinalizer|rcFrozen) != 0) {
				r.markCell(ref)
			}
			return true
		})
	}
	pre, preWeak := r.zzMarks()
	mark()
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, mark)
}
