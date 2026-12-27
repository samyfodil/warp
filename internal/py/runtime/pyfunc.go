package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Python functions on the shared layout (docs/56 §7.44): a function object cell (FuncObjBodySize)
// whose internal cell is a TagFuncCell running artifact function fi, its closure the cell's upvalue
// array of value boxes. Defaults, the attribute dict, annotations and the code object are internal
// (private) properties of the object, so a function carries all its state in the arena.

const (
	pkDefaults    = "\x00PyDefaults"
	pkKwDefaults  = "\x00PyKwDefaults"
	pkDict        = "\x00PyDict"
	pkAnnotations = "\x00PyAnnotations"
	pkCode        = "\x00PyCode"
	pkTypeParams  = "\x00PyTypeParams"
)

func isFunction(v Value) bool { return v.Kind == value.KindFunction }

// newFunction makes a function object running fi with the given upvalue array (0 for none), its
// globals those of the running frame.
func (r *Runtime) newFunction(fi int, upvals uint32) (Value, error) {
	return r.newFunctionIn(fi, upvals, r.curGlobals())
}

// newFunctionIn is newFunction with globals g, 0 for the program's (docs/56 §7.56).
func (r *Runtime) newFunctionIn(fi int, upvals uint32, g mem.Ref) (Value, error) {
	if fi >= len(r.art.Funcs) {
		r.unitOf(fi).pending = false
	}
	obj, err := r.heap.NewObject(value.FuncObjBodySize, 0)
	if err != nil {
		return Value{}, err
	}
	fn := r.held(Value{Kind: value.KindFunction, Payload: uint64(obj)})
	fc, err := r.heap.NewFuncCell(value.FuncKindJS, uint32(fi))
	if err != nil {
		return Value{}, err
	}
	r.heap.WriteU32(fc, value.FuncUpvalsOff, upvals)
	r.setCellRef(mem.Ref(fc), value.FuncEnvOff, uint32(g))
	r.setCellRef(mem.Ref(fc), value.FuncBuiltinsOff, uint32(r.builtinsFor(g)))
	r.heap.SetInternal(obj, fc)
	return fn, nil
}

func (r *Runtime) funcCell(fn Value) uint32 { return r.heap.ObjInternal(uint32(fn.Payload)) }

// fnBuiltins is the builtins a function was made with, 0 for the builtins module's (docs/56 §7.96).
func (r *Runtime) fnBuiltins(fn Value) mem.Ref {
	return mem.Ref(r.heap.ReadU32(r.funcCell(fn), value.FuncBuiltinsOff))
}

// builtinsFor is _PyEval_BuiltinsFromGlobals: the builtins of code made or run with globals g, its
// __builtins__ (a module gives its dict), else the running frame's; 0 is the builtins module's
// dict. Only a dict counts, as warp's lookups never consulted another mapping.
func (r *Runtime) builtinsFor(g mem.Ref) mem.Ref {
	if g == 0 {
		return 0
	}
	if b, ok := r.dictGetStr(g, "__builtins__"); ok {
		switch {
		case b.Kind == model.KDict && mem.Ref(b.Payload) != r.builtinsDict:
			return mem.Ref(b.Payload)
		case b.Kind == model.KModule && b != r.builtinsMod:
			return r.moduleDict(b)
		}
		return 0
	}
	if len(r.frames) > 0 {
		return r.frames[len(r.frames)-1].builtins
	}
	return 0
}

// builtinsValue is builtins b as a Python dict, the builtins module's for 0.
func (r *Runtime) builtinsValue(b mem.Ref) (Value, error) {
	if b != 0 {
		return Value{Kind: model.KDict, Payload: uint64(b)}, nil
	}
	if r.builtinsDict != 0 {
		return Value{Kind: model.KDict, Payload: uint64(r.builtinsDict)}, nil
	}
	if _, err := r.importModule("builtins"); err != nil {
		return Value{}, err
	}
	return Value{Kind: model.KDict, Payload: uint64(r.builtinsDict)}, nil
}

// fnGlobals is the globals dict a function runs with, 0 for the program's.
func (r *Runtime) fnGlobals(fn Value) mem.Ref {
	return mem.Ref(r.heap.ReadU32(r.funcCell(fn), value.FuncEnvOff))
}

// curBuiltins is the running frame's builtins, 0 for the builtins module's.
func (r *Runtime) curBuiltins() mem.Ref {
	if len(r.frames) == 0 {
		return 0
	}
	return r.frames[len(r.frames)-1].builtins
}

// curGlobals is the running frame's globals, 0 for the program's.
func (r *Runtime) curGlobals() mem.Ref {
	if len(r.frames) == 0 {
		return 0
	}
	return r.frames[len(r.frames)-1].globals
}

// globalsValue is globals g as a Python value: the dict, or the program's globals.
func globalsValue(g mem.Ref) Value {
	if g == 0 {
		return Value{Kind: model.KGlobals, Payload: 0}
	}
	return Value{Kind: model.KDict, Payload: uint64(g)}
}

