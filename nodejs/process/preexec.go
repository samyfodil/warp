package process

import (
	"fmt"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/process/pre_execution (lib/internal/process/pre_execution.js): what node runs before user
// code, for the main thread (prepareMainThreadExecution, which run_main_module calls), a worker
// (prepareWorkerThreadExecution) and a ShadowRealm; the module loaders' setup (setupUserModules)
// with --require and frozen intrinsics; and markBootstrapComplete. Each step runs in node's frame.
//
// warp builds the process object patched: patchProcessObject leaves the native patchProcessObject's
// properties, argv0 and argv[0] as the build made them (RunMain's argv[1] must survive), and does
// the rest. Left out with what warp lacks: setupSQLite (node:sqlite). warp's embedder options have
// no preload (hasEmbedderPreload is false), so setupUserModules has no runEmbedderPreload to run.

func init() { builtin.RegisterInternal("internal/process/pre_execution", loadPreExecution) }

// The module's exports, in their order.
const (
	peSetupUserModules = iota
	pePrepareMain
	pePrepareWorker
	pePrepareShadowRealm
	peMarkBootstrapComplete
	peLoadPreloadModules
	peInitializeFrozenIntrinsics
	numPreExecFns
)

type preExec struct {
	r *js.Runtime
	p *proc
	l *goutil.Lib
	f *goutil.Frames

	fns [numPreExecFns]js.Value

	// What the module takes as it loads.
	getOptionValue, getEmbedderOptions, refreshOptions, reconnectZeroFillToggle js.Value
	exposeLazyInterfaces, defineReplaceableLazyAttribute, setupCoverageHooks    js.Value
	emitExperimentalWarning, deprecate, assert                                  js.Value
	addSerializeCallback, isBuildingSnapshot, runDeserializeCallbacks           js.Value
	numberParseInt, arrayForEach, objectFreeze                                  js.Value

	// sequenceNumOfheapSnapshot, the heap snapshot files' sequence number.
	heapSnapshots int

	permissionT, bindingT, snapshotT, warningSerializeT, signalSerializeT *js.FunctionTemplate
}

func loadPreExecution(r *js.Runtime, module js.Value) error {
	p, err := procOf(r)
	if err != nil {
		return err
	}
	e := &preExec{r: r, p: p, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/process/pre_execution")}
	if err := builtin.Take(r, e.l,
		builtin.Prim(&e.numberParseInt, "NumberParseInt"), builtin.Prim(&e.arrayForEach, "ArrayPrototypeForEach"),
		builtin.Prim(&e.objectFreeze, "ObjectFreeze"),
		builtin.Imp("internal/options", &e.getOptionValue, "getOptionValue"),
		builtin.Imp("internal/options", &e.refreshOptions, "refreshOptions"),
		builtin.Imp("internal/options", &e.getEmbedderOptions, "getEmbedderOptions"),
		builtin.Imp("internal/buffer", &e.reconnectZeroFillToggle, "reconnectZeroFillToggle"),
		builtin.Imp("internal/util", &e.exposeLazyInterfaces, "exposeLazyInterfaces"),
		builtin.Imp("internal/util", &e.defineReplaceableLazyAttribute, "defineReplaceableLazyAttribute"),
		builtin.Imp("internal/util", &e.setupCoverageHooks, "setupCoverageHooks"),
		builtin.Imp("internal/util", &e.emitExperimentalWarning, "emitExperimentalWarning"),
		builtin.Imp("internal/util", &e.deprecate, "deprecate"),
		builtin.Imp("internal/assert", &e.assert),
		builtin.Imp("internal/v8/startup_snapshot", &e.addSerializeCallback, "namespace", "addSerializeCallback"),
		builtin.Imp("internal/v8/startup_snapshot", &e.isBuildingSnapshot, "namespace", "isBuildingSnapshot"),
		builtin.Imp("internal/v8/startup_snapshot", &e.runDeserializeCallbacks, "runDeserializeCallbacks"),
	); err != nil {
		return err
	}
	fn := func(i int) js.Value { return e.fns[i] }
	if err := e.l.Functions(
		goutil.Declare(&e.fns[peSetupUserModules], "setupUserModules", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.setupUserModules(c.This, fn(peSetupUserModules), c.Argument(0).ToBoolean())
		}),
		goutil.Declare(&e.fns[pePrepareMain], "prepareMainThreadExecution", 0, func(c js.FunctionCall) (js.Value, error) {
			initialize := c.Argument(1)
			return e.prepare(c.This, fn(pePrepareMain), "prepareMainThreadExecution", 47, 10, c.Argument(0).ToBoolean(),
				initialize.IsUndefined() || initialize.ToBoolean(), true)
		}),
		goutil.Declare(&e.fns[pePrepareWorker], "prepareWorkerThreadExecution", 0, func(c js.FunctionCall) (js.Value, error) {
			_, err := e.prepare(c.This, fn(pePrepareWorker), "prepareWorkerThreadExecution", 55, 3, false, false, false)
			return js.Value{}, err
		}),
		goutil.Declare(&e.fns[pePrepareShadowRealm], "prepareShadowRealmExecution", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.prepareShadowRealm(c.This, fn(pePrepareShadowRealm))
		}),
		goutil.Declare(&e.fns[peMarkBootstrapComplete], "markBootstrapComplete", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.in("markBootstrapComplete", 668, 34, c.This, fn(peMarkBootstrapComplete), func(x *goutil.Run) js.Value {
				perf := e.binding(x, 668, 3, "performance")
				x.Invoke(668, 34, perf, "markBootstrapComplete", "internalBinding(...).markBootstrapComplete")
				return js.Value{}
			})
		}),
		goutil.Declare(&e.fns[peLoadPreloadModules], "loadPreloadModules", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.in("loadPreloadModules", 656, 26, c.This, fn(peLoadPreloadModules), e.loadPreloadModules)
		}),
		goutil.Declare(&e.fns[peInitializeFrozenIntrinsics], "initializeFrozenIntrinsics", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.in("initializeFrozenIntrinsics", 644, 7, c.This, fn(peInitializeFrozenIntrinsics), e.initializeFrozenIntrinsics)
		}),
	); err != nil {
		return err
	}
	exports, err := e.l.Scope("setupUserModules", e.fns[peSetupUserModules],
		"prepareMainThreadExecution", e.fns[pePrepareMain], "prepareWorkerThreadExecution", e.fns[pePrepareWorker],
		"prepareShadowRealmExecution", e.fns[pePrepareShadowRealm], "markBootstrapComplete", e.fns[peMarkBootstrapComplete],
		"loadPreloadModules", e.fns[peLoadPreloadModules], "initializeFrozenIntrinsics", e.fns[peInitializeFrozenIntrinsics])
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// in runs body in the frame of the module's function name, called on this.
func (e *preExec) in(name string, line, col int, this, callee js.Value, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return e.l.In(e.f, name, line, col, this, callee, body)
}

