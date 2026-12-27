package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"slices"
	"sync"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A codeUnit is one compiled artifact (docs/56 §7.57): the program's, or code compiled at run time.
// Function indexes are flat across units, unit k's functions base .. base+len(Funcs)-1, so a function
// index alone finds its unit; instructions index their own unit's strings and constants.
type codeUnit struct {
	art  *bytecode.Artifact
	base int
	// tenured is set for the units that exist when start-up is sealed (tenureStartup): code and
	// functions of the sealed heap run them.
	tenured bool
	// calls is what a call of each function reads (fnCalls), computed once. deaths are each function's
	// temporaries' last instructions (liveness.TempDeaths), made at its first run; nil without.
	calls  []fnCall
	deaths [][][]uint16
	dsDone []bool
	// words is the code as instruction words (bytecode.Words), made at the first run, and qruns
	// the quick instructions in a row from each (quickRuns).
	words []uint64
	qruns []uint8
	// nats are each function's baseline code (nativeOf), made once hot is nativeThreshold; nil without.
	nats    []*nativeFn
	natDone []bool
	hot     []uint32
	// consts is the resolved constant pool, a pinned TagConsts cell; defs is, per constant, whether a
	// def makes it (defConsts).
	consts mem.Ref
	defs   []bool
	// dead is the number of function indexes a dropped unit (or run of them) held; art is nil then.
	dead int
	// pending is set from compilation until a function or code object over the unit exists: nothing
	// references it in between, while its caller may run Python (a module's spec) before making the
	// body, so the collector keeps it.
	pending bool
	// live is the objects a tree compiled from node objects gave as constants (KLiveConst), roots
	// of the collector while the unit lives: they are the caller's, never pinned by the unit.
	live []Value
	// ics is each function's attribute and global caches (attrSites), made at its first run.
	ics []*icSites
	// execs is what running each function reads of it (execOf), gathered at its first run.
	execs []*fnExec
}

// fnExec is what exec reads of a function at each run.
type fnExec struct {
	pf     *bytecode.PyFunc
	f      *bytecode.FuncProto
	words  []uint64
	qruns  []uint8
	deaths [][]uint16
	// dws is deaths packed, an instruction's word naming up to four registers (dyingRegs); dbig the
	// longer lists.
	dws  []uint64
	dbig [][]uint16
	ic   *icSites
}

// execOf is u's function fi's fnExec.
func (r *Runtime) execOf(u *codeUnit, fi int) *fnExec {
	k := fi - u.base
	if k < len(u.execs) && u.execs[k] != nil {
		return u.execs[k]
	}
	if u.execs == nil {
		u.execs = make([]*fnExec, len(u.art.Funcs))
	}
	f := &u.art.Funcs[k]
	lo, hi := f.Entry/bytecode.InstrSize, (f.Entry+f.Length)/bytecode.InstrSize
	x := &fnExec{
		pf: r.pyFunc(fi), f: f, words: u.codeWords()[lo:hi], qruns: u.quickRuns()[lo:hi],
		deaths: r.tempDeaths(u, fi), ic: r.attrSites(u, fi),
	}
	if x.deaths != nil {
		x.dws, x.dbig = packDeaths(x.deaths)
	}
	u.execs[k] = x
	return x
}

// droppedFunc is what a function index of a dropped unit names.
var droppedFunc = bytecode.FuncProto{Name: "<dropped code>"}

// unitOf is the unit function fi belongs to.
func (r *Runtime) unitOf(fi int) *codeUnit {
	if fi < len(r.art.Funcs) {
		return r.units[0]
	}
	return r.unitAt[fi-len(r.art.Funcs)]
}

// indexUnits makes unitAt anew from units.
func (r *Runtime) indexUnits() {
	r.unitAt = r.unitAt[:0]
	for _, u := range r.units[1:] {
		r.indexUnit(u)
	}
}

// indexUnit appends unit u's function indexes to unitAt.
func (r *Runtime) indexUnit(u *codeUnit) {
	n := u.dead
	if u.art != nil {
		n += len(u.art.Funcs)
	}
	for range n {
		r.unitAt = append(r.unitAt, u)
	}
}

