package runtime

import (
	"math"
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// What the embedding facade (package python, docs/58 §5) reaches the runtime through. The facade
// brackets each call with Enter and Leave: Enter takes the GIL as the main thread, Leave lets go of
// the values the call held for itself and releases the GIL, so the program's threads run between
// calls. Values the facade keeps are pinned.

// HostFunc is a Go function given to the program: the positional arguments and the keywords.
type HostFunc func(args []Value, kwn []string, kwv []Value) (Value, error)

type hostFunc struct {
	fn   HostFunc
	self Value // the tuple the builtin is bound to: (slot, name, module)
}

// hostCallID is the builtin a host function is bound to, so a host function is a
// builtin_function_or_method, as an embedder's C function is.
var hostCallID int

func init() {
	hostCallID = len(builtins)
	builtins = append(builtins, builtin{name: "hostcall", fn: func(r *Runtime, args []Value) (Value, error) {
		return r.callHostFunc(args, nil, nil)
	}, kw: func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return r.callHostFunc(args, kwn, kwv)
	}})
}

func (r *Runtime) callHostFunc(args []Value, kwn []string, kwv []Value) (Value, error) {
	if len(args) == 0 || args[0][0] != model.KTuple {
		return Value{}, raise("TypeError", "hostcall: no host function")
	}
	h, ok := r.hostFuncs[int(r.tupleAt(mem.Ref(args[0][1]), 0)[1])]
	if !ok {
		return Value{}, raise("SystemError", "hostcall: the host function is gone")
	}
	mark := len(r.roots)
	v, err := h.fn(args[1:], kwn, kwv)
	r.dropRoots(mark)
	if err != nil {
		return Value{}, err
	}
	return r.held(v), nil
}

// hostFuncOf is the bound host function m is, ok false for any other value.
func (r *Runtime) hostFuncOf(m Value) (name, module Value, ok bool) {
	if m[0] != model.KMeth {
		return Value{}, Value{}, false
	}
	if f := r.methFunc(m); f != (Value{model.KBuiltin, uint64(hostCallID)}) {
		return Value{}, Value{}, false
	}
	self := mem.Ref(r.methSelf(m)[1])
	return r.tupleAt(self, 1), r.tupleAt(self, 2), true
}

// hostFuncPass runs before the sweep: a host function the program no longer reaches is forgotten.
func (r *Runtime) hostFuncPass() {
	for slot, h := range r.hostFuncs {
		if ref := mem.Ref(h.self[1]); !r.m.IsMarked(ref) && !r.m.IsPinned(ref) {
			delete(r.hostFuncs, slot)
		}
	}
}

// NewHostFunc makes fn a builtin function called name, of module (None for none).
func (r *Runtime) NewHostFunc(name string, module Value, fn HostFunc) (Value, error) {
	n, err := r.newStr(name)
	if err != nil {
		return Value{}, err
	}
	r.hostFuncNext++
	slot := r.hostFuncNext
	self, err := r.newTuple([]Value{rawInt(int64(slot)), n, module})
	if err != nil {
		return Value{}, err
	}
	if r.hostFuncs == nil {
		r.hostFuncs = map[int]hostFunc{}
	}
	r.hostFuncs[slot] = hostFunc{fn: fn, self: self}
	return r.newMethod(model.KMeth, Value{model.KBuiltin, uint64(hostCallID)}, self)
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
	return err
}

// Close ends the run as CPython's shutdown does: err (the exception that ended it, if any)
// reported, the threads joined, the atexit handlers and finalizers run.
func (r *Runtime) Close(err error) error { return r.finish(err) }

// Enter starts a facade call: the GIL taken as the main thread. It returns the mark Leave gives back.
func (r *Runtime) Enter() (int, error) {
	if err := r.takeGIL(r.threads[1]); err != nil {
		return 0, err
	}
	return len(r.roots), nil
}

// Leave ends a facade call: the values it held for itself let go, an interrupt it did not see
// withdrawn, the GIL released.
func (r *Runtime) Leave(mark int) {
	r.dropRoots(mark)
	r.m.ClearInterrupt()
	r.releaseGIL()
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
	return r.call(r.builtinRef(run), []Value{code, Value{model.KGlobals, 0}})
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

// Repr is repr(v).
func (r *Runtime) Repr(v Value) (string, error) {
	var sb strings.Builder
	if err := r.writeRepr(&sb, v, nil); err != nil {
		return "", err
	}
	return sb.String(), nil
}

// Constructors.

func (r *Runtime) NewStr(s string) (Value, error)            { return r.newStr(s) }
func (r *Runtime) NewBytes(b []byte) (Value, error)          { return r.newBytes(string(b)) }
func (r *Runtime) NewBigInt(b *big.Int) (Value, error)       { return r.newBig(b) }
func (r *Runtime) NewList(vs []Value) (Value, error)         { return r.newList(vs) }
func (r *Runtime) NewTuple(vs []Value) (Value, error)        { return r.newTuple(vs) }
func (r *Runtime) NewDict() (Value, error)                   { return r.newDict() }
func (r *Runtime) DictSet(d, key, v Value) error             { return r.dictSet(mem.Ref(r.unwrap(d)[1]), key, v) }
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
func (r *Runtime) IsNone(v Value) bool { return v[0] == model.KNone }
func (r *Runtime) IsInt(v Value) bool  { return isIntLike(r.unwrap(v)) }
func (r *Runtime) IsFloat(v Value) bool {
	return r.unwrap(v)[0] == model.KFloat
}
func (r *Runtime) IsStr(v Value) bool { return r.unwrap(v)[0] == value.KindString }
func (r *Runtime) IsBytes(v Value) bool {
	u := r.unwrap(v)
	return u[0] == model.KBytes || u[0] == model.KByteArray
}
func (r *Runtime) IsList(v Value) bool  { return r.unwrap(v)[0] == model.KList }
func (r *Runtime) IsTuple(v Value) bool { return r.unwrap(v)[0] == model.KTuple }
func (r *Runtime) IsDict(v Value) bool  { return r.unwrap(v)[0] == model.KDict }

// BigIntOf is an int's value.
func (r *Runtime) BigIntOf(v Value) *big.Int { return new(big.Int).Set(r.bigOf(r.unwrap(v))) }

// FloatOf is a float's value.
func (r *Runtime) FloatOf(v Value) float64 { return math.Float64frombits(r.unwrap(v)[1]) }

// StrOf is a str's text, its UTF-8 (a lone surrogate as Python's surrogatepass would write it).
func (r *Runtime) StrOf(v Value) string { return r.m.ReadString(mem.Ref(r.unwrap(v)[1])) }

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
	_, err = r.call(r.builtinRef("exec"), []Value{code, Value{model.KGlobals, 0}})
	return err
}