// step is the call at line:col of the module's function name, whose body runs in its frame from
// bodyLine:bodyCol.
func (e *preExec) step(x *goutil.Run, line, col int, name string, bodyLine, bodyCol int, body func(y *goutil.Run)) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return e.in(name, bodyLine, bodyCol, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			body(y)
			return js.Value{}
		})
	})
}

// require is require(id) of node's lib at line:col.
func (e *preExec) require(x *goutil.Run, line, col int, id string) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return builtin.Require(e.r, id) })
}

// binding is internalBinding(name) at line:col.
func (e *preExec) binding(x *goutil.Run, line, col int, name string) js.Value {
	return x.Do(line, col, func() (js.Value, error) { return builtin.Binding(e.r, name) })
}

// env is process.env[key], the reads at line:col.
func (e *preExec) env(x *goutil.Run, line, col int, key string) js.Value {
	return x.Get(line, col+12, x.Get(line, col+8, e.p.o, "env"), key)
}

// deleteEnv is `delete process.env[key]` at line:col.
func (e *preExec) deleteEnv(x *goutil.Run, line, col int, key string) {
	env := x.Get(line, col+8, e.p.o, "env")
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, env.Delete(key) })
}

// throw is `throw new codes[code](...args)` at line:col.
func (e *preExec) throw(x *goutil.Run, line, col int, code string, args ...js.Value) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.Throw(nerrors.New(e.r, "", code, args...)) })
}

// option is getOptionValue(name) at line:col, as a JS value.
func (e *preExec) option(x *goutil.Run, line, col int, name string) js.Value {
	return x.Call(line, col, e.getOptionValue, js.Value{}, "getOptionValue", x.Str(name))
}

// prepare is prepareMainThreadExecution, prepareWorkerThreadExecution: prepareExecution({
// expandArgv1, initializeModules, isMainThread }) called at line:col of the export name.
func (e *preExec) prepare(this, callee js.Value, name string, line, col int, expandArgv1, initializeModules, isMainThread bool) (js.Value, error) {
	return e.in(name, line, col, this, callee, func(x *goutil.Run) js.Value {
		return x.Do(line, col, func() (js.Value, error) {
			return e.prepareExecution(expandArgv1, initializeModules, isMainThread)
		})
	})
}

