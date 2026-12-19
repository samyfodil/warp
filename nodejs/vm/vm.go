package vm

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
	"github.com/samyfodil/warp/nodejs/util"
)

// vm, node 23.11.1's lib/vm.js in Go: the class Script over the binding's ContextifyScript, the
// contexts createContext makes, the functions that run code in one, compileFunction and
// measureMemory.

const vmScript = "node:vm"

func init() { builtin.RegisterInternal("vm", loadVM) }

// vmModule is vm in a Runtime.
type vmModule struct {
	lib *vmLib

	arrayForEach, objectFreeze, promiseReject          js.Value // primordials
	makeContext, measureMemoryBinding                  js.Value // the binding's
	modeSummary, modeDetailed, execDefault, execEager  js.Value
	emitExperimental, kBreakFirstLine, noContextify    js.Value
	kParsingContext, process                           js.Value
	script, runInThis, runInContextM, runInNewContextM js.Value // Script and its methods
	isContext, createContext, createScript             js.Value
	runInContext, runInNewContext, runInThisContext    js.Value
	compileFunction, measureMemory                     js.Value
	contextNameIndex                                   int
	sigintT, extensionT                                *js.FunctionTemplate
}

// contextOptionsLit is the options getContextOptions makes for createContext.
var contextOptionsLit = goutil.NewLiteral("name", "origin", "codeGeneration", "microtaskMode")

func loadVM(r *js.Runtime, module js.Value) error {
	lib := libOf(r)
	m := &vmModule{lib: lib, contextNameIndex: 1}
	if err := builtin.Take(r, lib.l,
		builtin.Prim(&m.arrayForEach, "ArrayPrototypeForEach"), builtin.Prim(&m.objectFreeze, "ObjectFreeze"),
		builtin.Prim(&m.promiseReject, "PromiseReject"),
		builtin.Bind("contextify", &m.makeContext, "makeContext"),
		builtin.Bind("contextify", &m.modeSummary, "constants", "measureMemory", "mode", "SUMMARY"),
		builtin.Bind("contextify", &m.modeDetailed, "constants", "measureMemory", "mode", "DETAILED"),
		builtin.Bind("contextify", &m.execDefault, "constants", "measureMemory", "execution", "DEFAULT"),
		builtin.Bind("contextify", &m.execEager, "constants", "measureMemory", "execution", "EAGER"),
		builtin.Bind("contextify", &m.measureMemoryBinding, "measureMemory"),
		builtin.Imp("internal/errors", nil), builtin.Imp("internal/validators", nil),
		builtin.Imp("internal/util", &m.emitExperimental, "emitExperimentalWarning"),
		builtin.Imp("internal/util", &m.kBreakFirstLine, "kVmBreakFirstLineSymbol"),
		builtin.Imp("internal/vm", nil),
		builtin.Bind("symbols", &m.noContextify, "vm_context_no_contextify"),
	); err != nil {
		return err
	}
	sym, err := r.NewSymbol("script parsing context")
	if err != nil {
		return err
	}
	m.kParsingContext = sym.Keep()
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	m.process = process.Keep()
	if err := m.defineScript(); err != nil {
		return err
	}
	if err := lib.l.Functions(
		goutil.Declare(&m.isContext, "isContext", 1, m.isContextJS),
		goutil.Declare(&m.createContext, "createContext", 0, m.createContextJS),
		goutil.Declare(&m.createScript, "createScript", 2, m.createScriptJS),
		goutil.Declare(&m.runInContext, "runInContext", 3, m.runInContextJS),
		goutil.Declare(&m.runInNewContext, "runInNewContext", 3, m.runInNewContextJS),
		goutil.Declare(&m.runInThisContext, "runInThisContext", 2, m.runInThisContextJS),
		goutil.Declare(&m.compileFunction, "compileFunction", 2, m.compileFunctionJS),
		goutil.Declare(&m.measureMemory, "measureMemory", 0, m.measureMemoryJS),
	); err != nil {
		return err
	}
	constants, err := m.constants()
	if err != nil {
		return err
	}
	lib.vm = m
	exports, err := lib.l.Scope("Script", m.script, "createContext", m.createContext, "createScript", m.createScript,
		"runInContext", m.runInContext, "runInNewContext", m.runInNewContext, "runInThisContext", m.runInThisContext,
		"isContext", m.isContext, "compileFunction", m.compileFunction, "measureMemory", m.measureMemory,
		"constants", constants)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// constants is vm.constants, frozen, of no prototype.
func (m *vmModule) constants() (js.Value, error) {
	r, l := m.lib.r, m.lib.l
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	main, _ := l.Prop("USE_MAIN_CONTEXT_DEFAULT_LOADER")
	none, _ := l.Prop("DONT_CONTEXTIFY")
	o, err := r.NewObjectWith(null, []js.PropKey{main, none}, []js.Value{m.lib.importMainDefault, m.noContextify})
	if err != nil {
		return js.Value{}, err
	}
	_, err = r.Call(m.objectFreeze, js.Value{}, o)
	return o, err
}

// defineScript makes `class Script extends ContextifyScript`.
func (m *vmModule) defineScript() error {
	r := m.lib.r
	class, err := goutil.Subclass(r, "Script", 1, m.lib.contextifyScript, r.NewScopedFunction, m.construct)
	if err != nil {
		return err
	}
	m.script = class.Keep()
	proto, err := m.lib.l.Get(class, "prototype")
	if err != nil {
		return err
	}
	return goutil.DefineMethods(r, proto,
		goutil.NewMethod("runInThisContext", "runInThisContext", 1, m.runInThisJS).Into(&m.runInThis),
		goutil.NewMethod("runInContext", "runInContext", 2, m.runInContextMJS).Into(&m.runInContextM),
		goutil.NewMethod("runInNewContext", "runInNewContext", 2, m.runInNewContextMJS).Into(&m.runInNewContextM),
	)
}

// validate is the validator v called with args at line:col.
func (m *vmLib) validate(x *goutil.Run, line, col int, v util.Validator, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return util.Validate(m.r, v, args...) })
}

