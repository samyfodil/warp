package runtime

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// Calls in machine code (docs/75 "Calls in machine code"): a call template pushes the callee's frame, writes its
// call record (mem.PyRec*) and enters the callee's code through the Python function table; a return
// template pops it and jumps back. Go keeps no record of such a frame until an exit needs one
// (materializeFrames): from then on it is an interpreter activation like any other.

// publishNative puts function fi's code n in the Python function table, for call templates to enter.
func (r *Runtime) publishNative(u *codeUnit, fi int, n *nativeFn) {
	t := &r.ptab
	if t.M == nil {
		t.M = r.m
	}
	f := &u.art.Funcs[fi-u.base]
	t.Install(fi, &shared.Fn{Code: n.code, NumRegs: f.NumRegs, Offsets: n.offs})
	if t.InstallTable() != nil {
		t.Fns[fi] = nil
		return
	}
	pf := r.pyFunc(fi)
	flags := uint32(mem.FnTabFlagPy)
	c := r.callOf(fi)
	if !c.simple && !c.kwonly || pf.Generator || pf.Coroutine {
		flags |= mem.FnTabFlagNoDirect
		if c.varargs && !pf.Generator && !pf.Coroutine {
			flags |= mem.FnTabFlagPyVarArgs
		}
	}
	// Code linked for __main__'s globals is entered for a function with no globals dict (env 0).
	if n.g != 0 || n.prog {
		flags |= mem.FnTabFlagPyDicts
	}
	if n.g != 0 && n.b != r.builtinsDict {
		flags = flags&^mem.FnTabFlagPyVarArgs | mem.FnTabFlagNoDirect
	}
	if pf.Frees > 0 {
		flags |= uint32(pf.ClosureReg+1) << mem.FnTabPyClosureShift
	}
	e := t.Tab + mem.CellHeaderSize + mem.Ref(fi)*mem.FnTabEntrySize
	regs := uint32(f.NumRegs) * mem.SlotSize
	r.m.WriteUint64(e+mem.FnTabAddrOff, n.code.EntryAddr()+uint64(n.callEntry))
	r.m.WriteUint64(e+mem.PyTabCodeOff, n.code.EntryAddr())
	r.m.WriteUint64(e+mem.FnTabFrameOff, uint64(mem.FrameHeaderSize+regs+mem.PyRecSlots*mem.SlotSize)|uint64(regs)<<32)
	var kwonly uint32
	if c.kwonly {
		kwonly = uint32(pf.KwOnly)
	}
	r.m.WriteUint64(e+mem.FnTabParamsOff, uint64(uint32(f.NumParams)+kwonly)|uint64(flags)<<32)
	r.m.WriteUint64(e+mem.FnTabConstsOff, uint64(u.consts+mem.CellHeaderSize)|uint64(n.env)<<32)
	r.m.WriteUint32(e+mem.PyTabSlotsOff, uint32(f.NumRegs)+mem.PyRecSlots)
	r.m.WriteUint32(e+mem.PyTabKwOnlyOff, kwonly)
	r.linkDefaults(fi, e)
}

// linkDefaults writes function fi's positional defaults into its entry e, for call templates to fill
// the parameters a call leaves: the constants its def took, when no object of it has held defaults of
// its own and each is immortal or uncounted, which the template copies without counting.
func (r *Runtime) linkDefaults(fi int, e mem.Ref) {
	r.m.WriteUint64(e+mem.PyTabDefaultsOff, 0)
	r.unlinkDefaults(fi)
	pf := r.pyFunc(fi)
	defs := pf.Defaults
	if r.callOf(fi).kwonly {
		// The keyword-only parameters come last: their defaults follow the positionals'.
		defs = append(slices.Clip(defs), pf.KwDefaults...)
	}
	if len(defs) == 0 || r.ownDefaults[fi] {
		return
	}
	u := r.unitOf(fi)
	for _, c := range defs {
		if _, ok := r.refCount(u.constAt(r, int(c))); ok {
			return
		}
	}
	cell, err := r.m.Alloc(value.TagNativeFnTable, uint32(len(defs))*mem.SlotSize)
	if err != nil {
		return
	}
	r.m.Pin(cell)
	for i, c := range defs {
		r.m.WriteSlot(cell+mem.CellHeaderSize+mem.Ref(i)*mem.SlotSize, u.constAt(r, int(c)).Pair())
	}
	if r.defaultCells == nil {
		r.defaultCells = map[int]mem.Ref{}
	}
	r.defaultCells[fi] = cell
	r.m.WriteUint64(e+mem.PyTabDefaultsOff, uint64(cell+mem.CellHeaderSize)|uint64(len(defs))<<32)
}