// prepareExecution runs the steps before user code, and returns the main entry patchProcessObject
// resolves.
func (e *preExec) prepareExecution(expandArgv1, initializeModules, isMainThread bool) (js.Value, error) {
	return e.in("prepareExecution", 93, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		e.step(x, 93, 3, "refreshRuntimeOptions", 180, 3, func(y *goutil.Run) {
			y.Call(180, 3, e.refreshOptions, js.Value{}, "refreshOptions")
		})
		x.Call(94, 3, e.reconnectZeroFillToggle, js.Value{}, "reconnectZeroFillToggle")
		mainEntry := x.Do(97, 21, func() (js.Value, error) { return e.patchProcessObject(expandArgv1) })
		e.step(x, 98, 3, "setupTraceCategoryState", 422, 37, e.setupTraceCategoryState)
		e.step(x, 99, 3, "setupInspectorHooks", 433, 7, e.setupInspectorHooks)
		e.step(x, 100, 3, "setupNetworkInspection", 443, 7, e.setupNetworkInspection)
		e.step(x, 101, 3, "setupNavigator", 298, 7, e.setupNavigator)
		e.step(x, 102, 3, "setupWarningHandler", 264, 7, e.setupWarningHandler)
		e.step(x, 104, 3, "setupQuic", 325, 8, e.setupQuic)
		e.step(x, 105, 3, "setupWebStorage", 334, 7, e.setupWebStorage)
		e.step(x, 106, 3, "setupWebsocket", 282, 7, e.setupWebsocket)
		e.step(x, 107, 3, "setupEventsource", 290, 8, e.setupEventsource)
		e.step(x, 108, 3, "setupCodeCoverage", 352, 7, e.setupCodeCoverage)
		e.step(x, 109, 3, "setupDebugEnv", 382, 3, e.setupDebugEnv)
		e.step(x, 111, 3, "initializeReport", 370, 3, e.initializeReport)
		e.step(x, 114, 3, "initializePermission", 542, 22, e.initializePermission)
		e.step(x, 116, 3, "initializeSourceMapsHandlers", 631, 7, e.initializeSourceMapsHandlers)
		e.step(x, 117, 3, "initializeDeprecations", 456, 30, e.initializeDeprecations)
		e.step(x, 119, 3, "initializeConfigFileSupport", 318, 7, e.initializeConfigFileSupport)
		dns := e.require(x, 121, 3, "internal/dns/utils")
		x.Invoke(121, 33, dns, "initializeDns", "require(...).initializeDns")
		if isMainThread {
			isMain := x.Get(124, 37, e.binding(x, 124, 12, "worker"), "isMainThread")
			x.Call(124, 5, e.assert, js.Value{}, "assert", isMain)
			e.step(x, 128, 5, "setupStacktracePrinterOnSigint", 360, 8, e.setupStacktracePrinterOnSigint)
			e.step(x, 129, 5, "initializeReportSignalHandlers", 390, 7, e.initializeReportSignalHandlers)
			e.step(x, 130, 5, "initializeHeapSnapshotSignalHandlers", 397, 18, e.initializeHeapSnapshotSignalHandlers)
			e.step(x, 136, 5, "setupChildProcessIpcChannel", 516, 7, e.setupChildProcessIpcChannel)
			e.step(x, 140, 5, "initializeClusterIPC", 533, 7, e.initializeClusterIPC)
			x.Call(143, 5, e.runDeserializeCallbacks, js.Value{}, "runDeserializeCallbacks")
		} else {
			isMain := x.Get(145, 38, e.binding(x, 145, 13, "worker"), "isMainThread")
			x.Call(145, 5, e.assert, js.Value{}, "assert", x.Bool(!isMain.ToBoolean()))
			x.Call(147, 5, e.assert, js.Value{}, "assert", x.Bool(!initializeModules))
		}
		if initializeModules {
			x.Do(151, 5, func() (js.Value, error) { return e.setupUserModules(js.Value{}, js.Value{}, false) })
		}
		return mainEntry
	})
}

// setupUserModules sets up the CommonJS and ES module loaders, then the modules --require preloads
// (unless forceDefaultLoader) and frozen intrinsics.
func (e *preExec) setupUserModules(this, callee js.Value, forceDefaultLoader bool) (js.Value, error) {
	return e.in("setupUserModules", 158, 3, this, callee, func(x *goutil.Run) js.Value {
		e.step(x, 158, 3, "initializeCJSLoader", 607, 29, func(y *goutil.Run) {
			loader := e.require(y, 607, 29, "internal/modules/cjs/loader")
			y.Call(608, 3, y.Get(607, 11, loader, "initializeCJS"), js.Value{}, "initializeCJS")
		})
		e.step(x, 159, 3, "initializeESMLoader", 612, 29, func(y *goutil.Run) {
			utils := e.require(y, 612, 29, "internal/modules/esm/utils")
			y.Call(613, 3, y.Get(612, 11, utils, "initializeESM"), js.Value{}, "initializeESM", y.Bool(forceDefaultLoader))
			if e.option(y, 617, 7, "--experimental-vm-modules").ToBoolean() {
				mod := e.require(y, 620, 9, "internal/vm/module")
				classes := [3]js.Value{y.Get(619, 7, mod, "Module"), y.Get(619, 15, mod, "SourceTextModule"),
					y.Get(619, 33, mod, "SyntheticModule")}
				vm := e.require(y, 621, 16, "vm")
				y.Set(622, 15, vm, "Module", classes[0])
				y.Set(623, 25, vm, "SourceTextModule", classes[1])
				y.Set(624, 24, vm, "SyntheticModule", classes[2])
			}
		})
		helpers := e.require(x, 163, 7, "internal/modules/helpers")
		cjs := x.Get(161, 5, helpers, "hasStartedUserCJSExecution")
		esm := x.Get(162, 5, helpers, "hasStartedUserESMExecution")
		started := x.Call(164, 11, cjs, js.Value{}, "hasStartedUserCJSExecution")
		x.Call(164, 3, e.assert, js.Value{}, "assert", x.Bool(!started.ToBoolean()))
		started = x.Call(165, 11, esm, js.Value{}, "hasStartedUserESMExecution")
		x.Call(165, 3, e.assert, js.Value{}, "assert", x.Bool(!started.ToBoolean()))
		if !forceDefaultLoader {
			e.step(x, 173, 5, "loadPreloadModules", 656, 26, func(y *goutil.Run) { e.loadPreloadModules(y) })
		}
		e.step(x, 176, 3, "initializeFrozenIntrinsics", 644, 7, func(y *goutil.Run) { e.initializeFrozenIntrinsics(y) })
		return js.Value{}
	})
}

// loadPreloadModules preloads the modules --require names.
func (e *preExec) loadPreloadModules(x *goutil.Run) js.Value {
	modules := e.option(x, 656, 26, "--require")
	if !modules.ToBoolean() || !x.Gt(657, 26, x.Length(657, 41, modules), x.Number(0)) {
		return js.Value{}
	}
	loader := e.require(x, 662, 9, "internal/modules/cjs/loader")
	preload := x.Get(660, 9, x.Get(659, 7, loader, "Module"), "_preloadModules")
	x.Call(663, 5, preload, js.Value{}, "_preloadModules", modules)
	return js.Value{}
}