// orDefault is a destructured value with its default.
func orDefault(v, def js.Value) js.Value {
	if v.IsUndefined() {
		return def
	}
	return v
}

// construct is Script's constructor(code, options = kEmptyObject).
func (m *vmModule) construct(c js.FunctionCall) (js.Value, error) {
	lib := m.lib
	code, options := c.Argument(0), c.Argument(1)
	x := &goutil.Run{L: lib.l, F: lib.fvm, Name: "Script", Ctor: true}
	var this js.Value
	err := lib.fvm.Construct("Script", 86, 5, js.Value{}, func() error {
		code = x.ToStr(86, 5, code)
		if options.IsString() {
			options = x.Object("filename", options)
		} else if !options.IsUndefined() {
			lib.validate(x, 90, 7, util.ValidateObject, options, x.Str("options"))
		}
		var filename, lineOffset, columnOffset, cachedData, produce, imd, parsingContext js.Value
		if !options.IsUndefined() {
			filename = x.Get(94, 7, options, "filename")
			lineOffset = x.Get(95, 7, options, "lineOffset")
			columnOffset = x.Get(96, 7, options, "columnOffset")
			cachedData = x.Get(97, 7, options, "cachedData")
			produce = x.Get(98, 7, options, "produceCachedData")
			imd = x.Get(99, 7, options, "importModuleDynamically")
			parsingContext = x.GetK(100, 7, options, m.kParsingContext)
		}
		filename = orDefault(filename, x.Str("evalmachine.<anonymous>"))
		lineOffset, columnOffset = orDefault(lineOffset, x.Number(0)), orDefault(columnOffset, x.Number(0))
		produce = orDefault(produce, x.Bool(false))
		lib.validate(x, 103, 5, util.ValidateString, filename, x.Str("options.filename"))
		lib.validate(x, 104, 5, util.ValidateInt32, lineOffset, x.Str("options.lineOffset"))
		lib.validate(x, 105, 5, util.ValidateInt32, columnOffset, x.Str("options.columnOffset"))
		if !cachedData.IsUndefined() {
			lib.validate(x, 107, 7, util.ValidateBuffer, cachedData, x.Str("options.cachedData"))
		}
		lib.validate(x, 109, 5, util.ValidateBoolean, produce, x.Str("options.produceCachedData"))
		hostID := lib.hostDefinedOptionID(x, 112, 9, imd, filename)
		this = x.Do(117, 7, func() (js.Value, error) {
			return lib.r.Construct(lib.contextifyScript, c.NewTarget, code, filename, lineOffset, columnOffset, cachedData,
				produce, parsingContext, hostID)
		})
		lib.registerImportModuleDynamically(x, 129, 5, this, imd)
		return x.Err
	})
	return this, err
}

