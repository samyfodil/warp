package runtime

import (
	"math"
	"math/big"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// What the embedding facade (package python, docs/58 §5) reaches the runtime through. The facade
// brackets each call with Enter and Leave: Enter takes the GIL as the main thread, Leave lets go of
// the values the call held for itself and releases the GIL, so the program's threads run between
// calls. Values the facade keeps are pinned.

// HostFunc is a Go function given to the program: the positional arguments and the keywords. The
// slices may be the caller's registers: they are read before the function calls back into the
// runtime, which can move them, and never written.
type HostFunc func(args []Value, kwn []string, kwv []Value) (Value, error)

type hostFunc struct {
	fn   HostFunc
	body any   // what SetHostBody gave it
	self Value // the tuple the builtin is bound to: (slot, name, module)
}

// hostCallID is the builtin a host function is bound to, so a host function is a
// builtin_function_or_method, as an embedder's C function is.
var hostCallID int

func lazyInit17() {
	hostCallID = len(builtins)
	builtins = append(builtins, builtin{name: "hostcall", fn: func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "hostcall: no host function")
		}
		return r.callHostFunc(args[0], args[1:], nil, nil)
	}, kw: func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "hostcall: no host function")
		}
		return r.callHostFunc(args[0], args[1:], kwn, kwv)
	}})
}

// hostCallee is what a host function is a bound method of.
func hostCallee() Value { return Value{Kind: model.KBuiltin, Payload: uint64(hostCallID)} }

// callHostFunc calls the host function whose bound tuple is self.
func (r *Runtime) callHostFunc(self Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	if self.Kind != model.KTuple {
		return Value{}, raise("TypeError", "hostcall: no host function")
	}
	slot := int(r.tupleAt(mem.Ref(self.Payload), 0).Payload)
	if slot >= len(r.hostFuncs) || r.hostFuncs[slot].fn == nil {
		return Value{}, raise("SystemError", "hostcall: the host function is gone")
	}
	m := r.markHost()
	v, err := r.hostFuncs[slot].fn(args, kwn, kwv)
	if !r.EndedClean(m) {
		r.EndHostCall(m)
	}
	if err != nil {
		return Value{}, err
	}
	return r.held(v), nil
}

// hostFn is the Go function of host function callee, a bound method of the hostcall builtin, read in
// place from the arena at base; nil for any other callee.
func (r *Runtime) hostFn(base unsafe.Pointer, callee Value) HostFunc {
	if callee.Kind != model.KMeth {
		return nil
	}
	rec := unsafe.Add(base, uintptr(uint32(callee.Payload))+mem.CellHeaderSize+value.ElemSlotsOff)
	self := *(*Value)(unsafe.Add(rec, 2*mem.SlotSize))
	if *(*Value)(unsafe.Add(rec, mem.SlotSize)) != hostCallee() || self.Kind != model.KTuple {
		return nil
	}
	if slot := *(*uint64)(unsafe.Add(base, uintptr(uint32(self.Payload))+mem.CellHeaderSize+value.ElemSlotsOff+8)); slot < uint64(len(r.hostFuncs)) {
		return r.hostFuncs[slot].fn
	}
	return nil
}

// hostOf is hostFn's host function record, nil for a callee that is none.
func (r *Runtime) hostOf(base unsafe.Pointer, callee Value) *hostFunc {
	if callee.Kind != model.KMeth {
		return nil
	}
	rec := unsafe.Add(base, uintptr(uint32(callee.Payload))+mem.CellHeaderSize+value.ElemSlotsOff)
	self := *(*Value)(unsafe.Add(rec, 2*mem.SlotSize))
	if *(*Value)(unsafe.Add(rec, mem.SlotSize)) != hostCallee() || self.Kind != model.KTuple {
		return nil
	}
	if slot := *(*uint64)(unsafe.Add(base, uintptr(uint32(self.Payload))+mem.CellHeaderSize+value.ElemSlotsOff+8)); slot < uint64(len(r.hostFuncs)) {
		return &r.hostFuncs[slot]
	}
	return nil
}

// SetHostBody gives host function f, which NewHostFunc made, a body for the embedding: what it calls
// in place of a call of f through the runtime (HostBody).
func (r *Runtime) SetHostBody(f Value, body any) {
	if h := r.hostOf(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())), f); h != nil {
		h.body = body
	}
}

// HostBody is the body SetHostBody gave callee, nil when callee is no host function or has none. A
// call of callee the embedding makes itself is bracketed by EnterHostCall and EndHostCall, as the
// runtime's call of a host function is, CPython's vectorcall of a builtin's C function.
func (r *Runtime) HostBody(callee Value) any {
	if h := r.hostOf(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())), callee); h != nil && h.fn != nil {
		return h.body
	}
	return nil
}

