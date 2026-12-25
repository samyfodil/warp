package process

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/process/execution (lib/internal/process/execution.js): how `node -e`, `-p` and stdin run a
// script or a module (evalScript, evalModuleEntryPoint and their TypeScript forms, readStdin),
// tryGetCwd, and the uncaught exception handler that is process._fatalException, with the capture
// callback process.setUncaughtExceptionCaptureCallback sets. process's three are the module's
// functions, made with the process object; each runs in node's frame, with node's reads, calls and
// conversions at their lines and columns.

func init() { builtin.RegisterInternal("internal/process/execution", loadExecution) }

// The module's functions, in its exports' order, then noop.
const (
	xParseCommonjsTS = iota
	xParseModuleTS
	xReadStdin
	xTryGetCwd
	xEvalModule
	xEvalTS
	xEvalScript
	xSetCapture
	xHasCapture
	xNoop
	numExecFns
)

// kGenericUserError is the errors binding's exitCodes.kGenericUserError.
const kGenericUserError = 1

// The wrapper runScriptInContext compiles as <name>-wrapper, whose arrow calls the script's main.
const evalWrapper = `
      globalThis.module = module;
      globalThis.exports = exports;
      globalThis.__dirname = __dirname;
      globalThis.require = require;
      return (main) => main();
    `

type execution struct {
	r *js.Runtime
	p *proc
	l *goutil.Lib
	f *goutil.Frames

	fns [numExecFns]js.Value
	// fatal is onGlobalUncaughtException, the arrow that is process._fatalException.
	fatal js.Value
	// state is exceptionHandlerState: { captureFn, reportFlag }.
	state     js.Value
	evalIndex int

	// What the module takes as it loads, read on first use.
	taken                                       bool
	path, pathToFileURL, stripTS                js.Value
	clearDefaultTrigger, executionAsyncID       js.Value
	clearAsyncIDStack, hasAsyncIDStack          js.Value
	afterHooksExist, emitAfter, popAsyncCtx     js.Value
	containsModuleSyntax, makeScript, runScript js.Value
	emitExperimentalWarning, abortToggle        js.Value
	regexpExec, symbolCtor, caret               js.Value

	fatalT, evalFnT, mainT, exitLogT, loaderEvalT, tsLoaderT, importT, dataT, endT *js.FunctionTemplate
}

// newExecution makes the module's functions and its capture state, which process takes.
func newExecution(p *proc) (*execution, error) {
	e := &execution{r: p.r, p: p, l: goutil.NewLib(p.r), f: goutil.NewFrames(p.r, "node:internal/process/execution")}
	if err := e.l.Functions(
		goutil.Declare(&e.fns[xParseCommonjsTS], "parseAndEvalCommonjsTypeScript", 4, e.parseCommonjsTSJS),
		goutil.Declare(&e.fns[xParseModuleTS], "parseAndEvalModuleTypeScript", 2, e.parseModuleTSJS),
		goutil.Declare(&e.fns[xReadStdin], "readStdin", 1, e.readStdinJS),
		goutil.Declare(&e.fns[xTryGetCwd], "tryGetCwd", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.tryGetCwd(c.This, e.fns[xTryGetCwd])
		}),
		goutil.Declare(&e.fns[xEvalModule], "evalModuleEntryPoint", 2, func(c js.FunctionCall) (js.Value, error) {
			return e.evalModuleEntryPoint(c.This, e.fns[xEvalModule], c.Argument(0), c.Argument(1))
		}),
		goutil.Declare(&e.fns[xEvalTS], "evalTypeScript", 4, e.evalTypeScriptJS),
		goutil.Declare(&e.fns[xEvalScript], "evalScript", 4, func(c js.FunctionCall) (js.Value, error) {
			return e.evalScript(c.This, e.fns[xEvalScript], c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4))
		}),
		goutil.Declare(&e.fns[xSetCapture], "setUncaughtExceptionCaptureCallback", 1, e.setCaptureJS),
		goutil.Declare(&e.fns[xHasCapture], "hasUncaughtExceptionCaptureCallback", 0, func(js.FunctionCall) (js.Value, error) {
			fn, err := e.state.Get("captureFn")
			return e.r.Bool(!fn.IsNull()), err
		}),
		goutil.Declare(&e.fns[xNoop], "noop", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }),
	); err != nil {
		return nil, err
	}
	null, err := e.r.ToValue(nil)
	if err != nil {
		return nil, err
	}
	state, err := e.l.Scope("captureFn", null, "reportFlag", e.r.Bool(false))
	if err != nil {
		return nil, err
	}
	e.state = state.Keep()
	fatal, err := e.l.Closure(&e.fatalT, "", 2, e.onGlobalUncaughtException, e.state, false)
	if err != nil {
		return nil, err
	}
	e.fatal = fatal.Keep()
	return e, nil
}

