package runtime

import (
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/load"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Argument binding is docs/56 §7.5: positional arguments, keywords by name, defaults, *args and
// **kwargs, with CPython's messages.

func (r *Runtime) pyFunc(fi int) *bytecode.PyFunc {
	if u := r.unitOf(fi); u.art != nil && fi-u.base < len(u.art.PyFuncs) {
		return &u.art.PyFuncs[fi-u.base]
	}
	return &bytecode.PyFunc{}
}

// makeFunc is OpPyMakeFunc run in function cur's frame: each free variable's box comes from one of
// cur's cell registers or from cur's own closure (docs/56 §7.6, §7.44).
func (r *Runtime) makeFunc(cur int, frame mem.Ref, fi int, defaults, kwdefaults Value) (Value, error) {
	ups := r.fn(fi).Upvalues
	var upvals uint32
	if len(ups) > 0 {
		boxes := make([]uint32, len(ups))
		for i, u := range ups {
			if u.FromParentLocal {
				boxes[i] = uint32(r.get(frame, int(u.Index)).Payload)
			} else {
				boxes[i] = r.upvalBox(r.get(frame, int(r.pyFunc(cur).ClosureReg)), int(u.Index))
			}
		}
		var err error
		if upvals, err = r.newUpvals(boxes); err != nil {
			return Value{}, err
		}
	}
	fn, err := r.newFunction(fi, upvals)
	if err != nil {
		return Value{}, err
	}
	if defaults.Kind == model.KTuple {
		if err := r.setFnProp(fn, pkDefaults, defaults); err != nil {
			return Value{}, err
		}
	}
	if kwdefaults.Kind == model.KDict {
		if err := r.setFnProp(fn, pkKwDefaults, kwdefaults); err != nil {
			return Value{}, err
		}
	}
	return fn, nil
}

// simple reports whether a call of fi with n positional arguments and no keywords binds by copying.
func (r *Runtime) simple(fi, n int) bool {
	c := r.callOf(fi)
	return n == c.params && c.simple
}

// defaults is a function's positional defaults and its keyword-only defaults by parameter.
func (r *Runtime) defaults(fn Value, fi int) ([]Value, map[string]Value) {
	return r.posDefaults(nil, fn, fi), r.kwDefaults(fn, fi)
}

// posDefaults is a function's positional defaults, written into buf's storage.
// A function keeps the defaults a def evaluated, or __defaults__ assigned, in its own entries;
// constant defaults stay in the artifact.
func (r *Runtime) posDefaults(buf []Value, fn Value, fi int) []Value {
	pos := buf[:0]
	if d, ok := r.fnProp(fn, pkDefaults); ok {
		if d.Kind == model.KTuple {
			for i, n := 0, r.tupleLen(mem.Ref(d.Payload)); i < n; i++ {
				pos = append(pos, r.tupleAt(mem.Ref(d.Payload), i))
			}
		}
		return pos
	}
	pf := r.pyFunc(fi)
	for _, c := range pf.Defaults {
		pos = append(pos, r.unitOf(fi).constAt(r, int(c)))
	}
	return pos
}

// kwDefaults is a function's keyword-only defaults by parameter.
func (r *Runtime) kwDefaults(fn Value, fi int) map[string]Value {
	pf := r.pyFunc(fi)
	var kw map[string]Value
	if kd, ok := r.fnProp(fn, pkKwDefaults); ok {
		if kd.Kind == model.KDict {
			entries := r.dictEntries(mem.Ref(kd.Payload))
			kw = make(map[string]Value, r.dictLen(mem.Ref(kd.Payload)))
			for e, n := 0, r.dictUsed(mem.Ref(kd.Payload)); e < n; e++ {
				if k := r.recKey(entries, e); k.Kind != 0 {
					kw[r.m.ReadString(mem.Ref(k.Payload))] = r.recVal(entries, e)
				}
			}
		}
		return kw
	}
	kwonly := pf.Params[len(pf.Params)-int(pf.KwOnly)-b2i(pf.VarArgs)-b2i(pf.VarKw) : len(pf.Params)-b2i(pf.VarArgs)-b2i(pf.VarKw)]
	for i, c := range pf.KwDefaults {
		if c >= 0 {
			if kw == nil {
				kw = map[string]Value{}
			}
			kw[kwonly[i]] = r.unitOf(fi).constAt(r, int(c))
		}
	}
	return kw
}

// kwDefault is the default of fi's i-th parameter, keyword-only, ok false for none. kd is the
// function's own __kwdefaults__ when own is set; otherwise the defaults are the code's.
func (r *Runtime) kwDefault(kd Value, own bool, fi, i int) (Value, bool) {
	pf := r.pyFunc(fi)
	if own {
		if kd.Kind != model.KDict {
			return Value{}, false
		}
		return r.dictGetStr(mem.Ref(kd.Payload), pf.Params[i])
	}
	if j := i - int(r.fn(fi).NumParams); j < len(pf.KwDefaults) && pf.KwDefaults[j] >= 0 {
		return r.unitOf(fi).constAt(r, int(pf.KwDefaults[j])), true
	}
	return Value{}, false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// bindArgs writes a call's arguments into fi's fresh frame, as CPython binds them.
func (r *Runtime) bindArgs(fn Value, fi int, frame mem.Ref, pos []Value, kwn []string, kwv []Value) error {
	f, pf := r.fn(fi), r.pyFunc(fi)
	// The function's __qualname__, which a program may have reassigned (dataclasses do), names it.
	name := func() string {
		if q, err := r.getAttr(fn, "__qualname__"); err == nil && q.Kind == value.KindString {
			return r.m.ReadString(mem.Ref(q.Payload))
		}
		return f.Name
	}
	np, nk := int(f.NumParams), int(pf.KwOnly)
	n := min(len(pos), np)
	for i := 0; i < n; i++ {
		r.set(frame, i, pos[i])
	}
	var dbuf [8]Value
	var defs []Value
	if len(pos) < np {
		defs = r.posDefaults(dbuf[:], fn, fi)
	}
	slot := np + nk
	if pf.VarArgs {
		rest := []Value{}
		if len(pos) > np {
			rest = pos[np:]
		}
		t, err := r.newTuple(rest)
		if err != nil {
			return err
		}
		r.set(frame, slot, t)
		slot++
	}
	var extra mem.Ref
	if pf.VarKw {
		extras := 0
		for _, k := range kwn {
			if indexOf(pf.Params[pf.PosOnly:np+nk], k) < 0 {
				extras++
			}
		}
		d, err := r.newDictForStrs(extras)
		if err != nil {
			return err
		}
		r.set(frame, slot, d)
		extra = mem.Ref(d.Payload)
	}
	for i, k := range kwn {
		at := -1
		for j := int(pf.PosOnly); j < np+nk; j++ {
			if pf.Params[j] == k {
				at = j
				break
			}
		}
		switch {
		case at >= 0:
			if r.get(frame, at).Kind != model.KUnbound {
				return raise("TypeError", "%s() got multiple values for argument '%s'", name(), k)
			}
			r.set(frame, at, kwv[i])
		case pf.VarKw:
			if err := r.dictSetStr(extra, k, kwv[i]); err != nil {
				return err
			}
		case indexOf(pf.Params[:pf.PosOnly], k) >= 0:
			return raise("TypeError", "%s() got some positional-only arguments passed as keyword arguments: '%s'", name(), k)
		default:
			return raise("TypeError", "%s() got an unexpected keyword argument '%s'", name(), k)
		}
	}
	if len(pos) > np && !pf.VarArgs {
		kwGiven := 0
		for i := np; i < np+nk; i++ {
			if r.get(frame, i).Kind != model.KUnbound {
				kwGiven++
			}
		}
		return r.tooMany(name(), np, len(r.posDefaults(dbuf[:], fn, fi)), len(pos), kwGiven)
	}
	var missing []string
	for i := 0; i < np; i++ {
		if r.get(frame, i).Kind != model.KUnbound {
			continue
		}
		if d := i - (np - len(defs)); d >= 0 {
			r.set(frame, i, defs[d])
		} else {
			missing = append(missing, pf.Params[i])
		}
	}
	if len(missing) > 0 {
		return raise("TypeError", "%s() missing %d required positional argument%s: %s", name(), len(missing), plural(len(missing)), nameList(missing))
	}
	var kd Value
	own, looked := false, false
	for i := np; i < np+nk; i++ {
		if r.get(frame, i).Kind != model.KUnbound {
			continue
		}
		if !looked {
			kd, own = r.fnProp(fn, pkKwDefaults)
			looked = true
		}
		if d, ok := r.kwDefault(kd, own, fi, i); ok {
			r.set(frame, i, d)
		} else {
			missing = append(missing, pf.Params[i])
		}
	}
	if len(missing) > 0 {
		return raise("TypeError", "%s() missing %d required keyword-only argument%s: %s", name(), len(missing), plural(len(missing)), nameList(missing))
	}
	return nil
}

func (r *Runtime) tooMany(name string, np, ndef, given, nkw int) error {
	takes, s := itoa(np), plural(np)
	if ndef > 0 {
		takes, s = "from "+itoa(np-ndef)+" to "+itoa(np), "s"
	}
	was := "were"
	if given == 1 {
		was = "was"
	}
	extra := ""
	if nkw > 0 {
		extra = " positional argument" + plural(given) + " (and " + itoa(nkw) + " keyword-only argument" + plural(nkw) + ")"
		return raise("TypeError", "%s() takes %s positional argument%s but %d%s were given", name, takes, s, given, extra)
	}
	return raise("TypeError", "%s() takes %s positional argument%s but %d %s given", name, takes, s, given, was)
}

func itoa(n int) string { return strconv.Itoa(n) }

// nameList formats parameter names as CPython does: 'a', 'a' and 'b', 'a', 'b', and 'c'.
func nameList(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = "'" + n + "'"
	}
	switch len(q) {
	case 1:
		return q[0]
	case 2:
		return q[0] + " and " + q[1]
	}
	return strings.Join(q[:len(q)-1], ", ") + ", and " + q[len(q)-1]
}

func indexOf(xs []string, s string) int {
	for i, x := range xs {
		if x == s {
			return i
		}
	}
	return -1
}

// callKw calls with keyword arguments.
func (r *Runtime) callKw(callee Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	if len(kwn) == 0 {
		return r.call(callee, pos)
	}
	if r.m.InterruptRequested() {
		return Value{}, ErrInterrupted
	}
	switch callee.Kind {
	case value.KindFunction:
		return r.callFunc(callee, pos, kwn, kwv)
	case model.KMeth:
		return r.callKw(r.methFunc(callee), append([]Value{r.methSelf(callee)}, pos...), kwn, kwv)
	case model.KBuiltin:
		if err := r.selfCheck(callee.Payload, pos); err != nil {
			return Value{}, err
		}
		pos = r.valueSelf(callee.Payload, pos)
		b := builtins[callee.Payload]
		if b.kw == nil {
			return Value{}, raise("TypeError", "%s() takes no keyword arguments", r.functionStr(callee.Payload))
		}
		mark := len(r.roots)
		defer func() { r.dropRoots(mark) }()
		return b.kw(r, pos, kwn, kwv)
	case model.KClass:
		return r.callClassKw(callee, pos, kwn, kwv)
	case model.KAlias:
		return r.aliasCall(callee, pos, kwn, kwv)
	case model.KPartial, model.KCached, model.KCmpKey, model.KGetter:
		return r.callCallable(callee, pos, kwn, kwv)
	case model.KType:
		id := int(callee.Payload)
		if isExcType(id) && (isImportErrorType(id) || nameFieldsOK(id)) {
			e, err := r.newExc(id, pos)
			if err != nil {
				return Value{}, err
			}
			if nameFieldsOK(id) {
				return e, r.nameInit(e, id, kwn, kwv)
			}
			return e, r.impInit(e, id, pos, kwn, kwv)
		}
		if id == tyType && len(pos) == 3 {
			return r.typeCall(pos, kwn, kwv)
		}
		if b, ok := typeCtors[id]; ok {
			return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(b)}, pos, kwn, kwv)
		}
		if t := types[id]; t.ctor != "" {
			return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins[t.ctor])}, pos, kwn, kwv)
		} else if t.name == "partial" {
			return r.callKw(Value{Kind: model.KBuiltin, Payload: uint64(partialBuiltin)}, pos, kwn, kwv)
		}
		if nb, ok := typeMethods[typeKey{id, "__new__"}]; ok && builtins[nb].kw != nil {
			// type_call: the keywords go to the type's __new__, then to its __init__.
			obj, err := builtins[nb].kw(r, append([]Value{callee}, pos...), kwn, kwv)
			if err != nil {
				return Value{}, err
			}
			if ib, ok := typeMethods[typeKey{id, "__init__"}]; ok && builtins[ib].kw != nil {
				if _, err := builtins[ib].kw(r, append([]Value{obj}, pos...), kwn, kwv); err != nil {
					return Value{}, err
				}
			}
			return obj, nil
		}
		return Value{}, raise("TypeError", "%s() takes no keyword arguments", types[id].name)
	case model.KDesc:
		if r.descKind(callee) == descStatic {
			return r.callKw(r.descFn(callee, 0), pos, kwn, kwv)
		}
	}
	if fn, ok := r.special(callee, "__call__"); ok {
		if err := r.enterC(" while calling a Python object"); err != nil {
			return Value{}, err
		}
		defer r.leaveC()
		return r.callSpecialKw(fn, callee, pos, kwn, kwv)
	}
	return Value{}, raise("TypeError", "'%s' object is not callable", r.typeName(callee))
}