func (m *vmModule) runInThisJS(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	return m.lib.l.In(m.lib.fvm, "runInThisContext", 133, 37, c.This, m.runInThis, func(x *goutil.Run) js.Value {
		breakOnSigint, args := m.runArgs(x, 133, 37, x.Null(), options)
		return m.run(x, 134, c.This, breakOnSigint, args)
	})
}

func (m *vmModule) runInContextMJS(c js.FunctionCall) (js.Value, error) {
	contextified, options := c.Argument(0), c.Argument(1)
	return m.lib.l.In(m.lib.fvm, "runInContext", 141, 5, c.This, m.runInContextM, func(x *goutil.Run) js.Value {
		m.validateContext(x, 141, 5, contextified)
		breakOnSigint, args := m.runArgs(x, 142, 37, contextified, options)
		return m.run(x, 146, c.This, breakOnSigint, args)
	})
}

func (m *vmModule) runInNewContextMJS(c js.FunctionCall) (js.Value, error) {
	contextObject, options := c.Argument(0), c.Argument(1)
	return m.lib.l.In(m.lib.fvm, "runInNewContext", 153, 50, c.This, m.runInNewContextM, func(x *goutil.Run) js.Value {
		contextOptions := m.contextOptions(x, 153, 50, options)
		context := m.createContextAt(x, 153, 21, contextObject, contextOptions)
		return x.Invoke(154, 17, c.This, "runInContext", "this.runInContext", context, options)
	})
}

// run is the end of Script's runInThisContext and runInContext, from line on:
// super.runInContext(...args), with the process's SIGINT listeners taken off while it runs when
// breakOnSigint and there are any.
func (m *vmModule) run(x *goutil.Run, line int, this js.Value, breakOnSigint bool, args [5]js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if breakOnSigint {
		n := x.Invoke(line, 34, m.process, "listenerCount", "process.listenerCount", x.Str("SIGINT"))
		if x.Gt(line, 58, n, x.Number(0)) {
			return m.sigintHandlersWrap(x, line+1, 14, this, args[:])
		}
	}
	return x.Call(line+3, 12, m.lib.runInContext, this, "super.runInContext", args[:]...)
}