// EnterHostCall is what a call of a host function does before its body: the interrupt and thread
// switch checks, and the mark EndHostCall takes.
func (r *Runtime) EnterHostCall() (HostMark, error) {
	if r.m.InterruptRequested() {
		return HostMark{}, ErrInterrupted
	}
	if err := r.switchPoint(); err != nil {
		return HostMark{}, err
	}
	return r.markHost(), nil
}

// EndedClean ends the host call m marked when it left nothing to put back or let go of; false, with
// nothing done, is EndHostCall's to end. Apart from it so that every call's end inlines.
func (r *Runtime) EndedClean(m HostMark) bool {
	t := r.cur
	if t.hostDepth != deeper(m.depth) || len(r.roots) != m.roots {
		return false
	}
	t.hostDepth = m.depth
	return true
}

// EndHostCall ends the host call m marked, letting go of what its body held.
func (r *Runtime) EndHostCall(m HostMark) {
	t := r.cur
	// Most calls that are not clean entered Python and saw it all return: their record only goes,
	// here rather than a call further on.
	if n := len(t.found) - 1; n >= 0 && t.hostDepth == deeper(m.depth)+1 && len(r.frames) <= t.found[n].frames {
		t.found, t.hostDepth = t.found[:n], m.depth
	} else {
		r.hostReturned(m)
	}
	if len(r.roots) != m.roots {
		r.dropRoots(m.roots)
	}
}

// hostFuncOf is the bound host function m is, ok false for any other value.
func (r *Runtime) hostFuncOf(m Value) (name, module Value, ok bool) {
	if m.Kind != model.KMeth {
		return Value{}, Value{}, false
	}
	if r.methFunc(m) != hostCallee() {
		return Value{}, Value{}, false
	}
	self := mem.Ref(r.methSelf(m).Payload)
	return r.tupleAt(self, 1), r.tupleAt(self, 2), true
}

// hostFuncPass runs before the sweep: a host function the program no longer reaches is forgotten.
func (r *Runtime) hostFuncPass() {
	for slot, h := range r.hostFuncs {
		if ref := mem.Ref(h.self.Payload); h.fn != nil && !r.marked(ref) {
			r.hostFuncs[slot] = hostFunc{}
			r.hostFuncFree = append(r.hostFuncFree, slot)
		}
	}
}

// NewHostFunc makes fn a builtin function called name, of module (None for none).
func (r *Runtime) NewHostFunc(name string, module Value, fn HostFunc) (Value, error) {
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	slot := len(r.hostFuncs)
	if k := len(r.hostFuncFree); k > 0 {
		slot = r.hostFuncFree[k-1]
		r.hostFuncFree = r.hostFuncFree[:k-1]
	} else {
		r.hostFuncs = append(r.hostFuncs, hostFunc{})
	}
	self, err := r.newTuple([]Value{rawInt(int64(slot)), n, module})
	if err != nil {
		r.hostFuncFree = append(r.hostFuncFree, slot)
		return Value{}, err
	}
	r.hostFuncs[slot] = hostFunc{fn: fn, self: self}
	return r.newMethod(model.KMeth, hostCallee(), self)
}

// StartEmbedded starts a runtime made for an embedding: CPython's start-up, then the program, an
// empty __main__.
func (r *Runtime) StartEmbedded() error {
	if err := r.startUp(); err != nil {
		return err
	}
	main, err := r.newFunction(0, 0)
	if err != nil {
		return err
	}
	_, err = r.call(main, nil)
	// No frame runs between facade calls: the stack's top is here at each one's start.
	r.entrySP = mem.Ref(r.m.ReadUint64(mem.HdrStackSP))
	return err
}

// Close ends the run as CPython's shutdown does: err (the exception that ended it, if any)
// reported, the threads joined, the atexit handlers and finalizers run.
func (r *Runtime) Close(err error) error { return r.finish(err) }

// Enter starts a facade call of goroutine me (Goroutine): the GIL taken back with one CAS when the
// goroutine's last call left it idle (Leave) and no goroutine took it since, or else taken as the
// main thread. It returns the mark Leave gives back.
func (r *Runtime) Enter(me uintptr) (int, error) {
	if !r.gil.owner.CompareAndSwap(me|gilIdle, me) {
		if err := r.takeGIL(r.mainThread); err != nil {
			return 0, err
		}
	} else if r.cpuClock {
		r.clockIn()
	}
	return len(r.roots), nil
}