// callFunc calls a Python function, binding by copying when the call fits its parameters exactly.
func (r *Runtime) callFunc(fn Value, pos []Value, kwn []string, kwv []Value) (Value, error) {
	return r.callFuncBind(fn, pos, kwn, kwv, false)
}

// callFuncBind is callFunc; with owned, pos holds references the call takes: each is let go of once
// the arguments are bound, as CPython's frame steals the caller's, so an *args tuple holds the only
// count of its items the call adds.
func (r *Runtime) callFuncBind(fn Value, pos []Value, kwn []string, kwv []Value, owned bool) (Value, error) {
	release := func() {
		if owned {
			for _, a := range pos {
				if mayCount(a.Kind) {
					r.decRef(a)
				}
			}
		}
	}
	if len(kwn) == 0 && !owned {
		if v, ok, err := r.callIn(fn, pos); ok {
			return v, err
		}
		if v, ok, err := r.callNative(fn, pos); ok {
			return v, err
		}
	}
	fi, frame, err := r.pushFuncFrame(fn)
	if err != nil {
		release()
		return Value{}, err
	}
	if len(kwn) == 0 && r.simple(fi, len(pos)) {
		// The registers are unbound: each takes its argument and a reference to it.
		regs := r.regs(frame, len(pos))
		for i, a := range pos {
			regs[i] = a
			if mayCount(a.Kind) {
				r.incRef(a)
			}
		}
	} else if err := r.bindArgs(fn, fi, frame, pos, kwn, kwv); err != nil {
		r.popFrame(frame)
		release()
		return Value{}, err
	}
	release()
	v, err := r.runBound(fn, fi, frame)
	r.popFrame(frame)
	return v, err
}