// runArgs is getRunInContextArgs(contextifiedObject, options = kEmptyObject) called at line:col:
// breakOnSigint and the binding's runInContext arguments.
func (m *vmModule) runArgs(x *goutil.Run, line, col int, contextified, options js.Value) (bool, [5]js.Value) {
	args := [5]js.Value{contextified, x.Number(-1), x.Bool(true), x.Bool(false), x.Bool(false)}
	if options.IsUndefined() || x.Err != nil {
		return false, args
	}
	lib := m.lib
	x.Do(line, col, func() (js.Value, error) {
		return lib.l.In(lib.fvm, "getRunInContextArgs", 166, 3, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			lib.validate(y, 166, 3, util.ValidateObject, options, y.Str("options"))
			if timeout := y.Get(168, 25, options, "timeout"); !timeout.IsUndefined() {
				lib.validate(y, 172, 5, util.ValidateUint32, timeout, y.Str("options.timeout"), y.Bool(true))
				args[1] = timeout
			}
			args[2] = orDefault(y.Get(176, 5, options, "displayErrors"), args[2])
			args[3] = orDefault(y.Get(177, 5, options, "breakOnSigint"), args[3])
			args[4] = orDefault(y.GetK(178, 6, options, m.kBreakFirstLine), args[4])
			lib.validate(y, 181, 3, util.ValidateBoolean, args[2], y.Str("options.displayErrors"))
			lib.validate(y, 182, 3, util.ValidateBoolean, args[3], y.Str("options.breakOnSigint"))
			return js.Value{}
		})
	})
	return args[3].ToBoolean(), args
}

// sigintHandlersWrap is sigintHandlersWrap(super.runInContext, this, args) called at line:col: the
// process's SIGINT listeners taken off while the script runs and added back after.
func (m *vmModule) sigintHandlersWrap(x *goutil.Run, line, col int, this js.Value, args []js.Value) js.Value {
	lib := m.lib
	return x.Do(line, col, func() (js.Value, error) {
		return lib.l.In(lib.fvm, "sigintHandlersWrap", 275, 35, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			listeners := y.Invoke(275, 35, m.process, "rawListeners", "process.rawListeners", y.Str("SIGINT"))
			y.Invoke(277, 11, m.process, "removeAllListeners", "process.removeAllListeners", y.Str("SIGINT"))
			if y.Err != nil {
				return js.Value{}
			}
			res := y.Call(280, 12, lib.runInContext, this, "fn", args...)
			thrown := y.Err
			y.Err = nil
			addBack := y.Closure(&m.sigintT, "", 1, m.addBackJS, js.Value{}, false)
			y.Prim(284, 5, m.arrayForEach, listeners, addBack)
			if y.Err == nil {
				y.Err = thrown
			}
			return res
		})
	})
}

// addBackJS is sigintHandlersWrap's (listener) => { process.addListener('SIGINT', listener); }.
func (m *vmModule) addBackJS(c js.FunctionCall) (js.Value, error) {
	listener := c.Argument(0)
	return m.lib.l.In(m.lib.fvm, "", 285, 15, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(285, 15, m.process, "addListener", "process.addListener", x.Str("SIGINT"), listener)
		return js.Value{}
	})
}

// isContextAt is vm's isContext(object) called at line:col.
func (m *vmModule) isContextAt(x *goutil.Run, line, col int, object js.Value) bool {
	if x.Err != nil {
		return false
	}
	if !goutil.NotObject(object) {
		ok, err := m.lib.contextified(object)
		x.Fail(err)
		return ok
	}
	x.Do(line, col, func() (js.Value, error) {
		return m.lib.l.In(m.lib.fvm, "isContext", 79, 3, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			m.lib.validate(y, 79, 3, util.ValidateObject, object, y.Str("object"), y.Number(2))
			return js.Value{}
		})
	})
	return false
}

func (m *vmModule) isContextJS(c js.FunctionCall) (js.Value, error) {
	object := c.Argument(0)
	if !goutil.NotObject(object) {
		ok, err := m.lib.contextified(object)
		return m.lib.r.Bool(ok), err
	}
	return m.lib.l.In(m.lib.fvm, "isContext", 79, 3, c.This, m.isContext, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 79, 3, util.ValidateObject, object, x.Str("object"), x.Number(2))
		return js.Value{}
	})
}