// initializeFrozenIntrinsics freezes the intrinsics under --frozen-intrinsics.
func (e *preExec) initializeFrozenIntrinsics(x *goutil.Run) js.Value {
	if !e.option(x, 644, 7, "--frozen-intrinsics").ToBoolean() {
		return js.Value{}
	}
	x.Call(645, 5, e.emitExperimentalWarning, js.Value{}, "emitExperimentalWarning", x.Str("Frozen intristics"))
	freeze := e.require(x, 646, 5, "internal/freeze_intrinsics")
	x.Call(646, 5, freeze, js.Value{}, "require(...)")
	return js.Value{}
}

// patchProcessObject is the part of node's that the process object's build leaves: process.exitCode
// and process._exiting reset, process.argv[1] expanded into the main entry's absolute path (with
// expandArgv1, an error of which it ignores), the global console bound to process's streams, and
// the read-only aliases of the options set. It returns the main entry, or undefined.
func (e *preExec) patchProcessObject(expandArgv1 bool) (js.Value, error) {
	o := e.p.o
	return e.in("patchProcessObject", 203, 3, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		x.Set(203, 21, o, "exitCode", js.Value{})
		x.Set(204, 20, o, "_exiting", x.Bool(false))
		x.SetK(205, 19, x.Get(205, 11, o, "argv"), x.Number(0), x.Get(205, 31, o, "execPath"))
		var mainEntry js.Value
		if expandArgv1 && x.Err == nil {
			arg := x.GetK(211, 36, x.Get(211, 31, o, "argv"), x.Number(1))
			if x.Err == nil && arg.ToBoolean() {
				arg = x.GetK(211, 52, x.Get(211, 47, o, "argv"), x.Number(1))
				var dash bool
				if arg.IsString() {
					dash = strings.HasPrefix(arg.String(), "-")
				} else {
					dash = x.GetK(211, 55, arg, x.Number(0)).StrictEquals(x.Str("-"))
				}
				if x.Err == nil && !dash {
					path := e.require(x, 213, 18, "path")
					arg = x.GetK(215, 45, x.Get(215, 40, o, "argv"), x.Number(1))
					entry := x.Invoke(215, 24, path, "resolve", "path.resolve", arg)
					if x.Err == nil {
						mainEntry = entry
						x.SetK(216, 23, x.Get(216, 15, o, "argv"), x.Number(1), entry)
					}
					if _, thrown := goutil.Thrown(x.Err); thrown {
						x.Err = nil
					}
				}
			}
		}
		globalConsole := e.require(x, 224, 25, "internal/console/global")
		constructor := e.require(x, 225, 39, "internal/console/constructor")
		init := x.Get(225, 11, constructor, "initializeGlobalConsole")
		x.Call(226, 3, init, js.Value{}, "initializeGlobalConsole", globalConsole)
		x.Do(230, 3, func() (js.Value, error) {
			b := &builder{r: e.r, o: o}
			e.p.optionAliases(b)
			return js.Value{}, b.err
		})
		return mainEntry
	})
}

func (e *preExec) setupTraceCategoryState(x *goutil.Run) {
	enabled := x.Get(422, 11, e.binding(x, 422, 37, "trace_events"), "isTraceCategoryEnabled")
	toggle := x.Get(423, 11, e.require(x, 423, 40, "internal/process/per_thread"), "toggleTraceCategoryState")
	on := x.Call(424, 28, enabled, js.Value{}, "isTraceCategoryEnabled", x.Str("node.async_hooks"))
	x.Call(424, 3, toggle, js.Value{}, "toggleTraceCategoryState", on)
}

// hasInspector is internalBinding('config').hasInspector, read at line:col.
func (e *preExec) hasInspector(x *goutil.Run, line, col int) bool {
	return x.Get(line, col+24, e.binding(x, line, col, "config"), "hasInspector").ToBoolean()
}

func (e *preExec) setupInspectorHooks(x *goutil.Run) {
	if !e.hasInspector(x, 433, 7) || x.Err != nil {
		return
	}
	hook := e.require(x, 437, 9, "internal/inspector_async_hook")
	enable, disable := x.Get(435, 7, hook, "enable"), x.Get(436, 7, hook, "disable")
	inspector := e.binding(x, 438, 5, "inspector")
	x.Invoke(438, 34, inspector, "registerAsyncHook", "internalBinding(...).registerAsyncHook", enable, disable)
}

func (e *preExec) setupNetworkInspection(x *goutil.Run) {
	if !e.hasInspector(x, 443, 7) || !e.option(x, 443, 49, "--experimental-network-inspection").ToBoolean() {
		return
	}
	tracking := e.require(x, 447, 9, "internal/inspector_network_tracking")
	enable, disable := x.Get(445, 7, tracking, "enable"), x.Get(446, 7, tracking, "disable")
	inspector := e.binding(x, 448, 5, "inspector")
	x.Invoke(448, 34, inspector, "setupNetworkTracking", "internalBinding(...).setupNetworkTracking", enable, disable)
}

// noBrowserGlobals is getEmbedderOptions().noBrowserGlobals, the call at line:col.
func (e *preExec) noBrowserGlobals(x *goutil.Run, line, col int) bool {
	opts := x.Call(line, col, e.getEmbedderOptions, js.Value{}, "getEmbedderOptions")
	return x.Get(line, col+21, opts, "noBrowserGlobals").ToBoolean()
}

// setupNavigator exposes Navigator and navigator
// (https://html.spec.whatwg.org/multipage/system-state.html#the-navigator-object).
func (e *preExec) setupNavigator(x *goutil.Run) {
	if e.noBrowserGlobals(x, 298, 7) || e.option(x, 299, 7, "--no-experimental-global-navigator").ToBoolean() || x.Err != nil {
		return
	}
	g := e.global(x)
	id := x.Str("internal/navigator")
	x.Call(304, 3, e.exposeLazyInterfaces, js.Value{}, "exposeLazyInterfaces", g, id, x.Array(x.Str("Navigator")))
	x.Call(305, 3, e.defineReplaceableLazyAttribute, js.Value{}, "defineReplaceableLazyAttribute", g, id,
		x.Array(x.Str("navigator")), x.Bool(false))
}