// fn is function fi's bytecode record.
func (r *Runtime) fn(fi int) *bytecode.FuncProto {
	u := r.unitOf(fi)
	if u.art == nil {
		return &droppedFunc
	}
	return &u.art.Funcs[fi-u.base]
}

// defConsts is, per constant, whether it is a def's function (model.KFunc), whose slot in the pool
// stays empty.
func (u *codeUnit) defConsts() []bool {
	if u.defs == nil {
		u.defs = make([]bool, len(u.art.Constants))
		for i, k := range u.art.Constants {
			u.defs[i] = k.Kind == model.KFunc
		}
	}
	return u.defs
}

func (u *codeUnit) constAt(r *Runtime, i int) Value { return r.slot(u.consts, mem.SlotSize*i) }

// fnCall is what a call of a function reads of it. simple is a signature a positional call binds by
// moving its arguments: no *args, **kwargs or keyword-only parameters. direct is a body runBound runs
// at once: no closure cell, neither a generator nor a coroutine.
type fnCall struct {
	slots, params  int
	simple, direct bool
	// kwonly: keyword-only parameters, each with a constant default, and no *args or **kwargs: a
	// call template binds the positionals and fills the rest from the linked defaults.
	kwonly bool
	// varargs: *args and no **kwargs or keyword-only parameter: a call template packs the arguments
	// past the parameters into its tuple (mem.FnTabFlagPyVarArgs).
	varargs bool
}

// noCall is the fnCall of a dropped unit's function.
var noCall fnCall

func fnCalls(art *bytecode.Artifact) []fnCall {
	out := make([]fnCall, len(art.Funcs))
	for i := range out {
		f := &art.Funcs[i]
		var pf bytecode.PyFunc
		if i < len(art.PyFuncs) {
			pf = art.PyFuncs[i]
		}
		out[i] = fnCall{
			slots: int(f.NumRegs), params: int(f.NumParams),
			simple:  !pf.VarArgs && !pf.VarKw && pf.KwOnly == 0,
			direct:  pf.Frees == 0 && !pf.Generator && !pf.Coroutine,
			varargs: pf.VarArgs && !pf.VarKw && pf.KwOnly == 0,
		}
		if !pf.VarArgs && !pf.VarKw && pf.KwOnly != 0 && len(pf.KwDefaults) == int(pf.KwOnly) && !slices.Contains(pf.KwDefaults, -1) {
			out[i].kwonly = true
		}
	}
	return out
}

// callOf is function fi's fnCall.
func (r *Runtime) callOf(fi int) *fnCall {
	u := r.unitOf(fi)
	if k := fi - u.base; k < len(u.calls) {
		return &u.calls[k]
	}
	return &noCall
}

// frozenUnits caches what frozen stdlib source compiles to, process-wide: compiled code is
// immutable, so every runtime of the process compiles each module once; each still has its own unit
// (base index and constant pool).
var (
	frozenMu    sync.Mutex
	frozenUnits = map[unitKey]frozenUnit{}
)

type frozenUnit struct {
	art   *bytecode.Artifact
	calls []fnCall
}