// defFunc is the function a def whose defaults are constants and which closes over nothing makes: a
// new one each time, as CPython makes one per execution of the def.
func (r *Runtime) defFunc(u *codeUnit, k int, g mem.Ref) (Value, error) {
	return r.newFunctionIn(u.base+int(u.art.Constants[k].Payload), 0, g)
}

// funcIndex is the artifact function a function object runs.
func (r *Runtime) funcIndex(fn Value) int {
	return int(r.heap.ReadU32(r.funcCell(fn), value.FuncTargetOff))
}

// upvalBox is the value box of fn's upvalue i.
func (r *Runtime) upvalBox(fn Value, i int) uint32 {
	return r.heap.ReadU32(r.heap.ReadU32(r.funcCell(fn), value.FuncUpvalsOff), 4*i)
}

// fnProp reads one of a function's internal properties.
func (r *Runtime) fnProp(fn Value, name string) (Value, bool) {
	k, err := r.internKey(name)
	if err != nil {
		return Value{}, false
	}
	cell, off, _, ok := r.heap.OwnEntry(uint32(fn.Payload), k, 0)
	if !ok {
		return Value{}, false
	}
	return r.heap.EntryRaw(cell, off), true
}

// setFnProp writes one of a function's internal properties.
func (r *Runtime) setFnProp(fn Value, name string, v Value) error {
	if name == pkDefaults || name == pkKwDefaults {
		r.noteOwnDefaults(fn)
	}
	k, err := r.internKey(name)
	if err != nil {
		return err
	}
	if cell, off, _, ok := r.heap.OwnEntry(uint32(fn.Payload), k, 0); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, v)
		return nil
	}
	return r.heap.AppendProp(uint32(fn.Payload), k, v, value.PropPrivate|value.PropWritable)
}

// newBox is a closure cell: a shared value box holding v.
func (r *Runtime) newBox(v Value) (Value, error) {
	ref, err := r.heap.AllocBox(v)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: value.KindBox, Payload: uint64(ref)}), nil
}

func (r *Runtime) boxGet(box uint32) Value    { return r.heap.ReadBox(box) }
func (r *Runtime) boxSet(box uint32, v Value) { r.heap.WriteBox(box, v) }

// newUpvals is an upvalue array holding the given box refs.
func (r *Runtime) newUpvals(boxes []uint32) (uint32, error) {
	ref, err := r.m.Alloc(value.TagUpvals, uint32(4*len(boxes)))
	if err != nil {
		return 0, err
	}
	for i, b := range boxes {
		r.m.WriteU32(ref, 4*i, b)
		r.incRef(Value{Kind: value.KindBox, Payload: uint64(b)})
	}
	return uint32(ref), nil
}

// fnPropOr is fnProp, None when the property is absent.
func (r *Runtime) fnPropOr(fn Value, name string) Value {
	if v, ok := r.fnProp(fn, name); ok {
		return v
	}
	return None
}

// closureTuple is fn.__closure__: its upvalue boxes as cell objects, None when it has none.
func (r *Runtime) closureTuple(fn Value) (Value, error) {
	up := r.heap.ReadU32(r.funcCell(fn), value.FuncUpvalsOff)
	if up == 0 {
		return None, nil
	}
	cells := make([]Value, len(r.pyFunc(r.funcIndex(fn)).FreeNames))
	for i := range cells {
		cells[i] = Value{Kind: value.KindBox, Payload: uint64(r.heap.ReadU32(up, 4*i))}
	}
	return r.newTuple(cells)
}

// fnAttrProps are the private entries that hold a function's assigned __name__, __qualname__,
// __doc__ and __module__.
var fnAttrProps = map[string]string{"__name__": "\x00PyName", "__qualname__": "\x00PyQualname",
	"__doc__": "\x00PyDoc", "__module__": "\x00PyModule"}

// setFuncAttr assigns one of a function's own attributes, as Objects/funcobject.c's setters; handled
// is false for any other name, which goes to the function's dict.
func (r *Runtime) setFuncAttr(fn Value, name string, v Value) (bool, error) {
	switch name {
	case "__type_params__":
		if v.Kind != model.KTuple {
			return true, raise("TypeError", "__type_params__ must be set to a tuple")
		}
		return true, r.setFnProp(fn, pkTypeParams, v)
	case "__annotations__":
		if v.Kind != model.KDict {
			return true, raise("TypeError", "__annotations__ must be set to a dict object")
		}
		return true, r.setFnProp(fn, pkAnnotations, v)
	case "__name__", "__qualname__":
		if r.unwrap(v).Kind != value.KindString {
			return true, raise("TypeError", "%s must be set to a string object", name)
		}
		return true, r.setFnProp(fn, fnAttrProps[name], r.unwrap(v))
	case "__doc__", "__module__":
		return true, r.setFnProp(fn, fnAttrProps[name], v)
	case "__defaults__":
		if v.Kind != model.KTuple && v.Kind != model.KNone {
			return true, raise("TypeError", "__defaults__ must be set to a tuple object")
		}
		return true, r.setFnProp(fn, pkDefaults, v)
	case "__kwdefaults__":
		if v.Kind != model.KDict && v.Kind != model.KNone {
			return true, raise("TypeError", "__kwdefaults__ must be set to a dict object")
		}
		return true, r.setFnProp(fn, pkKwDefaults, v)
	case "__dict__":
		if v.Kind != model.KDict {
			return true, raise("TypeError", "__dict__ must be set to a dictionary, not a '%s'", r.typeName(v))
		}
		return true, r.setFnProp(fn, pkDict, v)
	case "__code__":
		fi, ok := r.codeFunc(v)
		if !ok {
			return true, raise("TypeError", "__code__ must be set to a code object")
		}
		return true, r.setFuncCode(fn, fi, v)
	case "__globals__", "__closure__", "__builtins__":
		return true, raise("AttributeError", "readonly attribute")
	}
	return false, nil
}