// Leave ends a facade call: the values it held for itself let go, an interrupt it did not see
// withdrawn, and the GIL, as releaseGIL lets it go, left the goroutine's but idle, for its next call
// to take back at once (Enter); with a goroutine waiting for it, it is released.
func (r *Runtime) Leave(mark int) {
	// A panic left the call when the thread is not idle. Arguments alone are left by a Go function
	// that recovered the panic of a direct call that entered no Python.
	if t := r.cur; len(r.frames)|t.hostDepth|len(t.args) != 0 && t == r.mainThread {
		r.unwindIdle(t)
	}
	if len(r.roots) != mark {
		r.dropRoots(mark)
	}
	r.m.ClearInterrupt()
	if r.cpuClock {
		r.clockOut()
	}
	g := &r.gil
	idle := g.owner.Load() | gilIdle
	g.owner.Store(idle)
	if g.waiting.Load() != 0 {
		g.handIdle(idle)
	}
}

// Pin keeps v alive while the embedding holds it, returning the slot Unpin frees.
func (r *Runtime) Pin(v Value) int {
	if n := len(r.pinFree); n > 0 {
		slot := r.pinFree[n-1]
		r.pinFree = r.pinFree[:n-1]
		r.own(v)
		r.pins[slot] = v
		return slot
	}
	r.own(v)
	r.pins = append(r.pins, v)
	return len(r.pins) - 1
}

// Unpin frees a slot Pin returned.
func (r *Runtime) Unpin(slot int) {
	r.disown(r.pins[slot])
	r.pins[slot] = None
	r.pinFree = append(r.pinFree, slot)
}

// Hold keeps v alive until the facade call, or the host function call, holding it returns.
func (r *Runtime) Hold(v Value) Value { return r.held(v) }

// Exec runs src, statements, in __main__; name is its file name in tracebacks.
func (r *Runtime) Exec(name, src string) error {
	_, err := r.runSource(name, src, "exec")
	return err
}

// Eval is the value of src, an expression, evaluated in __main__.
func (r *Runtime) Eval(name, src string) (Value, error) { return r.runSource(name, src, "eval") }