// global is globalThis.
func (e *preExec) global(x *goutil.Run) js.Value {
	g, err := e.r.GlobalObject()
	x.Fail(err)
	return g
}

// setupWarningHandler adds onWarning, the default 'warning' listener, unless --no-warnings or
// NODE_NO_WARNINGS=1 turn warnings off.
func (e *preExec) setupWarningHandler(x *goutil.Run) {
	warning := e.require(x, 264, 7, "internal/process/warning")
	onWarning := x.Get(262, 5, warning, "onWarning")
	resetForSerialization := x.Get(263, 5, warning, "resetForSerialization")
	if !e.option(x, 265, 7, "--warnings").ToBoolean() || x.Err != nil {
		return
	}
	if off := e.env(x, 266, 5, "NODE_NO_WARNINGS"); off.IsString() && off.String() == "1" || x.Err != nil {
		return
	}
	o := e.p.o
	x.Invoke(267, 13, o, "on", "process.on", x.Str("warning"), onWarning)
	if x.Call(271, 9, e.isBuildingSnapshot, js.Value{}, "isBuildingSnapshot").ToBoolean() {
		scope := x.Object("onWarning", onWarning, "resetForSerialization", resetForSerialization)
		cb := x.Closure(&e.warningSerializeT, "", 0, e.unsnapshotWarning, scope, false)
		x.Call(272, 7, e.addSerializeCallback, js.Value{}, "addSerializeCallback", cb)
	}
}

// unsnapshotWarning is setupWarningHandler's serialize callback: the listener removed and the
// warning module reset.
func (e *preExec) unsnapshotWarning(c js.FunctionCall) (js.Value, error) {
	return e.in("", 273, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(273, 17, e.p.o, "removeListener", "process.removeListener", x.Str("warning"), e.l.Var(c.Data, "onWarning"))
		x.Call(274, 9, e.l.Var(c.Data, "resetForSerialization"), js.Value{}, "resetForSerialization")
		return js.Value{}
	})
}

// allowRequireByUsers is require('internal/bootstrap/realm').BuiltinModule.allowRequireByUsers(id),
// the require at line:col and the call at callCol.
func (e *preExec) allowRequireByUsers(x *goutil.Run, line, col, callCol int, id string) {
	realm := e.require(x, line, col, "internal/bootstrap/realm")
	x.Invoke(line+1, callCol, x.Get(line, 11, realm, "BuiltinModule"), "allowRequireByUsers",
		"BuiltinModule.allowRequireByUsers", x.Str(id))
}

func (e *preExec) setupQuic(x *goutil.Run) {
	if e.option(x, 325, 8, "--experimental-quic").ToBoolean() {
		e.allowRequireByUsers(x, 329, 29, 17, "quic")
	}
}

// setupWebStorage exposes Storage, localStorage and sessionStorage under --experimental-webstorage
// (https://html.spec.whatwg.org/multipage/webstorage.html#webstorage).
func (e *preExec) setupWebStorage(x *goutil.Run) {
	if e.noBrowserGlobals(x, 334, 7) || !e.option(x, 335, 8, "--experimental-webstorage").ToBoolean() || x.Err != nil {
		return
	}
	g := e.global(x)
	id := x.Str("internal/webstorage")
	x.Call(340, 3, e.exposeLazyInterfaces, js.Value{}, "exposeLazyInterfaces", g, id, x.Array(x.Str("Storage")))
	x.Call(341, 3, e.defineReplaceableLazyAttribute, js.Value{}, "defineReplaceableLazyAttribute", g, id,
		x.Array(x.Str("localStorage"), x.Str("sessionStorage")))
}

// setupWebsocket removes WebSocket and CloseEvent under --no-experimental-websocket
// (https://websockets.spec.whatwg.org/).
func (e *preExec) setupWebsocket(x *goutil.Run) {
	if !e.option(x, 282, 7, "--no-experimental-websocket").ToBoolean() || x.Err != nil {
		return
	}
	g := e.global(x)
	x.Do(283, 5, func() (js.Value, error) { return js.Value{}, g.Delete("WebSocket") })
	x.Do(284, 5, func() (js.Value, error) { return js.Value{}, g.Delete("CloseEvent") })
}

// setupEventsource removes EventSource unless --experimental-eventsource
// (https://html.spec.whatwg.org/multipage/server-sent-events.html).
func (e *preExec) setupEventsource(x *goutil.Run) {
	if e.option(x, 290, 8, "--experimental-eventsource").ToBoolean() || x.Err != nil {
		return
	}
	g := e.global(x)
	x.Do(291, 5, func() (js.Value, error) { return js.Value{}, g.Delete("EventSource") })
}

// setupCodeCoverage resolves NODE_V8_COVERAGE into an absolute path in process.env, so child
// processes get it even after they change directory; the test runner's --experimental-test-coverage
// handles coverage itself.
func (e *preExec) setupCodeCoverage(x *goutil.Run) {
	dir := e.env(x, 352, 7, "NODE_V8_COVERAGE")
	if !dir.ToBoolean() || e.option(x, 353, 8, "--experimental-test-coverage").ToBoolean() || x.Err != nil {
		return
	}
	dir = e.env(x, 355, 26, "NODE_V8_COVERAGE")
	resolved := x.Call(355, 7, e.setupCoverageHooks, js.Value{}, "setupCoverageHooks", dir)
	x.Set(354, 29, x.Get(354, 13, e.p.o, "env"), "NODE_V8_COVERAGE", resolved)
}

