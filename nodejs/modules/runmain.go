package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const runMainScript = "node:internal/modules/run_main"

func init() {
	register("internal/modules/run_main", func(m *mod) (js.Value, error) {
		rm := &runMain{m: m, r: m.r, f: newFrames(m.r, runMainScript)}
		return rm.load()
	})
}

// runMain is internal/modules/run_main: how node runs the main entry point, through the CommonJS
// loader or the ES module loader, and runs an entry point through the latter.
type runMain struct {
	m *mod
	r *js.Runtime
	f *frames

	machines *agen.Machines
	kind     int // asyncRunEntryPointWithESMLoader's machines

	process, prim                     js.Value
	pathToFileURL, urlCtor, getCWDURL js.Value
	hasCaptureCallback                js.Value // internal/process/execution's hasUncaughtExceptionCaptureCallback
	triggerUncaught                   js.Value // the errors binding's triggerUncaughtException
	entryPromise                      js.Value // entry_point_promise_private_symbol
	executeFn, runEntryFn, asyncRunFn js.Value
	getNearestParentPackageJSONTypeFn js.Value
}

// asyncRunEntryPointWithESMLoader's variables, after the machine's own fields.
const (
	rmCallback = agen.MFields + iota
	rmLoader
	rmParentURL
	rmIndex // the --import being awaited
	rmEnd
	rmFields = rmEnd - agen.MFields
)

// Its awaits.
const (
	rmAwaitImport = iota
	rmAwaitCallback
)

func (rm *runMain) load() (js.Value, error) {
	r := rm.r
	var err error
	if rm.prim, err = builtin.Primordials(r); err != nil {
		return js.Value{}, err
	}
	if rm.process, err = r.Get("process"); err != nil {
		return js.Value{}, err
	}
	if rm.getNearestParentPackageJSONTypeFn, err = rm.m.modulesBinding.Get("getNearestParentPackageJSONType"); err != nil {
		return js.Value{}, err
	}
	if _, err := builtin.Require(r, "path"); err != nil {
		return js.Value{}, err
	}
	if rm.pathToFileURL, err = rm.m.url.Get("pathToFileURL"); err != nil {
		return js.Value{}, err
	}
	if rm.urlCtor, err = rm.m.url.Get("URL"); err != nil {
		return js.Value{}, err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return js.Value{}, err
	}
	if rm.getCWDURL, err = util.Get("getCWDURL"); err != nil {
		return js.Value{}, err
	}
	execution, err := builtin.Require(r, "internal/process/execution")
	if err != nil {
		return js.Value{}, err
	}
	if rm.hasCaptureCallback, err = execution.Get("hasUncaughtExceptionCaptureCallback"); err != nil {
		return js.Value{}, err
	}
	errorsBinding, err := builtin.Binding(r, "errors")
	if err != nil {
		return js.Value{}, err
	}
	if rm.triggerUncaught, err = errorsBinding.Get("triggerUncaughtException"); err != nil {
		return js.Value{}, err
	}
	if rm.entryPromise, err = builtin.PrivateSymbol(r, "entry_point_promise_private_symbol"); err != nil {
		return js.Value{}, err
	}
	if rm.machines, err = agen.Of(r); err != nil {
		return js.Value{}, err
	}
	rm.kind = rm.machines.Register(agen.Kind{Step: rm.step})
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&rm.executeFn, "executeUserEntryPoint", 0, rm.executeUserEntryPoint},
		{&rm.runEntryFn, "runEntryPointWithESMLoader", 1, rm.runEntryPointWithESMLoader},
	} {
		v, err := goutil.ScopedFunction(r, f.name, f.length, f.fn)
		if err != nil {
			return js.Value{}, err
		}
		*f.dst = v.Keep()
	}
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := exports.Set("executeUserEntryPoint", rm.executeFn); err != nil {
		return js.Value{}, err
	}
	return exports, exports.Set("runEntryPointWithESMLoader", rm.runEntryFn)
}

func (rm *runMain) str(s string) js.Value {
	v, _ := rm.r.ToValue(s)
	return v
}

// method is o[name](args...).
func (rm *runMain) method(o js.Value, name string, args ...js.Value) (js.Value, error) {
	fn, err := goutil.Get(rm.r, o, rm.str(name))
	if err != nil {
		return js.Value{}, err
	}
	return rm.r.Call(fn, o, args...)
}