// unlinkDefaults lets go of function fi's defaults cell.
func (r *Runtime) unlinkDefaults(fi int) {
	if cell, ok := r.defaultCells[fi]; ok {
		r.m.Unpin(cell)
		delete(r.defaultCells, fi)
	}
}

// noteOwnDefaults marks fn's function as one whose objects hold defaults of their own (__defaults__
// assigned, or evaluated by its def): its calls no longer take the linked ones.
func (r *Runtime) noteOwnDefaults(fn Value) {
	fi := r.funcIndex(fn)
	if r.ownDefaults[fi] {
		return
	}
	if r.ownDefaults == nil {
		r.ownDefaults = map[int]bool{}
	}
	r.ownDefaults[fi] = true
	if t := &r.ptab; fi < len(t.Fns) && t.Fns[fi] != nil && fi < t.TabEntries() {
		r.m.WriteUint64(t.Tab+mem.CellHeaderSize+mem.Ref(fi)*mem.FnTabEntrySize+mem.PyTabDefaultsOff, 0)
	}
	r.unlinkDefaults(fi)
}

// unpublishUnit takes a dropped unit's functions out of the Python function table.
func (r *Runtime) unpublishUnit(u *codeUnit) {
	t := &r.ptab
	for fi := u.base; fi < u.base+len(u.art.Funcs) && fi < len(t.Fns); fi++ {
		if t.Fns[fi] != nil {
			t.Fns[fi] = nil
			t.Unfill(fi)
		}
		r.unlinkDefaults(fi)
	}
}

// nativeDepthLimit is the frames call templates may push above the running ones: what the recursion
// limit leaves, none under gcstress (each call collects first, in Go).
func (r *Runtime) nativeDepthLimit() uint32 {
	if r.opts.GCStress {
		return 0
	}
	return uint32(max(r.recursionLimit()-len(r.frames), 0))
}

// recordAt is the call record of frame, a frame a call template pushed for function fi.
func (r *Runtime) recordAt(frame mem.Ref, fi int) mem.Ref {
	return slotOff(frame, r.callOf(fi).slots)
}

// materializeFrames gives every frame a call template pushed above the running activation root an
// activeFrame, from the bottom of the chain up to top (running fi): its caller's record names the
// call it runs for, its globals and builtins are its function's.
func (r *Runtime) materializeFrames(root, top mem.Ref, fi int) {
	chain := r.natChain[:0]
	for f, i := top, fi; f != root; {
		chain = append(chain, natFrame{f, i})
		w := r.m.ReadUint64(r.recordAt(f, i) + mem.PyRecCallerOff)
		f, i = mem.Ref(uint32(w)), int(w>>32)
	}
	for k := len(chain) - 1; k >= 0; k-- {
		c := chain[k]
		caller := &r.frames[len(r.frames)-1]
		pc := int(r.m.ReadUint32(r.recordAt(c.frame, c.fi) + mem.PyRecPCOff))
		caller.pc = pc
		fn := Value{Kind: value.KindFunction, Payload: uint64(r.m.ReadUint32(r.recordAt(c.frame, c.fi) + mem.PyRecFuncOff))}
		if fn.Payload == 0 {
			w := r.execOf(r.unitOf(caller.fi), caller.fi).words[pc]
			fn = r.get(caller.frame, int(uint16(w>>32)))
		}
		cell := r.funcCell(fn)
		g, b := mem.Ref(r.heap.ReadU32(cell, value.FuncEnvOff)), mem.Ref(r.heap.ReadU32(cell, value.FuncBuiltinsOff))
		n := len(r.frames)
		if n == cap(r.frames) {
			r.frames = append(r.frames, activeFrame{})
		}
		r.frames = r.frames[:n+1]
		f := &r.frames[n]
		*f = activeFrame{frame: c.frame, fi: c.fi, globals: g, builtins: b}
		r.holdRecord(f)
		if gen := r.recGen(c.frame, c.fi); gen.Kind != 0 {
			r.genLive = append(r.genLive, genLive{cell: r.genCell(gen), frame: c.frame})
		}
	}
	r.Stats.Materialized += len(chain)
	clear(chain)
	r.natChain = chain[:0]
}