func (e *preExec) setupDebugEnv(x *goutil.Run) {
	debuglog := e.require(x, 382, 3, "internal/util/debuglog")
	x.Invoke(382, 37, debuglog, "initializeDebugEnv", "require(...).initializeDebugEnv", e.env(x, 382, 56, "NODE_DEBUG"))
	if e.option(x, 383, 7, "--expose-internals").ToBoolean() {
		realm := e.require(x, 384, 5, "internal/bootstrap/realm")
		x.Invoke(384, 55, x.Get(384, 41, realm, "BuiltinModule"), "exposeInternals", "require(...).BuiltinModule.exposeInternals")
	}
}

// initializeReport defines process.report: a getter that loads internal/process/report.
func (e *preExec) initializeReport(x *goutil.Run) {
	get := x.Do(370, 3, func() (js.Value, error) {
		return e.r.NewScopedMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
			return e.in("get", 375, 26, c.This, js.Value{}, func(y *goutil.Run) js.Value {
				return y.Get(375, 13, e.require(y, 375, 26, "internal/process/report"), "report")
			})
		})
	})
	x.Do(370, 3, func() (js.Value, error) {
		return js.Value{}, e.p.o.DefineAccessorProperty("report", get, js.Value{}, true, true)
	})
}

// initializeReportSignalHandlers writes a report on --report-signal's signal with --report-on-signal.
func (e *preExec) initializeReportSignalHandlers(x *goutil.Run) {
	if !e.option(x, 390, 7, "--report-on-signal").ToBoolean() || x.Err != nil {
		return
	}
	add := x.Get(391, 11, e.require(x, 391, 34, "internal/process/report"), "addSignalHandler")
	x.Call(392, 5, add, js.Value{}, "addSignalHandler")
}

func (e *preExec) setupStacktracePrinterOnSigint(x *goutil.Run) {
	if !e.option(x, 360, 8, "--trace-sigint").ToBoolean() || x.Err != nil {
		return
	}
	watchdog := x.Get(363, 11, e.require(x, 363, 30, "internal/watchdog"), "SigintWatchdog")
	w := x.Construct(365, 20, watchdog)
	x.Invoke(366, 12, w, "start", "watchdog.start")
}

// initializeHeapSnapshotSignalHandlers writes a heap snapshot on --heapsnapshot-signal's signal,
// into --diagnostic-dir when given.
func (e *preExec) initializeHeapSnapshotSignalHandlers(x *goutil.Run) {
	signal := e.option(x, 397, 18, "--heapsnapshot-signal")
	diagnosticDir := e.option(x, 398, 25, "--diagnostic-dir")
	if !signal.ToBoolean() || x.Err != nil {
		return
	}
	validators := e.require(x, 403, 3, "internal/validators")
	x.Invoke(403, 34, validators, "validateSignalName", "require(...).validateSignalName", signal)
	writeHeapSnapshot := x.Get(404, 11, e.require(x, 404, 33, "v8"), "writeHeapSnapshot")
	scope := x.Object("diagnosticDir", diagnosticDir, "writeHeapSnapshot", writeHeapSnapshot)
	write := x.Closure(&e.snapshotT, "doWriteHeapSnapshot", 0, e.doWriteHeapSnapshot, scope, true)
	x.Invoke(410, 11, e.p.o, "on", "process.on", signal, write)
	if x.Call(414, 7, e.isBuildingSnapshot, js.Value{}, "isBuildingSnapshot").ToBoolean() {
		scope := x.Object("signal", signal, "doWriteHeapSnapshot", write)
		cb := x.Closure(&e.signalSerializeT, "", 0, e.unsnapshotSignal, scope, false)
		x.Call(415, 5, e.addSerializeCallback, js.Value{}, "addSerializeCallback", cb)
	}
}

// unsnapshotSignal is initializeHeapSnapshotSignalHandlers' serialize callback: the signal's listener
// removed.
func (e *preExec) unsnapshotSignal(c js.FunctionCall) (js.Value, error) {
	return e.in("", 416, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.Invoke(416, 15, e.p.o, "removeListener", "process.removeListener", e.l.Var(c.Data, "signal"),
			e.l.Var(c.Data, "doWriteHeapSnapshot"))
		return js.Value{}
	})
}

// doWriteHeapSnapshot writes a heap snapshot to getHeapSnapshotFilename(diagnosticDir).
func (e *preExec) doWriteHeapSnapshot(c js.FunctionCall) (js.Value, error) {
	return e.in("doWriteHeapSnapshot", 407, 34, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		name := x.Do(407, 34, func() (js.Value, error) { return e.heapSnapshotFilename(e.l.Var(c.Data, "diagnosticDir")) })
		x.Call(408, 5, e.l.Var(c.Data, "writeHeapSnapshot"), js.Value{}, "writeHeapSnapshot", name)
		return js.Value{}
	})
}