// validateContext is validateContext(contextifiedObject) called at line:col.
func (m *vmModule) validateContext(x *goutil.Run, line, col int, contextified js.Value) {
	if x.Err != nil {
		return
	}
	if !goutil.NotObject(contextified) {
		ok, err := m.lib.contextified(contextified)
		if x.Fail(err); ok || err != nil {
			return
		}
	}
	x.Do(line, col, func() (js.Value, error) {
		return m.lib.l.In(m.lib.fvm, "validateContext", 159, 8, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			if !m.isContextAt(y, 159, 8, contextified) {
				y.Do(160, 11, func() (js.Value, error) {
					return js.Value{}, nerrors.ThrowNew(m.lib.r, "", "ERR_INVALID_ARG_TYPE", "contextifiedObject", "vm.Context", contextified)
				})
			}
			return js.Value{}
		})
	})
}

// contextOptions is getContextOptions(options) called at line:col.
func (m *vmModule) contextOptions(x *goutil.Run, line, col int, options js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if !options.ToBoolean() {
		return x.Object()
	}
	lib := m.lib
	return x.Do(line, col, func() (js.Value, error) {
		return lib.l.In(lib.fvm, "getContextOptions", 200, 19, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			name := y.Get(200, 19, options, "contextName")
			origin := y.Get(201, 21, options, "contextOrigin")
			microtaskMode := y.Get(203, 28, options, "microtaskMode")
			var codeGeneration js.Value
			if !name.IsUndefined() {
				lib.validate(y, 206, 5, util.ValidateString, name, y.Str("options.contextName"))
			}
			if !origin.IsUndefined() {
				lib.validate(y, 208, 5, util.ValidateString, origin, y.Str("options.contextOrigin"))
			}
			if !y.Get(209, 15, options, "contextCodeGeneration").IsUndefined() {
				cg := y.Get(210, 28, options, "contextCodeGeneration")
				lib.validate(y, 210, 5, util.ValidateObject, cg, y.Str("options.contextCodeGeneration"))
				cg = y.Get(212, 39, options, "contextCodeGeneration")
				strings, wasm := y.Get(212, 13, cg, "strings"), y.Get(212, 22, cg, "wasm")
				if !strings.IsUndefined() {
					lib.validate(y, 214, 7, util.ValidateBoolean, strings, y.Str("options.contextCodeGeneration.strings"))
				}
				if !wasm.IsUndefined() {
					lib.validate(y, 216, 7, util.ValidateBoolean, wasm, y.Str("options.contextCodeGeneration.wasm"))
				}
				codeGeneration = y.Object("strings", strings, "wasm", wasm)
			}
			if !y.Get(219, 15, options, "microtaskMode").IsUndefined() {
				lib.validate(y, 220, 5, util.ValidateString, y.Get(220, 28, options, "microtaskMode"), y.Str("options.microtaskMode"))
			}
			return y.New(contextOptionsLit, name, origin, codeGeneration, microtaskMode)
		})
	})
}

// createContextAt is createContext(contextObject, options) called at line:col.
func (m *vmModule) createContextAt(x *goutil.Run, line, col int, contextObject, options js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.lib.l.In(m.lib.fvm, "createContext", 226, 53, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return m.createContextBody(y, contextObject, options)
		})
	})
}

func (m *vmModule) createContextJS(c js.FunctionCall) (js.Value, error) {
	contextObject, options := c.Argument(0), c.Argument(1)
	if !goutil.NotObject(contextObject) && !contextObject.StrictEquals(m.noContextify) {
		if ok, err := m.lib.contextified(contextObject); ok || err != nil {
			return contextObject, err
		}
	}
	return m.lib.l.In(m.lib.fvm, "createContext", 226, 53, c.This, m.createContext, func(x *goutil.Run) js.Value {
		return m.createContextBody(x, contextObject, options)
	})
}

