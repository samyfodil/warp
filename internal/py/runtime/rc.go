package runtime

import (
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Reference counts (docs/65). Every Python object's cell has a prefix word (mem.SetCellPrefix): its low
// byte is mem.TagPrefix, bits 8-15 are the flags below, bits 16-63 the count of the references held
// in arena slots and owned Go roots.
const (
	rcImmortal  = 1 << 8  // never counted (builtin types, interned strings, constants)
	rcDead      = 1 << 9  // died by count; the next sweep reclaims it
	rcZero      = 1 << 10 // queued in the zero table
	rcWeak      = 1 << 11 // a weak reference names it
	rcFinalizer = 1 << 12 // it has a finalizer to run first (__del__, a suspended generator)
	rcFinalized = 1 << 13 // its finalizer ran (PEP 442; gc.is_finalized)
	rcFrozen    = 1 << 14 // gc.freeze() keeps it: the collector treats it as a root
	rcInSet     = 1 << 15 // garbageOf's scratch: the word holds the member's index above 16
	rcOne       = 1 << 16
)

// zzRCCheck, set by a test, runs before each death point (the counts oracle, rc_oracle_test.go).
var zzRCCheck func(*Runtime)

// zzRCUnder is a test hook: it sees the value whose count would go below zero.
var zzRCUnder func(*Runtime, Value)

// counted is the cell whose count v's reference is part of: a kind model.CountedLow or model.CountedHigh
// lists, with a payload other than 0. Strings, bytes and big ints are not counted: they hold no weak
// references and run no finalizer, so their death cannot be observed; they are reclaimed by the sweep.
func counted(v Value) (mem.Ref, bool) {
	k := v.Kind
	if k < 64 {
		return mem.Ref(v.Payload), uint64(model.CountedLow)>>k&1 != 0 && v.Payload != 0
	}
	k -= 0x80
	return mem.Ref(v.Payload), k < 64 && uint64(model.CountedHigh)>>k&1 != 0 && v.Payload != 0
}

// mayCount is false for a kind no value of which holds a counted reference (counted, without its
// payload test); kinds from 64 to 0x80 hold none and may answer true.
func mayCount(k uint64) bool { return k >= 0x80 || model.CountedLow>>(k&63)&1 != 0 }

// incRef counts one more reference to v's object. A dead object counted again comes back: its
// death had no effect anyone sees (deaths), so undoing it is reviving what it held.
func (r *Runtime) incRef(v Value) {
	c, ok := counted(v)
	if !ok {
		return
	}
	w := r.m.CellPrefixWord(c)
	if *w&(rcImmortal|rcDead) == 0 {
		*w += rcOne
		return
	}
	if *w&rcImmortal == 0 {
		r.revive(c)
	}
}

// revive brings the dead object at c back with one reference, and with it each dead object it holds.
func (r *Runtime) revive(c mem.Ref) {
	work := []mem.Ref{c}
	for len(work) > 0 {
		c := work[len(work)-1]
		work = work[:len(work)-1]
		if r.zzFreed[c] {
			panic("py: a reference revived an object freed at count zero")
		}
		*r.m.CellPrefixWord(c) = *r.m.CellPrefixWord(c)&^rcDead + rcOne
		if r.m.Generational() {
			r.m.MakeOld(c) // unmarked as it died (forgetDead)
		}
		r.m.Barrier(c) // what it holds without a count was forgotten as it died
		r.relinkDict(c)
		r.forChildren(c, func(v Value) {
			k, ok := counted(v)
			if !ok {
				return
			}
			w := r.m.CellPrefixWord(k)
			switch {
			case *w&rcImmortal != 0:
			case *w&rcDead != 0:
				work = append(work, k)
			default:
				*w += rcOne
			}
		})
	}
}

// decRef counts one reference to v's object fewer; at zero the object waits in the zero table for
// the next death point.
func (r *Runtime) decRef(v Value) {
	c, ok := counted(v)
	if !ok {
		return
	}
	w := r.m.CellPrefixWord(c)
	if *w&rcImmortal == 0 && *w >= 2*rcOne {
		*w -= rcOne
		return
	}
	r.decRefLast(v, w)
}

// decRefLast is decRef of an immortal object or of a reference that may be its object's last.
func (r *Runtime) decRefLast(v Value, w *uint64) {
	if *w&rcImmortal != 0 {
		return
	}
	if *w < rcOne {
		if zzRCUnder != nil {
			zzRCUnder(r, v)
		}
		panic("py: a reference count went below zero")
	}
	*w -= rcOne
	if *w&rcZero == 0 {
		*w |= rcZero
		r.zero = append(r.zero, Value{Kind: v.Kind, Payload: v.Payload})
	} else {
		r.zeroDue = true // a kept entry's count went up and back to zero
	}
}

// recount is one counted store: the slot's old value is replaced by v. Most stores replace an
// uncounted value (an int, None, a string) or store one, and call neither.
func (r *Runtime) recount(old, v Value) {
	if _, ok := counted(v); ok {
		r.incRef(v)
	}
	if _, ok := counted(old); ok {
		r.decRef(old)
	}
}

// refCount is the count of v's object, and whether it is counted at all.
func (r *Runtime) refCount(v Value) (uint64, bool) {
	c, ok := counted(v)
	if !ok {
		return 0, false
	}
	w := *r.m.CellPrefixWord(c)
	if w&rcImmortal != 0 {
		return 0, false
	}
	return w >> 16, true
}

// deaths runs at a death point. Each object of the zero table whose count is still zero dies, and
// what it held counts one reference fewer, which can queue more. One the exception being raised or a
// queued finalizer still holds is not dead: it stays queued for the next death point.
// A death a holder nothing counts makes early has no effect anyone sees, and incRef undoes it. Two
// deaths are seen: an object with a finalizer (__del__, a suspended generator) runs it first, and one
// with weak references has them cleared and their callbacks run.
func (r *Runtime) deaths() {
	if r.inDeaths {
		if r.finThread != r.cur {
			return
		}
	} else {
		r.inDeaths = true
		defer func() { r.inDeaths = false }()
	}
	r.zeroDue = false
	var held []mem.Ref
	var heldSet map[mem.Ref]bool
	heldDone, scans := false, 0
	// A few held values are searched; many get a set.
	isHeld := func(c mem.Ref) bool {
		if len(held) <= 64 {
			return slices.Contains(held, c)
		}
		if heldSet == nil {
			heldSet = make(map[mem.Ref]bool, len(held))
			for _, h := range held {
				heldSet[h] = true
			}
		}
		return heldSet[c]
	}
	floor := r.zeroFloor
	var keep []Value
	if floor == 0 {
		keep = r.keepBuf[:0]
	}
	// Objects die in the order their counts reached zero, each with what its death lets go of before
	// the next, as CPython's decrefs run tp_finalize and dealloc on the spot: the list is a stack whose
	// top is the oldest, and what one death adds goes on top, oldest first.
	slices.Reverse(r.zero[floor:])
	for len(r.zero) > floor {
		v := r.zero[len(r.zero)-1]
		r.zero = r.zero[:len(r.zero)-1]
		n0 := len(r.zero)
		c, _ := counted(v)
		w := r.m.CellPrefixWord(c)
		if *w >= rcOne || *w&(rcDead|rcImmortal) != 0 {
			*w &^= rcZero
			continue
		}
		var h bool
		if !heldDone && scans < 4 {
			// An entry or two are looked for directly; past that, the list of what is held is
			// made once.
			scans++
			h = r.heldBy(c)
		} else {
			if !heldDone {
				heldDone = true
				held = r.heldRefs()
			}
			h = isHeld(c)
		}
		if h {
			keep = append(keep, v)
			continue
		}
		if *w&rcFinalizer != 0 {
			// PEP 442: the finalizer runs first, once, with the object alive; it dies after unless
			// the finalizer made something hold it again. What dies while it runs dies before it.
			*w = *w&^(rcZero|rcFinalizer) | rcFinalized
			if !r.weakListRemove(&r.delFinList, v) {
				r.weakListRemove(&r.agFinList, v)
			}
			mark := len(r.roots)
			r.hold(v) // alive, counted and rooted, while its finalizer runs
			r.runFinalizer(v, n0)
			r.dropRoots(mark)
			held, heldDone, heldSet, scans = nil, false, nil, 0 // the finalizer ran code: what holds what is to be seen again
			slices.Reverse(r.zero[n0:])
			continue
		}
		if *w&rcWeak != 0 {
			r.clearWeak(c)
		}
		*w = *w&^rcZero | rcDead
		if r.m.Generational() {
			r.forgetDead(c)
		}
		r.gcs.died++
		switch v.Kind {
		case model.KClass:
			r.dropSubclasses(v)
		case model.KMemView:
			r.mvRelease(v) // memory_dealloc releases the view's export
		case model.KGen, model.KCoro, model.KAsyncGen:
			r.genDied(v)
		case model.KExc:
			r.excDied(mem.Ref(v.Payload))
			r.dictOwnerDied(c)
		case model.KWeakRef:
			r.weakDied(v)
		case model.KObj:
			if b := r.instBase(c); b.Kind == model.KWeakRef && r.weakOwner(b) == v {
				r.weakOwnerDied(b)
			}
			r.hostHeldDied(c)
			r.dictOwnerDied(c)
		}
		if r.releaseVisit == nil {
			r.releaseVisit = func(v value.Value) { r.releaseChild(r.dying, v) }
		}
		r.dying = c
		r.forChildrenV(c, r.releaseVisit)
		if freedAtZero(v.Kind) && !r.collecting {
			r.freeDead(v)
		}
		// A list or a tuple lets go of its items last first (list_dealloc, tupledealloc); the
		// walk visits them first first.
		if v.Kind != model.KList && v.Kind != model.KTuple {
			slices.Reverse(r.zero[n0:])
		}
	}
	r.zero = append(r.zero, keep...)
	if floor == 0 {
		r.keepBuf = keep[:0]
	}
	r.zeroKept, r.zeroRoots = len(r.zero), len(r.roots)
	if len(r.m.Births()) >= r.gcs.birthsCap {
		r.compactBirths()
	}
	r.weakCallbacks()
}

// runFinalizer runs v's finalizer from the death point that found it dead, the zero table's first n
// entries waiting: what dies while it runs dies there, at the finalizer's own death points, as
// CPython's decrefs inside a __del__ run.
// Another thread's death points wait, as for any death point under way.
func (r *Runtime) runFinalizer(v Value, n int) {
	th, floor, kept, roots := r.finThread, r.zeroFloor, r.zeroKept, r.zeroRoots
	r.finThread, r.zeroFloor, r.zeroKept, r.zeroRoots = r.cur, n, n, len(r.roots)
	defer func() { r.finThread, r.zeroFloor, r.zeroKept, r.zeroRoots = th, floor, kept, roots }()
	r.callDel(v)
}

// releaseChild is decRef of v, a reference the dying object at c held.
func (r *Runtime) releaseChild(c mem.Ref, v Value) {
	k, ok := counted(v)
	if !ok {
		return
	}
	w := r.m.CellPrefixWord(k)
	switch {
	case *w&rcImmortal != 0:
	case *w >= 2*rcOne:
		*w -= rcOne
	case *w < rcOne:
		r.uncountedChild(c, k, v)
	default:
		r.decRefLast(v, w)
	}
}

// uncountedChild panics: the dying object at c holds v, a reference to k that nothing counted.
func (r *Runtime) uncountedChild(c, k mem.Ref, v Value) {
	internal := uint32(0)
	if r.m.Cell(c).Tag == value.TagObject {
		internal = r.heap.ObjInternal(uint32(c))
	}
	itag := uint8(0)
	if internal != 0 {
		itag = r.m.Cell(mem.Ref(internal)).Tag
	}
	panic(fmt.Sprintf("py: a dying object (cell %d tag %d, internal tag %d) holds a reference nothing counted: kind %#x cell %d tag %d",
		c, r.m.Cell(c).Tag, itag, v.Kind, k, r.m.Cell(k).Tag))
}

// clearWeak clears the weak references to the object at c, which is dying: each reads None from now
// on and its callback is due.
func (r *Runtime) clearWeak(c mem.Ref) { r.clearWeakFrom(c, nil) }

// clearWeakFrom is clearWeak for an object of garbage the collector found: a reference that is
// itself garbage (in garbage) is cleared and calls nothing, as CPython's handle_weakrefs does.
func (r *Runtime) clearWeakFrom(c mem.Ref, garbage map[mem.Ref]bool) {
	if zzCycleTrace != nil {
		zzCycleTrace(r, "clearWeak", []mem.Ref{c})
	}
	ws := r.weakOf[c]
	for i := len(ws) - 1; i >= 0; i-- {
		w := ws[i]
		owner := r.weakOwner(Value{Kind: model.KWeakRef, Payload: uint64(w)})
		if *r.m.CellPrefixWord(mem.Ref(w))&rcDead != 0 || r.isDead(owner) {
			continue // a reference that died first calls nothing
		}
		at := heap.FinRegRec(0) + value.FRTargetOff
		if t, ok := counted(r.heap.ReadCellValue(w, at)); !ok || t != c {
			continue
		}
		r.heap.WriteWeakValue(w, at, value.Undefined)
		if oc, _ := counted(owner); garbage[mem.Ref(w)] || garbage[oc] {
			continue
		}
		r.m.WriteU32(mem.Ref(w), value.FRPendingOff, r.m.ReadU32(mem.Ref(w), value.FRPendingOff)+1)
		r.hold(Value{Kind: model.KWeakRef, Payload: uint64(w)}, owner) // it lives until its callback has run, as in CPython
		r.weakPending = append(r.weakPending, w)
	}
	delete(r.weakOf, c)
	*r.m.CellPrefixWord(c) &^= rcWeak
}

// deathPoint runs the deaths due, between instructions: when the zero table has new entries or a kept
// one reached zero again, or what kept entries alive may have let go (a builtin's roots).
func (r *Runtime) deathPoint() {
	if len(r.zero) > r.zeroKept || r.zeroDue || r.zeroKept != 0 && len(r.roots) < r.zeroRoots {
		if zzRCCheck != nil {
			zzRCCheck(r)
		}
		r.deaths()
	}
}

// deathPointWith is deathPoint while Go code holds err, whose exception nothing counts until a
// handler binds it: it and what it holds stay alive.
func (r *Runtime) deathPointWith(err error) {
	pe := r.fly(err)
	r.deathPoint()
	r.landed(pe)
}

// flight is an exception Go code holds on thread t, whose hostDepth was depth.
type flight struct {
	pe    *PyError
	t     *pyThread
	depth int
}

// fly keeps err's exception, which nothing counts until a handler binds it, alive while the Go code
// holding it runs code, until landed: a death point or another thread's collection may run there.
func (r *Runtime) fly(err error) *PyError {
	pe, ok := err.(*PyError)
	if ok {
		r.flying = append(r.flying, flight{pe, r.cur, r.cur.hostDepth})
	}
	return pe
}

// landed takes pe off flying (none when nil). Threads interleave there, so it is the last entry naming pe, not the
// last one.
func (r *Runtime) landed(pe *PyError) {
	for i := len(r.flying) - 1; i >= 0; i-- {
		if r.flying[i].pe == pe {
			r.flying = slices.Delete(r.flying, i, i+1)
			return
		}
	}
}

// uncountedHolds is the set of objects held where nothing counts them while the program runs: the
// finalizers a collection queued and the exception being raised.
func (r *Runtime) uncountedHolds() map[mem.Ref]bool {
	if r.heldSet == nil {
		r.heldSet = map[mem.Ref]bool{}
	}
	clear(r.heldSet)
	for _, c := range r.heldRefs() {
		r.heldSet[c] = true
	}
	return r.heldSet
}

// heldRefs is uncountedHolds as a list, made without a map, into a buffer it keeps.
func (r *Runtime) heldRefs() []mem.Ref {
	held := r.heldBuf[:0]
	r.eachUncountedRoot(func(v Value) {
		if c, ok := counted(v); ok {
			held = append(held, c)
		}
	})
	r.heldBuf = held
	return held
}

// heldBy is whether something uncountedHolds lists holds c, found without making the list.
func (r *Runtime) heldBy(c mem.Ref) (held bool) {
	r.eachUncountedRoot(func(v Value) {
		if k, ok := counted(v); ok && k == c {
			held = true
		}
	})
	return held
}

// eachUncountedRoot calls f with what the runtime holds outside every frame without counting it:
// the finalizers a collection queued and the exception being raised.
func (r *Runtime) eachUncountedRoot(f func(Value)) {
	for _, v := range r.agDue {
		f(v)
	}
	for _, v := range r.delDue {
		f(v)
	}
	if pe := r.runErr; pe != nil {
		pe.eachValue(f)
	}
	for _, fl := range r.flying {
		fl.pe.eachValue(f)
	}
}

func (pe *PyError) eachValue(f func(Value)) {
	f(pe.Exc)
	f(pe.Context)
	f(pe.attrObj)
	for _, v := range pe.Args {
		f(v)
	}
	for _, e := range pe.TB {
		f(e.fobj)
		f(e.code)
	}
}

// forChildren calls fn with each value the object at c references: its slots, its internal storage's,
// its prototype.
func (r *Runtime) forChildren(c mem.Ref, fn func(Value)) {
	r.forChildrenV(c, func(v value.Value) { fn(v) })
}

// forChildrenV is forChildren with the values as the arena holds them, for a visitor made once.
func (r *Runtime) forChildrenV(c mem.Ref, visit func(value.Value)) {
	switch r.m.Cell(c).Tag {
	case value.TagElements:
		r.tracer.EachElement(uint32(c), visit)
	case value.TagObject:
		r.tracer.ObjectChildren(uint32(c), visit)
	case value.TagValueBox:
		r.tracer.Children(value.Value{Kind: value.KindBox, Payload: uint64(c)}, visit)
	default:
		r.tracer.CellChildren(uint32(c), visit)
	}
}

// protoValue is the reference an object's prototype field holds, as a value.
func protoValue(proto uint32) Value {
	if proto == 0 {
		return Value{}
	}
	return Value{Kind: value.KindObject, Payload: uint64(proto)}
}

func (r *Runtime) setRCFlag(v Value, f uint64) {
	if c, ok := counted(v); ok {
		*r.m.CellPrefixWord(c) |= f
	}
}

func (r *Runtime) clearRCFlag(v Value, f uint64) {
	if c, ok := counted(v); ok {
		*r.m.CellPrefixWord(c) &^= f
	}
}

// setCellRef stores an object reference held as a bare cell ref (a function's globals or builtins),
// counted like a value.
func (r *Runtime) setCellRef(cell mem.Ref, off int, ref uint32) {
	old := r.m.ReadU32(cell, off)
	r.m.WriteU32(cell, off, ref)
	r.recount(protoValue(old), protoValue(ref))
}

// A frame record holds its globals, builtins, frame object, locals mapping and f_locals snapshot:
// counted references, let go with the record.
func (r *Runtime) holdRecord(f *activeFrame) {
	r.holdDict(f.globals)
	r.holdDict(f.builtins)
}

func (r *Runtime) releaseRecord(f *activeFrame) {
	r.releaseDict(f.globals)
	r.releaseDict(f.builtins)
	if f.fobj.Kind != 0 {
		r.decRef(f.fobj)
	}
	if f.locals.Kind != 0 {
		r.decRef(f.locals)
	}
	if f.flocals != 0 {
		r.decRef(Value{Kind: model.KDict, Payload: uint64(f.flocals)})
	}
}

// holdDict counts one more reference to dict d, none for 0 (the program's globals, the builtins
// module's dict): incRef of a mortal live dict inline.
func (r *Runtime) holdDict(d mem.Ref) {
	if d == 0 {
		return
	}
	if w := r.m.CellPrefixWord(d); *w&(rcImmortal|rcDead) == 0 {
		*w += rcOne
		return
	}
	r.incRef(Value{Kind: model.KDict, Payload: uint64(d)})
}

// releaseDict lets go of a reference to dict d that holdDict counted: decRef of one that stays alive
// inline.
func (r *Runtime) releaseDict(d mem.Ref) {
	if d == 0 {
		return
	}
	if w := r.m.CellPrefixWord(d); *w&rcImmortal == 0 && *w >= 2*rcOne {
		*w -= rcOne
		return
	}
	r.decRef(Value{Kind: model.KDict, Payload: uint64(d)})
}

// setRecordValue stores v in a frame record's field at p, counted.
func (r *Runtime) setRecordValue(p *Value, v Value) {
	r.recount(*p, v)
	*p = v
}

// own counts a reference one of the runtime's Go tables keeps, and disown one it lets go of.
func (r *Runtime) own(v Value)    { r.incRef(v) }
func (r *Runtime) disown(v Value) { r.decRef(v) }

// forever makes v's object immortal: a table that keeps it for the runtime's life (a native class,
// a cached descriptor) holds it, as CPython's static types are immortal.
func (r *Runtime) forever(v Value) {
	if c, ok := counted(v); ok {
		*r.m.CellPrefixWord(c) |= rcImmortal
	}
}

// setModule enters m in the module registry under name, and dropModule takes it out: the registry
// counts what it holds.
func (r *Runtime) setModule(name string, m Value) {
	r.recount(r.modules[name], m)
	r.modules[name] = m
}

func (r *Runtime) dropModule(name string) {
	r.disown(r.modules[name])
	delete(r.modules, name)
}

// dropRoots lets go of the roots past n.
func (r *Runtime) dropRoots(n int) {
	for _, v := range r.roots[n:] {
		r.decRef(v)
	}
	r.roots = r.roots[:n]
}

// keepRoots makes vs the roots past n, for a loop that carries them into its next iteration: what
// the roots past n held before is let go of once vs are counted, so a value kept never reaches zero.
func (r *Runtime) keepRoots(n int, vs ...Value) {
	r.hold(vs...)
	kept := len(r.roots) - len(vs)
	for _, v := range r.roots[n:kept] {
		r.decRef(v)
	}
	r.roots = append(r.roots[:n], r.roots[kept:]...)
}

// releaseCell lets go of what the cell at c, storage its owner dropped, held.
func (r *Runtime) releaseCell(c mem.Ref) {
	if r.decRefVisit == nil {
		r.decRefVisit = func(v value.Value) { r.decRef(v) }
	}
	r.tracer.CellChildren(uint32(c), r.decRefVisit)
}

// tempDeaths is function fi's liveness.TempDeaths over its temporaries, made at its first run, nil
// when there is no liveness. A temporary is a register no name binds: not a local, not the closure,
// not an inlined comprehension's target, which the runtime also reads without an instruction naming
// them.
func (r *Runtime) tempDeaths(u *codeUnit, fi int) [][]uint16 {
	k := fi - u.base
	if u.art == nil || k >= len(u.art.Funcs) {
		return nil
	}
	if u.dsDone == nil {
		u.deaths, u.dsDone = make([][][]uint16, len(u.art.Funcs)), make([]bool, len(u.art.Funcs))
	}
	if !u.dsDone[k] {
		u.dsDone[k] = true
		pf := &u.art.PyFuncs[k]
		kept := map[uint16]bool{}
		if pf.Frees > 0 {
			kept[pf.ClosureReg] = true
		}
		temp := func(reg uint16) bool {
			return !kept[reg] && (int(reg) >= len(pf.Locals) || pf.Locals[reg] == "")
		}
		// An except clause's register is read by the runtime across the clause and is a temporary
		// beyond it: the exception dies where the clause ends, as POP_EXCEPT drops it. A for loop's
		// iterator is on CPython's stack through the loop, so it dies at the loop's exit, a break or
		// a return, not at its last read. An inlined comprehension's targets are its locals while it
		// runs (locals(), a frame's f_locals) and die where it ends, as CPython restores the names.
		reads := pf.Handlers
		if len(pf.Loops) > 0 || len(pf.CompLocals) > 0 {
			fn := u.art.Funcs[k]
			body := u.art.Code[fn.Entry : int(fn.Entry)+int(fn.Length)]
			reads = slices.Clone(pf.Handlers)
			for _, c := range pf.CompLocals {
				reads = append(reads, bytecode.HandlerRange{Lo: c.Lo, Hi: c.Hi, Reg: c.Reg})
			}
			for _, l := range pf.Loops {
				if op, _, it, _ := bytecode.DecodeAt(body, int(l.Lo)*bytecode.InstrSize); op == bytecode.OpPyForIter {
					reads = append(reads, bytecode.HandlerRange{Lo: l.Lo, Hi: l.Hi, Reg: it})
				}
			}
		}
		if d, ok := liveness.TempDeaths(u.art, k, temp, reads); ok {
			u.deaths[k] = d
		}
	}
	return u.deaths[k]
}

// isDead says v's object died by count, waiting for the collector to free it.
func (r *Runtime) isDead(v Value) bool {
	c, ok := counted(v)
	return ok && *r.m.CellPrefixWord(c)&rcDead != 0
}