// callNative is callFunc of fn with positional arguments that bind by copying, when its function runs
// in baseline code from its entry (invoke) and nothing is due that the interpreter's prologue or a
// call point services: callFunc, runBound and invoke in one, each lookup made once. ok is false,
// with nothing done, for any other call.
func (r *Runtime) callNative(fn Value, pos []Value) (Value, bool, error) {
	cell := r.funcCell(fn)
	fi := int(r.heap.ReadU32(cell, value.FuncTargetOff))
	u := r.unitOf(fi)
	k := fi - u.base
	if k >= len(u.calls) || u.natDone == nil || !u.natDone[k] {
		return Value{}, false, nil
	}
	c, n := &u.calls[k], u.nats[k]
	g, b := mem.Ref(r.heap.ReadU32(cell, value.FuncEnvOff)), mem.Ref(r.heap.ReadU32(cell, value.FuncBuiltinsOff))
	// nativeIn's choice for a frame with no locals mapping, but for one whose globals extras
	// (globalsExtra) are still to make.
	nb, ng := b, g
	if nb == 0 {
		nb = r.builtinsDict
	}
	if g == 0 && u.base != 0 {
		ng = r.extraGlobals
	}
	if n == nil || !n.entry || !c.direct || !c.simple || c.params != len(pos) || g == 0 && u.base != 0 && ng == 0 ||
		n.g != 0 && (n.g != ng || n.b != nb || n.env != g) || n.prog && ng != 0 ||
		r.tracers != 0 || r.m.Attention() != 0 && (r.m.InterruptRequested() || r.switchOrGCDue()) ||
		len(r.zero) > r.zeroKept || r.zeroDue || r.zeroKept != 0 || len(r.frames) >= r.recursionLimit() {
		return Value{}, false, nil
	}
	frame, err := r.m.PushFrameNoZero(uint32(c.slots))
	if err != nil {
		return Value{}, false, nil
	}
	top := len(r.frames)
	if top == cap(r.frames) {
		r.frames = append(r.frames, activeFrame{})
	}
	r.frames = r.frames[:top+1]
	f := &r.frames[top]
	*f = activeFrame{frame: frame, fi: fi, globals: g, builtins: b}
	r.holdRecord(f)
	regs := r.regs(frame, c.slots)
	for i, a := range pos {
		regs[i] = a
		if mayCount(a.Kind) {
			r.incRef(a)
		}
	}
	clear(regs[len(pos):])
	v, err := r.runEntered(n, u, fi, frame)
	r.popFrameRegs(frame, c.slots)
	return v, true, err
}