// createContextBody is createContext(contextObject = {}, options = kEmptyObject) in its frame x.
func (m *vmModule) createContextBody(x *goutil.Run, contextObject, options js.Value) js.Value {
	lib := m.lib
	if contextObject.IsUndefined() {
		contextObject = x.Object()
	}
	if !contextObject.StrictEquals(m.noContextify) && m.isContextAt(x, 226, 53, contextObject) {
		return contextObject
	}
	var name, origin, codeGeneration, microtaskMode, imd js.Value
	if !options.IsUndefined() {
		lib.validate(x, 230, 3, util.ValidateObject, options, x.Str("options"))
		name = x.Get(233, 5, options, "name")
	}
	if x.Err != nil {
		return js.Value{}
	}
	if name.IsUndefined() {
		name = x.Text("VM Context " + strconv.Itoa(m.contextNameIndex))
		m.contextNameIndex++
	}
	if !options.IsUndefined() {
		origin = x.Get(234, 5, options, "origin")
		codeGeneration = x.Get(235, 5, options, "codeGeneration")
		microtaskMode = x.Get(236, 5, options, "microtaskMode")
		imd = x.Get(237, 5, options, "importModuleDynamically")
	}
	lib.validate(x, 240, 3, util.ValidateString, name, x.Str("options.name"))
	if !origin.IsUndefined() {
		lib.validate(x, 242, 5, util.ValidateString, origin, x.Str("options.origin"))
	}
	strings, wasm := x.Bool(true), x.Bool(true)
	if !codeGeneration.IsUndefined() {
		lib.validate(x, 244, 5, util.ValidateObject, codeGeneration, x.Str("options.codeGeneration"))
		strings = orDefault(x.Get(249, 8, codeGeneration, "strings"), strings)
		wasm = orDefault(x.Get(249, 24, codeGeneration, "wasm"), wasm)
		lib.validate(x, 250, 5, util.ValidateBoolean, strings, x.Str("options.codeGeneration.strings"))
		lib.validate(x, 251, 5, util.ValidateBoolean, wasm, x.Str("options.codeGeneration.wasm"))
	}
	afterEvaluate := goutil.Is(microtaskMode, "afterEvaluate")
	if !afterEvaluate && !microtaskMode.IsUndefined() {
		lib.validate(x, 254, 3, util.ValidateOneOf, microtaskMode, x.Str("options.microtaskMode"),
			x.Array(x.Str("afterEvaluate"), js.Value{}))
	}
	hostID := lib.hostDefinedOptionID(x, 260, 5, imd, name)
	result := x.Call(262, 18, m.makeContext, js.Value{}, "makeContext", contextObject, name, origin, strings, wasm,
		x.Bool(afterEvaluate), hostID)
	lib.registerImportModuleDynamically(x, 264, 3, result, imd)
	return result
}

// createScriptAt is createScript(code, options) called at line:col.
func (m *vmModule) createScriptAt(x *goutil.Run, line, col int, code, options js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.lib.l.In(m.lib.fvm, "createScript", 269, 10, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return y.Construct(269, 10, m.script, code, options)
		})
	})
}

func (m *vmModule) createScriptJS(c js.FunctionCall) (js.Value, error) {
	code, options := c.Argument(0), c.Argument(1)
	return m.lib.l.In(m.lib.fvm, "createScript", 269, 10, c.This, m.createScript, func(x *goutil.Run) js.Value {
		return x.Construct(269, 10, m.script, code, options)
	})
}

// withParsingContext is the literal { ...options, [kParsingContext]: context }, its spread at
// line:col.
func (m *vmModule) withParsingContext(x *goutil.Run, line, col int, options, context js.Value) js.Value {
	o := x.Object()
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, o.CopyDataProperties(options) })
	if x.Err == nil {
		x.Fail(o.DefineDataProperty(m.kParsingContext, context, true, true, true))
	}
	return o
}