// recGen is the generator a frame a call template pushed runs for: the one machine code resumed in it
// (mem.PyRecGenOff), none (kind 0) for a call's frame.
func (r *Runtime) recGen(frame mem.Ref, fi int) Value {
	if g := r.m.ReadUint32(r.recordAt(frame, fi) + mem.PyRecGenOff); g != 0 {
		return Value{Kind: model.KGen, Payload: uint64(g)}
	}
	return Value{}
}

type natFrame struct {
	frame mem.Ref
	fi    int
}

// finishCall is the rest of call instruction pc (OpPyCall, OpPyCallMethod, OpPyCallKw) of function fi in frame
// once its callee returned v: what follows callFuncFrom in exec's case, and the instruction's deaths.
// v is one counted reference when counted (a return template's), else the uncounted value a Go return
// gives. A class call's callee is its __init__, the instance in slot b in the class's place: as
// constructPlain finishes, the result is the instance, and __init__ must have returned None. A
// subscript's callee is its container's __getitem__, whose result it takes; a store's is
// __setitem__, whose result it drops; an attribute load's is its receiver's class's
// __getattribute__, whose result it takes.
func (r *Runtime) finishCall(frame mem.Ref, fi, pc int, v Value, counted bool) error {
	x := r.execOf(r.unitOf(fi), fi)
	w := x.words[pc]
	op, a, b, c := bytecode.WordOp(w), int(uint16(w>>16)), int(uint16(w>>32)), int(uint16(w>>48))
	n := c + 1
	switch op {
	case bytecode.OpPyCall, bytecode.OpPyCallMethod:
	case bytecode.OpPyCallKw:
		n = 1 + c&0xFF + 2*(c>>8&0x7F)
	case bytecode.OpPyForIter:
		// A generator machine code resumed yielded v, the loop's next item.
		r.setResult(frame, c, v, counted)
		return r.callFinished(x, frame, pc)
	case bytecode.OpPyGetItem, bytecode.OpPySetItem, bytecode.OpPyGetAttr:
		if op != bytecode.OpPySetItem {
			r.setResult(frame, a, v, counted)
		} else if counted && mayCount(v.Kind) {
			r.decRef(v)
		}
		return r.callFinished(x, frame, pc)
	default:
		return fmt.Errorf("py: a call returned to %v", op)
	}
	if p := r.slotPtr(slotOff(frame, b)); p.Kind == model.KObj {
		if v.Kind != model.KNone {
			err := raise("TypeError", "__init__() should return None, not '%s'", r.typeName(v))
			if counted {
				r.decRef(v)
			}
			return err
		}
		v, counted = *p, true
		*p = Value{}
	}
	r.clearRegs(frame, b, n)
	r.setResult(frame, a, v, counted)
	return r.callFinished(x, frame, pc)
}