func loadExecution(r *js.Runtime, module js.Value) error {
	p, err := procOf(r)
	if err != nil {
		return err
	}
	e := p.ex
	if err := e.take(); err != nil {
		return err
	}
	exports, err := e.l.Scope("parseAndEvalCommonjsTypeScript", e.fns[xParseCommonjsTS],
		"parseAndEvalModuleTypeScript", e.fns[xParseModuleTS], "readStdin", e.fns[xReadStdin], "tryGetCwd", e.fns[xTryGetCwd],
		"evalModuleEntryPoint", e.fns[xEvalModule], "evalTypeScript", e.fns[xEvalTS], "evalScript", e.fns[xEvalScript],
		"onGlobalUncaughtException", e.fatal, "setUncaughtExceptionCaptureCallback", e.fns[xSetCapture],
		"hasUncaughtExceptionCaptureCallback", e.fns[xHasCapture])
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// take reads what the module takes as it loads.
func (e *execution) take() error {
	if e.taken {
		return nil
	}
	var regExp js.Value
	if err := builtin.Take(e.r, e.l,
		builtin.Prim(&e.regexpExec, "RegExpPrototypeExec"), builtin.Prim(&e.symbolCtor, "Symbol"),
		builtin.Prim(&regExp, "RegExp"),
		builtin.Imp("path", &e.path),
		builtin.Imp("internal/url", &e.pathToFileURL, "pathToFileURL"),
		builtin.Imp("internal/modules/typescript", &e.stripTS, "stripTypeScriptModuleTypes"),
		builtin.Imp("internal/async_hooks", &e.executionAsyncID, "executionAsyncId"),
		builtin.Imp("internal/async_hooks", &e.clearDefaultTrigger, "clearDefaultTriggerAsyncId"),
		builtin.Imp("internal/async_hooks", &e.clearAsyncIDStack, "clearAsyncIdStack"),
		builtin.Imp("internal/async_hooks", &e.hasAsyncIDStack, "hasAsyncIdStack"),
		builtin.Imp("internal/async_hooks", &e.afterHooksExist, "afterHooksExist"),
		builtin.Imp("internal/async_hooks", &e.emitAfter, "emitAfter"),
		builtin.Imp("internal/async_hooks", &e.popAsyncCtx, "popAsyncContext"),
		builtin.Bind("contextify", &e.containsModuleSyntax, "containsModuleSyntax"),
		builtin.Imp("internal/vm", &e.makeScript, "makeContextifyScript"),
		builtin.Imp("internal/vm", &e.runScript, "runScriptInThisContext"),
		builtin.Imp("internal/util", &e.emitExperimentalWarning, "emitExperimentalWarning"),
		builtin.Bind("util", &e.abortToggle, "shouldAbortOnUncaughtToggle"),
	); err != nil {
		return err
	}
	caret, err := e.r.New(regExp, e.l.Key("^"))
	if err != nil {
		return err
	}
	e.caret = caret.Keep()
	e.taken = true
	return nil
}

// in runs body in the frame of the module's function name, called on this.
func (e *execution) in(name string, line, col int, this, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	if err := e.take(); err != nil {
		return js.Value{}, err
	}
	return e.l.In(e.f, name, line, col, this, callee, body)
}

// throw is `throw new codes[code](...args)` at line:col.
func (e *execution) throw(x *goutil.Run, line, col int, code string, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.Throw(nerrors.New(e.r, "", code, args...)) })
}

// sub is x running the module's function name, called with no receiver, at line:col of the caller.
func (e *execution) sub(x *goutil.Run, line, col int, op func() (js.Value, error)) js.Value {
	return x.Do(line, col, op)
}

// require is require(id) of node's lib.
func (e *execution) require(x *goutil.Run, line, col int, id string) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return builtin.Require(e.r, id) })
}

// resetRegExpStatics is RegExpPrototypeExec(/^/, the empty string), which resets RegExp's legacy
// statics before user code runs.
func (e *execution) resetRegExpStatics(x *goutil.Run, line int) {
	x.Call(line, 3, e.regexpExec, js.Value{}, "RegExpPrototypeExec", e.caret, x.Str(""))
}

// optionTrue is getOptionValue(name)'s truthiness.
func (e *execution) optionTrue(name string) bool { return optionTruthy(builtin.OptionValue(e.r, name)) }

func (e *execution) tryGetCwd(this, callee js.Value) (js.Value, error) {
	o := e.p.o
	return e.in("tryGetCwd", 45, 20, this, callee, func(x *goutil.Run) js.Value {
		cwd := x.Invoke(45, 20, o, "cwd", "process.cwd")
		if x.Err == nil {
			return cwd
		}
		if _, ok := goutil.Thrown(x.Err); !ok {
			return js.Value{}
		}
		x.Err = nil
		// getcwd(3) fails when the working directory was removed: the executable's directory stands in.
		execPath := x.Get(50, 33, o, "execPath")
		return x.Invoke(50, 17, e.path, "dirname", "path.dirname", execPath)
	})
}