// setFuncCode makes fn run code fi: what the function owns rather than its code (its names, doc and
// defaults) is first kept in its own entries, then the cell's target moves.
func (r *Runtime) setFuncCode(fn Value, fi int, code Value) error {
	have := len(r.pyFunc(r.funcIndex(fn)).FreeNames)
	if want := len(r.pyFunc(fi).FreeNames); want != have {
		q, err := r.getAttr(fn, "__name__")
		if err != nil {
			return err
		}
		return raise("ValueError", "%s() requires a code object with %d free vars, not %d", r.m.ReadString(mem.Ref(q.Payload)), have, want)
	}
	for _, n := range []string{"__name__", "__qualname__", "__doc__", "__defaults__", "__kwdefaults__"} {
		prop := fnAttrProps[n]
		switch n {
		case "__defaults__":
			prop = pkDefaults
		case "__kwdefaults__":
			prop = pkKwDefaults
		}
		if _, ok := r.fnProp(fn, prop); ok {
			continue
		}
		v, err := r.getAttr(fn, n)
		if err != nil {
			return err
		}
		if err := r.setFnProp(fn, prop, v); err != nil {
			return err
		}
	}
	r.heap.WriteU32(r.funcCell(fn), value.FuncTargetOff, uint32(fi))
	return r.setFnProp(fn, pkCode, code)
}

// functionType is types.FunctionType(code, globals, name=None, argdefs=None, closure=None).
func (r *Runtime) functionType(args []Value) (Value, error) {
	if err := arity("function", args, 2, 5); err != nil {
		return Value{}, err
	}
	fi, ok := r.codeFunc(args[0])
	if !ok {
		return Value{}, raise("TypeError", "function() argument 'code' must be code, not %s", r.typeName(args[0]))
	}
	var g mem.Ref
	switch args[1].Kind {
	case model.KDict:
		g = mem.Ref(args[1].Payload)
	case model.KGlobals:
	default:
		return Value{}, raise("TypeError", "function() argument 'globals' must be dict, not %s", r.typeName(args[1]))
	}
	opt := func(i int) Value {
		if i < len(args) {
			return args[i]
		}
		return None
	}
	name, defs, closure := opt(2), opt(3), opt(4)
	if name.Kind != model.KNone && r.unwrap(name).Kind != value.KindString {
		return Value{}, raise("TypeError", "arg 3 (name) must be None or string")
	}
	if defs.Kind != model.KNone && defs.Kind != model.KTuple {
		return Value{}, raise("TypeError", "arg 4 (defaults) must be None or tuple")
	}
	nfree := len(r.pyFunc(fi).FreeNames)
	var cells []Value
	if closure.Kind == model.KTuple {
		cells, _ = r.items(closure)
	} else if closure.Kind != model.KNone {
		return Value{}, raise("TypeError", "arg 5 (closure) must be tuple")
	}
	if nfree > 0 && closure.Kind == model.KNone {
		return Value{}, raise("TypeError", "arg 5 (closure) must be tuple")
	}
	if len(cells) != nfree {
		return Value{}, raise("ValueError", "%s requires closure of length %d, not %d", r.coName(fi), nfree, len(cells))
	}
	var upvals uint32
	if nfree > 0 {
		boxes := make([]uint32, nfree)
		for i, c := range cells {
			if c.Kind != value.KindBox {
				return Value{}, raise("TypeError", "arg 5 (closure) expected cell, found %s", r.typeName(c))
			}
			boxes[i] = uint32(c.Payload)
		}
		var err error
		if upvals, err = r.newUpvals(boxes); err != nil {
			return Value{}, err
		}
	}
	fn, err := r.newFunctionIn(fi, upvals, g)
	if err != nil {
		return Value{}, err
	}
	if err := r.setFnProp(fn, pkCode, args[0]); err != nil {
		return Value{}, err
	}
	if name.Kind == value.KindString {
		if err := r.setFnProp(fn, fnAttrProps["__name__"], name); err != nil {
			return Value{}, err
		}
	}
	// The defaults are the function's, never the code's: argdefs or none.
	if err := r.setFnProp(fn, pkDefaults, defs); err != nil {
		return Value{}, err
	}
	if err := r.setFnProp(fn, pkKwDefaults, None); err != nil {
		return Value{}, err
	}
	return fn, nil
}
