package amaro

import (
	"context"
	"errors"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/textcodec"
	"github.com/samyfodil/warp/nodejs/wasm"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
)

// An import is one of lib/wasm.js's module2.exports, which the wasm imports from
// __wbindgen_placeholder__, as its Go: stack holds its params, then its result.
type hostImport struct {
	name    string
	params  int
	results int
	fn      func(in *instance, stack []uint64)
}

func i32(v uint64) int32 { return int32(uint32(v)) }

// instantiateImports instantiates __wbindgen_placeholder__ in rt.
func instantiateImports(ctx context.Context, rt wazy.Runtime) error {
	b := rt.NewHostModuleBuilder("__wbindgen_placeholder__")
	for _, im := range imports {
		params := make([]wa.ValueType, im.params)
		results := make([]wa.ValueType, im.results)
		for i := range params {
			params[i] = wa.ValueTypeI32
		}
		for i := range results {
			results[i] = wa.ValueTypeI32
		}
		fn := im.fn
		b = b.NewFunctionBuilder().WithGoModuleFunction(wa.GoModuleFunc(func(ctx context.Context, _ wa.Module, stack []uint64) {
			fn(of(ctx), stack)
		}), params, results).Export(im.name)
	}
	_, err := b.Instantiate(ctx)
	return err
}