// getEvalModuleUrl is `${pathToFileURL(process.cwd())}/[eval${++evalIndex}]`.
func (e *execution) getEvalModuleUrl() (js.Value, error) {
	return e.in("getEvalModuleUrl", 56, 35, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		cwd := x.Invoke(56, 35, e.p.o, "cwd", "process.cwd")
		u := x.ToStr(56, 13, x.Call(56, 13, e.pathToFileURL, js.Value{}, "pathToFileURL", cwd))
		if x.Err != nil {
			return js.Value{}
		}
		e.evalIndex++
		return x.Str(u.String() + "/[eval" + strconv.Itoa(e.evalIndex) + "]")
	})
}

// runEntryPointWithESMLoader is require('internal/modules/run_main').runEntryPointWithESMLoader(fn) at
// line, the require at col and the call at callCol.
func (e *execution) runEntryPointWithESMLoader(x *goutil.Run, line, col, callCol int, fn js.Value) js.Value {
	runMain := e.require(x, line, col, "internal/modules/run_main")
	return x.Invoke(line, callCol, runMain, "runEntryPointWithESMLoader", "require(...).runEntryPointWithESMLoader", fn)
}

// evalModuleEntryPoint evaluates source as the ESM entry point, and returns the promise its
// evaluation settles.
func (e *execution) evalModuleEntryPoint(this, callee, source, print js.Value) (js.Value, error) {
	return e.in("evalModuleEntryPoint", 68, 11, this, callee, func(x *goutil.Run) js.Value {
		if print.ToBoolean() {
			e.throw(x, 68, 11, "ERR_EVAL_ESM_CANNOT_PRINT")
			return js.Value{}
		}
		e.resetRegExpStatics(x, 70)
		scope := x.Object("source", source)
		arrow := x.Closure(&e.loaderEvalT, "", 1, e.loaderEval, scope, false)
		return e.runEntryPointWithESMLoader(x, 71, 10, 47, arrow)
	})
}

// loaderEval is evalModuleEntryPoint's (loader) => loader.eval(source, getEvalModuleUrl(), true).
func (e *execution) loaderEval(c js.FunctionCall) (js.Value, error) {
	loader := c.Argument(0)
	return e.in("", 72, 24, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		url := e.sub(x, 72, 37, e.getEvalModuleUrl)
		return x.Invoke(72, 24, loader, "eval", "loader.eval", e.l.Var(c.Data, "source"), url, x.Bool(true))
	})
}

// shouldUseModuleEntryPoint is whether `node -e` runs body as a module: syntax detection is on, no
// --input-type was given, and body has module syntax.
func (e *execution) shouldUseModuleEntryPoint(name, body js.Value) (js.Value, error) {
	if !e.optionTrue("--experimental-detect-module") || builtin.OptionString(e.r, "--input-type") != "" {
		return e.r.Bool(false), nil
	}
	return e.in("shouldUseModuleEntryPoint", 407, 5, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		return x.Call(407, 5, e.containsModuleSyntax, js.Value{}, "containsModuleSyntax", body, name, x.Null(),
			x.Str("no CJS variables"))
	})
}

// createModule is the CJS module `node -e` runs name as: in the working directory, with its paths.
func (e *execution) createModule(name js.Value) (js.Value, error) {
	return e.in("createModule", 416, 21, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		cjsModule := x.Get(416, 60, e.require(x, 416, 21, "internal/modules/cjs/loader"), "Module")
		cwd := e.sub(x, 417, 15, func() (js.Value, error) { return e.tryGetCwd(js.Value{}, js.Value{}) })
		module := x.Construct(418, 18, cjsModule, name)
		x.Set(419, 19, module, "filename", x.Invoke(419, 26, e.path, "join", "path.join", cwd, name))
		x.Set(420, 16, module, "paths", x.Invoke(420, 28, cjsModule, "_nodeModulePaths", "CJSModule._nodeModulePaths", cwd))
		return module
	})
}

// evalPrelude is evalScript's and evalTypeScript's first steps, at line: the global module, the
// module createModule makes for name and its file URL's href.
func (e *execution) evalPrelude(x *goutil.Run, line int, name js.Value) (origModule, module, baseUrl js.Value) {
	g, err := e.r.GlobalObject()
	if err != nil {
		x.Fail(err)
		return
	}
	origModule = x.Get(line, 33, g, "module")
	module = e.sub(x, line+1, 18, func() (js.Value, error) { return e.createModule(name) })
	filename := x.Get(line+2, 40, module, "filename")
	baseUrl = x.Get(line+2, 50, x.Call(line+2, 19, e.pathToFileURL, js.Value{}, "pathToFileURL", filename), "href")
	return origModule, module, baseUrl
}