// heapSnapshotFilename is getHeapSnapshotFilename(diagnosticDir): a file in diagnosticDir named by
// the local time, the process and thread ids and a sequence number, or undefined without one.
func (e *preExec) heapSnapshotFilename(diagnosticDir js.Value) (js.Value, error) {
	if !diagnosticDir.ToBoolean() {
		return js.Value{}, nil
	}
	return e.in("getHeapSnapshotFilename", 678, 16, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		dir := x.ToStr(693, 13, diagnosticDir)
		pid := x.ToStr(689, 15, x.Get(689, 23, e.p.o, "pid"))
		threadID := x.ToStr(690, 20, x.Get(690, 46, e.binding(x, 690, 20, "worker"), "threadId"))
		if x.Err != nil {
			return js.Value{}
		}
		now := time.Now()
		e.heapSnapshots++
		return x.Str(fmt.Sprintf("%s/Heap.%d%02d%02d.%02d%02d%02d.%s.%s.%03d.heapsnapshot", dir.String(),
			now.Year(), int(now.Month()), now.Day(), now.Hour(), now.Minute(), now.Second(), pid.String(),
			threadID.String(), e.heapSnapshots))
	})
}

// initializeDeprecations deprecates APIs implemented in C++ where node's deprecation utilities are
// out of reach: the util binding's type checkers (DEP0103, a documentation-only deprecation unless
// --pending-deprecation) and, with --pending-deprecation, process.binding (DEP0111) and
// process._tickCallback (DEP0134).
func (e *preExec) initializeDeprecations(x *goutil.Run) {
	pending := e.option(x, 456, 30, "--pending-deprecation").ToBoolean()
	utilBinding := e.binding(x, 460, 23, "util")
	types := e.require(x, 461, 17, "internal/util/types")
	for _, name := range []string{"isArrayBuffer", "isArrayBufferView", "isAsyncFunction", "isDataView", "isDate",
		"isExternal", "isMap", "isMapIterator", "isNativeError", "isPromise", "isRegExp", "isSet", "isSetIterator",
		"isTypedArray", "isUint8Array", "isAnyArrayBuffer"} {
		if x.Err != nil {
			return
		}
		fn := x.Get(486, 7, types, name)
		if pending {
			fn = x.Call(481, 7, e.deprecate, js.Value{}, "deprecate", x.Get(481, 23, types, name),
				x.Str("Accessing native typechecking bindings of Node directly is deprecated. Please use `util.types."+name+"` instead."),
				x.Str("DEP0103"))
		}
		x.Set(480, 22, utilBinding, name, fn)
	}
	o := e.p.o
	noBrowserGlobals := x.Get(493, 11, e.binding(x, 493, 32, "config"), "noBrowserGlobals")
	if x.Err == nil && noBrowserGlobals.ToBoolean() {
		x.Do(495, 5, func() (js.Value, error) {
			return js.Value{}, o.DefineDataProperty("_noBrowserGlobals", noBrowserGlobals, false, true, true)
		})
	}
	if pending {
		x.Set(505, 21, o, "binding", x.Call(505, 23, e.deprecate, js.Value{}, "deprecate", x.Get(505, 41, o, "binding"),
			x.Str("process.binding() is deprecated. Please use public APIs instead."), x.Str("DEP0111")))
		x.Set(509, 27, o, "_tickCallback", x.Call(509, 29, e.deprecate, js.Value{}, "deprecate",
			x.Get(509, 47, o, "_tickCallback"), x.Str("process._tickCallback() is deprecated"), x.Str("DEP0134")))
	}
}

func (e *preExec) initializeConfigFileSupport(x *goutil.Run) {
	if e.option(x, 318, 7, "--experimental-default-config-file").ToBoolean() ||
		e.option(x, 319, 7, "--experimental-config-file").ToBoolean() {
		x.Call(320, 5, e.emitExperimentalWarning, js.Value{}, "emitExperimentalWarning", x.Str("--experimental-config-file"))
	}
}

func (e *preExec) initializeSourceMapsHandlers(x *goutil.Run) {
	set := x.Get(630, 5, e.require(x, 631, 7, "internal/source_map/source_map_cache"), "setSourceMapsSupport")
	enabled := e.option(x, 632, 19, "--enable-source-maps")
	if x.Err != nil {
		return
	}
	opts, err := e.l.Scope("nodeModules", enabled, "generatedCode", enabled)
	if err == nil {
		err = opts.SetPrototype(x.Null())
	}
	x.Fail(err)
	x.Call(633, 3, set, js.Value{}, "setSourceMapsSupport", enabled, opts)
}

// setupChildProcessIpcChannel opens the IPC channel of a process child_process spawned with
// NODE_CHANNEL_FD: process.send(), process.channel, process.connected and process.disconnect().
func (e *preExec) setupChildProcessIpcChannel(x *goutil.Run) {
	if !e.env(x, 516, 7, "NODE_CHANNEL_FD").ToBoolean() || x.Err != nil {
		return
	}
	fd := x.Call(517, 16, e.numberParseInt, js.Value{}, "NumberParseInt", e.env(x, 517, 31, "NODE_CHANNEL_FD"), x.Number(10))
	x.Call(518, 5, e.assert, js.Value{}, "assert", x.Bool(x.Ge(518, 15, fd, x.Number(0))))
	// Not inherited by this process's own children.
	e.deleteEnv(x, 521, 5, "NODE_CHANNEL_FD")
	mode := e.env(x, 524, 7, "NODE_CHANNEL_SERIALIZATION_MODE")
	if x.Err == nil && !mode.ToBoolean() {
		mode = x.Str("json")
	}
	e.deleteEnv(x, 525, 5, "NODE_CHANNEL_SERIALIZATION_MODE")
	childProcess := e.require(x, 527, 5, "child_process")
	x.Invoke(527, 30, childProcess, "_forkChild", "require(...)._forkChild", fd, mode)
	x.Call(528, 5, e.assert, js.Value{}, "assert", x.Get(528, 20, e.p.o, "send"))
}