var imports = []hostImport{
	{"__wbindgen_string_get", 2, 0, (*instance).stringGet},
	{"__wbindgen_is_string", 1, 1, func(in *instance, s []uint64) { s[0] = b2i(in.getV(i32(s[0])).IsString()) }},
	{"__wbindgen_is_object", 1, 1, func(in *instance, s []uint64) {
		v := in.getV(i32(s[0]))
		s[0] = b2i(v.TypeOf() == "object" && !v.IsNull())
	}},
	{"__wbindgen_is_undefined", 1, 1, func(in *instance, s []uint64) { s[0] = b2i(in.getV(i32(s[0])).IsUndefined()) }},
	{"__wbindgen_in", 2, 1, func(in *instance, s []uint64) {
		key, o := in.getV(i32(s[0])), in.getV(i32(s[1]))
		must(in.f.In("module2.exports.__wbindgen_in", 408, 35, func() error {
			has, err := o.Has(key)
			s[0] = b2i(has)
			return err
		}))
	}},
	{"__wbg_new_23a2665fac83c611", 2, 1, asyncOnly},
	{"__wbindgen_is_falsy", 1, 1, func(in *instance, s []uint64) { s[0] = b2i(!in.getV(i32(s[0])).ToBoolean()) }},
	{"__wbg_getwithrefkey_1dc361bd10053bfe", 2, 1, func(in *instance, s []uint64) {
		o, key := in.getV(i32(s[0])), in.getV(i32(s[1]))
		in.result(s, "module2.exports.__wbg_getwithrefkey_1dc361bd10053bfe", 275, 34, func() (js.Value, error) { return o.GetKey(key) })
	}},
	{"__wbg_length_e2d2a49132c1b256", 1, 1, func(in *instance, s []uint64) { in.length(s, 303) }},
	{"__wbg_get_b9b93047fe3cf45b", 2, 1, func(in *instance, s []uint64) {
		o, i := in.getV(i32(s[0])), int64(uint32(s[1]))
		in.result(s, "module2.exports.__wbg_get_b9b93047fe3cf45b", 271, 34, func() (js.Value, error) { return o.GetIndex(i) })
	}},
	{"__wbindgen_string_new", 2, 1, func(in *instance, s []uint64) {
		v, err := in.r.ToValue(in.str(uint32(s[0]), uint32(s[1])))
		must(err)
		s[0] = in.addV(v)
	}},
	{"__wbg_toString_5285597960676b7b", 1, 1, func(in *instance, s []uint64) {
		o := in.getV(i32(s[0]))
		in.result(s, "module2.exports.__wbg_toString_5285597960676b7b", 375, 35, func() (js.Value, error) { return in.invoke(o, "toString") })
	}},
	{"__wbg_new_405e22f390576ce2", 0, 1, func(in *instance, s []uint64) {
		o, err := in.r.NewObject()
		must(err)
		s[0] = in.addV(o)
	}},
	{"__wbg_set_3f1d0b984ed272ed", 3, 0, func(in *instance, s []uint64) {
		o := in.getV(i32(s[0]))
		k, err := in.take(i32(s[1]))
		must(err)
		v, err := in.take(i32(s[2]))
		must(err)
		must(in.f.In("module2.exports.__wbg_set_3f1d0b984ed272ed", 349, 41, func() error { return o.SetKey(k, v) }))
	}},
	{"__wbindgen_boolean_get", 1, 1, func(in *instance, s []uint64) {
		v := in.getV(i32(s[0]))
		switch {
		case v.TypeOf() != "boolean":
			s[0] = 2
		default:
			s[0] = b2i(v.ToBoolean())
		}
	}},
	{"__wbg_newnoargs_105ed471475aaf50", 2, 1, func(in *instance, s []uint64) {
		var body js.Value
		if ptr, n := uint32(s[0]), uint32(s[1]); ptr == 0 {
			body = in.getV(int32(n))
		} else {
			var err error
			body, err = in.r.ToValue(in.str(ptr, n))
			must(err)
		}
		in.result(s, "module2.exports.__wbg_newnoargs_105ed471475aaf50", 334, 19, func() (js.Value, error) { return in.construct("Function", body) })
	}},
	{"__wbg_call_672a4d21634d4a24", 2, 1, func(in *instance, s []uint64) {
		fn, this := in.getV(i32(s[0])), in.getV(i32(s[1]))
		in.handleError(s, "module2.exports.__wbg_call_672a4d21634d4a24", 256, func() (js.Value, error) { return in.invoke(fn, "call", this) })
	}},
	{"__wbg_static_accessor_GLOBAL_88a902d13a557d07", 0, 1, func(in *instance, s []uint64) { in.global(s, "global") }},
	{"__wbg_static_accessor_GLOBAL_THIS_56578be7e9f832b0", 0, 1, func(in *instance, s []uint64) { in.global(s, "globalThis") }},
	{"__wbg_static_accessor_WINDOW_5de37043a91a9c40", 0, 1, func(in *instance, s []uint64) { in.global(s, "window") }},
	{"__wbg_static_accessor_SELF_37c5d418e4bf5819", 0, 1, func(in *instance, s []uint64) { in.global(s, "self") }},
	{"__wbg_call_7cccdd69e0791ae2", 3, 1, func(in *instance, s []uint64) {
		fn, this, a := in.getV(i32(s[0])), in.getV(i32(s[1])), in.getV(i32(s[2]))
		in.handleError(s, "module2.exports.__wbg_call_7cccdd69e0791ae2", 262, func() (js.Value, error) { return in.invoke(fn, "call", this, a) })
	}},
	{"__wbg_length_a446193dc22c12f8", 1, 1, func(in *instance, s []uint64) { in.length(s, 299) }},
	{"__wbindgen_memory", 0, 1, func(in *instance, s []uint64) {
		if in.memory.IsUndefined() {
			m, err := wasm.MemoryObject(in.r, in.mem)
			must(err)
			in.memory = m.Keep()
		}
		s[0] = in.addV(in.memory)
	}},
	{"__wbg_buffer_609cc3eee51ed158", 1, 1, func(in *instance, s []uint64) {
		o := in.getV(i32(s[0]))
		in.result(s, "module2.exports.__wbg_buffer_609cc3eee51ed158", 251, 35, func() (js.Value, error) { return o.Get("buffer") })
	}},
	{"__wbg_new_a12002a7f91c75be", 1, 1, func(in *instance, s []uint64) {
		x := in.getV(i32(s[0]))
		in.result(s, "module2.exports.__wbg_new_a12002a7f91c75be", 329, 19, func() (js.Value, error) { return in.construct("Uint8Array", x) })
	}},
	{"__wbg_set_65595bdd868b3009", 3, 0, func(in *instance, s []uint64) {
		u8, src, off := in.getV(i32(s[0])), in.getV(i32(s[1])), in.r.Number(float64(uint32(s[2])))
		must(in.f.In("module2.exports.__wbg_set_65595bdd868b3009", 352, 23, func() error {
			_, err := in.invoke(u8, "set", src, off)
			return err
		}))
	}},
	{"__wbg_instanceof_Uint8Array_17156bcf118086a9", 1, 1, func(in *instance, s []uint64) { in.instanceOf(s, "Uint8Array") }},
	{"__wbindgen_object_drop_ref", 1, 0, func(in *instance, s []uint64) { must(in.drop(i32(s[0]))) }},
	{"__wbindgen_object_clone_ref", 1, 1, func(in *instance, s []uint64) { s[0] = in.addV(in.getV(i32(s[0]))) }},
	{"__wbindgen_error_new", 2, 1, func(in *instance, s []uint64) {
		msg, err := in.r.ToValue(in.str(uint32(s[0]), uint32(s[1])))
		must(err)
		in.result(s, "module2.exports.__wbindgen_error_new", 404, 19, func() (js.Value, error) { return in.construct("Error", msg) })
	}},
	{"__wbindgen_jsval_loose_eq", 2, 1, func(in *instance, s []uint64) {
		a, b := in.getV(i32(s[0])), in.getV(i32(s[1]))
		must(in.f.In("module2.exports.__wbindgen_jsval_loose_eq", 433, 35, func() error {
			eq, err := in.r.Equals(a, b)
			s[0] = b2i(eq)
			return err
		}))
	}},
	{"__wbindgen_number_get", 2, 0, func(in *instance, s []uint64) {
		ret, v := uint32(s[0]), in.getV(i32(s[1]))
		f, is := 0.0, v.IsNumber()
		if is {
			f, _ = v.ToNumber()
		}
		in.mem.WriteFloat64Le(ret+8, f)
		in.mem.WriteUint32Le(ret, uint32(b2i(is)))
	}},
	{"__wbg_instanceof_ArrayBuffer_e14585432e3737fc", 1, 1, func(in *instance, s []uint64) { in.instanceOf(s, "ArrayBuffer") }},
	{"__wbg_entries_3265d4158b33e5dc", 1, 1, func(in *instance, s []uint64) {
		o := in.getV(i32(s[0]))
		in.result(s, "module2.exports.__wbg_entries_3265d4158b33e5dc", 267, 26, func() (js.Value, error) {
			object, err := in.globalGet("Object")
			if err != nil {
				return js.Value{}, err
			}
			return in.invoke(object, "entries", o)
		})
	}},
	{"__wbindgen_throw", 2, 0, func(in *instance, s []uint64) {
		msg, err := in.r.ToValue(in.str(uint32(s[0]), uint32(s[1])))
		must(err)
		must(in.f.In("module2.exports.__wbindgen_throw", 466, 13, func() error {
			e, err := in.construct("Error", msg)
			if err != nil {
				return err
			}
			return in.r.Throw(e)
		}))
	}},
	{"__wbindgen_debug_string", 2, 0, func(in *instance, s []uint64) {
		ret, v := uint32(s[0]), in.getV(i32(s[1]))
		var d string
		must(in.f.In("module2.exports.__wbindgen_debug_string", 397, 19, func() (err error) {
			d, err = in.debugString(v)
			return err
		}))
		ptr := in.passString(d)
		in.mem.WriteUint32Le(ret+4, in.vecLen)
		in.mem.WriteUint32Le(ret, ptr)
	}},
	{"__wbg_then_44b73946d2fb3e7d", 2, 1, asyncOnly},
	{"__wbg_queueMicrotask_97d92b4fcc8a61c5", 1, 0, asyncOnly},
	{"__wbg_queueMicrotask_d3219def82552485", 1, 1, asyncOnly},
	{"__wbindgen_is_function", 1, 1, func(in *instance, s []uint64) { s[0] = b2i(in.getV(i32(s[0])).TypeOf() == "function") }},
	{"__wbg_resolve_4851785c9c5f573d", 1, 1, asyncOnly},
	{"__wbindgen_cb_drop", 1, 1, asyncOnly},
	{"__wbindgen_closure_wrapper8369", 3, 1, asyncOnly},
}