// evalScript runs body as `node -e` does, as the script name, or as a module when it has module
// syntax. With shouldLoadESM it runs once the ESM loader is ready, and returns that promise.
func (e *execution) evalScript(this, callee, name, body, breakFirstLine, print, shouldLoadESM js.Value) (js.Value, error) {
	return e.in("evalScript", 77, 33, this, callee, func(x *goutil.Run) js.Value {
		origModule, module, baseUrl := e.evalPrelude(x, 77, name)
		if x.Err != nil {
			return js.Value{}
		}
		if use := e.sub(x, 81, 7, func() (js.Value, error) { return e.shouldUseModuleEntryPoint(name, body) }); use.ToBoolean() {
			if e.optionTrue("--experimental-strip-types") {
				return e.sub(x, 83, 7, func() (js.Value, error) { return e.evalTypeScriptModuleEntryPoint(body, print) })
			}
			return e.sub(x, 84, 7, func() (js.Value, error) {
				return e.evalModuleEntryPoint(js.Value{}, js.Value{}, body, print)
			})
		}
		if x.Err != nil {
			return js.Value{}
		}
		run := &scriptRun{name: name, body: body, breakFirstLine: breakFirstLine, print: print, module: module,
			baseUrl: baseUrl, origModule: origModule}
		return e.evalFunction(x, run, 87, shouldLoadESM.ToBoolean(), 97, 99)
	})
}

// A scriptRun is runScriptInContext's arguments.
type scriptRun struct {
	name, body, breakFirstLine, print, module, baseUrl, compiledScript, origModule js.Value
}

// scriptRunKeys are a scriptRun's fields' names in an evalFunction's scope.
var scriptRunKeys = [...]string{"name", "body", "breakFirstLine", "print", "module", "baseUrl", "compiledScript", "origModule"}

func (s *scriptRun) values() []js.Value {
	return []js.Value{s.name, s.body, s.breakFirstLine, s.print, s.module, s.baseUrl, s.compiledScript, s.origModule}
}

// evalFunction is `const evalFunction = () => runScriptInContext(...)` at line, then
// runEntryPointWithESMLoader(evalFunction) at esmLine with esm, else evalFunction() at callLine.
func (e *execution) evalFunction(x *goutil.Run, run *scriptRun, line int, esm bool, esmLine, callLine int) js.Value {
	if esm {
		kv := make([]any, 0, 2*len(scriptRunKeys)+2)
		for i, v := range run.values() {
			kv = append(kv, scriptRunKeys[i], v)
		}
		kv = append(kv, "line", x.Number(float64(line)))
		fn := x.Closure(&e.evalFnT, "evalFunction", 0, e.evalFunctionJS, x.Object(kv...), false)
		return e.runEntryPointWithESMLoader(x, esmLine, 12, 49, fn)
	}
	e.sub(x, callLine, 3, func() (js.Value, error) {
		return e.in("evalFunction", line, 30, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return e.sub(y, line, 30, func() (js.Value, error) { return e.runScriptInContext(run) })
		})
	})
	return js.Value{}
}

func (e *execution) evalFunctionJS(c js.FunctionCall) (js.Value, error) {
	run := &scriptRun{}
	dst := []*js.Value{&run.name, &run.body, &run.breakFirstLine, &run.print, &run.module, &run.baseUrl, &run.compiledScript, &run.origModule}
	for i, k := range scriptRunKeys {
		*dst[i] = e.l.Var(c.Data, k)
	}
	n, _ := e.l.Var(c.Data, "line").ToInteger()
	line := int(n)
	return e.in("evalFunction", line, 30, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return e.sub(x, line, 30, func() (js.Value, error) { return e.runScriptInContext(run) })
	})
}

// runScriptInContext runs the script through a wrapper module that puts module, exports, __dirname
// and require on the global object; with print, its completion value is logged as the process exits.
func (e *execution) runScriptInContext(run *scriptRun) (js.Value, error) {
	return e.in("runScriptInContext", 445, 25, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		g, err := e.r.GlobalObject()
		if err != nil {
			x.Fail(err)
			return js.Value{}
		}
		x.Set(445, 25, g, "__filename", run.name)
		e.resetRegExpStatics(x, 446)
		name := x.ToStr(447, 42, run.name)
		if x.Err != nil {
			return js.Value{}
		}
		wrapper := x.Invoke(447, 25, run.module, "_compile", "module._compile", x.Str(evalWrapper), x.Str(name.String()+"-wrapper"))
		scope := x.Object("name", run.name, "body", run.body, "breakFirstLine", run.breakFirstLine, "baseUrl", run.baseUrl,
			"compiledScript", run.compiledScript)
		main := x.Closure(&e.mainT, "", 0, e.mainJS, scope, false)
		result := x.Call(447, 60, wrapper, js.Value{}, "module._compile(...)", main)
		if x.Err == nil && run.print.ToBoolean() {
			log := x.Get(454, 13, e.require(x, 454, 21, "internal/console/global"), "log")
			exit := x.Closure(&e.exitLogT, "", 0, e.exitLogJS, x.Object("log", log, "result", result), false)
			x.Invoke(456, 13, e.p.o, "on", "process.on", x.Str("exit"), exit)
		}
		if x.Err == nil && !run.origModule.IsUndefined() {
			x.Set(461, 23, g, "module", run.origModule)
		}
		return js.Value{}
	})
}