// resolvePool makes u's constant pool: each constant as a value. A function constant's slot stays
// empty: each def makes its function (defFunc).
func (r *Runtime) resolvePool(u *codeUnit) error {
	art := u.art
	pool, err := r.m.Alloc(value.TagConsts, uint32(len(art.Constants)*mem.SlotSize))
	if err != nil {
		return err
	}
	r.m.Pin(pool)
	u.consts = pool
	for i, k := range art.Constants {
		v := k
		switch k.Kind {
		case value.KindBigIntConst:
			b, ok := new(big.Int).SetString(art.BigInts[k.Payload], 10)
			if !ok {
				return fmt.Errorf("py: bad big int constant %q", art.BigInts[k.Payload])
			}
			if v, err = r.newBig(b); err != nil {
				return err
			}
		case value.KindStringConst:
			if v, err = r.newStr(art.Strings[k.Payload]); err != nil {
				return err
			}
		case model.KBytesConst:
			if v, err = r.newBytes(art.Strings[k.Payload]); err != nil {
				return err
			}
		case model.KImagConst:
			if v, err = r.newComplex(cplx{0, math.Float64frombits(k.Payload)}); err != nil {
				return err
			}
		case model.KLiveConst:
			if k.Payload >= uint64(len(u.live)) {
				return fmt.Errorf("py: live constant %d of %d", k.Payload, len(u.live))
			}
			r.setSlot(pool, mem.SlotSize*i, u.live[k.Payload])
			continue
		case model.KComplexConst:
			b := art.Strings[k.Payload]
			if len(b) != 16 {
				return fmt.Errorf("py: bad complex constant")
			}
			re, im := binary.LittleEndian.Uint64([]byte(b[:8])), binary.LittleEndian.Uint64([]byte(b[8:]))
			if v, err = r.newComplex(cplx{math.Float64frombits(re), math.Float64frombits(im)}); err != nil {
				return err
			}
		case model.KTupleConst, model.KFrozenSetConst:
			if v, err = r.itemsConst(art, pool, i, k); err != nil {
				return err
			}
		case model.KFunc:
			continue
		}
		if poolPinned(v.Kind) {
			r.m.Pin(mem.Ref(v.Payload))
		}
		r.setSlot(pool, mem.SlotSize*i, v)
	}
	return nil
}

// poolPinned reports whether a constant of kind k is a cell the pool pins.
func poolPinned(k uint64) bool {
	switch k {
	case value.KindBigInt, value.KindString, model.KBytes, model.KComplex, model.KTuple, model.KFrozenSet:
		return true
	}
	return false
}

// itemsConst builds the tuple or frozenset constant k of the pool, whose items are earlier constants
// of the pool.
func (r *Runtime) itemsConst(art *bytecode.Artifact, pool mem.Ref, at int, k value.Value) (Value, error) {
	idx := art.Strings[k.Payload]
	if len(idx)%4 != 0 {
		return Value{}, fmt.Errorf("py: bad collection constant")
	}
	items := make([]Value, len(idx)/4)
	for i := range items {
		j := int(binary.LittleEndian.Uint32([]byte(idx[4*i:])))
		if j >= at {
			return Value{}, fmt.Errorf("py: bad collection constant")
		}
		items[i] = r.slot(pool, mem.SlotSize*j)
	}
	if k.Kind == model.KTupleConst {
		return r.newTuple(items)
	}
	return r.constFrozenSet(items)
}

func (r *Runtime) markPool(u *codeUnit, mark func(Value)) {
	for i := range u.art.Constants {
		mark(u.constAt(r, i))
	}
}

// unitPassDue reports whether this collection drops unreferenced units: when the units compiled at
// run time have doubled since the last pass, so the heap walk it costs is amortized over them.
func (r *Runtime) unitPassDue() bool {
	return len(r.units) >= 2*max(r.unitsAtPass, 4)
}

// markUnits runs after marking: a unit is live when a marked function cell or generator, a running
// frame or a marked code object runs its code, and a live unit's pool is marked now. It returns the
// live units, for dropUnits.
func (r *Runtime) markUnits(mark func(Value)) map[*codeUnit]bool {
	live := r.liveUnits()
	pools := func() {
		for _, u := range r.units {
			if live[u] && u.base != 0 {
				r.markPool(u, mark)
			}
		}
	}
	pre, preWeak := r.zzMarks()
	pools()
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, pools)
	return live
}

// dropUnits runs once the finalizers' objects are marked again: a unit they run is live after all
// (its pool marked now), and a dead unit's pool and pinned constants are released and it leaves the
// source cache, its index range never reused.
func (r *Runtime) dropUnits(live map[*codeUnit]bool, resurrected bool, mark func(Value)) {
	var woke []*codeUnit
	if resurrected {
		for u, ok := range r.liveUnits() {
			if ok && !live[u] {
				live[u] = true
				if u.base != 0 {
					woke = append(woke, u)
				}
			}
		}
	}
	pools := func() {
		for _, u := range woke {
			r.markPool(u, mark)
		}
	}
	pre, preWeak := r.zzMarks()
	pools()
	kept, dropped := r.units[:0], false
	for _, u := range r.units {
		switch {
		case live[u]:
			kept = append(kept, u)
			continue
		case u.art != nil:
			r.releaseUnit(u)
			u = &codeUnit{base: u.base, dead: len(u.art.Funcs)}
			dropped = true
		}
		// A dropped unit stays as its index range, merged with a dropped neighbour.
		if last := kept[len(kept)-1]; last.art == nil {
			last.dead += u.dead
			continue
		}
		kept = append(kept, u)
	}
	r.units = kept
	if dropped {
		r.indexUnits()
	}
	r.tracer.Drain()
	r.zzMarkDiff(pre, preWeak, pools)
	for fi, c := range r.codeObjs {
		if fi >= len(r.art.Funcs) && !r.marked(mem.Ref(c.Payload)) {
			r.disown(c)
			delete(r.codeObjs, fi)
		}
	}
	r.unitsAtPass = len(r.units)
}