// goEntry is the code Go enters to call a Python function in machine code (load.NewPyGoEntry), made
// once for the process: none on a host with no baseline backend (callIn's runtimes have an empty
// goOffs).
var goEntry struct {
	once sync.Once
	code *load.CompiledFn
	offs []int
}

// goEntryCode is goEntry's code and the offsets of its ways, one per argument count.
func goEntryCode() (*load.CompiledFn, []int) {
	goEntry.once.Do(func() {
		if c, offs, err := load.NewPyGoEntry(); err == nil {
			goEntry.code, goEntry.offs = c, offs
		}
	})
	return goEntry.code, goEntry.offs
}

// goCaller is HdrCurrent's function index while Go's call of a function in machine code (callIn) is
// the caller: no function's.
const goCaller = 0xFFFFFFFF

// callIn is callNative made by machine code (load.NewPyGoEntry): pos written past the stack's top
// (entryWindow) and the call made there (callEntered). ok is false, with nothing done, when the code
// declines the call.
func (r *Runtime) callIn(fn Value, pos []Value) (Value, bool, error) {
	p := r.entryArgs(fn, len(pos))
	if p == nil {
		return Value{}, false, nil
	}
	for i, a := range pos {
		*(*Value)(unsafe.Add(p, i*mem.SlotSize)) = a
	}
	return r.callEntered(fn, len(pos))
}