// getattrFallback is the rest of instruction pc of function fi in frame when its template called the
// receiver's class's __getattribute__ for an attribute load and the call raised err: getAttr's after
// the call (getAttrMissing), an AttributeError going to the class's __getattr__, whose result the
// load takes. An instruction of another op leaves err as it is.
func (r *Runtime) getattrFallback(frame mem.Ref, fi, pc int, err error) error {
	x := r.execOf(r.unitOf(fi), fi)
	w := x.words[pc]
	if bytecode.WordOp(w) != bytecode.OpPyGetAttr {
		return err
	}
	a, b, c := int(uint16(w>>16)), int(uint16(w>>32)), int(uint16(w>>48))
	v, err := r.getAttrMissing(r.get(frame, b), r.unitOf(fi).art.Strings[c], Value{}, err)
	if err != nil {
		return err
	}
	r.setResult(frame, a, v, false)
	return r.callFinished(x, frame, pc)
}

// setResult writes a call's result v to slot a of frame: one counted reference when counted, which
// the slot takes, else a value the slot counts.
func (r *Runtime) setResult(frame mem.Ref, a int, v Value, counted bool) {
	if !counted {
		r.set(frame, a, v)
		return
	}
	p := r.slotPtr(slotOff(frame, a))
	old := *p
	*p = v
	if mayCount(old.Kind) {
		r.decRef(old)
	}
}

// callFinished is the end of finishCall: the switch point and call instruction pc's deaths.
func (r *Runtime) callFinished(x *fnExec, frame mem.Ref, pc int) error {
	if r.gil.drop.Load() {
		if err := r.switchPoint(); err != nil {
			return err
		}
	}
	if x.deaths != nil && x.dws[pc] != 0 {
		r.releaseDeaths(x, frame, pc)
	}
	return nil
}

// runChain runs in Go the frames materializeFrames gave records above the activation at index root: the
// top one from instruction pc, raising pending there when it is set; each caller, once its callee
// is done, from after its call, or raising the callee's error at it. It returns where root's exec
// continues: after root's call, or root's error, raised at its call.
func (r *Runtime) runChain(root, pc int, pending error) (int, error) {
	for {
		top := len(r.frames) - 1
		t := &r.frames[top]
		frame, fi := t.frame, t.fi
		gen := r.recGen(frame, fi)
		hs := r.handlersOf(fi, r.takeHandlers(), pc)
		v, err := r.resumeFrom(fi, frame, pc, &hs, pending)
		done := false
		if gen.Kind != 0 {
			v, done, err = r.genStepEnded(gen, frame, v, err, hs)
		}
		r.putHandlers(hs)
		r.popFrame(frame)
		p := &r.frames[top-1]
		at := p.pc
		next := at + 1
		switch {
		case err != nil:
			err = r.getattrFallback(p.frame, p.fi, at, err)
		case gen.Kind != 0:
			next = r.finishGenStep(p.frame, p.fi, at, v, done)
		default:
			err = r.finishCall(p.frame, p.fi, at, v, false)
		}
		if top-1 == root {
			return next, err
		}
		pc, pending = next, err
		if err != nil {
			pc = at
		}
	}
}

// genStepEnded ends, as resumeIn does, the step of generator gen machine code resumed in frame
// (HandPyGenResume) once its activation ran to v and err in Go: a yield suspends it, its value the
// step's; a return or a raise finishes it, a StopIteration out of it a RuntimeError.
func (r *Runtime) genStepEnded(gen Value, frame mem.Ref, v Value, err error, hs []handler) (Value, bool, error) {
	ref := r.genCell(gen)
	defer r.genStopped(ref, frame)
	if y, ok := err.(*yieldSignal); ok {
		if err := r.suspend(gen, ref, frame, y, hs); err != nil {
			return Value{}, false, err
		}
		return y.v, false, nil
	}
	r.setGenState(ref, genDone)
	if pe, ok := err.(*PyError); ok && pe.Type == "StopIteration" {
		return Value{}, false, r.fromCause(raise("RuntimeError", "%s raised %s", genKindName(gen), pe.Type), pe)
	}
	return v, err == nil, err
}

// finishGenStep is the rest of for loop step pc of function fi in frame, which machine code resumed a
// generator for, once the step gave v (done: the generator returned): the loop's next item into its
// register, or at the end the loop's exit. It returns the instruction to go on at.
func (r *Runtime) finishGenStep(frame mem.Ref, fi, pc int, v Value, done bool) int {
	w := r.execOf(r.unitOf(fi), fi).words[pc]
	if done {
		return bytecode.WordTarget(w)
	}
	r.set(frame, int(uint16(w>>48)), v)
	return pc + 1
}