// mainJS is runScriptInContext's () => runScriptInThisContext(compiledScript ?? compileScript(...),
// true, !!breakFirstLine).
func (e *execution) mainJS(c js.FunctionCall) (js.Value, error) {
	v := func(k string) js.Value { return e.l.Var(c.Data, k) }
	return e.in("", 449, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		script := v("compiledScript")
		if script.IsNullish() {
			script = e.sub(x, 450, 25, func() (js.Value, error) { return e.compileScript(v("name"), v("body"), v("baseUrl")) })
		}
		return x.Call(449, 12, e.runScript, js.Value{}, "runScriptInThisContext", script, x.Bool(true),
			x.Bool(v("breakFirstLine").ToBoolean()))
	})
}

// exitLogJS is runScriptInContext's () => { log(result); }, an 'exit' listener.
func (e *execution) exitLogJS(c js.FunctionCall) (js.Value, error) {
	return e.in("", 457, 7, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Call(457, 7, e.l.Var(c.Data, "log"), js.Value{}, "log", e.l.Var(c.Data, "result"))
		return js.Value{}
	})
}

// compileScript is the ContextifyScript of body as the script name, whose import() goes through the
// cascaded ESM loader from baseUrl.
func (e *execution) compileScript(name, body, baseUrl js.Value) (js.Value, error) {
	return e.in("compileScript", 386, 10, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		id := x.Call(381, 31, e.symbolCtor, js.Value{}, "Symbol", name)
		if x.Err != nil {
			return js.Value{}
		}
		scope := x.Object("baseUrl", baseUrl)
		imd := x.Do(382, 3, func() (js.Value, error) {
			return e.l.AsyncClosure(&e.importT, "importModuleDynamically", 3, e.importJS, scope)
		})
		zero := x.Number(0)
		return x.Call(386, 10, e.makeScript, js.Value{}, "makeContextifyScript", body, name, zero, zero, js.Value{},
			x.Bool(false), js.Value{}, id, imd)
	})
}

// importJS is compileScript's async function importModuleDynamically(specifier, _, importAttributes).
func (e *execution) importJS(c js.FunctionCall) (js.Value, error) {
	v, err := e.in("importModuleDynamically", 383, 28, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		loader := e.require(x, 383, 28, "internal/modules/esm/loader")
		cascaded := x.Invoke(383, 67, loader, "getOrInitializeCascadedLoader", "require(...).getOrInitializeCascadedLoader")
		return x.Invoke(384, 27, cascaded, "import", "cascadedLoader.import", c.Argument(0), e.l.Var(c.Data, "baseUrl"), c.Argument(2))
	})
	return goutil.Settle(e.r, v, err)
}

// evalTypeScriptJS is evalTypeScript(name, source, breakFirstLine, print, shouldLoadESM = false):
// evalScript for TypeScript, which runs source as it is when it compiles, else stripped of its types.
func (e *execution) evalTypeScriptJS(c js.FunctionCall) (js.Value, error) {
	name, source, breakFirstLine, print, shouldLoadESM := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return e.in("evalTypeScript", 243, 33, c.This, e.fns[xEvalTS], func(x *goutil.Run) js.Value {
		origModule, module, baseUrl := e.evalPrelude(x, 243, name)
		if x.Err != nil {
			return js.Value{}
		}
		if use := e.sub(x, 247, 7, func() (js.Value, error) { return e.shouldUseModuleEntryPoint(name, source) }); use.ToBoolean() {
			return e.sub(x, 248, 12, func() (js.Value, error) { return e.evalTypeScriptModuleEntryPoint(source, print) })
		}
		if x.Err != nil {
			return js.Value{}
		}
		sourceToRun := source
		compiled := e.sub(x, 255, 22, func() (js.Value, error) { return e.compileScript(name, source, baseUrl) })
		if x.Err != nil {
			originalError, ok := goutil.Thrown(x.Err)
			if !ok {
				return js.Value{}
			}
			x.Err = nil
			sourceToRun = x.Call(258, 21, e.stripTS, js.Value{}, "stripTypeScriptModuleTypes", source, name, x.Bool(false))
			if x.Err == nil {
				use := e.sub(x, 260, 11, func() (js.Value, error) { return e.shouldUseModuleEntryPoint(name, sourceToRun) })
				if x.Err == nil && use.ToBoolean() {
					return e.sub(x, 261, 16, func() (js.Value, error) { return e.evalTypeScriptModuleEntryPoint(source, print) })
				}
				compiled = e.sub(x, 265, 24, func() (js.Value, error) { return e.compileScript(name, sourceToRun, baseUrl) })
				x.Call(267, 7, e.emitExperimentalWarning, js.Value{}, "emitExperimentalWarning", x.Str("Type Stripping"))
			}
			if x.Err != nil {
				tsError, ok := goutil.Thrown(x.Err)
				if !ok {
					return js.Value{}
				}
				x.Err = nil
				if e.isTSSyntaxError(x, 271, tsError, 19, 71) {
					message := x.Get(272, 90, tsError, "message")
					stack := x.Get(272, 75, originalError, "stack")
					decorated := e.sub(x, 272, 31, func() (js.Value, error) { return e.decorateCJSErrorWithTSMessage(stack, message) })
					x.Set(272, 29, originalError, "stack", decorated)
					x.Fail(e.r.Throw(originalError))
					return js.Value{}
				}
				x.Fail(e.r.Throw(tsError))
				return js.Value{}
			}
		}
		run := &scriptRun{name: name, body: sourceToRun, breakFirstLine: breakFirstLine, print: print, module: module,
			baseUrl: baseUrl, compiledScript: compiled, origModule: origModule}
		return e.evalFunction(x, run, 280, shouldLoadESM.ToBoolean(), 290, 292)
	})
}