// liveUnits is the units a marked function cell or generator, a running frame or a marked code
// object runs.
func (r *Runtime) liveUnits() map[*codeUnit]bool {
	live := map[*codeUnit]bool{r.units[0]: true}
	for _, u := range r.units {
		if u.pending || u.tenured {
			live[u] = true
		}
	}
	note := func(fi int) {
		if fi >= len(r.art.Funcs) {
			live[r.unitOf(fi)] = true
		}
	}
	r.m.WalkYoung(func(ref mem.Ref, h *mem.CellHeader) bool {
		if !r.m.IsMarked(ref) {
			return true
		}
		switch h.Tag {
		case value.TagFuncCell:
			note(int(r.m.ReadU32(ref, value.FuncTargetOff)))
		case value.TagGenerator:
			note(r.genFunc(ref))
		}
		return true
	})
	for _, f := range r.frames {
		note(f.fi)
	}
	for _, t := range r.threads {
		if t == r.cur {
			continue
		}
		for _, f := range t.frames {
			note(f.fi)
		}
	}
	for fi, c := range r.codeObjs {
		if fi >= len(r.art.Funcs) && r.marked(mem.Ref(c.Payload)) {
			note(fi)
		}
	}
	for _, u := range r.units {
		if u.art == nil {
			live[u] = false
		}
	}
	return live
}

// releaseUnit unpins a dropped unit's pool and constants and forgets its source.
func (r *Runtime) releaseUnit(u *codeUnit) {
	for i, k := range u.art.Constants {
		if k.Kind == model.KLiveConst {
			continue
		}
		if v := u.constAt(r, i); poolPinned(v.Kind) {
			r.m.Unpin(mem.Ref(v.Payload))
		}
	}
	for _, v := range u.live {
		r.disown(v)
	}
	u.live = nil
	r.m.Unpin(u.consts)
	r.releaseSites(u)
	r.unpublishUnit(u)
	u.execs = nil
	for k, cu := range r.unitCache {
		if cu == u {
			delete(r.unitCache, k)
		}
	}
}

// codeWords is u's code as instruction words.
func (u *codeUnit) codeWords() []uint64 {
	if u.words == nil {
		u.words = bytecode.Words(u.art.Code)
	}
	return u.words
}

// packDeaths packs each instruction's dying registers in a word: up to four, each plus one in a 16-bit
// lane from the lowest, 0 for none. A longer list (or one naming a register past 0xFFFD) is dbig's,
// its word 0xFFFF and its index above.
func packDeaths(deaths [][]uint16) (dws []uint64, dbig [][]uint16) {
	dws = make([]uint64, len(deaths))
	for i, regs := range deaths {
		if len(regs) > 4 || slices.ContainsFunc(regs, func(r uint16) bool { return r >= 0xFFFE }) {
			dws[i] = 0xFFFF | uint64(len(dbig))<<16
			dbig = append(dbig, regs)
			continue
		}
		for k, reg := range regs {
			dws[i] |= uint64(reg+1) << (16 * k)
		}
	}
	return dws, dbig
}

// releaseDeaths unbinds the temporaries dying after instruction at of function x in frame.
func (r *Runtime) releaseDeaths(x *fnExec, frame mem.Ref, at int) {
	for _, reg := range x.deaths[at] {
		if r.get(frame, int(reg)).Kind != 0 {
			r.set(frame, int(reg), Value{})
		}
	}
}