// entryArgs is where the n positional arguments of a call of fn from Go into machine code
// (callEntered) go: slot 2 of the frame the call pushes at the stack's top, fn written in its slot 1,
// for the caller to write them before anything else runs in the runtime; nil when no such call can
// be made now.
func (r *Runtime) entryArgs(fn Value, n int) unsafe.Pointer {
	if n >= len(r.goOffs) || r.tracers != 0 || len(r.zero) != 0 || r.zeroKept != 0 || r.zeroDue ||
		r.m.Attention() != 0 && (r.m.InterruptRequested() || r.switchOrGCDue()) {
		return nil
	}
	base := unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	sp := uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))
	if sp+mem.FrameHeaderSize+uintptr(2+n)*mem.SlotSize > uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackLimit))) {
		return nil
	}
	w := unsafe.Add(base, sp+mem.FrameHeaderSize)
	*(*Value)(unsafe.Add(w, mem.SlotSize)) = fn
	return unsafe.Add(w, 2*mem.SlotSize)
}

// callEntered calls fn with the n arguments entryArgs' slots hold, in its code. The code pushes
// the window as a frame of Go's, the arguments counted, and pushes the callee's frame as a call
// template does, so the callee's return lets go of its registers and pops it. Go keeps no record of
// the callee's frame unless the code exits inside it or a frame it pushed: the callee then becomes
// the activation Go entered, one frame less deep, and goes on as invoke's does. ok is false, with
// nothing done, when the code declines the call.
func (r *Runtime) callEntered(fn Value, n int) (Value, bool, error) {
	base := unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	stage := uintptr(*(*uint64)(unsafe.Add(base, mem.HdrStackSP)))
	w := unsafe.Add(base, stage+mem.FrameHeaderSize)
	*(*uint64)(unsafe.Add(base, mem.HdrPyDepth)) = uint64(max(r.recursionLimit()-len(r.frames), 0)) << 32
	r.Stats.Entries++
	r.m.SetInlineFree(r.inlineDeaths())
	exit := load.EnterHooked(r.goCode, r.goOffs[n], (*uint64)(w), (*byte)(base), (*uint64)(base), &r.hook)
	if exit != load.PyGoEntryDone {
		return r.callInExit(fn, mem.Ref(stage), n, exit)
	}
	// The callee's result, one reference, in the out slot past the frame, as a frame Go pops leaves
	// the value its return read. The arena may have moved.
	r.Stats.Returned++
	r.Stats.GoEntered++
	base = unsafe.Pointer(unsafe.SliceData(r.m.Bytes()))
	*(*uint64)(unsafe.Add(base, mem.HdrStackSP)) = uint64(stage)
	v := *(*Value)(unsafe.Add(base, stage+2*mem.FrameHeaderSize+uintptr(2+n)*mem.SlotSize))
	if mayCount(v.Kind) {
		r.decRef(v)
	}
	return v, true, nil
}