// isTSSyntaxError is tsError.code === 'ERR_INVALID_TYPESCRIPT_SYNTAX' || tsError.code ===
// 'ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX', the reads at line (or the next) and the columns given.
func (e *execution) isTSSyntaxError(x *goutil.Run, line int, tsError js.Value, col, col2 int) bool {
	code := x.Get(line, col, tsError, "code")
	if x.Err != nil {
		return false
	}
	if code.IsString() && code.String() == "ERR_INVALID_TYPESCRIPT_SYNTAX" {
		return true
	}
	line2 := line
	if col2 < col {
		line2++
	}
	code = x.Get(line2, col2, tsError, "code")
	return x.Err == nil && code.IsString() && code.String() == "ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX"
}

// decorateCJSErrorWithTSMessage is originalStack with newMessage on a line of its own after its
// third line.
func (e *execution) decorateCJSErrorWithTSMessage(originalStack, newMessage js.Value) (js.Value, error) {
	return e.in("decorateCJSErrorWithTSMessage", 215, 13, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		stack := x.ToStr(215, 13, originalStack)
		if x.Err != nil {
			return js.Value{}
		}
		s := stack.String()
		// The first search starts at undefined + 1, NaN: from 0.
		index := -1
		for range 3 {
			from := index + 1
			if from < 0 || from > len(s) {
				from = min(max(from, 0), len(s))
			}
			if i := strings.IndexByte(s[from:], '\n'); i >= 0 {
				index = from + i
			} else {
				index = -1
			}
		}
		msg := x.ToStr(218, 17, newMessage)
		if x.Err != nil {
			return js.Value{}
		}
		// StringPrototypeSlice(s, 0, -1) drops the last character; slice(s, -1) keeps it.
		head, tail := s, ""
		if index >= 0 {
			head, tail = s[:index], s[index:]
		} else if len(s) > 0 {
			head, tail = s[:len(s)-1], s[len(s)-1:]
		}
		return x.Str(head + "\n" + msg.String() + tail)
	})
}

// evalTypeScriptModuleEntryPoint is evalModuleEntryPoint for TypeScript: source as it is when it
// compiles, else stripped of its types.
func (e *execution) evalTypeScriptModuleEntryPoint(source, print js.Value) (js.Value, error) {
	return e.in("evalTypeScriptModuleEntryPoint", 307, 11, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if print.ToBoolean() {
			e.throw(x, 307, 11, "ERR_EVAL_ESM_CANNOT_PRINT")
			return js.Value{}
		}
		e.resetRegExpStatics(x, 310)
		arrow := x.Do(313, 5, func() (js.Value, error) {
			return e.l.AsyncClosure(&e.tsLoaderT, "", 1, e.tsLoaderJS, x.Object("source", source))
		})
		return e.runEntryPointWithESMLoader(x, 312, 10, 47, arrow)
	})
}

// tsLoaderJS is evalTypeScriptModuleEntryPoint's async (loader) => { ... }.
func (e *execution) tsLoaderJS(c js.FunctionCall) (js.Value, error) {
	loader, source := c.Argument(0), e.l.Var(c.Data, "source")
	v, err := e.in("", 314, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		url := e.sub(x, 314, 19, e.getEvalModuleUrl)
		if x.Err != nil {
			return js.Value{}
		}
		wrap := x.Invoke(318, 29, loader, "createModuleWrap", "loader.createModuleWrap", source, url)
		if x.Err != nil {
			originalError, ok := goutil.Thrown(x.Err)
			if !ok {
				return js.Value{}
			}
			x.Err = nil
			stripped := x.Call(321, 34, e.stripTS, js.Value{}, "stripTypeScriptModuleTypes", source, url, x.Bool(false))
			wrap = x.Invoke(324, 31, loader, "createModuleWrap", "loader.createModuleWrap", stripped, url)
			x.Call(326, 11, e.emitExperimentalWarning, js.Value{}, "emitExperimentalWarning", x.Str("Type Stripping"))
			if x.Err != nil {
				tsError, ok := goutil.Thrown(x.Err)
				if !ok {
					return js.Value{}
				}
				x.Err = nil
				if e.isTSSyntaxError(x, 330, tsError, 23, 21) {
					message := x.ToStr(332, 38, x.Get(332, 46, tsError, "message"))
					stack := x.ToStr(332, 60, x.Get(332, 74, originalError, "stack"))
					if x.Err == nil {
						x.Set(332, 33, originalError, "stack", x.Str(message.String()+"\n\n"+stack.String()))
					}
					if x.Err == nil {
						x.Fail(e.r.Throw(originalError))
					}
					return js.Value{}
				}
				x.Fail(e.r.Throw(tsError))
				return js.Value{}
			}
		}
		return x.Invoke(341, 21, loader, "executeModuleJob", "loader.executeModuleJob", url, wrap, x.Bool(true))
	})
	return goutil.Settle(e.r, v, err)
}

