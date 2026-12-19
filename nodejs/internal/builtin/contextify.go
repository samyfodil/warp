package builtin

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/require"
)

// internalBinding('contextify') (src/node_contextify.cc), for the principal context: compiling
// CommonJS modules and vm functions and scripts, telling ES module syntax apart, and running code
// under a timeout; vm contexts are vmcontext.go.

// cjsParams are the CommonJS wrapper's parameters (GetCJSParameters).
var cjsParams = []string{"exports", "require", "module", "__filename", "__dirname"}

func init() {
	RegisterBinding("contextify", contextifyBinding)
}

// compileFunctionFrom is ScriptCompiler::CompileFunction of body as a function of params from the
// origin name, lineOffset, columnOffset and hostDefined give, in the context global names (the
// principal one when global is undefined); exts are its context extensions, cache the compile
// cache that keeps its unit (nil: the runtime's).
func compileFunctionFrom(r *js.Runtime, global js.Value, name, body string, params []string, exts []js.Value, lineOffset, columnOffset int, hostDefined js.Value, cache *js.CompileCache) (js.Value, error) {
	if global.IsUndefined() {
		global = js.Value{}
	}
	return r.CompileFunction(global, body, js.ScriptOrigin{Name: name, LineOffset: lineOffset, ColumnOffset: columnOffset, HostDefined: hostDefined, CompileCache: cache}, params, exts)
}

// isSyntaxError reports whether err is a thrown SyntaxError.
func isSyntaxError(err error) bool {
	var ex *js.Exception
	if !errors.As(err, &ex) || !ex.Value().IsObject() {
		return false
	}
	name, nerr := ex.Value().Get("name")
	return nerr == nil && name.String() == "SyntaxError"
}

// shouldRetryAsESM is node's ShouldRetryAsESM for source that failed to compile as CommonJS: it is
// an ES module when it compiles as one. (node reads V8's messages for the ES-only syntax and for the
// CommonJS-only conflicts, then compiles as a module; that is this test, with the parse as the
// judge.)
func shouldRetryAsESM(r *js.Runtime, code string) bool {
	return r.CheckSyntax(code, true) == nil
}

// containsModuleSyntax is node's ContainsModuleSyntax: code does not compile as CommonJS (a function
// of the wrapper's parameters, or a plain script without cjsVars) and does compile as a module.
func containsModuleSyntax(r *js.Runtime, code string, cjsVars bool) bool {
	var err error
	if cjsVars {
		_, err = r.CompileFunction(js.Value{}, code, js.ScriptOrigin{}, cjsParams, nil)
	} else {
		err = r.CheckSyntax(code, false)
	}
	return err != nil && shouldRetryAsESM(r, code)
}

// contextifyScript is a Script's compiled program. Its origin's host-defined option lives on the
// Script object (host_defined_option_symbol), where the collector traces it as V8 traces a script's
// host-defined options: held here it would be a root, and node's module registry, a WeakMap keyed by
// that symbol whose entry refers to the Script, would keep every Script alive.
type contextifyScript struct {
	prog     *js.Program
	origin   js.ScriptOrigin
	rejected bool
}

func (*contextifyScript) LibObject() {}

func contextifyBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	syms, err := Binding(r, "symbols")
	if err != nil {
		return js.Value{}, err
	}
	defaultImport, err := syms.Get("vm_dynamic_import_default_internal")
	if err != nil {
		return js.Value{}, err
	}
	hostDefinedSym, err := PrivateSymbol(r, "host_defined_option_symbol")
	if err != nil {
		return js.Value{}, err
	}
	warnedRequireESM := false
	// withTimeout runs f bounded by timeout milliseconds (-1: none); running out is node's
	// ERR_SCRIPT_EXECUTION_TIMEOUT.
	withTimeout := func(timeout int64, f func() (js.Value, error)) (js.Value, error) {
		if timeout < 0 {
			return f()
		}
		var res js.Value
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Millisecond)
		defer cancel()
		err := r.RunContext(ctx, func() error {
			var err error
			res, err = f()
			return err
		})
		if errors.Is(err, context.DeadlineExceeded) {
			return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "Error", "ERR_SCRIPT_EXECUTION_TIMEOUT", "Script execution timed out after "+strconv.FormatInt(timeout, 10)+"ms"))
		}
		return res, err
	}
	sourceMapURLOf := func(src string) (js.Value, error) {
		if u, ok := sourceMappingURL(src); ok {
			return r.ToValue(u)
		}
		return js.Value{}, nil
	}

	fns := map[string]js.Func{
		// compileFunctionForCJSLoader(content, filename, isSeaMain, shouldDetectModule).
		"compileFunctionForCJSLoader": func(call js.FunctionCall) (js.Value, error) {
			code, filename := call.Argument(0).String(), call.Argument(1).String()
			detect := call.Argument(3).ToBoolean()
			if err := require.Sealed(r, filename, false); err != nil {
				return js.Value{}, err
			}
			var fn js.Value
			var cerr error
			if p, err := require.CompiledFor(r, filename, code); err != nil {
				return js.Value{}, err
			} else if p != nil && !p.IsModule() {
				fn, cerr = r.RunProgramFrom(p, js.ScriptOrigin{Name: filename, HostDefined: defaultImport})
			} else {
				fn, cerr = compileFunctionFrom(r, js.Value{}, filename, code, cjsParams, nil, 0, 0, defaultImport, nodehost.Of(r).CompileCache)
			}
			canParseAsESM := false
			if cerr != nil {
				if !isSyntaxError(cerr) || !shouldRetryAsESM(r, code) {
					return js.Value{}, compileFailed(r, cerr, 0, 0, true)
				}
				canParseAsESM = true
				if !detect {
					if !warnedRequireESM {
						warnedRequireESM = true
						if err := emitWarningSync(r, "Failed to load the ES module: "+filename+". Make sure to set \"type\": \"module\" in the nearest package.json file or use the .mjs extension."); err != nil {
							return js.Value{}, err
						}
					}
					return js.Value{}, compileFailed(r, cerr, 0, 0, true)
				}
			}
			res, err := nullProtoObject(r)
			if err != nil {
				return js.Value{}, err
			}
			smu := js.Value{}
			if cerr == nil {
				if smu, err = sourceMapURLOf(code); err != nil {
					return js.Value{}, err
				}
			}
			for _, p := range []struct {
				k string
				v any
			}{{"cachedDataRejected", false}, {"sourceMapURL", smu}, {"function", fn}, {"canParseAsESM", canParseAsESM}} {
				if err := res.Set(p.k, p.v); err != nil {
					return js.Value{}, err
				}
			}
			return res, nil
		},
		// containsModuleSyntax(code, filename, resourceName, cjsVar).
		"containsModuleSyntax": func(call js.FunctionCall) (js.Value, error) {
			cjsVar := call.Argument(3).IsUndefined() || call.Argument(3).ToBoolean()
			return r.ToValue(containsModuleSyntax(r, call.Argument(0).String(), cjsVar))
		},
		// shouldRetryAsESM(message, code, resourceName).
		"shouldRetryAsESM": func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(shouldRetryAsESM(r, call.Argument(1).String()))
		},
		// compileFunction(code, filename, lineOffset, columnOffset, cachedData, produceCachedData,
		// parsingContext, contextExtensions, params, hostDefinedOptionId).
		"compileFunction": func(call js.FunctionCall) (js.Value, error) {
			var inContext js.Value
			if pc := call.Argument(6); !pc.IsUndefined() {
				g, err := contextGlobal(r, pc)
				if err != nil {
					return js.Value{}, err
				}
				inContext = g
			}
			code, filename := call.Argument(0).String(), call.Argument(1).String()
			lineOff, err := call.Argument(2).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			colOff, err := call.Argument(3).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			var exts []js.Value
			if e := call.Argument(7); !e.IsUndefined() {
				if exts, err = arrayItems(e); err != nil {
					return js.Value{}, err
				}
			}
			var params []string
			if p := call.Argument(8); !p.IsUndefined() {
				items, err := arrayItems(p)
				if err != nil {
					return js.Value{}, err
				}
				for _, it := range items {
					params = append(params, it.String())
				}
			}
			id := call.Argument(9)
			fn, err := compileFunctionFrom(r, inContext, filename, code, params, exts, int(lineOff), int(colOff), id, nil)
			if err != nil {
				return js.Value{}, compileFailed(r, err, int(lineOff), int(colOff), true)
			}
			if err := fn.SetKey(hostDefinedSym, id); err != nil {
				return js.Value{}, err
			}
			res, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			smu, err := sourceMapURLOf(code)
			if err != nil {
				return js.Value{}, err
			}
			if err := res.Set("function", fn); err != nil {
				return js.Value{}, err
			}
			if err := res.Set("sourceMapURL", smu); err != nil {
				return js.Value{}, err
			}
			if !call.Argument(4).IsUndefined() {
				// A code cache, which this engine does not take for a function.
				if err := res.Set("cachedDataRejected", true); err != nil {
					return js.Value{}, err
				}
			}
			if call.Argument(5).ToBoolean() {
				// The function's code cache: its body compiled ahead of time, as LoadProgram reads one.
				p, err := js.CompileFunctionProgram(filename, code, params)
				if err != nil {
					return js.Value{}, err
				}
				data, err := p.Marshal()
				if err != nil {
					return js.Value{}, err
				}
				buf, err := buffer.WrapBytes(r, data)
				if err != nil {
					return js.Value{}, err
				}
				if err := res.Set("cachedData", buf); err != nil {
					return js.Value{}, err
				}
				if err := res.Set("cachedDataProduced", true); err != nil {
					return js.Value{}, err
				}
			}
			return res, nil
		},
		"makeContext": func(call js.FunctionCall) (js.Value, error) {
			return makeContext(r, call)
		},
		// measureMemory(mode, execution): a promise for the heap's size, as V8's summary gives it.
		"measureMemory": func(call js.FunctionCall) (js.Value, error) {
			p, resolve, _, err := r.NewPromise()
			if err != nil {
				return js.Value{}, err
			}
			size := r.HeapSize()
			total, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := total.Set("jsMemoryEstimate", size); err != nil {
				return js.Value{}, err
			}
			if err := total.Set("jsMemoryRange", []any{size, size}); err != nil {
				return js.Value{}, err
			}
			res, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := res.Set("total", total); err != nil {
				return js.Value{}, err
			}
			return p, resolve(res)
		},
	}
	// node_contextify.cc's order: these two, ContextifyScript, then the rest.
	for _, name := range []string{"makeContext", "compileFunction"} {
		if err := goutil.SetFunc(r, o, name, fns[name]); err != nil {
			return js.Value{}, err
		}
		delete(fns, name)
	}

	// ContextifyScript(code, filename, lineOffset, columnOffset, cachedData, produceCachedData,
	// parsingContext, hostDefinedOptionId): compiled now, run by runInContext.
	scriptOf := func(this js.Value) (*contextifyScript, error) {
		if d, ok := r.HostData(this); ok {
			if s, ok := d.(*contextifyScript); ok {
				return s, nil
			}
		}
		return nil, nerrors.Throw(r.NewError("TypeError", "Illegal invocation"))
	}
	ctor, err := r.NewScopedAPIConstructor("ContextifyScript", func(call js.FunctionCall) (js.Value, error) {
		code, filename := call.Argument(0).String(), call.Argument(1).String()
		var lineOff, colOff int64
		if len(call.Arguments) > 2 {
			var err error
			if lineOff, err = call.Argument(2).ToInteger(); err != nil {
				return js.Value{}, err
			}
			if colOff, err = call.Argument(3).ToInteger(); err != nil {
				return js.Value{}, err
			}
		}
		s := &contextifyScript{origin: js.ScriptOrigin{Name: filename, LineOffset: int(lineOff), ColumnOffset: int(colOff)}}
		if cached := call.Argument(4); !cached.IsUndefined() {
			s.rejected = true
			if p, err := js.LoadProgram(buffer.Bytes(r, cached)); err == nil && p.Source() == code && !p.IsModule() {
				s.prog, s.rejected = p, false
			}
			if err := call.This.Set("cachedDataRejected", s.rejected); err != nil {
				return js.Value{}, err
			}
		}
		if s.prog == nil {
			p, err := js.Compile(filename, code)
			if err != nil {
				return js.Value{}, compileFailed(r, err, int(lineOff), int(colOff), true)
			}
			s.prog = p
		}
		if call.Argument(5).ToBoolean() {
			data, err := s.prog.Marshal()
			if err != nil {
				return js.Value{}, err
			}
			buf, err := buffer.WrapBytes(r, data)
			if err != nil {
				return js.Value{}, err
			}
			if err := call.This.Set("cachedData", buf); err != nil {
				return js.Value{}, err
			}
			if err := call.This.Set("cachedDataProduced", true); err != nil {
				return js.Value{}, err
			}
		}
		if hd := call.Argument(7); !hd.IsUndefined() {
			if err := call.This.SetKey(hostDefinedSym, hd); err != nil {
				return js.Value{}, err
			}
		}
		smu, err := sourceMapURLOf(code)
		if err != nil {
			return js.Value{}, err
		}
		if err := call.This.Set("sourceMapURL", smu); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.SetHostData(call.This, s)
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	methods := map[string]js.Func{
		// runInContext(contextifiedObject | null, timeout, displayErrors, breakOnSigint,
		// breakOnFirstLine).
		"runInContext": func(call js.FunctionCall) (js.Value, error) {
			s, err := scriptOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			timeout, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			origin := s.origin
			if origin.HostDefined, err = call.This.GetKey(hostDefinedSym); err != nil {
				return js.Value{}, err
			}
			if c := call.Argument(0); c.IsObject() {
				global, err := contextGlobal(r, c)
				if err != nil {
					return js.Value{}, err
				}
				return withTimeout(timeout, func() (js.Value, error) {
					return r.RunScriptFrom(global, s.prog.Source(), origin)
				})
			}
			return withTimeout(timeout, func() (js.Value, error) { return r.RunProgramFrom(s.prog, origin) })
		},
		"createCachedData": func(call js.FunctionCall) (js.Value, error) {
			s, err := scriptOf(call.This)
			if err != nil {
				return js.Value{}, err
			}
			data, err := s.prog.Marshal()
			if err != nil {
				return js.Value{}, err
			}
			return buffer.WrapBytes(r, data)
		},
	}
	if err := goutil.DropConstructor(proto); err != nil {
		return js.Value{}, err
	}
	for _, name := range []string{"createCachedData", "runInContext"} {
		if err := goutil.SetScopedFunc(r, proto, name, methods[name]); err != nil {
			return js.Value{}, err
		}
	}
	if err := goutil.ConstructorLast(proto, ctor); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("ContextifyScript", ctor); err != nil {
		return js.Value{}, err
	}
	if err := goutil.SetFuncs(r, o, fns, "measureMemory", "compileFunctionForCJSLoader", "containsModuleSyntax", "shouldRetryAsESM"); err != nil {
		return js.Value{}, err
	}

	constants, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	mm, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	mode, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	execution, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		o js.Value
		k string
		v int
	}{{mode, "SUMMARY", 0}, {mode, "DETAILED", 1}, {execution, "DEFAULT", 0}, {execution, "EAGER", 1}} {
		if err := kv.o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	if err := mm.Set("mode", mode); err != nil {
		return js.Value{}, err
	}
	if err := mm.Set("execution", execution); err != nil {
		return js.Value{}, err
	}
	if err := constants.Set("measureMemory", mm); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("constants", constants)
}

// emitWarningSync is node's ProcessEmitWarningSync: process.emitWarning(message), now.
func emitWarningSync(r *js.Runtime, message string) error {
	proc, err := processObject(r)
	if err != nil {
		return err
	}
	emit, err := proc.Get("emitWarning")
	if err != nil || !emit.IsFunction() {
		return err
	}
	m, err := r.ToValue(message)
	if err != nil {
		return err
	}
	_, err = r.Call(emit, proc, m)
	return err
}