func (m *vmModule) runInContextJS(c js.FunctionCall) (js.Value, error) {
	code, contextified, options := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.lib.l.In(m.lib.fvm, "runInContext", 291, 3, c.This, m.runInContext, func(x *goutil.Run) js.Value {
		m.validateContext(x, 291, 3, contextified)
		if x.Err != nil {
			return js.Value{}
		}
		if options.IsString() {
			options = x.Object("filename", options)
			x.Fail(options.DefineDataProperty(m.kParsingContext, contextified, true, true, true))
		} else {
			options = m.withParsingContext(x, 298, 17, options, contextified)
		}
		script := m.createScriptAt(x, 300, 10, code, options)
		return x.Invoke(301, 6, script, "runInContext", "createScript(...).runInContext", contextified, options)
	})
}

func (m *vmModule) runInNewContextJS(c js.FunctionCall) (js.Value, error) {
	code, contextObject, options := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.lib.l.In(m.lib.fvm, "runInNewContext", 308, 48, c.This, m.runInNewContext, func(x *goutil.Run) js.Value {
		if options.IsString() {
			options = x.Object("filename", options)
		}
		contextOptions := m.contextOptions(x, 308, 48, options)
		contextObject = m.createContextAt(x, 308, 19, contextObject, contextOptions)
		options = m.withParsingContext(x, 309, 15, options, contextObject)
		script := m.createScriptAt(x, 310, 10, code, options)
		return x.Invoke(310, 38, script, "runInNewContext", "createScript(...).runInNewContext", contextObject, options)
	})
}

func (m *vmModule) runInThisContextJS(c js.FunctionCall) (js.Value, error) {
	code, options := c.Argument(0), c.Argument(1)
	return m.lib.l.In(m.lib.fvm, "runInThisContext", 317, 10, c.This, m.runInThisContext, func(x *goutil.Run) js.Value {
		if options.IsString() {
			options = x.Object("filename", options)
		}
		script := m.createScriptAt(x, 317, 10, code, options)
		return x.Invoke(317, 38, script, "runInThisContext", "createScript(...).runInThisContext", options)
	})
}

func (m *vmModule) compileFunctionJS(c js.FunctionCall) (js.Value, error) {
	code, params, options := c.Argument(0), c.Argument(1), c.Argument(2)
	lib := m.lib
	return lib.l.In(lib.fvm, "compileFunction", 321, 3, c.This, m.compileFunction, func(x *goutil.Run) js.Value {
		lib.validate(x, 321, 3, util.ValidateString, code, x.Str("code"))
		if !options.IsUndefined() {
			lib.validate(x, 322, 3, util.ValidateObject, options, x.Str("options"))
		}
		if !params.IsUndefined() {
			lib.validate(x, 324, 5, util.ValidateStringArray, params, x.Str("params"))
		}
		var filename, columnOffset, lineOffset, cachedData, produce, parsingContext, extensions, imd js.Value
		if !options.IsUndefined() {
			filename = x.Get(327, 5, options, "filename")
			columnOffset = x.Get(328, 5, options, "columnOffset")
			lineOffset = x.Get(329, 5, options, "lineOffset")
			cachedData = x.Get(330, 5, options, "cachedData")
			produce = x.Get(331, 5, options, "produceCachedData")
			parsingContext = x.Get(332, 5, options, "parsingContext")
			extensions = x.Get(333, 5, options, "contextExtensions")
			imd = x.Get(334, 5, options, "importModuleDynamically")
		}
		filename = orDefault(filename, x.Str(""))
		columnOffset, lineOffset = orDefault(columnOffset, x.Number(0)), orDefault(lineOffset, x.Number(0))
		produce = orDefault(produce, x.Bool(false))
		defaultExtensions := extensions.IsUndefined()
		if defaultExtensions {
			extensions = x.Array()
		}
		lib.validate(x, 337, 3, util.ValidateString, filename, x.Str("options.filename"))
		lib.validate(x, 338, 3, util.ValidateInt32, columnOffset, x.Str("options.columnOffset"))
		lib.validate(x, 339, 3, util.ValidateInt32, lineOffset, x.Str("options.lineOffset"))
		if !cachedData.IsUndefined() {
			lib.validate(x, 341, 5, util.ValidateBuffer, cachedData, x.Str("options.cachedData"))
		}
		lib.validate(x, 342, 3, util.ValidateBoolean, produce, x.Str("options.produceCachedData"))
		if x.Err == nil && !parsingContext.IsUndefined() &&
			(goutil.NotObject(parsingContext) || !m.isContextAt(x, 347, 8, parsingContext)) {
			x.Do(349, 13, func() (js.Value, error) {
				return js.Value{}, nerrors.ThrowNew(lib.r, "", "ERR_INVALID_ARG_TYPE", "options.parsingContext", "Context", parsingContext)
			})
		}
		lib.validate(x, 356, 3, util.ValidateArray, extensions, x.Str("options.contextExtensions"))
		if !defaultExtensions {
			check := x.Closure(&m.extensionT, "", 2, m.checkExtensionJS, js.Value{}, false)
			x.Prim(357, 3, m.arrayForEach, extensions, check)
		}
		hostID := lib.hostDefinedOptionID(x, 363, 7, imd, filename)
		result := lib.internalCompileFunction(x, 365, 10, []js.Value{code, filename, lineOffset, columnOffset, cachedData,
			produce, parsingContext, extensions, params, hostID, imd})
		return x.Get(369, 5, result, "function")
	})
}