// initializeClusterIPC starts a cluster worker's link to its primary, before any user code (the
// preloaded modules too).
func (e *preExec) initializeClusterIPC(x *goutil.Run) {
	main := x.GetK(533, 20, x.Get(533, 15, e.p.o, "argv"), x.Number(1))
	if !main.ToBoolean() || !e.env(x, 533, 26, "NODE_UNIQUE_ID").ToBoolean() || x.Err != nil {
		return
	}
	cluster := e.require(x, 534, 21, "cluster")
	x.Invoke(535, 13, cluster, "_setupWorker", "cluster._setupWorker")
	// Not inherited by this process's own children.
	e.deleteEnv(x, 537, 5, "NODE_UNIQUE_ID")
}

// The flags of the permission model: those that weaken it, and those that once took a
// comma-separated list.
var (
	permissionWarnFlags  = []string{"--allow-addons", "--allow-child-process", "--allow-wasi", "--allow-worker"}
	permissionCommaFlags = []string{"--allow-fs-read", "--allow-fs-write"}
)

// initializePermission turns on the permission model under --permission: process.binding denied,
// path frozen, process.permission. Without it, a permission flag given is an error.
func (e *preExec) initializePermission(x *goutil.Run) {
	o := e.p.o
	if !e.option(x, 542, 22, "--permission").ToBoolean() {
		flags := make([]js.Value, 0, len(permissionCommaFlags)+len(permissionWarnFlags))
		for _, f := range append(append([]string{}, permissionCommaFlags...), permissionWarnFlags...) {
			flags = append(flags, x.Str(f))
		}
		check := x.Closure(&e.permissionT, "", 1, e.permissionFlagUnset, js.Value{}, false)
		x.Call(597, 5, e.arrayForEach, js.Value{}, "ArrayPrototypeForEach", x.Array(flags...), check)
		return
	}
	binding := x.Closure(&e.bindingT, "binding", 1, e.deniedBinding, js.Value{}, true)
	x.Set(544, 21, o, "binding", binding)
	x.Call(548, 5, e.objectFreeze, js.Value{}, "ObjectFreeze", e.require(x, 548, 18, "path"))
	has := x.Get(549, 13, e.require(x, 549, 21, "internal/process/permission"), "has")
	for _, flag := range permissionWarnFlags {
		if x.Err != nil {
			return
		}
		if e.option(x, 557, 11, flag).ToBoolean() {
			x.Invoke(558, 17, o, "emitWarning", "process.emitWarning",
				x.Str("The flag "+flag+" must be used with extreme caution. It could invalidate the permission model."),
				x.Str("SecurityWarning"))
		}
	}
	for _, flag := range permissionCommaFlags {
		if x.Err != nil {
			return
		}
		value := e.option(x, 568, 21, flag)
		if !x.Length(569, 15, value).StrictEquals(x.Number(1)) {
			continue
		}
		first := x.ToStr(569, 43, x.GetK(569, 34, value, x.Number(0)))
		if x.Err == nil && strings.Contains(first.String(), ",") {
			x.Invoke(570, 17, o, "emitWarning", "process.emitWarning",
				x.Str("The "+flag+" CLI flag has changed. Passing a comma-separated list of paths is no longer valid. "+
					"Documentation can be found at https://nodejs.org/api/permissions.html#file-system-permissions"),
				x.Str("Warning"))
		}
	}
	if x.Err != nil {
		return
	}
	permission, err := e.l.Scope("has", has)
	if err == nil {
		err = o.DefineDataProperty("permission", permission, false, true, false)
	}
	x.Fail(err)
}

// permissionFlagUnset is initializePermission's (flag) => { ... }: a permission flag given without
// --permission is ERR_MISSING_OPTION.
func (e *preExec) permissionFlagUnset(c js.FunctionCall) (js.Value, error) {
	flag := c.Argument(0)
	return e.in("", 598, 21, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		value := x.Call(598, 21, e.getOptionValue, js.Value{}, "getOptionValue", flag)
		if x.Length(599, 17, value).ToBoolean() {
			e.throw(x, 600, 15, "ERR_MISSING_OPTION", x.Str("--permission"))
		}
		return js.Value{}
	})
}

// deniedBinding is the permission model's process.binding: function binding(_module) { throw }.
func (e *preExec) deniedBinding(c js.FunctionCall) (js.Value, error) {
	return e.in("binding", 545, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		e.throw(x, 545, 13, "ERR_ACCESS_DENIED", x.Str("process.binding"))
		return js.Value{}
	})
}

// prepareShadowRealm is prepareShadowRealmExecution: the process object patched, the debug
// environment set, the default module loaders (no custom loader, no preload), and the global's
// host-defined option sending importValue() to the default import (its referrer has no name).
func (e *preExec) prepareShadowRealm(this, callee js.Value) (js.Value, error) {
	return e.in("prepareShadowRealmExecution", 65, 3, this, callee, func(x *goutil.Run) js.Value {
		x.Do(65, 3, func() (js.Value, error) { return e.patchProcessObject(false) })
		e.step(x, 66, 3, "setupDebugEnv", 382, 3, e.setupDebugEnv)
		x.Do(69, 3, func() (js.Value, error) { return e.setupUserModules(js.Value{}, js.Value{}, true) })
		sym := x.Get(72, 7, x.Get(71, 5, e.binding(x, 74, 7, "util"), "privateSymbols"), "host_defined_option_symbol")
		def := x.Get(76, 5, e.binding(x, 77, 7, "symbols"), "vm_dynamic_import_default_internal")
		x.SetK(86, 43, e.global(x), sym, def)
		return js.Value{}
	})
}