// optionList is getOptionValue(name) of an option that is a list.
func optionList(name string) []string {
	vs, _ := builtin.OptionValue(name).([]any)
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// endsWith is StringPrototypeEndsWith(v, suffix).
func (rm *runMain) endsWith(v js.Value, suffix string) (bool, error) {
	if v.IsString() {
		return strings.HasSuffix(v.String(), suffix), nil
	}
	fn, err := rm.prim.Get("StringPrototypeEndsWith")
	if err != nil {
		return false, err
	}
	b, err := rm.r.Call(fn, js.Value{}, v, rm.str(suffix))
	return b.ToBoolean(), err
}

// resolveMainPath is node's resolveMainPath(main): the absolute path of the main entry point, its
// extension searched for as require's is, through Module._findPath (which a program may patch).
func (rm *runMain) resolveMainPath(main js.Value) (js.Value, error) {
	const fn = "resolveMainPath"
	var out js.Value
	err := rm.f.In(fn, 33, 22, func() error {
		r := rm.r
		loader, err := builtin.Require(r, "internal/modules/cjs/loader")
		if err != nil {
			return err
		}
		module, err := loader.Get("Module")
		if err != nil {
			return err
		}
		rm.f.At(fn, 34, 36)
		resolved, err := rm.m.path.ResolveValue(rm.m.path.Module(), main)
		if err != nil {
			return err
		}
		rm.f.At(fn, 34, 21)
		mainPath, err := rm.method(module, "_findPath", rm.str(resolved), rm.m.null, r.Bool(true))
		if err != nil || !mainPath.ToBoolean() {
			return err
		}
		if on, _ := builtin.OptionValue("--preserve-symlinks-main").(bool); on {
			out = mainPath
			return nil
		}
		rm.f.At(fn, 39, 28)
		helpers, err := builtin.Require(r, "internal/modules/helpers")
		if err != nil {
			return err
		}
		toRealPath, err := helpers.Get("toRealPath")
		if err != nil {
			return err
		}
		rm.f.At(fn, 40, 16)
		out, err = r.Call(toRealPath, js.Value{}, mainPath)
		return err
	})
	return out, err
}

// shouldUseESMLoader is node's shouldUseESMLoader(mainPath): whether the main entry point loads
// through the ES module loader, for --experimental-loader or --import, its extension, or its
// package.json's type.
func (rm *runMain) shouldUseESMLoader(mainPath js.Value) (bool, error) {
	const fn = "shouldUseESMLoader"
	var use bool
	err := rm.f.In(fn, 55, 23, func() error {
		if len(optionList("--experimental-loader")) > 0 || len(optionList("--import")) > 0 {
			use = true
			return nil
		}
		has := mainPath.ToBoolean()
		suffix := func(line, col int, s string) (bool, error) {
			rm.f.At(fn, line, col)
			return rm.endsWith(mainPath, s)
		}
		if has {
			mjs, err := suffix(64, 19, ".mjs")
			if err != nil || mjs {
				use = mjs
				return err
			}
		}
		if !has {
			return nil
		}
		if cjs, err := suffix(65, 20, ".cjs"); err != nil || cjs {
			return err
		}
		if on, _ := builtin.OptionValue("--experimental-strip-types").(bool); on {
			if cts, err := suffix(68, 22, ".cts"); err != nil || cts {
				return err
			}
			mts, err := suffix(70, 21, ".mts")
			if err != nil || mts {
				use = mts
				return err
			}
		}
		rm.f.At(fn, 73, 16)
		typ, err := rm.r.Call(rm.getNearestParentPackageJSONTypeFn, js.Value{}, mainPath)
		if err != nil {
			return err
		}
		use = isString(typ, "module")
		return nil
	})
	return use, err
}

// executeUserEntryPoint is node's executeUserEntryPoint(main = process.argv[1]), Module.runMain:
// the main entry point run through the CommonJS loader, or the ES module loader when it is one (or
// --entry-url names it).
func (rm *runMain) executeUserEntryPoint(c js.FunctionCall) (js.Value, error) {
	const fn = "executeUserEntryPoint"
	return js.Value{}, rm.f.Method(fn, 140, 7, c.This, rm.executeFn, func() error {
		r := rm.r
		main := c.Argument(0)
		if main.IsUndefined() {
			rm.f.At(fn, 137, 47)
			argv, err := rm.process.Get("argv")
			if err != nil {
				return err
			}
			rm.f.At(fn, 137, 51)
			if main, err = goutil.Get(r, argv, r.Number(1)); err != nil {
				return err
			}
		}
		entryURL, _ := builtin.OptionValue("--entry-url").(bool)
		useESM := entryURL
		var resolvedMain js.Value
		if !entryURL {
			rm.f.At(fn, 143, 20)
			var err error
			if resolvedMain, err = rm.resolveMainPath(main); err != nil {
				return err
			}
			rm.f.At(fn, 144, 20)
			if useESM, err = rm.shouldUseESMLoader(resolvedMain); err != nil {
				return err
			}
		}
		if !useESM {
			rm.f.At(fn, 149, 23)
			if _, err := builtin.Require(r, "internal/modules/cjs/loader"); err != nil {
				return err
			}
			rm.f.At(fn, 151, 5)
			_, err := rm.m.cjs.wrapModuleLoad(main, rm.m.null, r.Bool(true))
			return err
		}
		mainPath := resolvedMain
		if !mainPath.ToBoolean() {
			mainPath = main
		}
		var mainURL js.Value
		var err error
		if entryURL {
			rm.f.At(fn, 154, 71)
			cwd, err := r.Call(rm.getCWDURL, js.Value{})
			if err != nil {
				return err
			}
			rm.f.At(fn, 154, 53)
			if mainURL, err = r.New(rm.urlCtor, mainPath, cwd); err != nil {
				return err
			}
		} else {
			rm.f.At(fn, 154, 86)
			if mainURL, err = r.Call(rm.pathToFileURL, js.Value{}, mainPath); err != nil {
				return err
			}
		}
		mainURL = mainURL.Keep()
		callback, err := r.NewScopedMethod("", 1, func(c js.FunctionCall) (js.Value, error) {
			var out js.Value
			err := rm.f.In("", 159, 29, func() error {
				opts, err := r.NewObjectWithPrototype(rm.m.null)
				if err != nil {
					return err
				}
				out, err = rm.method(c.Argument(0), "import", mainURL, js.Value{}, opts, r.Bool(true))
				return err
			})
			return out, err
		})
		if err != nil {
			return err
		}
		rm.f.At(fn, 156, 5)
		_, err = rm.runEntry(callback)
		return err
	})
}

// runEntryPointWithESMLoader is node's runEntryPointWithESMLoader(callback): the ES module loader
// made, --import's modules imported, then callback(loader), the promise of all that kept in
// globalThis[entry_point_promise_private_symbol] for the check of an unsettled top-level await at
// exit.
func (rm *runMain) runEntryPointWithESMLoader(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := rm.f.Method("runEntryPointWithESMLoader", 120, 19, c.This, rm.runEntryFn, func() (err error) {
		out, err = rm.runEntryBody(c.Argument(0))
		return err
	})
	return out, err
}

// runEntry is runEntryPointWithESMLoader(callback), plainly called.
func (rm *runMain) runEntry(callback js.Value) (js.Value, error) {
	var out js.Value
	err := rm.f.In("runEntryPointWithESMLoader", 120, 19, func() (err error) {
		out, err = rm.runEntryBody(callback)
		return err
	})
	return out, err
}

func (rm *runMain) runEntryBody(callback js.Value) (js.Value, error) {
	promise, err := rm.asyncRun(callback)
	if err != nil {
		return js.Value{}, err
	}
	g, err := rm.r.GlobalObject()
	if err != nil {
		return js.Value{}, err
	}
	rm.f.At("runEntryPointWithESMLoader", 124, 50)
	return promise, g.SetKeyValue(rm.entryPromise, promise)
}

const asyncRunName = "asyncRunEntryPointWithESMLoader"

// asyncRun is node's async function asyncRunEntryPointWithESMLoader(callback): it gets the ES
// module loader, imports --import's modules (or forces the load hooks), then awaits
// callback(loader); what any of that throws is an uncaught exception, from a promise.
func (rm *runMain) asyncRun(callback js.Value) (js.Value, error) {
	m := rm.machines
	st, err := m.Async(rm.kind, rmFields)
	if err != nil {
		return js.Value{}, err
	}
	st = st.Keep()
	if err := st.SetInternalField(rmCallback, callback); err != nil {
		return js.Value{}, err
	}
	if err := rm.f.In(asyncRunName, 87, 26, func() error { return rm.start(st) }); err != nil {
		if err := m.EndErr(st, err); err != nil {
			return js.Value{}, err
		}
	}
	return agen.Field(st, agen.MPromise), nil
}

// start runs the function up to its first await.
func (rm *runMain) start(st js.Value) error {
	esmLoader, err := builtin.Require(rm.r, "internal/modules/esm/loader")
	if err != nil {
		return err
	}
	rm.f.At(asyncRunName, 87, 65)
	loader, err := rm.method(esmLoader, "getOrInitializeCascadedLoader")
	if err != nil {
		return err
	}
	if err := st.SetInternalField(rmLoader, loader); err != nil {
		return err
	}
	return rm.try(st, func() error {
		if len(optionList("--import")) == 0 {
			rm.f.At(asyncRunName, 96, 22)
			if _, err := rm.method(loader, "forceLoadHooks"); err != nil {
				return err
			}
			return rm.awaitCallback(st)
		}
		rm.f.At(asyncRunName, 91, 25)
		cwd, err := rm.r.Call(rm.getCWDURL, js.Value{})
		if err != nil {
			return err
		}
		rm.f.At(asyncRunName, 91, 37)
		parentURL, err := goutil.Get(rm.r, cwd, rm.str("href"))
		if err != nil {
			return err
		}
		if err := st.SetInternalField(rmParentURL, parentURL); err != nil {
			return err
		}
		return rm.awaitImport(st, 0)
	})
}

// try runs body, the function's try block: what it throws goes to the catch, and the function
// returns from there.
func (rm *runMain) try(st js.Value, body func() error) error {
	err := body()
	if err == nil {
		return nil
	}
	ex, ok := thrown(err)
	if !ok {
		return err
	}
	if err := rm.catch(ex); err != nil {
		return err
	}
	return rm.machines.End(st, agen.Normal(js.Value{}))
}

// catch is the function's catch (err): process._fatalException(err) when a capture callback is
// set, else triggerUncaughtException(err, true).
func (rm *runMain) catch(ex js.Value) error {
	r := rm.r
	rm.f.At(asyncRunName, 100, 9)
	has, err := r.Call(rm.hasCaptureCallback, js.Value{})
	if err != nil {
		return err
	}
	if has.ToBoolean() {
		rm.f.At(asyncRunName, 101, 15)
		_, err := rm.method(rm.process, "_fatalException", ex)
		return err
	}
	rm.f.At(asyncRunName, 104, 5)
	_, err = r.Call(rm.triggerUncaught, js.Value{}, ex, r.Bool(true))
	return err
}

// awaitImport awaits the import of the --import module i.
func (rm *runMain) awaitImport(st js.Value, i int) error {
	if err := st.SetInternalFieldNumber(rmIndex, float64(i)); err != nil {
		return err
	}
	rm.f.At(asyncRunName, 93, 30)
	p, err := rm.method(agen.Field(st, rmLoader), "import", rm.str(optionList("--import")[i]), agen.Field(st, rmParentURL), rm.m.emptyObject)
	if err != nil {
		return err
	}
	return rm.machines.AwaitAt(st, p, rmAwaitImport, rm.f.Site(asyncRunName, 93, 9), js.Value{})
}

// awaitCallback awaits callback(loader).
func (rm *runMain) awaitCallback(st js.Value) error {
	rm.f.At(asyncRunName, 98, 11)
	v, err := rm.r.Call(agen.Field(st, rmCallback), js.Value{}, agen.Field(st, rmLoader))
	if err != nil {
		return err
	}
	return rm.machines.AwaitAt(st, v, rmAwaitCallback, rm.f.Site(asyncRunName, 98, 5), js.Value{})
}

// step goes on after one of the function's awaits settles, in its frame at that await.
func (rm *runMain) step(st js.Value, phase int, ok bool, v js.Value) error {
	line, col := 98, 5
	if phase == rmAwaitImport {
		line, col = 93, 9
	}
	err := rm.f.In(asyncRunName, line, col, func() error {
		return rm.try(st, func() error {
			if !ok {
				return rm.r.Throw(v)
			}
			if phase == rmAwaitImport {
				if i := agen.IntField(st, rmIndex) + 1; i < len(optionList("--import")) {
					return rm.awaitImport(st, i)
				}
				return rm.awaitCallback(st)
			}
			return rm.machines.End(st, agen.Normal(js.Value{}))
		})
	})
	if err != nil {
		return rm.machines.EndErr(st, err)
	}
	return nil
}