// Why a call instruction's code left a call to Go (Stats.CallHandoffs): its callee was a builtin,
// one whose kernel declined the call (nativebuiltins.go), a class or builtin type, a bound method
// object, another object, a Python function with no code yet, one no call template enters
// (FnTabFlagNoDirect), one given another count of arguments than its parameters, one linked for
// other dicts, or the recursion limit; CallEligible counts the rest (a yield, an interrupt, a
// destination or a death that would reach zero).
const (
	CallBuiltin = iota
	CallQuick
	CallKernel
	CallClass
	CallMethod
	CallOther
	CallUnlinked
	CallNoDirect
	CallGen
	CallArgs
	CallDicts
	CallDepth
	CallEligible
	NumCallReasons
)

// CallReasonNames names the reasons, by index.
var CallReasonNames = [NumCallReasons]string{"builtin", "quick", "kernel", "class", "method", "other", "unlinked", "nodirect", "gen", "args", "dicts", "depth", "eligible"}

// noteCallHandoff counts why instruction pc of function fi in frame, when a call, was handed to Go.
func (r *Runtime) noteCallHandoff(frame mem.Ref, fi, pc int, depth uint32) {
	w := r.execOf(r.unitOf(fi), fi).words[pc]
	op, b, c := bytecode.WordOp(w), int(uint16(w>>32)), int(uint16(w>>48))
	n := c
	switch op {
	case bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod, bytecode.OpPySetAttr, bytecode.OpPySuperMethod:
		r.noteAttrHandoff(frame, fi, pc, op, b, c, int(uint16(w>>16)), r.handoffWhy(frame, fi, pc, op, depth))
		return
	case bytecode.OpPyCall:
	case bytecode.OpPyCallMethod:
		if r.get(frame, b+1).Kind == model.KUnbound {
			n--
		}
	default:
		r.noteHandoff("op " + op.String() + r.operandWhy(frame, fi, pc, op, int(uint16(w>>16)), b, c) + r.handoffWhy(frame, fi, pc, op, depth))
		return
	}
	var y Value
	if n == 2 {
		y = r.get(frame, b+c)
	}
	callee := r.get(frame, b)
	why := r.callReason(callee, r.get(frame, b+c-n+1), y, n)
	r.Stats.CallHandoffs[why]++
	if (why == CallBuiltin || why == CallKernel) && callee.Kind == model.KBuiltin && int(callee.Payload) < len(builtins) {
		if r.Stats.BuiltinHandoffs == nil {
			r.Stats.BuiltinHandoffs = map[string]int{}
		}
		name := builtins[callee.Payload].name
		if why == CallKernel {
			name += " (declined)"
		}
		// The arguments' types say which calls a kernel would answer (the first's), or which its
		// kernel misses (the first two's); a lookup's name says which the plan table misses.
		first := b + c - n + 1
		if n >= 1 {
			name += " " + r.typeName(r.get(frame, first))
		}
		if s, ok := r.strValue(y); ok && n == 2 && (strings.HasPrefix(name, "hasattr") || strings.HasPrefix(name, "getattr")) {
			name += " ." + s
		} else if why == CallKernel && n >= 2 {
			second := r.get(frame, first+1)
			name += ", " + r.typeName(second)
			if s, ok := r.strValue(second); ok && len(s) <= 16 {
				name += " " + strconv.Quote(s)
			}
		}
		if why == CallKernel && n >= 1 {
			if s, ok := r.strValue(r.get(frame, first)); ok {
				name += fmt.Sprintf(" (len %d ascii %t)", len(s), isASCII(s))
			}
		}
		r.Stats.BuiltinHandoffs[name]++
	}
	if why == CallClass {
		if r.Stats.BuiltinHandoffs == nil {
			r.Stats.BuiltinHandoffs = map[string]int{}
		}
		key := "class " + r.className(callee) + " " + r.ctorWhy(callee)
		first := b + c - n + 1
		for i := range min(n, 2) {
			key += " " + r.typeName(r.get(frame, first+i))
		}
		r.Stats.BuiltinHandoffs[fmt.Sprintf("%s argc=%d", key, n)]++
	}
	if why == CallArgs {
		pf := r.pyFunc(r.funcIndex(callee))
		if r.Stats.BuiltinHandoffs == nil {
			r.Stats.BuiltinHandoffs = map[string]int{}
		}
		r.Stats.BuiltinHandoffs[fmt.Sprintf("args %d of %v defaults %d varargs %t kwonly %d", n, pf.Params, len(pf.Defaults), pf.VarArgs, pf.KwOnly)]++
	}
	if why == CallKernel {
		if r.Stats.KernelDeclines == nil {
			r.Stats.KernelDeclines = map[int]int{}
		}
		r.Stats.KernelDeclines[kernelIndex(callee)]++
	}
}