func (e *execution) parseModuleTSJS(c js.FunctionCall) (js.Value, error) {
	source, print := c.Argument(0), c.Argument(1)
	return e.in("parseAndEvalModuleTypeScript", 354, 26, c.This, e.fns[xParseModuleTS], func(x *goutil.Run) js.Value {
		url := e.sub(x, 354, 61, e.getEvalModuleUrl)
		stripped := x.Call(354, 26, e.stripTS, js.Value{}, "stripTypeScriptModuleTypes", source, url)
		e.sub(x, 355, 3, func() (js.Value, error) { return e.evalModuleEntryPoint(js.Value{}, js.Value{}, stripped, print) })
		return js.Value{}
	})
}

func (e *execution) parseCommonjsTSJS(c js.FunctionCall) (js.Value, error) {
	name, source, breakFirstLine, print, shouldLoadESM := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3), c.Argument(4)
	return e.in("parseAndEvalCommonjsTypeScript", 369, 26, c.This, e.fns[xParseCommonjsTS], func(x *goutil.Run) js.Value {
		url := e.sub(x, 369, 61, e.getEvalModuleUrl)
		stripped := x.Call(369, 26, e.stripTS, js.Value{}, "stripTypeScriptModuleTypes", source, url)
		e.sub(x, 370, 3, func() (js.Value, error) {
			return e.evalScript(js.Value{}, js.Value{}, name, stripped, breakFirstLine, print, shouldLoadESM)
		})
		return js.Value{}
	})
}

// readStdinJS is readStdin(callback): process.stdin read as UTF-8, and callback called with all of it
// at its end.
func (e *execution) readStdinJS(c js.FunctionCall) (js.Value, error) {
	o := e.p.o
	return e.in("readStdin", 192, 17, c.This, e.fns[xReadStdin], func(x *goutil.Run) js.Value {
		x.Invoke(192, 17, x.Get(192, 11, o, "stdin"), "setEncoding", "process.stdin.setEncoding", x.Str("utf8"))
		scope := x.Object("code", x.Str(""), "callback", c.Argument(0))
		stdin := x.Get(195, 11, o, "stdin")
		x.Invoke(195, 17, stdin, "on", "process.stdin.on", x.Str("data"), x.Closure(&e.dataT, "", 1, e.stdinData, scope, false))
		stdin = x.Get(199, 11, o, "stdin")
		x.Invoke(199, 17, stdin, "on", "process.stdin.on", x.Str("end"), x.Closure(&e.endT, "", 0, e.stdinEnd, scope, false))
		return js.Value{}
	})
}

// stdinData is readStdin's (d) => { code += d; }.
func (e *execution) stdinData(c js.FunctionCall) (js.Value, error) {
	d := c.Argument(0)
	code := e.l.Var(c.Data, "code")
	if code.IsString() && d.IsString() {
		s, err := e.r.ToValue(code.String() + d.String())
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, e.l.Set(c.Data, "code", s)
	}
	return e.in("", 196, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		v := x.Add(196, 10, code, d)
		if x.Err == nil {
			x.Fail(e.l.Set(c.Data, "code", v))
		}
		return js.Value{}
	})
}

// stdinEnd is readStdin's () => { callback(code); }.
func (e *execution) stdinEnd(c js.FunctionCall) (js.Value, error) {
	return e.in("", 200, 5, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Call(200, 5, e.l.Var(c.Data, "callback"), js.Value{}, "callback", e.l.Var(c.Data, "code"))
		return js.Value{}
	})
}