func (r *Runtime) runSource(name, src, mode string) (Value, error) {
	s, err := r.newStr(src)
	if err != nil {
		return Value{}, err
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	m, err := r.newStr(mode)
	if err != nil {
		return Value{}, err
	}
	code, err := r.call(r.builtinRef("compile"), []Value{s, n, m})
	if err != nil {
		return Value{}, err
	}
	run := "exec"
	if mode == "eval" {
		run = "eval"
	}
	return r.call(r.builtinRef(run), []Value{code, Value{Kind: model.KGlobals, Payload: 0}})
}

// Import is importlib.import_module(name).
func (r *Runtime) Import(name string) (Value, error) {
	il, err := r.importModule("importlib")
	if err != nil {
		return Value{}, err
	}
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	return r.callMethod(il, "import_module", n)
}

// Main is the __main__ module.
func (r *Runtime) Main() (Value, error) { return r.mainModule() }

// The object protocol, as the facade's Value exposes it.

func (r *Runtime) GetAttr(v Value, name string) (Value, error) { return r.getAttr(v, name) }
func (r *Runtime) SetAttr(v Value, name string, x Value) error { return r.setAttr(v, name, x) }
func (r *Runtime) DelAttr(v Value, name string) error          { return r.delAttr(v, name) }
func (r *Runtime) GetItem(v, key Value) (Value, error)         { return r.getItem(v, key) }
func (r *Runtime) SetItem(v, key, x Value) error               { return r.setItem(v, key, x) }
func (r *Runtime) DelItem(v, key Value) error                  { return r.delItem(v, key) }
func (r *Runtime) Len(v Value) (int, error)                    { return r.length(v) }
func (r *Runtime) Truth(v Value) (bool, error)                 { return r.truth(v) }
func (r *Runtime) Items(v Value) ([]Value, error)              { return r.items(v) }
func (r *Runtime) Str(v Value) (string, error)                 { return r.toStr(v) }
func (r *Runtime) TypeName(v Value) string                     { return r.typeName(v) }
func (r *Runtime) TypeOf(v Value) Value                        { return r.classOf(v) }

// Call calls callee with positional arguments and keywords.
func (r *Runtime) Call(callee Value, args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(kwn) == 0 {
		return r.call(callee, args)
	}
	return r.callKw(callee, args, kwn, kwv)
}

// CallStage is a window of n values on the running thread's argument stack, for the caller to fill
// with the arguments of the call CallStaged makes next (or DropStage gives up); nil when no thread runs.
func (r *Runtime) CallStage(n int) []Value {
	t := r.cur
	if t == nil {
		return nil
	}
	base := len(t.args)
	t.args = slices.Grow(t.args, n)[:base+n]
	return t.args[base : base+n : base+n]
}

// CallStaged calls callee with the n values CallStage staged last, taking them off the stack.
func (r *Runtime) CallStaged(callee Value, n int) (Value, error) {
	t := r.cur
	base := len(t.args) - n
	v, err := r.call(callee, t.args[base:len(t.args):len(t.args)])
	t.args = t.args[:base]
	return v, err
}

// CallArgs calls callee with the positional arguments args, which it reads and does not keep.
func (r *Runtime) CallArgs(callee Value, args []Value) (Value, error) {
	if callee.Kind == value.KindFunction {
		if v, ok, err := r.callIn(callee, args); ok {
			return v, err
		}
	}
	return r.callArgs(callee, args)
}

// callArgs is CallArgs in the interpreter's way: args copied onto the running thread's argument
// stack.
func (r *Runtime) callArgs(callee Value, args []Value) (Value, error) {
	t := r.cur
	if t == nil {
		return r.call(callee, slices.Clone(args))
	}
	base := len(t.args)
	t.args = append(t.args, args...)
	v, err := r.call(callee, t.args[base:len(t.args):len(t.args)])
	t.args = t.args[:base]
	return v, err
}

// EntryArgs is the place of the n positional arguments of a call of callee from Go into its machine
// code (CallEntry): n slots past the stack's top, nil when callee is not a function or the call
// cannot be made now. The caller writes values it holds there and calls CallEntry before anything
// else runs in the runtime, or leaves them.
func (r *Runtime) EntryArgs(callee Value, n int) *Value {
	if callee.Kind != value.KindFunction {
		return nil
	}
	return (*Value)(r.entryArgs(callee, n))
}

// CallEntry calls callee with the n arguments written where EntryArgs said, in its machine code. ok
// is false, with nothing done and the arguments where they were, when the code declines the call:
// CallDeclined makes it.
func (r *Runtime) CallEntry(callee Value, n int) (v Value, ok bool, err error) {
	return r.callEntered(callee, n)
}

// CallDeclined is the call CallEntry declined.
func (r *Runtime) CallDeclined(callee Value, n int) (Value, error) {
	sp := uintptr(r.m.ReadUint64(mem.HdrStackSP))
	args := unsafe.Slice((*Value)(unsafe.Add(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())), sp+mem.FrameHeaderSize+2*mem.SlotSize)), n)
	return r.callArgs(callee, args)
}

// DropStage takes the n values CallStage staged last off the stack, uncalled.
func (r *Runtime) DropStage(n int) { r.cur.args = r.cur.args[:len(r.cur.args)-n] }

// Repr is repr(v).
func (r *Runtime) Repr(v Value) (string, error) { return r.toRepr(v) }

// Constructors.

func (r *Runtime) NewStr(s string) (Value, error)      { return r.newStr(s) }
func (r *Runtime) NewBytes(b []byte) (Value, error)    { return r.newBytes(string(b)) }
func (r *Runtime) NewBigInt(b *big.Int) (Value, error) { return r.newBig(b) }

// NewInt is the int x: small, or else an int object of the arena.
func (r *Runtime) NewInt(x int64) (Value, error) {
	if model.IsSmall(x) {
		return Int(x), nil
	}
	return r.newBig(big.NewInt(x))
}
func (r *Runtime) NewList(vs []Value) (Value, error)  { return r.newList(vs) }
func (r *Runtime) NewTuple(vs []Value) (Value, error) { return r.newTuple(vs) }
func (r *Runtime) NewDict() (Value, error)            { return r.newDict() }
func (r *Runtime) DictSet(d, key, v Value) error {
	return r.dictSet(mem.Ref(r.unwrap(d).Payload), key, v)
}
func (r *Runtime) NewModuleNamed(name string) (Value, error) { return r.newEmbeddedModule(name) }

func (r *Runtime) newEmbeddedModule(name string) (Value, error) {
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	return r.newModule(n, None)
}

// Conversions out.