// checkExtensionJS is compileFunction's (extension, i) => { validateObject(extension,
// `options.contextExtensions[${i}]`, kValidateObjectAllowNullable); }.
func (m *vmModule) checkExtensionJS(c js.FunctionCall) (js.Value, error) {
	extension, i := c.Argument(0), c.Argument(1)
	return m.lib.l.In(m.lib.fvm, "", 359, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		name := x.Add(358, 18, x.Add(358, 18, x.Str("options.contextExtensions["), i), x.Str("]"))
		m.lib.validate(x, 359, 5, util.ValidateObject, extension, name, x.Number(1))
		return js.Value{}
	})
}

func (m *vmModule) measureMemoryJS(c js.FunctionCall) (js.Value, error) {
	options := c.Argument(0)
	lib := m.lib
	return lib.l.In(lib.fvm, "measureMemory", 383, 3, c.This, m.measureMemory, func(x *goutil.Run) js.Value {
		x.Call(383, 3, m.emitExperimental, js.Value{}, "emitExperimentalWarning", x.Str("vm.measureMemory"))
		mode, execution := x.Str("summary"), x.Str("default")
		if !options.IsUndefined() {
			lib.validate(x, 384, 3, util.ValidateObject, options, x.Str("options"))
			mode = orDefault(x.Get(385, 11, options, "mode"), mode)
			execution = orDefault(x.Get(385, 29, options, "execution"), execution)
		}
		detailed, eager := goutil.Is(mode, "detailed"), goutil.Is(execution, "eager")
		if !detailed && !goutil.Is(mode, "summary") {
			lib.validate(x, 386, 3, util.ValidateOneOf, mode, x.Str("options.mode"),
				x.Array(x.Str("summary"), x.Str("detailed")))
		}
		if !eager && !goutil.Is(execution, "default") {
			lib.validate(x, 387, 3, util.ValidateOneOf, execution, x.Str("options.execution"),
				x.Array(x.Str("default"), x.Str("eager")))
		}
		modeV, execV := m.modeSummary, m.execDefault
		if detailed {
			modeV = m.modeDetailed
		}
		if eager {
			execV = m.execEager
		}
		result := x.Call(388, 18, m.measureMemoryBinding, js.Value{}, "_measureMemory", modeV, execV)
		if x.Err != nil || !result.IsUndefined() {
			return result
		}
		err := x.Do(391, 26, func() (js.Value, error) { return nerrors.New(lib.r, "", "ERR_CONTEXT_NOT_INITIALIZED") })
		return x.Prim(391, 12, m.promiseReject, err)
	})
}
