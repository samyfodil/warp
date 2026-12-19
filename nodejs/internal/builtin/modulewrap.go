package builtin

import (
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// internalBinding('module_wrap') (src/module_wrap.cc): ModuleWrap, node's handle on an ES module
// record, over the Runtime's module records (js.Module), and the realm's import() and import.meta
// callbacks.

type moduleWrap struct {
	m         *js.Module
	obj       js.Value
	synthetic bool
	steps     js.Value // a synthetic module's evaluation steps, until they run
	src       string   // a source text module's source
}

type moduleWraps struct {
	byModule map[*js.Module]*moduleWrap
}

const requiredModuleFacadeURL = "node:internal/require_module_default_facade"
const requiredModuleFacadeSource = "export * from 'original'; export { default } from 'original'; export const __esModule = true;"

func init() {
	RegisterBinding("module_wrap", moduleWrapBinding)
}

func moduleWrapBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ws := &moduleWraps{byModule: map[*js.Module]*moduleWrap{}}
	hostDefined, err := PrivateSymbol(r, "host_defined_option_symbol")
	if err != nil {
		return js.Value{}, err
	}
	sourceMapData, err := PrivateSymbol(r, "source_map_data_private_symbol")
	if err != nil {
		return js.Value{}, err
	}
	syms, err := Binding(r, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	importedCJS, err := syms.Get("imported_cjs_symbol")
	if err != nil {
		return js.Value{}, err
	}
	illegal := func() error { return nerrors.Throw(r.NewError("TypeError", "Illegal invocation")) }
	wrapOf := func(this js.Value) (*moduleWrap, error) {
		if d, ok := r.HostData(this); ok {
			if w, ok := d.(*moduleWrap); ok {
				return w, nil
			}
		}
		return nil, illegal()
	}
	ctor, err := r.NewAPIConstructor("ModuleWrap", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, illegal()
		}
		url := call.Argument(0).String()
		// A module of a vm context is made, and so runs, in that context.
		in := func(f func() error) error { return f() }
		if sandbox := call.Argument(1); !sandbox.IsUndefined() {
			global, err := contextGlobal(r, sandbox)
			if err != nil {
				return js.Value{}, err
			}
			in = func(f func() error) error { return r.InContext(global, f) }
		}
		w := &moduleWrap{obj: call.This}
		if names := call.Argument(2); names.IsArray() {
			items, err := arrayItems(names)
			if err != nil {
				return js.Value{}, err
			}
			exports := make([]string, len(items))
			for i, n := range items {
				exports[i] = n.String()
			}
			w.synthetic, w.steps = true, call.Argument(3)
			if err := in(func() (err error) {
				w.m, err = r.NewSyntheticModule(url, exports, func(*js.Module) error {
					steps := w.steps
					w.steps = js.Value{}
					_, err := r.Call(steps, w.obj)
					return err
				})
				return err
			}); err != nil {
				return js.Value{}, err
			}
			if cjs := call.Argument(4); cjs.IsObject() {
				if err := call.This.SetKey(importedCJS, cjs); err != nil {
					return js.Value{}, err
				}
			}
		} else {
			src := call.Argument(2).String()
			lineOff, err := call.Argument(3).ToInt32()
			if err != nil {
				return js.Value{}, err
			}
			colOff, err := call.Argument(4).ToInt32()
			if err != nil {
				return js.Value{}, err
			}
			var p *js.Program
			if opt := call.Argument(5); !opt.IsUndefined() && !opt.IsSymbol() {
				// A code cache, as createCachedData gives one: the module compiled ahead of time.
				cached, err := js.LoadProgram(buffer.Bytes(r, opt))
				if err != nil || !cached.IsModule() || cached.Source() != src {
					return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_VM_MODULE_CACHED_DATA_REJECTED", "cachedData buffer was rejected"))
				}
				p = cached
			}
			id := call.Argument(5)
			if !id.IsSymbol() {
				if id, err = r.NewSymbol(url); err != nil {
					return js.Value{}, err
				}
			}
			if err := require.Sealed(r, url, true); err != nil {
				return js.Value{}, err
			}
			if p == nil {
				if p, err = require.CompiledFor(r, url, src); err != nil {
					return js.Value{}, err
				}
			}
			if err := in(func() (err error) {
				if p != nil && p.IsModule() {
					w.m, err = r.NewProgramModuleAt(url, p, int(lineOff), int(colOff))
				} else {
					w.m, err = r.NewSourceModuleAt(url, src, int(lineOff), int(colOff))
				}
				return err
			}); err != nil {
				return js.Value{}, compileFailed(r, err, 0, 0, false)
			}
			w.src = src
			if err := w.m.SetHostDefined(id); err != nil {
				return js.Value{}, err
			}
			if err := call.This.SetKey(hostDefined, id); err != nil {
				return js.Value{}, err
			}
			smu := js.Value{}
			if u, ok := sourceMappingURL(src); ok {
				if smu, err = r.ToValue(u); err != nil {
					return js.Value{}, err
				}
			}
			if err := call.This.Set("sourceMapURL", smu); err != nil {
				return js.Value{}, err
			}
		}
		if err := call.This.Set("url", url); err != nil {
			return js.Value{}, err
		}
		if err := call.This.SetKey(sourceMapData, js.Value{}); err != nil {
			return js.Value{}, err
		}
		ws.byModule[w.m] = w
		return js.Value{}, r.SetHostData(call.This, w)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	method := func(f func(w *moduleWrap, call js.FunctionCall) (js.Value, error)) js.Func {
		return func(call js.FunctionCall) (js.Value, error) {
			w, err := wrapOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return f(w, call)
		}
	}
	notInstantiated := func(msg string) error { return nerrors.Throw(r.NewError("Error", msg)) }
	requireAsync := func(call js.FunctionCall) error {
		msg := "require() cannot be used on an ESM graph with top-level await. Use import() instead. To see where the top-level await comes from, use --experimental-print-required-tla."
		if p := call.Argument(1); p.IsString() {
			msg += "\n  From " + p.String()
		}
		if f := call.Argument(0); f.IsString() {
			msg += "\n  Requiring " + f.String()
		}
		return nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_REQUIRE_ASYNC_MODULE", msg))
	}
	fns := map[string]js.Func{
		"link": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			specs, err := arrayItems(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			mods, err := arrayItems(call.Argument(1))
			if err != nil {
				return js.Value{}, err
			}
			if len(specs) != len(mods) {
				return js.Value{}, illegal()
			}
			deps := make(map[string]*js.Module, len(specs))
			for i, s := range specs {
				d, err := wrapOf(mods[i])
				if err != nil {
					return js.Value{}, err
				}
				deps[s.String()] = d.m
			}
			w.m.Link(deps)
			return js.Value{}, nil
		}),
		"getModuleRequests": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			var out []js.Value
			for _, req := range w.m.Requests() {
				o, err := nullProtoObject(r)
				if err != nil {
					return js.Value{}, err
				}
				attrs, err := nullProtoObject(r)
				if err != nil {
					return js.Value{}, err
				}
				for _, k := range attributeKeys(req.Attributes) {
					if err := attrs.Set(k, req.Attributes[k]); err != nil {
						return js.Value{}, err
					}
				}
				if err := o.Set("specifier", req.Specifier); err != nil {
					return js.Value{}, err
				}
				if err := o.Set("attributes", attrs); err != nil {
					return js.Value{}, err
				}
				out = append(out, o)
			}
			return r.NewArray(out...)
		}),
		"instantiate": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			return js.Value{}, decorateLinkError(r, w.m.Instantiate())
		}),
		"instantiateSync": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			if err := w.m.Instantiate(); err != nil {
				return js.Value{}, decorateLinkError(r, err)
			}
			return r.ToValue(w.m.IsGraphAsync())
		}),
		"evaluate": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			timeout, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			return runBounded(r, timeout, call.Argument(1).ToBoolean(), w.m.Evaluate)
		}),
		"evaluateSync": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			p, err := w.m.Evaluate()
			if err != nil {
				return js.Value{}, err
			}
			if err := throwIfRejected(r, p); err != nil {
				return js.Value{}, err
			}
			if w.m.IsGraphAsync() {
				return js.Value{}, requireAsync(call)
			}
			return w.m.Namespace()
		}),
		"getNamespaceSync": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			switch w.m.Status() {
			case js.ModuleUninstantiated, js.ModuleInstantiating:
				return js.Value{}, notInstantiated("Cannot get namespace, module has not been instantiated")
			}
			if w.m.IsGraphAsync() {
				return js.Value{}, requireAsync(call)
			}
			return w.m.Namespace()
		}),
		"getNamespace": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			switch w.m.Status() {
			case js.ModuleUninstantiated, js.ModuleInstantiating:
				return js.Value{}, notInstantiated("cannot get namespace, module has not been instantiated")
			}
			return w.m.Namespace()
		}),
		"getStatus": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			return r.ToValue(int(w.m.Status()))
		}),
		"getError": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			return w.m.Error()
		}),
		"setExport": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			return js.Value{}, w.m.SetExport(call.Argument(0).String(), call.Argument(1))
		}),
		"createCachedData": method(func(w *moduleWrap, call js.FunctionCall) (js.Value, error) {
			if w.synthetic {
				return buffer.WrapBytes(r, nil)
			}
			p, err := js.CompileModule(w.m.URL(), w.src)
			if err != nil {
				return js.Value{}, err
			}
			data, err := p.Marshal()
			if err != nil {
				return js.Value{}, err
			}
			return buffer.WrapBytes(r, data)
		}),
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFuncs(r, proto, fns, "link", "getModuleRequests", "instantiateSync", "evaluateSync",
		"getNamespaceSync", "instantiate", "evaluate", "setExport", "createCachedData", "getNamespace",
		"getStatus", "getError"); err != nil {
		return js.Value{}, err
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("ModuleWrap", ctor); err != nil {
		return js.Value{}, err
	}
	statics := map[string]js.Func{
		"setImportModuleDynamicallyCallback": func(call js.FunctionCall) (js.Value, error) {
			cb := call.Argument(0)
			r.SetDynamicImport(func(ref js.ImportReferrer, specifier string, attrs map[string]string) (js.Value, error) {
				a, err := nullProtoObject(r)
				if err != nil {
					return js.Value{}, err
				}
				for _, k := range attributeKeys(attrs) {
					if err := a.Set(k, attrs[k]); err != nil {
						return js.Value{}, err
					}
				}
				spec, err := r.ToValue(specifier)
				if err != nil {
					return js.Value{}, err
				}
				name, err := r.ToValue(ref.Name)
				if err != nil {
					return js.Value{}, err
				}
				return r.Call(cb, js.Value{}, ref.HostDefined, spec, a, name)
			})
			return js.Value{}, nil
		},
		"setInitializeImportMetaObjectCallback": func(call js.FunctionCall) (js.Value, error) {
			cb := call.Argument(0)
			r.SetImportMeta(func(m *js.Module, meta js.Value) error {
				w := ws.byModule[m]
				if w == nil {
					return nil
				}
				id, err := w.obj.GetKey(hostDefined)
				if err != nil {
					return err
				}
				_, err = r.Call(cb, js.Value{}, id, meta, w.obj)
				return err
			})
			return js.Value{}, nil
		},
		"createRequiredModuleFacade": func(call js.FunctionCall) (js.Value, error) {
			orig, err := wrapOf(call.Argument(0))
			if err != nil {
				return js.Value{}, err
			}
			facade, err := r.NewSourceModule(requiredModuleFacadeURL, requiredModuleFacadeSource)
			if err != nil {
				return js.Value{}, err
			}
			facade.Link(map[string]*js.Module{"original": orig.m})
			if err := facade.Instantiate(); err != nil {
				return js.Value{}, err
			}
			if _, err := facade.Evaluate(); err != nil {
				return js.Value{}, err
			}
			return facade.Namespace()
		},
		"throwIfPromiseRejected": func(call js.FunctionCall) (js.Value, error) {
			return js.Value{}, throwIfRejected(r, call.Argument(0))
		},
	}
	if err := goutil.SetFuncs(r, o, statics, "setImportModuleDynamicallyCallback",
		"setInitializeImportMetaObjectCallback", "createRequiredModuleFacade", "throwIfPromiseRejected"); err != nil {
		return js.Value{}, err
	}
	for i, name := range []string{"kUninstantiated", "kInstantiating", "kInstantiated", "kEvaluating", "kEvaluated", "kErrored"} {
		if err := o.Set(name, i); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// attributeKeys is the keys of an import's attributes in V8's order of them: sorted, as V8 keeps
// them (ImportAttributesKeyComparer).
func attributeKeys(attrs map[string]string) []string {
	return slices.SortedFunc(maps.Keys(attrs), func(a, b string) int {
		return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	})
}

// decorateLinkError is node's AppendExceptionLine for a link failure: the error gets its arrow
// message ("url:line", the line, a caret under the name), which decorateErrorStack puts above
// its stack.
func decorateLinkError(r *js.Runtime, err error) error {
	var le *js.LinkError
	if !errors.As(err, &le) || le.Line == 0 || !le.Value().IsObject() {
		return err
	}
	site := js.SyntaxSite{Resource: le.URL, Line: le.Line, StartColumn: le.Column - 1, EndColumn: le.Column - 1 + le.Length, SourceLine: le.SourceLine}
	if aerr := appendExceptionLine(r, le.Value(), errorSource(site, 0, 0)); aerr != nil {
		return aerr
	}
	return le.Exception
}

// throwIfRejected is node's ThrowIfPromiseRejected: a rejected promise is marked handled (the
// rejection is thrown here instead) and its reason thrown.
func throwIfRejected(r *js.Runtime, p js.Value) error {
	st, reason, ok, err := r.PromiseState(p)
	if err != nil || !ok || st != js.PromiseRejected {
		return err
	}
	if err := markHandled(r, p); err != nil {
		return err
	}
	return r.Throw(reason)
}

// markHandled gives p a rejection handler, as PromiseHandlerAddedAfterReject tells node's rejection
// tracking.
func markHandled(r *js.Runtime, p js.Value) error {
	then, err := p.Get("then")
	if err != nil {
		return err
	}
	noop, err := r.NewFunction("", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil })
	if err != nil {
		return err
	}
	_, err = r.Call(then, p, js.Value{}, noop)
	return err
}

// arrayItems are v[0..v.length): an array node's lib hands a binding, which may have no prototype
// (SafePromiseAllReturnArrayLike's), so it is read by index, not iterated.
func arrayItems(v js.Value) ([]js.Value, error) {
	n, err := v.Get("length")
	if err != nil {
		return nil, err
	}
	l, err := n.ToInteger()
	if err != nil {
		return nil, err
	}
	items := make([]js.Value, l)
	for i := range items {
		if items[i], err = v.Get(strconv.Itoa(i)); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func nullProtoObject(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	return o, o.SetPrototype(null)
}

// sourceMappingURL is the url of the source's last `//# sourceMappingURL=` (or `//@`) comment
// line, as V8 reads a script's magic comment.
func sourceMappingURL(src string) (string, bool) {
	url, found := "", false
	for len(src) > 0 {
		line := src
		if i := strings.IndexByte(src, '\n'); i >= 0 {
			line, src = src[:i], src[i+1:]
		} else {
			src = ""
		}
		t := strings.TrimLeft(line, " \t")
		if len(t) < 4 || t[0] != '/' || t[1] != '/' || t[2] != '#' && t[2] != '@' || t[3] != ' ' && t[3] != '\t' {
			continue
		}
		rest, ok := strings.CutPrefix(strings.TrimLeft(t[4:], " \t"), "sourceMappingURL=")
		if !ok {
			continue
		}
		if i := strings.IndexAny(rest, " \t\r\"'"); i >= 0 {
			rest = rest[:i]
		}
		url, found = rest, true
	}
	return url, found
}