func (r *Runtime) callReason(callee, x, y Value, n int) int {
	switch callee.Kind {
	case value.KindFunction:
	case model.KBuiltin:
		if _, ok := r.quickCall(callee, x, y, n); ok {
			return CallQuick
		}
		if r.hasBuiltinKernel(callee) {
			return CallKernel
		}
		return CallBuiltin
	case model.KClass, model.KType:
		if _, ok := r.quickCall(callee, x, y, n); ok {
			return CallQuick
		}
		if callee.Kind == model.KType && r.hasBuiltinKernel(callee) {
			return CallKernel
		}
		return CallClass
	case model.KMeth:
		return CallMethod
	default:
		return CallOther
	}
	fi := r.funcIndex(callee)
	t := &r.ptab
	if fi >= len(t.Fns) || t.Fns[fi] == nil || fi >= t.TabEntries() {
		return CallUnlinked
	}
	e := t.Tab + mem.CellHeaderSize + mem.Ref(fi)*mem.FnTabEntrySize
	params, flags := r.m.ReadUint32(e+mem.FnTabParamsOff), r.m.ReadUint32(e+mem.FnTabFlagsOff)
	cell := r.funcCell(callee)
	varargs := flags&mem.FnTabFlagPyVarArgs != 0
	switch {
	case varargs && uint32(n) <= params:
		return CallArgs
	case flags&mem.FnTabFlagNoDirect != 0 && !varargs:
		if pf := r.pyFunc(fi); pf.Generator || pf.Coroutine {
			return CallGen
		}
		return CallNoDirect
	case !varargs && (uint32(n) > params || params-uint32(n) > r.m.ReadUint32(e+mem.PyTabDefaultsNOff)):
		return CallArgs
	case flags&mem.FnTabFlagPyDicts != 0 && (r.heap.ReadU32(cell, value.FuncEnvOff) != r.m.ReadUint32(e+mem.PyTabGlobalsOff) || r.heap.ReadU32(cell, value.FuncBuiltinsOff) != 0):
		return CallDicts
	case r.nativeDepthLimit() == 0:
		return CallDepth
	}
	return CallEligible
}

var attrOpNames = map[bytecode.Op]string{bytecode.OpPyGetAttr: "get", bytecode.OpPyLoadMethod: "method", bytecode.OpPySetAttr: "set", bytecode.OpPySuperMethod: "super"}

var icKindNames = [...]string{"empty", "inst", "store", "class", "datadesc", "classattr", "global", "builtin", "mega", "module", "typemethod", "supermethod", "subscrbase"}