// asyncOnly is an import only the wasm's transform imports, the async transform the bundle does not
// export: its promise, its microtasks and its closures.
func asyncOnly(*instance, []uint64) {
	panic(&thrown{errors.New("amaro: an import of the async transform, which nothing can call")})
}

func b2i(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// getV is get from an import.
func (in *instance) getV(idx int32) js.Value {
	v, err := in.get(idx)
	must(err)
	return v
}

// addV is add from an import, its index the import's result.
func (in *instance) addV(v js.Value) uint64 {
	idx, err := in.add(v)
	must(err)
	return uint64(uint32(idx))
}

// result runs fn in the frame of the import name, at line:col, and adds the value it makes.
func (in *instance) result(s []uint64, name string, line, col int, fn func() (js.Value, error)) {
	var v js.Value
	must(in.f.In(name, line, col, func() (err error) {
		v, err = fn()
		return err
	}))
	s[0] = in.addV(v)
}

// length is getObject(arg0).length, at line:35 of its import.
func (in *instance) length(s []uint64, line int) {
	o := in.getV(i32(s[0]))
	name := "module2.exports.__wbg_length_a446193dc22c12f8"
	if line == 303 {
		name = "module2.exports.__wbg_length_e2d2a49132c1b256"
	}
	must(in.f.In(name, line, 35, func() error {
		n, err := o.Get("length")
		if err != nil {
			return err
		}
		i, err := n.ToInt32()
		s[0] = uint64(uint32(i))
		return err
	}))
}

// handleError is handleError(f, args) around the import name's function, which starts at line: a
// throw is handed to the wasm (__wbindgen_exn_store), and the import returns undefined.
func (in *instance) handleError(s []uint64, name string, line int, call func() (js.Value, error)) {
	var v js.Value
	err := in.f.In(name, line-1, 14, func() error {
		return in.f.In("handleError", 56, 18, func() error {
			return in.f.In("", line, 37, func() (err error) {
				v, err = call()
				return err
			})
		})
	})
	var ex *js.Exception
	if !errors.As(err, &ex) {
		must(err)
		s[0] = in.addV(v)
		return
	}
	idx := in.addV(ex.Value())
	if _, err := in.call1(in.exnStore, idx); err != nil {
		panic(&thrown{err})
	}
	s[0] = 0
}

// global is a static accessor: typeof name === "undefined" ? null : name, 0 for none.
func (in *instance) global(s []uint64, name string) {
	v, err := in.globalGet(name)
	must(err)
	if v.IsNullish() {
		s[0] = 0
		return
	}
	s[0] = in.addV(v)
}

// instanceOf is getObject(arg0) instanceof ctor, false for a throw.
func (in *instance) instanceOf(s []uint64, ctor string) {
	o := in.getV(i32(s[0]))
	c, err := in.globalGet(ctor)
	is := false
	if err == nil {
		is, err = in.r.InstanceOf(o, c)
	}
	var ex *js.Exception
	if err != nil && !errors.As(err, &ex) {
		must(err)
	}
	s[0] = b2i(is && err == nil)
}

func (in *instance) globalGet(name string) (js.Value, error) {
	g, err := in.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	return g.Get(name)
}

// construct is new name(args...), name the global's.
func (in *instance) construct(name string, args ...js.Value) (js.Value, error) {
	ctor, err := in.globalGet(name)
	if err != nil {
		return js.Value{}, err
	}
	return in.r.New(ctor, args...)
}

// invoke is o[method](args...).
func (in *instance) invoke(o js.Value, method string, args ...js.Value) (js.Value, error) {
	fn, err := o.Get(method)
	if err != nil {
		return js.Value{}, err
	}
	return in.r.Call(fn, o, args...)
}

// ── strings ────────────────────────────────────────────────────────────────────────────────────

// str is getStringFromWasm0(ptr, len): the bytes decoded as UTF-8, a BOM kept, those past the
// memory's end left out as subarray leaves them.
func (in *instance) str(ptr, n uint32) string {
	size := in.mem.Size()
	ptr = min(ptr, size)
	n = min(n, size-ptr)
	b, _ := in.mem.Read(ptr, n)
	return textcodec.DecodeUTF8NoBOM(b)
}

// passString is passStringToWasm0(s, malloc, realloc): s as UTF-8, its lone surrogates U+FFFD as
// TextEncoder writes them, in memory wasm allocated, whose length it leaves in vecLen.
func (in *instance) passString(s string) uint32 {
	n := uint32(len(s))
	ptr, err := in.call1(in.malloc, uint64(n), 1)
	if err != nil {
		panic(&thrown{err})
	}
	if b, ok := in.mem.Read(ptr, n); ok {
		copy(b, s)
		wtf8.ReplaceSurrogates(b)
	}
	in.vecLen = n
	return ptr
}

// stringGet is __wbindgen_string_get(ret, idx): the string's pointer and length at ret, a pointer of
// 0 for a value no string.
func (in *instance) stringGet(s []uint64) {
	ret, v := uint32(s[0]), in.getV(i32(s[1]))
	var ptr uint32
	if v.IsString() {
		str, err := v.ToString()
		must(err)
		ptr = in.passString(str)
	}
	in.mem.WriteUint32Le(ret+4, in.vecLen)
	in.mem.WriteUint32Le(ret, ptr)
}

// debugString is lib/wasm.js's debugString(val), what the wasm's Debug of a JsValue prints.
func (in *instance) debugString(val js.Value) (string, error) {
	r, f := in.r, in.f
	switch t := val.TypeOf(); {
	case t == "number" || t == "boolean" || val.IsNullish():
		return val.ToString()
	case t == "string":
		s, err := val.ToString()
		return `"` + s + `"`, err
	case t == "symbol":
		var d js.Value
		err := f.In("debugString", 129, 33, func() (err error) {
			d, err = val.Get("description")
			return err
		})
		if err != nil || d.IsNullish() {
			return "Symbol", err
		}
		s, err := d.ToString()
		return "Symbol(" + s + ")", err
	case t == "function":
		var name js.Value
		if err := f.In("debugString", 137, 26, func() (err error) {
			name, err = val.Get("name")
			return err
		}); err != nil {
			return "", err
		}
		if name.IsString() {
			if s, _ := name.ToString(); s != "" {
				return "Function(" + s + ")", nil
			}
		}
		return "Function", nil
	}
	array, err := in.globalGet("Array")
	if err != nil {
		return "", err
	}
	var isArray js.Value
	if err := f.In("debugString", 144, 17, func() (err error) {
		isArray, err = in.invoke(array, "isArray", val)
		return err
	}); err != nil {
		return "", err
	}
	if isArray.ToBoolean() {
		return in.debugArray(val)
	}
	toString, err := in.globalGet("toString")
	if err != nil {
		return "", err
	}
	var tag string
	if err := f.In("debugString", 156, 66, func() error {
		v, err := r.Call(toString, val)
		if err == nil {
			tag, err = v.ToString()
		}
		return err
	}); err != nil {
		return "", err
	}
	className, ok := builtInMatch(tag)
	if !ok {
		var s string
		err := f.In("debugString", 161, 25, func() error {
			v, err := r.Call(toString, val)
			if err == nil {
				s, err = v.ToString()
			}
			return err
		})
		return s, err
	}
	if className == "Object" {
		var s string
		err := f.In("debugString", 165, 35, func() error {
			json, err := in.globalGet("JSON")
			if err != nil {
				return err
			}
			v, err := in.invoke(json, "stringify", val)
			if err == nil {
				s, err = v.ToString()
			}
			return err
		})
		var ex *js.Exception
		if errors.As(err, &ex) {
			return "Object", nil
		}
		return "Object(" + s + ")", err
	}
	errCtor, err := in.globalGet("Error")
	if err != nil {
		return "", err
	}
	var isErr bool
	if err := f.In("debugString", 170, 15, func() (err error) {
		isErr, err = r.InstanceOf(val, errCtor)
		return err
	}); err != nil || !isErr {
		return className, err
	}
	var parts [3]string
	for i, p := range [...]struct {
		key string
		col int
	}{{"name", 23}, {"message", 36}, {"stack", 7}} {
		line := 171
		if i == 2 {
			line = 172
		}
		if err := f.In("debugString", line, p.col, func() error {
			v, err := val.Get(p.key)
			if err == nil {
				parts[i], err = v.ToString()
			}
			return err
		}); err != nil {
			return "", err
		}
	}
	return parts[0] + ": " + parts[1] + "\n" + parts[2], nil
}

// debugArray is debugString's array: its elements' debug strings, between brackets.
func (in *instance) debugArray(val js.Value) (string, error) {
	var n int64
	if err := in.f.In("debugString", 145, 28, func() error {
		l, err := val.Get("length")
		if err == nil {
			var f float64
			f, err = l.ToNumber()
			n = int64(f)
		}
		return err
	}); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteByte('[')
	for i := int64(0); i < n; i++ {
		if i > 0 {
			b.WriteString(", ")
		}
		line, get, call := 151, 42, 27
		if i == 0 {
			line, get, call = 148, 35, 20
		}
		var e js.Value
		if err := in.f.In("debugString", line, get, func() (err error) {
			e, err = val.GetIndex(i)
			return err
		}); err != nil {
			return "", err
		}
		var s string
		if err := in.f.In("debugString", line, call, func() (err error) {
			s, err = in.debugString(e)
			return err
		}); err != nil {
			return "", err
		}
		b.WriteString(s)
	}
	b.WriteByte(']')
	return b.String(), nil
}

// builtInMatch is /\[object ([^\]]+)\]/.exec(s)[1]: the first "[object " a name and a "]" follow.
func builtInMatch(s string) (string, bool) {
	const open = "[object "
	for i := 0; ; i++ {
		j := strings.Index(s[i:], open)
		if j < 0 {
			return "", false
		}
		i += j
		rest := s[i+len(open):]
		if k := strings.IndexByte(rest, ']'); k > 0 {
			return rest[:k], true
		}
	}
}