// callInExit is callIn's way on from an exit of its code other than the callee's return. Nothing in
// Go ran while the code did, as a host call at a depth above Go's activation exits.
func (r *Runtime) callInExit(fn Value, stage mem.Ref, n int, exit uint64) (Value, bool, error) {
	if exit == load.PyGoEntryDeclined || uint32(r.m.ReadUint64(mem.HdrPyDepth)) == 0 {
		// Declined, or an interrupt the trampoline saw before the code ran: the arguments are in
		// stage, counted, once the code pushed it.
		if mem.Ref(r.m.ReadUint64(mem.HdrStackSP)) == stage {
			return Value{}, false, nil
		}
		for _, a := range r.regs(stage, 2+n)[2:] {
			if mayCount(a.Kind) {
				r.decRef(a)
			}
		}
		r.m.PopFrame(stage)
		return Value{}, false, nil
	}
	r.Stats.GoEntered++
	// The callee is the frame whose call record names stage.
	w := r.m.ReadUint64(mem.HdrCurrent)
	frame, ffi := mem.Ref(uint32(w)), int(w>>32)
	for {
		c := r.m.ReadUint64(r.recordAt(frame, ffi) + mem.PyRecCallerOff)
		if mem.Ref(uint32(c)) == stage {
			break
		}
		frame, ffi = mem.Ref(uint32(c)), int(c>>32)
	}
	r.m.WriteUint64(mem.HdrPyDepth, r.m.ReadUint64(mem.HdrPyDepth)-1)
	cell := r.funcCell(fn)
	fi := int(r.heap.ReadU32(cell, value.FuncTargetOff))
	u := r.unitOf(fi)
	k := fi - u.base
	g, b := mem.Ref(r.heap.ReadU32(cell, value.FuncEnvOff)), mem.Ref(r.heap.ReadU32(cell, value.FuncBuiltinsOff))
	top := len(r.frames)
	if top == cap(r.frames) {
		r.frames = append(r.frames, activeFrame{})
	}
	r.frames = r.frames[:top+1]
	f := &r.frames[top]
	*f = activeFrame{frame: frame, fi: fi, globals: g, builtins: b}
	r.holdRecord(f)
	v, err := r.runEnteredFrom(u.nats[k], u, fi, frame, exit, len(r.roots), len(r.pend))
	r.popFrameRegs(frame, u.calls[k].slots)
	r.m.PopFrame(stage)
	return v, true, err
}