// noteAttrHandoff counts an attribute instruction's handoff by its cache entry's kind and flags and
// its receiver's kind (Stats.AttrHandoffs).
func (r *Runtime) noteAttrHandoff(frame mem.Ref, fi, pc int, op bytecode.Op, b, c, a int, why string) {
	recv, name := r.get(frame, b), c
	if op == bytecode.OpPySetAttr {
		recv, name = r.get(frame, a), b
	}
	key := attrOpNames[op]
	if op == bytecode.OpPyLoadMethod && b == a+1 {
		key += "(self)"
	}
	u := r.unitOf(fi)
	x := r.execOf(u, fi)
	if e := x.ic.entry(pc); e < 0 {
		key += " nosite"
	} else {
		w := r.icWord(x.ic, e, value.PyICKindOff)
		k := int(w & value.PyICKindMask)
		if k < len(icKindNames) {
			key += " " + icKindNames[k]
		} else {
			key += fmt.Sprintf(" kind%d", k)
		}
		if w&value.PyICShaped != 0 {
			key += "+shaped"
		}
		if w&value.PyICShadow != 0 {
			key += "+shadow"
		}
		if k == value.PyICClassValue || k == value.PyICDataDesc {
			if r.icWord(x.ic, e, value.PyICAuxOff) != 0 {
				key += " aux"
			}
			key += fmt.Sprintf(" v%d", r.icValue(x.ic, e).Kind)
		}
		if (k == value.PyICInstStore || k == value.PyICInstValue) && w&value.PyICShaped != 0 && recv.Kind == model.KObj {
			switch {
			case r.icShaped(x.ic, e, recv, r.icWord(x.ic, e, value.PyICAuxOff)):
				key += " fits"
			case k == value.PyICInstStore && r.icWord(x.ic, e, value.PyICPrevOff) != 0 && r.icShaped(x.ic, e, recv, r.icWord(x.ic, e, value.PyICPrevOff)):
				key += " append"
			default:
				key += " othershape"
			}
			if r.icWord(x.ic, e, value.PyICLocOff) == 0 {
				key += " noloc"
			}
		}
		if k == value.PyICEmpty || k == value.PyICMega || k == value.PyICDataDesc || k == value.PyICClassValue {
			key += " ." + u.art.Strings[name]
			if (k == value.PyICEmpty || k == value.PyICMega) && recv.Kind == model.KObj {
				key += " " + r.typeName(recv)
			}
		}
	}
	if recv.Kind != model.KObj {
		key += fmt.Sprintf(" recv%d", recv.Kind)
	}
	r.noteHandoff(key + why)
}

// operandWhy names what instruction pc's operands were when its template handed it off: the kinds
// of the container and the index or key of a subscript or a membership test, the iterator's type of
// a for loop, whether the destination dies at once, and an index out of range.
func (r *Runtime) operandWhy(frame mem.Ref, fi, pc int, op bytecode.Op, a, b, c int) string {
	x := r.execOf(r.unitOf(fi), fi)
	dies := ""
	dst := a
	switch op {
	case bytecode.OpPyForIter:
		dst = c
	case bytecode.OpPySetItem:
		dst = -1
	}
	if dst >= 0 && slices.Contains(x.deaths[pc], uint16(dst)) {
		dies = " dstdies"
	}
	switch op {
	case bytecode.OpPyGetItem, bytecode.OpPySetItem:
		cont, idx := r.get(frame, b), r.get(frame, c)
		if op == bytecode.OpPySetItem {
			cont, idx = r.get(frame, a), r.get(frame, b)
		}
		s := " " + r.typeName(cont) + "[" + kindName(idx) + "]"
		if idx.Kind == model.KInt {
			switch cont.Kind {
			case model.KList, model.KTuple:
				n := r.listLen(mem.Ref(cont.Payload))
				if cont.Kind == model.KTuple {
					n = r.tupleLen(mem.Ref(cont.Payload))
				}
				if i := int(idx.Payload); i >= n || i < -n {
					s += " range"
				}
			}
		}
		if cont.Kind == model.KDict && idx.Kind == value.KindString {
			s += r.strKeyWhy(mem.Ref(cont.Payload), idx)
		}
		return s + dies
	case bytecode.OpPyContains:
		s := " " + kindName(r.get(frame, b)) + " in " + r.typeName(r.get(frame, c))
		if d, k := r.get(frame, c), r.get(frame, b); d.Kind == model.KDict && k.Kind == value.KindString {
			s += r.strKeyWhy(mem.Ref(d.Payload), k)
		}
		return s + dies
	case bytecode.OpPyGetSlice:
		// The sliced value's type, a step not None or 1, and a str past ASCII.
		s := " " + r.typeName(r.get(frame, b))
		if st := r.get(frame, c+2); st.Kind != model.KNone && st != Int(1) {
			s += " step"
		}
		if v, ok := r.strValue(r.get(frame, b)); ok && !isASCII(v) {
			s += " nonascii"
		}
		return s + dies
	case bytecode.OpPyForIter:
		return " " + r.typeName(r.get(frame, b)) + dies
	case bytecode.OpPyGetIter:
		return " " + r.typeName(r.get(frame, b)) + dies
	case bytecode.OpPyJumpIfTrue, bytecode.OpPyJumpIfFalse, bytecode.OpPyNot:
		return " " + r.typeName(r.get(frame, b)) + dies
	case bytecode.OpPyCallKw:
		// The callee, and whether the site's entry binds its keywords as positionals (fillCallKw).
		s := " " + r.typeName(r.get(frame, b))
		if e := x.ic.entry(pc); e >= 0 && r.icWord(x.ic, e, value.PyICKindOff)&value.PyICKindMask == value.PyICCallKw {
			s += " inorder"
		} else if callee := r.get(frame, b); callee.Kind == value.KindFunction {
			s += r.callKwWhy(r.funcIndex(callee))
		} else if callee.Kind == model.KClass {
			s += " " + r.className(callee)
		}
		return s + dies
	}
	return dies
}

