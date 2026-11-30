package builtin

import (
	_ "embed"
	"math/big"
	"slices"
	"unicode"

	"golang.org/x/text/width"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// The bindings util.inspect reads (lib/internal/util/inspect.js): V8's introspection in
// internalBinding('util') and 'types', from the engine's read-only calls (PromiseState, ProxyParts,
// CollectionEntries, IsArgumentsObject, IsModuleNamespace); ICU's column width ('icu'); the build
// configuration ('config'); and BuiltinModule.exists ('builtins').

type nativeKey struct{}

// native is the engine introspection the util and types bindings are built on, once per Runtime.
func native(r *js.Runtime) (js.Value, error) {
	if v, ok := r.Data(nativeKey{}).(js.Value); ok {
		return v, nil
	}
	n, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	fns := []struct {
		name string
		f    func(js.Value) (js.Value, error)
	}{
		// [state, result] as V8's GetPromiseDetails reports it: 0 pending, 1 fulfilled, 2 rejected.
		{"getPromiseDetails", func(v js.Value) (js.Value, error) {
			state, result, ok, err := r.PromiseState(v)
			if err != nil || !ok {
				return js.Value{}, err
			}
			code, err := r.ToValue(int(state))
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(code, result)
		}},
		{"getProxyDetails", func(v js.Value) (js.Value, error) {
			target, handler, ok, err := r.ProxyParts(v)
			if err != nil || !ok {
				return js.Value{}, err
			}
			return r.NewArray(target, handler)
		}},
		// [entries, isKeyValue], V8's previewEntries.
		{"previewEntries", func(v js.Value) (js.Value, error) {
			entries, pairs, kind, err := r.CollectionEntries(v)
			if err != nil || kind == js.CollectionNone {
				return js.Value{}, err
			}
			list, err := r.NewArray(entries...)
			if err != nil {
				return js.Value{}, err
			}
			isKeyValue, err := r.ToValue(pairs)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(list, isKeyValue)
		}},
		{"collectionKind", func(v js.Value) (js.Value, error) {
			_, _, k, err := r.CollectionEntries(v)
			if err != nil {
				return js.Value{}, err
			}
			kind := ""
			switch k {
			case js.CollectionMapIterator:
				kind = "MapIterator"
			case js.CollectionSetIterator:
				kind = "SetIterator"
			}
			return r.ToValue(kind)
		}},
		{"isArgumentsObject", func(v js.Value) (js.Value, error) { return r.ToValue(r.IsArgumentsObject(v)) }},
		{"internalClass", func(v js.Value) (js.Value, error) { return r.ToValue(r.InternalClass(v)) }},
		// An object a binding made, which V8 would see as having embedder fields.
		{"isHostObject", func(v js.Value) (js.Value, error) {
			_, ok := r.HostData(v)
			return r.ToValue(ok)
		}},
		{"require", func(id js.Value) (js.Value, error) { return Require(r, id.String()) }},
		{"isModuleNamespaceObject", func(v js.Value) (js.Value, error) { return r.ToValue(r.IsModuleNamespace(v)) }},
	}
	for _, e := range fns {
		f := e.f
		err := goutil.SetFunc(r, n, e.name, func(call js.FunctionCall) (js.Value, error) {
			return f(call.Argument(0))
		})
		if err != nil {
			return js.Value{}, err
		}
	}
	r.SetData(nativeKey{}, n)
	return n, nil
}

// typesBinding is internalBinding('types') (src/node_types.cc): V8's Value::IsX checks, in
// node's order.
func typesBinding(r *js.Runtime) (js.Value, error) {
	class := func(want ...string) func(js.Value) bool {
		return func(v js.Value) bool {
			c := r.InternalClass(v)
			for _, w := range want {
				if c == w {
					return true
				}
			}
			return false
		}
	}
	boxed := func(kind string) func(js.Value) bool {
		return func(v js.Value) bool {
			p, ok, err := r.BoxedPrimitive(v)
			return err == nil && ok && p.TypeOf() == kind
		}
	}
	isArrayBuffer := func(v js.Value) bool { return class("ArrayBuffer")(v) && !r.IsSharedArrayBuffer(v) }
	checks := []struct {
		name string
		is   func(js.Value) bool
	}{
		{"isExternal", func(js.Value) bool { return false }},
		{"isDate", class("Date")},
		{"isArgumentsObject", r.IsArgumentsObject},
		{"isBigIntObject", boxed("bigint")},
		{"isBooleanObject", boxed("boolean")},
		{"isNumberObject", boxed("number")},
		{"isStringObject", boxed("string")},
		{"isSymbolObject", boxed("symbol")},
		{"isNativeError", r.IsNativeError},
		{"isRegExp", class("RegExp")},
		{"isAsyncFunction", func(v js.Value) bool { _, async := r.FunctionKind(v); return async }},
		{"isGeneratorFunction", func(v js.Value) bool { gen, _ := r.FunctionKind(v); return gen }},
		{"isGeneratorObject", class("Generator", "AsyncGenerator")},
		{"isPromise", class("Promise")},
		{"isMap", class("Map")},
		{"isSet", class("Set")},
		{"isMapIterator", class("MapIterator")},
		{"isSetIterator", class("SetIterator")},
		{"isWeakMap", class("WeakMap")},
		{"isWeakSet", class("WeakSet")},
		{"isArrayBuffer", isArrayBuffer},
		{"isDataView", class("DataView")},
		{"isSharedArrayBuffer", r.IsSharedArrayBuffer},
		{"isProxy", func(v js.Value) bool { _, _, ok, err := r.ProxyParts(v); return err == nil && ok }},
		{"isModuleNamespaceObject", r.IsModuleNamespace},
		{"isAnyArrayBuffer", func(v js.Value) bool { return isArrayBuffer(v) || r.IsSharedArrayBuffer(v) }},
		{"isBoxedPrimitive", func(v js.Value) bool { _, ok, err := r.BoxedPrimitive(v); return err == nil && ok }},
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, c := range checks {
		is := c.is
		f, err := r.NewScopedFunction(c.name, func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(is(call.Argument(0)))
		})
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(c.name, f); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// utilIntrospection puts on o the introspection half of internalBinding('util') (src/node_util.cc)
// that util.inspect reads, in node's order. getConstructorName answers the builtin kind of an object
// whose prototype chain names no constructor, where V8 answers the class it was made by.
func utilIntrospection(r *js.Runtime, o js.Value) error {
	constants, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, c := range []struct {
		name string
		v    int
	}{{"kPending", 0}, {"kFulfilled", 1}, {"kRejected", 2}, {"kExiting", 0}, {"kExitCode", 1}, {"kHasExitCode", 2},
		{"ALL_PROPERTIES", 0}, {"ONLY_WRITABLE", int(js.OnlyWritable)}, {"ONLY_ENUMERABLE", int(js.OnlyEnumerable)},
		{"ONLY_CONFIGURABLE", int(js.OnlyConfigurable)}, {"SKIP_STRINGS", int(js.SkipStrings)}, {"SKIP_SYMBOLS", int(js.SkipSymbols)},
		{"kDisallowCloneAndTransfer", 0}, {"kTransferable", 1}, {"kCloneable", 2}} {
		if err := constants.Set(c.name, c.v); err != nil {
			return err
		}
	}
	if err := o.Set("constants", constants); err != nil {
		return err
	}
	builtinKinds := []string{"Map", "Set", "WeakMap", "WeakSet", "Promise", "Date", "RegExp", "ArrayBuffer", "DataView"}
	fns := []struct {
		name string
		fn   js.Func
	}{
		// getOwnNonIndexProperties(obj, filter): obj's own keys but its indices, by V8's PropertyFilter.
		{"getOwnNonIndexProperties", func(call js.FunctionCall) (js.Value, error) {
			filter, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			keys, err := call.Argument(0).OwnPropertyNames(js.PropertyFilter(filter), true)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(keys...)
		}},
		// [state, result], V8's promise state and result; undefined for anything but a promise.
		{"getPromiseDetails", func(call js.FunctionCall) (js.Value, error) {
			state, result, ok, err := r.PromiseState(call.Argument(0))
			if err != nil || !ok {
				return js.Value{}, err
			}
			code, err := r.ToValue(int(state))
			if err != nil {
				return js.Value{}, err
			}
			if state == js.PromisePending {
				return r.NewArray(code)
			}
			return r.NewArray(code, result)
		}},
		// getProxyDetails(value, showProxy = true): [target, handler], or the target alone.
		{"getProxyDetails", func(call js.FunctionCall) (js.Value, error) {
			target, handler, ok, err := r.ProxyParts(call.Argument(0))
			if err != nil || !ok {
				return js.Value{}, err
			}
			if show := call.Argument(1); !show.IsUndefined() && !show.ToBoolean() {
				return target, nil
			}
			return r.NewArray(target, handler)
		}},
		// previewEntries(value, isIterator): a collection's entries, with whether they are key-value
		// pairs for an iterator.
		{"previewEntries", func(call js.FunctionCall) (js.Value, error) {
			entries, pairs, kind, err := r.CollectionEntries(call.Argument(0))
			if err != nil || kind == js.CollectionNone {
				return js.Value{}, err
			}
			list, err := r.NewArray(entries...)
			if err != nil || !call.Argument(1).ToBoolean() {
				return list, err
			}
			isKeyValue, err := r.ToValue(pairs)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewArray(list, isKeyValue)
		}},
		{"getConstructorName", func(call js.FunctionCall) (js.Value, error) {
			v := call.Argument(0)
			name := "Object"
			switch class := r.InternalClass(v); {
			case v.IsArray():
				name = "Array"
			case v.IsFunction():
				name = "Function"
			case slices.Contains(builtinKinds, class) && !r.IsSharedArrayBuffer(v):
				name = class
			case r.IsSharedArrayBuffer(v):
				name = "SharedArrayBuffer"
			case r.TypedArrayName(v) != "":
				name = r.TypedArrayName(v)
			case r.IsNativeError(v):
				name = "Error"
			default:
				if p, ok, err := r.BoxedPrimitive(v); err != nil {
					return js.Value{}, err
				} else if ok {
					name = map[string]string{"number": "Number", "string": "String", "boolean": "Boolean", "bigint": "BigInt", "symbol": "Symbol"}[p.TypeOf()]
				}
			}
			return r.ToValue(name)
		}},
		{"getExternalValue", func(js.FunctionCall) (js.Value, error) { return r.ToValue(big.NewInt(0)) }},
	}
	for _, f := range fns {
		if err := goutil.SetFunc(r, o, f.name, f.fn); err != nil {
			return err
		}
	}
	return nil
}

// stringWidth is node's icu.getStringWidth(str) with its defaults (ambiguous characters narrow,
// emoji sequences expanded): the sum of each code point's column width, as node_i18n.cc's
// GetColumnWidth gives it. East Asian Wide and Fullwidth are two columns; control, format, enclosing
// and nonspacing marks are none (the soft hyphen aside); everything else is one.
func stringWidth(s string) int {
	n := 0
	for _, c := range s {
		switch width.LookupRune(c).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			n += 2
			continue
		}
		if c != 0xAD && (unicode.In(c, unicode.Cc, unicode.Cf, unicode.Me, unicode.Mn) || c >= 0x1F3FB && c <= 0x1F3FF) {
			continue
		}
		n++
	}
	return n
}

func init() {
	RegisterBinding("types", typesBinding)
	RegisterBinding("serdes", serdesBinding)
	RegisterBinding("icu", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		err = goutil.SetFunc(r, o, "getStringWidth", func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(stringWidth(call.Argument(0).String()))
		})
		return o, err
	})
	// hasIntl: the engine has Intl, and string widths come from Unicode's tables (icu above).
	// hasOpenSSL: the build has crypto and TLS (Go's, in nodejs/crypto and nodejs/tls).
	RegisterBinding("config", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set("hasOpenSSL", true); err != nil {
			return js.Value{}, err
		}
		return o, o.Set("hasIntl", true)
	})
	// internalBinding('builtins') (src/node_builtins.cc): the builtin ids, each one's function, and
	// where realm.js hands back its loaders.
	RegisterBinding("builtins", func(r *js.Runtime) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set("builtinIds", builtinIDs()); err != nil {
			return js.Value{}, err
		}
		fns := map[string]js.Func{
			"compileFunction": func(call js.FunctionCall) (js.Value, error) {
				return compileFunction(r, call.Argument(0).String())
			},
			"setInternalLoaders": func(call js.FunctionCall) (js.Value, error) {
				s, err := get(r)
				if err != nil {
					return js.Value{}, err
				}
				s.binding, s.require = call.Argument(0), call.Argument(1)
				return js.Value{}, nil
			},
			// No code cache is built in: every builtin compiles from its source.
			"hasCachedBuiltins": func(js.FunctionCall) (js.Value, error) { return r.ToValue(false) },
		}
		for name, f := range fns {
			if err := goutil.SetFunc(r, o, name, f); err != nil {
				return js.Value{}, err
			}
		}
		natives, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, id := range builtinIDs() {
			if src := source(id); src != "" {
				if err := natives.Set(id, src); err != nil {
					return js.Value{}, err
				}
			}
		}
		return o, o.Set("natives", natives)
	})

}