// pushFuncFrame pushes the frame of a call of fn, a Python function, with its globals and builtins.
func (r *Runtime) pushFuncFrame(fn Value) (int, mem.Ref, error) {
	cell := r.funcCell(fn)
	fi := int(r.heap.ReadU32(cell, value.FuncTargetOff))
	frame, err := r.pushFrame(fi, mem.Ref(r.heap.ReadU32(cell, value.FuncEnvOff)), mem.Ref(r.heap.ReadU32(cell, value.FuncBuiltinsOff)))
	return fi, frame, err
}

// callFuncFrom is call of fn, a Python function, with the n arguments in the caller's registers from
// first on. A call that binds simply moves them into the callee's frame: the references go with the
// values, as CPython's vectorcall steals them, so nothing is counted twice and the registers are left
// empty. Any other (defaults, *args, keywords) takes callFunc, the arguments copied onto the thread's
// argument stack.
func (r *Runtime) callFuncFrom(fn Value, caller mem.Ref, first, n int) (Value, error) {
	if r.m.InterruptRequested() {
		return Value{}, ErrInterrupted
	}
	if r.gil.drop.Load() {
		if err := r.switchPoint(); err != nil {
			return Value{}, err
		}
	}
	if !r.simple(r.funcIndex(fn), n) {
		t := r.cur
		base := len(t.args)
		for i := range n {
			from := r.slotPtr(slotOff(caller, first+i))
			t.args = append(t.args, *from)
			*from = Value{}
		}
		v, err := r.callFuncBind(fn, t.args[base:len(t.args):len(t.args)], nil, nil, true)
		t.args = t.args[:base]
		return v, err
	}
	fi, frame, err := r.pushFuncFrame(fn)
	if err != nil {
		return Value{}, err
	}
	for i := range n {
		from := r.slotPtr(slotOff(caller, first+i))
		*r.slotPtr(slotOff(frame, i)) = *from
		*from = Value{}
	}
	v, err := r.runBound(fn, fi, frame)
	r.popFrame(frame)
	return v, err
}

// runBound runs function fi in frame, its arguments bound: a generator or a coroutine is made, any
// other function runs.
func (r *Runtime) runBound(fn Value, fi int, frame mem.Ref) (Value, error) {
	if r.callOf(fi).direct && !r.opts.GCStress {
		return r.invoke(fi, frame)
	}
	pf := r.pyFunc(fi)
	if pf.Frees > 0 {
		r.set(frame, int(pf.ClosureReg), fn) // the running function: its upvalue array is the closure
	}
	if pf.Generator && pf.Coroutine {
		return r.newAsyncGen(fn, fi, frame)
	}
	if pf.Generator {
		return r.newGen(fn, fi, frame)
	}
	if pf.Coroutine {
		g, err := r.newGen(fn, fi, frame)
		if err != nil {
			return Value{}, err
		}
		g.Kind = model.KCoro
		r.held(g)
		// Collected before it starts, it warns that it was never awaited.
		if err := r.weakListAdd(&r.delFinList, g); err != nil {
			return Value{}, err
		}
		if r.coroOriginDepth > 0 {
			if err := r.recordCoroOrigin(g); err != nil {
				return Value{}, err
			}
		}
		return g, nil
	}
	if r.opts.GCStress {
		r.stressGC()
	}
	return r.invoke(fi, frame)
}