// strKeyWhy says what of str key k a dict's templates miss: no slot for a kept hash, a hash not yet
// kept, or the key absent from dict d.
func (r *Runtime) strKeyWhy(d mem.Ref, k Value) string {
	ref := mem.Ref(k.Payload)
	switch {
	case ref == 0 || r.m.Cell(ref).Aux&value.StrSlot == 0:
		return " noslot"
	case r.m.StringSlot(ref) == 0:
		return " nohash"
	}
	if _, i, _, settled := r.dictProbe(d, k); settled && i < 0 {
		return " missing"
	}
	return ""
}

// handoffWhy marks a handoff in a frame a call template pushed (nested) and one where a death of
// the instruction, or for a return any register, holds an object's last reference.
func (r *Runtime) handoffWhy(frame mem.Ref, fi, pc int, op bytecode.Op, depth uint32) string {
	why := ""
	if depth != 0 {
		why = " nested"
	}
	if r.roomHandoff() {
		why += " room"
	}
	x := r.execOf(r.unitOf(fi), fi)
	regs := x.deaths[pc]
	if op == bytecode.OpReturn {
		regs = nil
		for i := range int(x.f.NumRegs) {
			regs = append(regs, uint16(i))
		}
	}
	for _, reg := range regs {
		v := r.get(frame, int(reg))
		if n, ok := r.refCount(v); ok && n <= 1 {
			return why + " +zero " + r.typeName(v)
		}
	}
	return why
}

// roomHandoff reports whether the handoff being noted is a kernel's request for room (OutRoom) with
// the allocation buffer still too full for it: the pacing exit that lets Go collect, one per
// collection, which lands on whichever allocation finds the buffer full, the largest most often. The
// request is taken off the header, so a later handoff does not read it again.
func (r *Runtime) roomHandoff() bool {
	w := r.m.ReadUint64(mem.HdrCoreOut)
	if coreout.Out(uint32(w)) != coreout.OutRoom {
		return false
	}
	r.m.WriteUint64(mem.HdrCoreOut, 0)
	lim := r.m.ReadUint64(mem.HdrPrefixLimit)
	return lim == 0 || r.m.ReadUint64(mem.HdrHeapNext)+r.m.ReadUint64(mem.HdrCoreArgs) > lim
}

func (r *Runtime) noteHandoff(key string) {
	if r.Stats.OpHandoffs == nil {
		r.Stats.OpHandoffs = map[string]int{}
	}
	r.Stats.OpHandoffs[key]++
}