// IsNone, IsInt, ... report v's builtin type (a subclass instance counts as its base).
func (r *Runtime) IsNone(v Value) bool { return v.Kind == model.KNone }
func (r *Runtime) IsInt(v Value) bool  { return isIntLike(r.unwrap(v)) }
func (r *Runtime) IsFloat(v Value) bool {
	return r.unwrap(v).Kind == model.KFloat
}
func (r *Runtime) IsStr(v Value) bool { return r.unwrap(v).Kind == value.KindString }
func (r *Runtime) IsBytes(v Value) bool {
	u := r.unwrap(v)
	return u.Kind == model.KBytes || u.Kind == model.KByteArray
}
func (r *Runtime) IsList(v Value) bool  { return r.unwrap(v).Kind == model.KList }
func (r *Runtime) IsTuple(v Value) bool { return r.unwrap(v).Kind == model.KTuple }
func (r *Runtime) IsDict(v Value) bool  { return r.unwrap(v).Kind == model.KDict }

// BigIntOf is an int's value.
func (r *Runtime) BigIntOf(v Value) *big.Int { return new(big.Int).Set(r.bigOf(r.unwrap(v))) }

// FloatOf is a float's value.
func (r *Runtime) FloatOf(v Value) float64 { return math.Float64frombits(r.unwrap(v).Payload) }

// StrOf is a str's text, its UTF-8 (a lone surrogate as Python's surrogatepass would write it). A
// short one comes from a table of the texts read last, so a host that reads the same short text again
// gets the same Go string, not a new copy.
func (r *Runtime) StrOf(v Value) string {
	ref := mem.Ref(r.unwrap(v).Payload)
	view := r.m.ViewString(ref)
	if len(view) == 0 || len(view) > hostStrMax {
		return r.m.ReadString(ref)
	}
	h := uint32(2166136261)
	for i := range len(view) {
		h = (h ^ uint32(view[i])) * 16777619
	}
	slot := &r.hostStrs[(h^h>>15)%hostStrSlots]
	if *slot != view {
		*slot = r.m.ReadString(ref)
	}
	return *slot
}

// StrOf's table: its slots and the longest text it keeps.
const (
	hostStrSlots = 1024
	hostStrMax   = 32
)

// AppendStr appends the text of v, a str, to dst: StrOf's text read where it lies, no Go string made.
func (r *Runtime) AppendStr(dst []byte, v Value) []byte {
	return append(dst, r.m.ViewString(mem.Ref(r.unwrap(v).Payload))...)
}

// BytesOf is a bytes or bytearray's content, copied.
func (r *Runtime) BytesOf(v Value) []byte { return []byte(r.bytesOf(r.unwrap(v))) }

// DictItems is a dict's items in order.
func (r *Runtime) DictItems(v Value) (keys, vals []Value, err error) {
	items, err := r.callMethod(v, "items")
	if err != nil {
		return nil, nil, err
	}
	pairs, err := r.items(items)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range pairs {
		kv, err := r.items(p)
		if err != nil {
			return nil, nil, err
		}
		keys, vals = append(keys, kv[0]), append(vals, kv[1])
	}
	return keys, vals, nil
}

// Exception is what err raised, for the facade: the exception object, its type's name and the
// report CPython prints for it; ok false when err is no Python exception.
func (r *Runtime) Exception(err error) (exc Value, typeName, report string, ok bool) {
	pe, isPy := err.(*PyError)
	if !isPy {
		return Value{}, "", "", false
	}
	report = r.FormatException(pe)
	exc, ok = r.caught(pe)
	if !ok {
		return Value{}, pe.Type, report, true
	}
	return exc, r.typeName(exc), report, true
}

// Raise is the error that raises exc, an exception instance or class, in the program.
func (r *Runtime) Raise(exc Value) error {
	if isClass(exc) {
		v, err := r.call(exc, nil)
		if err != nil {
			return err
		}
		exc = v
	}
	return r.excError(exc)
}

// RaiseNew is the error that raises a new exception of builtin type name with message msg.
func RaiseNew(name, msg string) error { return &PyError{Type: name, Msg: msg} }

// PinsFree is the slots Unpin freed (tests).
func (r *Runtime) PinsFree() []int { return r.pinFree }

// ExecCompiled runs art, a unit compiled from statements (compiler.CompileUnitWith, mode exec), in
// __main__, as Exec runs source.
func (r *Runtime) ExecCompiled(art *bytecode.Artifact) error {
	u, err := r.addUnit(frozenUnit{art, fnCalls(art)}, nil)
	if err != nil {
		return err
	}
	code, err := r.codeObject(u.base)
	if err != nil {
		return err
	}
	_, err = r.call(r.builtinRef("exec"), []Value{code, Value{Kind: model.KGlobals, Payload: 0}})
	return err
}

func init() { lazyInits = append(lazyInits, lazyInit17) }