// callEx is f(*args, **kwargs).
func (r *Runtime) callEx(callee, args, kwargs Value) (Value, error) {
	pos, err := r.items(args)
	if err != nil {
		return Value{}, err
	}
	var kwn []string
	var kwv []Value
	if kwargs.Kind == model.KDict {
		keys, vals := r.dictRecords(mem.Ref(kwargs.Payload))
		for i, k := range keys {
			name, ok := r.strValue(k)
			if !ok {
				return Value{}, raise("TypeError", "keywords must be strings")
			}
			kwn = append(kwn, name)
			kwv = append(kwv, vals[i])
		}
	}
	return r.callKw(callee, pos, kwn, kwv)
}

// funcStr names a callee in a call's error, as CPython's _PyObject_FunctionStr does.
func (r *Runtime) funcStr(f Value) string {
	switch f.Kind {
	case value.KindFunction:
		return "__main__." + r.fn(r.funcIndex(f)).Name + "()"
	case model.KMeth:
		return r.funcStr(r.methFunc(f))
	case model.KBuiltin:
		return builtins[f.Payload].name + "()"
	case model.KClass, model.KType:
		return r.qualName(f) + "()"
	}
	return r.typeName(f) + " object"
}

// dictMerge is DICT_MERGE, a call's **m into its keyword dict d (dictMergeNew), its errors reworded
// as format_kwargs_error does: an AttributeError of one argument is m not being a mapping, a
// KeyError of one a keyword given twice. callee names the function. Keys that are not strings are
// the call's error (callEx).
func (r *Runtime) dictMerge(d mem.Ref, m, callee Value) error {
	err := r.dictMergeNew(d, m)
	if err == nil {
		return nil
	}
	if _, ok := r.soleArg(err, "AttributeError"); ok {
		return raise("TypeError", "%s argument after ** must be a mapping, not %s", r.funcStr(callee), r.typeName(m))
	}
	if k, ok := r.soleArg(err, "KeyError"); ok {
		s, err := r.toStr(k)
		if err != nil {
			return err
		}
		return raise("TypeError", "%s got multiple values for keyword argument '%s'", r.funcStr(callee), s)
	}
	return err
}

// soleArg is the argument of err when it is an exception of type name (or a subclass) with exactly
// one.
func (r *Runtime) soleArg(err error, name string) (Value, bool) {
	pe, ok := err.(*PyError)
	if !ok || !r.errIs(err, name) {
		return Value{}, false
	}
	switch {
	case pe.Exc.Kind == model.KExc:
		args := r.excArgs(mem.Ref(pe.Exc.Payload))
		if args.Kind != model.KTuple || r.tupleLen(mem.Ref(args.Payload)) != 1 {
			return Value{}, false
		}
		return r.tupleAt(mem.Ref(args.Payload), 0), true
	case pe.Args != nil:
		if len(pe.Args) != 1 {
			return Value{}, false
		}
		return pe.Args[0], true
	case pe.Msg != "":
		s, err := r.newStr(pe.Msg)
		return s, err == nil
	}
	return Value{}, false
}

// valueSelf is the arguments of builtin id with an instance of a builtin subclass as self replaced
// by the value it carries, when id is a value kind's method (dict.pop(od, k), od.pop(k)).
func (r *Runtime) valueSelf(id uint64, args []Value) []Value {
	if b := builtins[id]; b.owner == 0 || b.owner == ownerType || b.instSelf || len(args) == 0 {
		return args
	}
	if base, ok := r.baseOf(args[0]); ok {
		return append([]Value{base}, args[1:]...)
	}
	return args
}