// setCaptureJS is setUncaughtExceptionCaptureCallback(fn): fn takes every uncaught exception in place
// of 'uncaughtException'; null clears it.
func (e *execution) setCaptureJS(c js.FunctionCall) (js.Value, error) {
	fn := c.Argument(0)
	return e.in("setUncaughtExceptionCaptureCallback", 108, 7, c.This, e.fns[xSetCapture], func(x *goutil.Run) js.Value {
		if fn.IsNull() {
			x.Set(109, 37, e.state, "captureFn", fn)
			if x.Err == nil {
				x.Fail(e.toggleAbort(1))
			}
			report := x.Get(111, 13, e.p.o, "report")
			flag := x.Get(111, 70, e.state, "reportFlag")
			x.Set(111, 46, report, "reportOnUncaughtException", flag)
			return js.Value{}
		}
		if !fn.IsFunction() {
			e.throw(x, 115, 11, "ERR_INVALID_ARG_TYPE", x.Str("fn"), x.Array(x.Str("Function"), x.Str("null")), fn)
			return js.Value{}
		}
		if cur := x.Get(117, 29, e.state, "captureFn"); x.Err == nil && !cur.IsNull() {
			e.throw(x, 118, 11, "ERR_UNCAUGHT_EXCEPTION_CAPTURE_ALREADY_SET")
			return js.Value{}
		}
		x.Set(120, 35, e.state, "captureFn", fn)
		if x.Err == nil {
			x.Fail(e.toggleAbort(0))
		}
		on := x.Get(123, 20, x.Get(123, 13, e.p.o, "report"), "reportOnUncaughtException")
		x.Set(122, 36, e.state, "reportFlag", x.Bool(on.IsBool() && on.ToBoolean()))
		x.Set(124, 44, x.Get(124, 11, e.p.o, "report"), "reportOnUncaughtException", x.Bool(false))
		return js.Value{}
	})
}

// toggleAbort is shouldAbortOnUncaughtToggle[0] = v.
func (e *execution) toggleAbort(v float64) error {
	if err := e.take(); err != nil {
		return err
	}
	return e.abortToggle.SetIndex(0, e.r.Number(v))
}

// onGlobalUncaughtException is process._fatalException(er, fromPromise): 'uncaughtExceptionMonitor',
// then the capture callback or 'uncaughtException'. Unhandled, it emits 'exit' with
// kGenericUserError and returns false, and node's C++ ends the process; handled, it keeps the next
// immediate cycle from being empty so the ticks left behind run, and ends the contexts the
// exception left.
func (e *execution) onGlobalUncaughtException(c js.FunctionCall) (js.Value, error) {
	if e.p.loop == nil {
		return e.r.Bool(false), nil
	}
	er, fromPromise := c.Argument(0), c.Argument(1)
	o := e.p.o
	return e.in("", 148, 5, c.This, e.fatal, func(x *goutil.Run) js.Value {
		x.Call(148, 5, e.clearDefaultTrigger, js.Value{}, "clearDefaultTriggerAsyncId")
		kind := "uncaughtException"
		if fromPromise.ToBoolean() {
			kind = "unhandledRejection"
		}
		typ := x.Str(kind)
		x.Invoke(151, 13, o, "emit", "process.emit", x.Str("uncaughtExceptionMonitor"), er, typ)
		if capture := x.Get(152, 31, e.state, "captureFn"); x.Err == nil && !capture.IsNull() {
			x.Invoke(153, 29, e.state, "captureFn", "exceptionHandlerState.captureFn", er)
		} else if handled := x.Invoke(154, 25, o, "emit", "process.emit", x.Str("uncaughtException"), er, typ); x.Err == nil && !handled.ToBoolean() {
			e.exitUnhandled(x)
			return x.Bool(false)
		}
		timers := e.require(x, 171, 5, "timers")
		x.Invoke(171, 23, timers, "setImmediate", "require(...).setImmediate", e.fns[xNoop])
		if exist := x.Call(174, 9, e.afterHooksExist, js.Value{}, "afterHooksExist"); x.Err == nil && exist.ToBoolean() {
			for x.Err == nil {
				id := x.Call(176, 25, e.executionAsyncID, js.Value{}, "executionAsyncId")
				if x.Err != nil {
					break
				}
				if id.StrictEquals(x.Number(0)) {
					x.Call(178, 11, e.popAsyncCtx, js.Value{}, "popAsyncContext", x.Number(0))
				} else {
					x.Call(180, 11, e.emitAfter, js.Value{}, "emitAfter", id)
				}
				if more := x.Call(181, 16, e.hasAsyncIDStack, js.Value{}, "hasAsyncIdStack"); !more.ToBoolean() {
					break
				}
			}
		}
		x.Call(185, 5, e.clearAsyncIDStack, js.Value{}, "clearAsyncIdStack")
		return x.Bool(true)
	})
}

// exitUnhandled is the handler's try block for an exception nothing handled: process._exiting set,
// process.exitCode kGenericUserError and 'exit' emitted, when the process is not exiting already.
// An exception from these is dropped; the process ends after all.
func (e *execution) exitUnhandled(x *goutil.Run) {
	o := e.p.o
	if exiting := x.Get(158, 22, o, "_exiting"); x.Err == nil && !exiting.ToBoolean() {
		x.Set(159, 28, o, "_exiting", x.Bool(true))
		x.Set(160, 28, o, "exitCode", x.Number(kGenericUserError))
		x.Invoke(161, 19, o, "emit", "process.emit", x.Str("exit"), x.Number(kGenericUserError))
	}
	if x.Err != nil {
		if _, ok := goutil.Thrown(x.Err); ok {
			x.Err = nil
		}
	}
}
