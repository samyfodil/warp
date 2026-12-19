package vm

import (
	"strconv"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/vm/module, node 23.11.1's lib/internal/vm/module.js in Go: vm.Module and its
// SourceTextModule and SyntheticModule, over internalBinding('module_wrap')'s ModuleWrap, and
// importModuleDynamicallyWrap. An async method returns its promise and carries its state across an
// await in the arguments of a reaction (goutil.AwaitBound).

const moduleScript = "node:internal/vm/module"

func init() { builtin.RegisterInternal("internal/vm/module", loadModule) }

// A SourceTextModule's private fields: #error, set when linking failed, and #statusOverride.
var (
	errorField          = js.NewPrivate("#error")
	statusOverrideField = js.NewPrivate("#statusOverride")
)

type moduleLib struct {
	lib *vmLib
	r   *js.Runtime
	l   *goutil.Lib
	f   *goutil.Frames

	objectFreeze, promiseResolve, reflectApply, reflectGet, promiseAll js.Value // primordials
	assert, customInspect, emitExperimental, getConstructorOf          js.Value
	moduleWrap                                                         js.Value
	kInstantiated, kEvaluated, kErrored                                float64
	statusNames                                                        map[float64]string

	kWrap, kContext, kPerContextModuleID, kLink, kDependencySpecifiers js.Value
	globalModuleID                                                     int

	module, stmProto                                                 js.Value
	link, evaluate, createCachedData, setExport, wrapFn              js.Value
	linkOK, resolve, reject, kLinkOK, kLinkFail, linkedOK, wrapperOK js.Value // await continuations: (promise, state..., value)
	linked                                                           js.Value // [kLink]'s (module) => { ... }
	wrapperT                                                         *js.FunctionTemplate
}

func loadModule(r *js.Runtime, module js.Value) error {
	lib := libOf(r)
	m := &moduleLib{lib: lib, r: r, l: lib.l, f: goutil.NewFrames(r, moduleScript)}
	var statuses [6]js.Value
	if err := builtin.Take(r, m.l,
		builtin.Prim(&m.objectFreeze, "ObjectFreeze"), builtin.Prim(&m.promiseResolve, "PromiseResolve"),
		builtin.Prim(&m.reflectApply, "ReflectApply"), builtin.Prim(&m.reflectGet, "ReflectGet"),
		builtin.Prim(&m.promiseAll, "SafePromiseAllReturnArrayLike"),
		builtin.Imp("internal/assert", &m.assert),
		builtin.Imp("internal/util/types", nil),
		builtin.Imp("internal/util", &m.customInspect, "customInspectSymbol"),
		builtin.Imp("internal/util", &m.emitExperimental, "emitExperimentalWarning"),
		builtin.Imp("internal/util", &m.getConstructorOf, "getConstructorOf"),
		builtin.Imp("internal/errors", nil), builtin.Imp("internal/validators", nil),
		builtin.Bind("module_wrap", &m.moduleWrap, "ModuleWrap"),
		builtin.Bind("module_wrap", &statuses[0], "kUninstantiated"),
		builtin.Bind("module_wrap", &statuses[1], "kInstantiating"),
		builtin.Bind("module_wrap", &statuses[2], "kInstantiated"),
		builtin.Bind("module_wrap", &statuses[3], "kEvaluating"),
		builtin.Bind("module_wrap", &statuses[4], "kEvaluated"),
		builtin.Bind("module_wrap", &statuses[5], "kErrored"),
		builtin.Imp("internal/vm", nil),
	); err != nil {
		return err
	}
	m.statusNames = map[float64]string{}
	var nums [6]float64
	for i, name := range []string{"unlinked", "linking", "linked", "evaluating", "evaluated", "errored"} {
		n, err := statuses[i].ToNumber()
		if err != nil {
			return err
		}
		nums[i] = n
		m.statusNames[n] = name
	}
	m.kInstantiated, m.kEvaluated, m.kErrored = nums[2], nums[4], nums[5]
	for _, s := range []struct {
		dst  *js.Value
		name string
	}{{&m.kWrap, "kWrap"}, {&m.kContext, "kContext"}, {&m.kPerContextModuleID, "kPerContextModuleId"},
		{&m.kLink, "kLink"}, {&m.kDependencySpecifiers, "kDependencySpecifiers"}} {
		sym, err := r.NewSymbol(s.name)
		if err != nil {
			return err
		}
		*s.dst = sym.Keep()
	}
	for _, h := range []struct {
		dst    *js.Value
		length int
		fn     js.Func
	}{
		{&m.linkOK, 3, m.linkResumeJS}, {&m.resolve, 2, m.resolveJS}, {&m.reject, 2, m.rejectJS},
		{&m.kLinkOK, 4, m.kLinkResumeJS}, {&m.kLinkFail, 4, m.kLinkFailJS}, {&m.linked, 4, m.linkedJS},
		{&m.linkedOK, 3, m.linkedResumeJS}, {&m.wrapperOK, 2, m.wrapperResumeJS},
	} {
		fn, err := r.NewScopedMethod("", h.length, h.fn)
		if err != nil {
			return err
		}
		*h.dst = fn.Keep()
	}
	stm, err := m.defineClasses()
	if err != nil {
		return err
	}
	sm, err := m.defineSyntheticModule()
	if err != nil {
		return err
	}
	if err := m.l.Functions(goutil.Declare(&m.wrapFn, "importModuleDynamicallyWrap", 1, m.wrapJS)); err != nil {
		return err
	}
	exports, err := m.l.Scope("Module", m.module, "SourceTextModule", stm, "SyntheticModule", sm,
		"importModuleDynamicallyWrap", m.wrapFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// defineClasses makes Module and SourceTextModule, which it returns.
func (m *moduleLib) defineClasses() (js.Value, error) {
	r := m.r
	module, err := goutil.ClassWithNewTarget(r, "Module", 1, r.NewScopedFunction, m.constructModule)
	if err != nil {
		return js.Value{}, err
	}
	m.module = module.Keep()
	proto, err := m.l.Get(module, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := goutil.DefineMethods(r, proto,
		goutil.NewMethod("identifier", "get identifier", 0, m.identifierJS),
		goutil.NewMethod("context", "get context", 0, m.contextJS),
		goutil.NewMethod("namespace", "get namespace", 0, m.namespaceJS),
		goutil.NewMethod("status", "get status", 0, m.statusJS),
		goutil.NewMethod("error", "get error", 0, m.errorJS),
		goutil.NewMethod("link", "link", 1, m.linkJS).Into(&m.link).Async(),
		goutil.NewMethod("evaluate", "evaluate", 0, m.evaluateJS).Into(&m.evaluate).Async(),
		goutil.NewMethod(m.customInspect, "[nodejs.util.inspect.custom]", 2, m.inspectJS),
	); err != nil {
		return js.Value{}, err
	}
	stm, err := goutil.Subclass(r, "SourceTextModule", 1, module, r.NewScopedFunction, m.constructSourceText)
	if err != nil {
		return js.Value{}, err
	}
	if proto, err = m.l.Get(stm, "prototype"); err != nil {
		return js.Value{}, err
	}
	m.stmProto = proto.Keep()
	return stm, goutil.DefineMethods(r, proto,
		goutil.NewMethod(m.kLink, "[kLink]", 1, m.kLinkJS).Async(),
		goutil.NewMethod("dependencySpecifiers", "get dependencySpecifiers", 0, m.dependencySpecifiersJS),
		goutil.NewMethod("status", "get status", 0, m.stmStatusJS),
		goutil.NewMethod("error", "get error", 0, m.stmErrorJS),
		goutil.NewMethod("createCachedData", "createCachedData", 0, m.createCachedDataJS).Into(&m.createCachedData),
	)
}

// defineSyntheticModule makes SyntheticModule.
func (m *moduleLib) defineSyntheticModule() (js.Value, error) {
	r := m.r
	sm, err := goutil.Subclass(r, "SyntheticModule", 2, m.module, r.NewScopedFunction, m.constructSynthetic)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := m.l.Get(sm, "prototype")
	if err != nil {
		return js.Value{}, err
	}
	return sm, goutil.DefineMethods(r, proto,
		goutil.NewMethod("setExport", "setExport", 2, m.setExportJS).Into(&m.setExport),
		goutil.NewMethod(m.kLink, "[kLink]", 0, func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }),
	)
}

// isModule is isModule(object): an object with its own kWrap.
func (m *moduleLib) isModule(x *goutil.Run, line, col int, object js.Value) bool {
	if goutil.NotObject(object) {
		return false
	}
	own := false
	x.Do(line, col, func() (js.Value, error) {
		_, ok, err := object.OwnPropertyDescriptor(m.kWrap)
		own = ok
		return js.Value{}, err
	})
	return own
}

// throw is the error of internal/errors' code made with args, thrown at line:col.
func (m *moduleLib) throw(x *goutil.Run, line, col int, code string, args ...any) {
	x.Do(line, col, func() (js.Value, error) { return js.Value{}, nerrors.ThrowNew(m.r, "", code, args...) })
}

// wrapStatus is this[kWrap].getStatus(), its this[kWrap] read at line:getCol and called at callCol.
func (m *moduleLib) wrapStatus(x *goutil.Run, line, getCol, callCol int, this js.Value) float64 {
	wrap := x.GetK(line, getCol, this, m.kWrap)
	st := x.Invoke(line, callCol, wrap, "getStatus", "this[kWrap].getStatus")
	if x.Err != nil {
		return 0
	}
	n, err := st.ToNumber()
	x.Fail(err)
	return n
}

// wrapCall is this[kWrap].method(...args), its this[kWrap] read at line:getCol and called at callCol.
func (m *moduleLib) wrapCall(x *goutil.Run, line, getCol, callCol int, this js.Value, method string, args ...js.Value) js.Value {
	wrap := x.GetK(line, getCol, this, m.kWrap)
	return x.Invoke(line, callCol, wrap, method, "this[kWrap]."+method, args...)
}

// is reports whether v is the string s.
func is(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// constructModule is Module's constructor(options).
func (m *moduleLib) constructModule(c js.FunctionCall) (js.Value, error) {
	r, lib := m.r, m.lib
	this, options := c.This, c.Argument(0)
	x := &goutil.Run{L: m.l, F: m.f, Name: "Module", Ctor: true}
	err := m.f.Construct("Module", 94, 5, this, func() error {
		x.Call(94, 5, m.emitExperimental, js.Value{}, "emitExperimentalWarning", x.Str("VM Modules"))
		if x.Err == nil && c.NewTarget.StrictEquals(m.module) {
			x.Do(98, 13, func() (js.Value, error) { return js.Value{}, r.ThrowTypeError("Module is not a constructor") })
		}
		context := x.Do(102, 7, func() (js.Value, error) { return goutil.Destructure(r, options, "context", "options") })
		sourceText := x.Get(103, 7, options, "sourceText")
		exportNames := x.Get(104, 7, options, "syntheticExportNames")
		steps := x.Get(105, 7, options, "syntheticEvaluationSteps")
		if x.Err != nil {
			return x.Err
		}
		if !context.IsUndefined() {
			lib.validate(x, 109, 7, util.ValidateObject, context, x.Str("context"))
			if x.Err != nil {
				return x.Err
			}
			if ok, err := lib.contextified(context); err != nil || !ok {
				x.Fail(err)
				m.throw(x, 111, 15, "ERR_INVALID_ARG_TYPE", "options.context", "vm.Context", context)
			}
		}
		identifier := m.identifier(x, options, context)
		if x.Err != nil {
			return x.Err
		}
		if !sourceText.IsUndefined() {
			lineOffset := x.Get(139, 44, options, "lineOffset")
			columnOffset := x.Get(139, 64, options, "columnOffset")
			cachedData := x.Get(140, 44, options, "cachedData")
			x.SetK(138, 19, this, m.kWrap, x.Construct(138, 21, m.moduleWrap, identifier, context, sourceText,
				lineOffset, columnOffset, cachedData))
			initializeImportMeta := x.Get(143, 39, options, "initializeImportMeta")
			imd := x.Get(144, 42, options, "importModuleDynamically")
			if imd.ToBoolean() {
				imd = x.Get(145, 47, options, "importModuleDynamically")
				imd = x.Do(145, 11, func() (js.Value, error) { return m.wrapImport(js.Value{}, imd) })
			} else {
				imd = js.Value{}
			}
			registry := x.Do(141, 18, func() (js.Value, error) {
				null, err := r.ToValue(nil)
				if err != nil {
					return js.Value{}, err
				}
				k1, _ := m.l.Prop("initializeImportMeta")
				k2, _ := m.l.Prop("importModuleDynamically")
				return r.NewObjectWith(null, []js.PropKey{k1, k2}, []js.Value{initializeImportMeta, imd})
			})
			x.Set(150, 33, registry, "callbackReferrer", this)
			utils := x.Do(151, 34, func() (js.Value, error) { return builtin.Require(r, "internal/modules/esm/utils") })
			registerModule := x.Get(151, 15, utils, "registerModule")
			x.Call(152, 7, registerModule, js.Value{}, "registerModule", x.GetK(152, 26, this, m.kWrap), registry)
		} else {
			x.Call(154, 7, m.assert, js.Value{}, "assert", steps)
			x.SetK(155, 19, this, m.kWrap, x.Construct(155, 21, m.moduleWrap, identifier, context, exportNames, steps))
		}
		x.SetK(160, 20, this, m.kContext, context)
		return x.Err
	})
	return this, err
}

// identifier is the constructor's identifier: options.identifier, or the next of the realm's
// "vm:module(n)" for a module of the main context, or of context's.
func (m *moduleLib) identifier(x *goutil.Run, options, context js.Value) js.Value {
	identifier := x.Get(116, 11, options, "identifier")
	switch {
	case x.Err != nil:
	case !identifier.IsUndefined():
		m.lib.validate(x, 118, 7, util.ValidateString, identifier, x.Str("options.identifier"))
	case context.IsUndefined():
		identifier = x.Text("vm:module(" + strconv.Itoa(m.globalModuleID) + ")")
		m.globalModuleID++
	default:
		if x.GetK(121, 23, context, m.kPerContextModuleID).IsUndefined() {
			if x.Err == nil {
				identifier = x.Str("vm:module(0)")
				x.Do(127, 7, func() (js.Value, error) {
					return js.Value{}, context.DefineDataProperty(m.kPerContextModuleID, x.Number(1), true, false, true)
				})
			}
			break
		}
		id := x.ToStr(123, 44, x.GetK(122, 28, context, m.kPerContextModuleID))
		if x.Err == nil {
			identifier = x.Text("vm:module(" + id.String() + ")")
		}
		x.SetK(124, 36, context, m.kPerContextModuleID, x.Add(124, 36, x.GetK(124, 14, context, m.kPerContextModuleID), x.Number(1)))
	}
	return identifier
}

// constructSourceText is SourceTextModule's constructor(sourceText, options = kEmptyObject).
func (m *moduleLib) constructSourceText(c js.FunctionCall) (js.Value, error) {
	lib := m.lib
	sourceText, options := c.Argument(0), c.Argument(1)
	x := &goutil.Run{L: m.l, F: m.f, Name: "SourceTextModule", Ctor: true}
	var this js.Value
	err := m.f.Construct("SourceTextModule", 262, 5, js.Value{}, func() error {
		lib.validate(x, 262, 5, util.ValidateString, sourceText, x.Str("sourceText"))
		var lineOffset, columnOffset, initializeImportMeta, imd, context, identifier, cachedData js.Value
		if !options.IsUndefined() {
			lib.validate(x, 263, 5, util.ValidateObject, options, x.Str("options"))
			lineOffset = x.Get(266, 7, options, "lineOffset")
			columnOffset = x.Get(267, 7, options, "columnOffset")
			initializeImportMeta = x.Get(268, 7, options, "initializeImportMeta")
			imd = x.Get(269, 7, options, "importModuleDynamically")
			context = x.Get(270, 7, options, "context")
			identifier = x.Get(271, 7, options, "identifier")
			cachedData = x.Get(272, 7, options, "cachedData")
		}
		lineOffset, columnOffset = orDefault(lineOffset, x.Number(0)), orDefault(columnOffset, x.Number(0))
		lib.validate(x, 275, 5, util.ValidateInt32, lineOffset, x.Str("options.lineOffset"))
		lib.validate(x, 276, 5, util.ValidateInt32, columnOffset, x.Str("options.columnOffset"))
		if !initializeImportMeta.IsUndefined() {
			lib.validate(x, 279, 7, util.ValidateFunction, initializeImportMeta, x.Str("options.initializeImportMeta"))
		}
		if !imd.IsUndefined() {
			lib.validate(x, 283, 7, util.ValidateFunction, imd, x.Str("options.importModuleDynamically"))
		}
		if !cachedData.IsUndefined() {
			lib.validate(x, 287, 7, util.ValidateBuffer, cachedData, x.Str("options.cachedData"))
		}
		if x.Err != nil {
			return x.Err
		}
		superOptions := x.Object("sourceText", sourceText, "context", context, "identifier", identifier,
			"lineOffset", lineOffset, "columnOffset", columnOffset, "cachedData", cachedData,
			"initializeImportMeta", initializeImportMeta, "importModuleDynamically", imd)
		this = x.Do(290, 5, func() (js.Value, error) { return m.r.Construct(m.module, c.NewTarget, superOptions) })
		x.SetK(301, 33, this, m.kDependencySpecifiers, js.Value{})
		return x.Err
	})
	return this, err
}

// constructSynthetic is SyntheticModule's constructor(exportNames, evaluateCallback, options =
// kEmptyObject).
func (m *moduleLib) constructSynthetic(c js.FunctionCall) (js.Value, error) {
	lib := m.lib
	exportNames, steps, options := c.Argument(0), c.Argument(1), c.Argument(2)
	x := &goutil.Run{L: m.l, F: m.f, Name: "SyntheticModule", Ctor: true}
	var this js.Value
	err := m.f.Construct("SyntheticModule", 392, 10, js.Value{}, func() error {
		if !exportNames.IsArray() || m.anyNotString(x, exportNames) {
			m.throw(x, 394, 13, "ERR_INVALID_ARG_TYPE", "exportNames", "Array of unique strings", exportNames)
			return x.Err
		}
		m.checkDuplicates(x, exportNames)
		lib.validate(x, 406, 5, util.ValidateFunction, steps, x.Str("evaluateCallback"))
		var context, identifier js.Value
		if !options.IsUndefined() {
			lib.validate(x, 408, 5, util.ValidateObject, options, x.Str("options"))
			context = x.Get(410, 13, options, "context")
			identifier = x.Get(410, 22, options, "identifier")
		}
		if x.Err != nil {
			return x.Err
		}
		superOptions := x.Object("syntheticExportNames", exportNames, "syntheticEvaluationSteps", steps,
			"context", context, "identifier", identifier)
		this = x.Do(412, 5, func() (js.Value, error) { return m.r.Construct(m.module, c.NewTarget, superOptions) })
		return x.Err
	})
	return this, err
}

// length is the length of array-like v, read at line:col.
func length(x *goutil.Run, line, col int, v js.Value) int64 {
	var n int64
	x.Do(line, col, func() (js.Value, error) {
		var err error
		n, err = v.Length()
		return js.Value{}, err
	})
	return n
}

// element is v[i] when v has it (an array method's HasProperty then Get), read at line:col.
func (m *moduleLib) element(x *goutil.Run, line, col int, v js.Value, i int64) (js.Value, bool) {
	var e js.Value
	has := false
	x.Do(line, col, func() (js.Value, error) {
		var err error
		if has, err = v.Has(m.r.Number(float64(i))); err != nil || !has {
			return js.Value{}, err
		}
		e, err = v.GetIndex(i)
		return js.Value{}, err
	})
	return e, has && x.Err == nil
}

// anyNotString is ArrayPrototypeSome(exportNames, (e) => typeof e !== 'string').
func (m *moduleLib) anyNotString(x *goutil.Run, exportNames js.Value) bool {
	n := length(x, 393, 7, exportNames)
	for i := int64(0); x.Err == nil && i < n; i++ {
		if e, ok := m.element(x, 393, 7, exportNames, i); ok && !e.IsString() {
			return true
		}
	}
	return false
}

// checkDuplicates is the ArrayPrototypeForEach over exportNames that throws for the first name
// the rest of the list repeats.
func (m *moduleLib) checkDuplicates(x *goutil.Run, exportNames js.Value) {
	n := length(x, 398, 7, exportNames)
	for i := int64(0); x.Err == nil && i < n; i++ {
		name, ok := m.element(x, 398, 7, exportNames, i)
		if !ok {
			continue
		}
		x.At(398, 7)
		_, err := m.l.In(m.f, "", 399, 13, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			rest := length(y, 399, 13, exportNames)
			for k := i + 1; y.Err == nil && k < rest; k++ {
				if e, ok := m.element(y, 399, 13, exportNames, k); ok && e.StrictEquals(name) {
					s := y.ToStr(400, 44, name)
					if y.Err == nil {
						m.throw(y, 400, 17, "ERR_INVALID_ARG_VALUE", "exportNames."+s.String(), name, "is duplicated")
					}
				}
			}
			return js.Value{}
		})
		x.Fail(err)
	}
}

func (m *moduleLib) identifierJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get identifier", 164, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 164, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		return x.Get(165, 24, x.GetK(165, 16, this, m.kWrap), "url")
	})
}

func (m *moduleLib) contextJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get context", 169, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 169, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		return x.GetK(170, 16, this, m.kContext)
	})
}

func (m *moduleLib) namespaceJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get namespace", 174, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 174, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		if st := m.wrapStatus(x, 175, 13, 21, this); x.Err == nil && st < m.kInstantiated {
			m.throw(x, 176, 13, "ERR_VM_MODULE_STATUS", "must not be unlinked or linking")
		}
		return m.wrapCall(x, 178, 16, 24, this, "getNamespace")
	})
}

func (m *moduleLib) statusJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get status", 182, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 182, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		st := m.wrapStatus(x, 183, 22, 35, this)
		if name, ok := m.statusNames[st]; ok && x.Err == nil {
			return x.Str(name)
		}
		return js.Value{}
	})
}

func (m *moduleLib) errorJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get error", 187, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 187, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		if st := m.wrapStatus(x, 188, 13, 21, this); x.Err == nil && st != m.kErrored {
			m.throw(x, 189, 13, "ERR_VM_MODULE_STATUS", "must be errored")
		}
		return m.wrapCall(x, 191, 16, 24, this, "getError")
	})
}

// linkJS is Module's async link(linker).
func (m *moduleLib) linkJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, linker := c.This, c.Argument(0)
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var linking js.Value
	_, err = m.l.In(m.f, "link", 195, 5, this, m.link, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 195, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		m.lib.validate(x, 196, 5, util.ValidateFunction, linker, x.Str("linker"))
		if is(x.Get(197, 14, this, "status"), "linked") {
			m.throw(x, 198, 13, "ERR_VM_MODULE_ALREADY_LINKED")
		}
		if st := x.Get(200, 14, this, "status"); x.Err == nil && !is(st, "unlinked") {
			m.throw(x, 201, 13, "ERR_VM_MODULE_STATUS", "must be unlinked")
		}
		linking = x.CallK(203, 15, 22, this, m.kLink, "this[kLink]", linker)
		return js.Value{}
	})
	if err != nil {
		return p, goutil.Complete(r, p, js.Value{}, err)
	}
	return p, goutil.AwaitBound(r, linking, m.linkOK, m.reject, p, this)
}

// linkResumeJS is link after `await this[kLink](linker)`: (promise, this, value).
func (m *moduleLib) linkResumeJS(c js.FunctionCall) (js.Value, error) {
	p, this := c.Argument(0), c.Argument(1)
	_, err := m.l.In(m.f, "link", 204, 9, this, m.link, func(x *goutil.Run) js.Value {
		m.wrapCall(x, 204, 9, 17, this, "instantiate")
		return js.Value{}
	})
	return js.Value{}, goutil.Complete(m.r, p, js.Value{}, err)
}

// resolveJS ends an async function that returns nothing after its last await: (promise, value).
func (m *moduleLib) resolveJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.ResolvePromise(c.Argument(0), js.Value{})
}

// rejectJS is the continuation of an await whose rejection the async function lets through: its
// promise, the first argument, rejects with the reason, the last.
func (m *moduleLib) rejectJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.r.RejectPromise(c.Argument(0), c.Arguments[len(c.Arguments)-1])
}

// evaluateJS is Module's async evaluate(options = kEmptyObject).
func (m *moduleLib) evaluateJS(c js.FunctionCall) (js.Value, error) {
	r, lib := m.r, m.lib
	this, options := c.This, c.Argument(0)
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var evaluated js.Value
	_, err = m.l.In(m.f, "evaluate", 208, 5, this, m.evaluate, func(x *goutil.Run) js.Value {
		lib.validate(x, 208, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		var timeout, breakOnSigint js.Value
		if !options.IsUndefined() {
			lib.validate(x, 209, 5, util.ValidateObject, options, x.Str("options"))
			timeout = x.Get(211, 27, options, "timeout")
		}
		if timeout.IsUndefined() {
			timeout = x.Number(-1)
		} else {
			lib.validate(x, 215, 7, util.ValidateUint32, timeout, x.Str("options.timeout"), x.Bool(true))
		}
		if !options.IsUndefined() {
			breakOnSigint = x.Get(217, 13, options, "breakOnSigint")
		}
		breakOnSigint = orDefault(breakOnSigint, x.Bool(false))
		lib.validate(x, 218, 5, util.ValidateBoolean, breakOnSigint, x.Str("options.breakOnSigint"))
		if st := m.wrapStatus(x, 219, 24, 32, this); x.Err == nil && st != m.kInstantiated && st != m.kEvaluated && st != m.kErrored {
			m.throw(x, 223, 13, "ERR_VM_MODULE_STATUS", "must be one of linked, evaluated, or errored")
		}
		evaluated = m.wrapCall(x, 227, 15, 23, this, "evaluate", timeout, breakOnSigint)
		return js.Value{}
	})
	if err != nil {
		return p, goutil.Complete(r, p, js.Value{}, err)
	}
	return p, goutil.AwaitBound(r, evaluated, m.resolve, m.reject, p)
}

// inspectJS is Module's [customInspectSymbol](depth, options).
func (m *moduleLib) inspectJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, depth, options := c.This, c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "[nodejs.util.inspect.custom]", 231, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 231, 5, util.ValidateInternalField, this, m.kWrap, x.Str("Module"))
		if x.Err != nil {
			return js.Value{}
		}
		if depth.IsNumber() {
			if d, _ := depth.ToNumber(); d < 0 {
				return this
			}
		}
		constructor := x.Call(235, 25, m.getConstructorOf, js.Value{}, "getConstructorOf", this)
		if x.Err == nil && !constructor.ToBoolean() {
			constructor = m.module
		}
		o := x.Do(236, 15, func() (js.Value, error) {
			proto, err := m.l.Scope("constructor", constructor)
			if err != nil {
				return js.Value{}, err
			}
			return r.NewObjectWithPrototype(proto)
		})
		x.Set(237, 14, o, "status", x.Get(237, 21, this, "status"))
		x.Set(238, 18, o, "identifier", x.Get(238, 25, this, "identifier"))
		x.Set(239, 15, o, "context", x.Get(239, 22, this, "context"))
		proto := x.Do(241, 29, func() (js.Value, error) { return this.Prototype() })
		x.Do(241, 5, func() (js.Value, error) { return js.Value{}, o.SetPrototype(proto) })
		name := x.Get(244, 26, constructor, "name")
		x.Do(242, 5, func() (js.Value, error) {
			tag, err := r.Symbol("toStringTag")
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, o.DefineDataProperty(tag, name, false, false, true)
		})
		mod := x.Do(249, 25, func() (js.Value, error) { return builtin.Require(r, "internal/util/inspect") })
		inspect := x.Get(249, 13, mod, "inspect")
		opts := x.Do(250, 23, func() (js.Value, error) {
			opts, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := opts.CopyDataProperties(options); err != nil {
				return js.Value{}, err
			}
			return opts, opts.Set("customInspect", r.Bool(false))
		})
		return x.Call(250, 12, inspect, js.Value{}, "inspect", o, opts)
	})
}

// superGet is super[key] in a method of SourceTextModule.prototype, called on this.
func (m *moduleLib) superGet(x *goutil.Run, line, col int, key string, this js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		home, err := m.stmProto.Prototype()
		if err != nil {
			return js.Value{}, err
		}
		return m.r.Call(m.reflectGet, js.Value{}, home, m.l.Key(key), this)
	})
}

// kLinkJS is SourceTextModule's async [kLink](linker): each of the module's requests linked to the
// module linker answers, linked itself first when it is unlinked, then the module to them all.
func (m *moduleLib) kLinkJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, linker := c.This, c.Argument(0)
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var all, specifiers js.Value
	inTry := false
	_, err = m.l.In(m.f, "[kLink]", 305, 26, this, js.Value{}, func(x *goutil.Run) js.Value {
		x.Do(305, 26, func() (js.Value, error) { return js.Value{}, this.SetPrivate(statusOverrideField, x.Str("linking")) })
		requests := m.wrapCall(x, 307, 32, 40, this, "getModuleRequests")
		n := length(x, 310, 45, requests)
		specs, promises := make([]js.Value, 0, n), make([]js.Value, 0, n)
		for idx := int64(0); x.Err == nil && idx < n; idx++ {
			request := x.Do(314, 55, func() (js.Value, error) { return requests.GetIndex(idx) })
			specifier := x.Get(314, 15, request, "specifier")
			attributes := x.Get(314, 26, request, "attributes")
			extra := x.Object("attributes", attributes, "assert", attributes)
			result := x.Call(316, 28, linker, js.Value{}, "linker", specifier, this, extra)
			resolved := x.Prim(321, 9, m.promiseResolve, result)
			promise := x.Do(320, 29, func() (js.Value, error) { return r.ThenBound(resolved, m.linked, js.Value{}, this, specifier, linker) })
			specs, promises = append(specs, specifier), append(promises, promise)
		}
		specifiers = x.Array(specs...)
		list := x.Array(promises...)
		inTry = x.Err == nil
		all = x.Prim(341, 29, m.promiseAll, list)
		return js.Value{}
	})
	if err != nil {
		if inTry {
			return p, m.kLinkDone(this, p, err)
		}
		return p, goutil.Complete(r, p, js.Value{}, err)
	}
	return p, goutil.AwaitBound(r, all, m.kLinkOK, m.kLinkFail, p, this, specifiers)
}

// kLinkResumeJS is [kLink] after `await SafePromiseAllReturnArrayLike(modulePromises)`: (promise,
// this, specifiers, modules).
func (m *moduleLib) kLinkResumeJS(c js.FunctionCall) (js.Value, error) {
	p, this, specifiers, modules := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	_, err := m.l.In(m.f, "[kLink]", 342, 11, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.wrapCall(x, 342, 11, 19, this, "link", specifiers, modules)
		return js.Value{}
	})
	return js.Value{}, m.kLinkDone(this, p, err)
}

// kLinkFailJS is [kLink] when a linked module failed: (promise, this, specifiers, reason).
func (m *moduleLib) kLinkFailJS(c js.FunctionCall) (js.Value, error) {
	return js.Value{}, m.kLinkDone(c.Argument(1), c.Argument(0), m.r.Throw(c.Argument(3)))
}

// kLinkDone is the end of [kLink]'s try: the catch keeps what err throws as the module's #error,
// the finally clears #statusOverride, and the promise settles.
func (m *moduleLib) kLinkDone(this, p js.Value, err error) error {
	if e, ok := goutil.Thrown(err); ok {
		if serr := this.SetPrivate(errorField, e); serr != nil {
			return serr
		}
	}
	if serr := this.SetPrivate(statusOverrideField, js.Value{}); serr != nil {
		return serr
	}
	return goutil.Complete(m.r, p, js.Value{}, err)
}

// linkedJS is [kLink]'s async (module) => { ... } for a request: (this, specifier, linker,
// module), the module the linker answered checked, and linked when unlinked; it returns the
// module's ModuleWrap.
func (m *moduleLib) linkedJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	this, specifier, linker, module := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var linking, wrap js.Value
	pending := false
	_, err = m.l.In(m.f, "", 322, 16, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if !m.isModule(x, 322, 16, module) {
			m.throw(x, 323, 19, "ERR_VM_MODULE_NOT_MODULE")
			return js.Value{}
		}
		if context := x.Get(325, 22, module, "context"); !context.StrictEquals(x.Get(325, 39, this, "context")) {
			m.throw(x, 326, 19, "ERR_VM_MODULE_DIFFERENT_CONTEXT")
		}
		if is(x.Get(328, 22, module, "status"), "errored") {
			s := x.ToStr(329, 66, specifier)
			cause := x.Get(329, 93, module, "error")
			if x.Err == nil {
				m.throw(x, 329, 19, "ERR_VM_MODULE_LINK_FAILURE", "request for '"+s.String()+"' resolved to an errored module", cause)
			}
		}
		if is(x.Get(331, 22, module, "status"), "unlinked") {
			linking = x.CallK(332, 25, 32, module, m.kLink, "module[kLink]", linker)
			pending = x.Err == nil
			return js.Value{}
		}
		wrap = x.GetK(334, 24, module, m.kWrap)
		return js.Value{}
	})
	if err != nil || !pending {
		return p, goutil.Complete(r, p, wrap, err)
	}
	return p, goutil.AwaitBound(r, linking, m.linkedOK, m.reject, p, module)
}

// linkedResumeJS is the request's arrow after `await module[kLink](linker)`: (promise, module,
// value).
func (m *moduleLib) linkedResumeJS(c js.FunctionCall) (js.Value, error) {
	p, module := c.Argument(0), c.Argument(1)
	var wrap js.Value
	_, err := m.l.In(m.f, "", 334, 24, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		wrap = x.GetK(334, 24, module, m.kWrap)
		return js.Value{}
	})
	return js.Value{}, goutil.Complete(m.r, p, wrap, err)
}

func (m *moduleLib) dependencySpecifiersJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get dependencySpecifiers", 352, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 352, 5, util.ValidateInternalField, this, m.kDependencySpecifiers, x.Str("SourceTextModule"))
		if cur := x.GetK(355, 9, this, m.kDependencySpecifiers); x.Err == nil && cur.IsNullish() {
			requests := m.wrapCall(x, 356, 29, 37, this, "getModuleRequests")
			n := length(x, 356, 7, requests)
			specs := make([]js.Value, 0, n)
			for i := int64(0); x.Err == nil && i < n; i++ {
				request := x.Do(356, 7, func() (js.Value, error) { return requests.GetIndex(i) })
				specs = append(specs, x.Get(356, 79, request, "specifier"))
			}
			list := x.Array(specs...)
			x.Prim(355, 37, m.objectFreeze, list)
			x.SetK(355, 33, this, m.kDependencySpecifiers, list)
		}
		return x.GetK(357, 16, this, m.kDependencySpecifiers)
	})
}

func (m *moduleLib) stmStatusJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get status", 361, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 361, 5, util.ValidateInternalField, this, m.kDependencySpecifiers, x.Str("SourceTextModule"))
		switch {
		case x.Err != nil:
			return js.Value{}
		case this.HasPrivate(errorField):
			return x.Str("errored")
		}
		if override := x.Do(365, 14, func() (js.Value, error) { return this.GetPrivate(statusOverrideField) }); override.ToBoolean() {
			return override
		}
		return m.superGet(x, 368, 18, "status", this)
	})
}

func (m *moduleLib) stmErrorJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "get error", 372, 5, this, js.Value{}, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 372, 5, util.ValidateInternalField, this, m.kDependencySpecifiers, x.Str("SourceTextModule"))
		if x.Err == nil && this.HasPrivate(errorField) {
			return x.Do(373, 14, func() (js.Value, error) { return this.GetPrivate(errorField) })
		}
		return m.superGet(x, 376, 18, "error", this)
	})
}

func (m *moduleLib) createCachedDataJS(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.l.In(m.f, "createCachedData", 380, 13, this, m.createCachedData, func(x *goutil.Run) js.Value {
		status := x.Do(380, 13, func() (js.Value, error) { return goutil.Destructure(m.r, this, "status", "this") })
		if is(status, "evaluating") || is(status, "evaluated") || is(status, "errored") {
			m.throw(x, 384, 13, "ERR_VM_MODULE_CANNOT_CREATE_CACHED_DATA")
		}
		return m.wrapCall(x, 386, 16, 24, this, "createCachedData")
	})
}

func (m *moduleLib) setExportJS(c js.FunctionCall) (js.Value, error) {
	this, name, value := c.This, c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "setExport", 425, 5, this, m.setExport, func(x *goutil.Run) js.Value {
		m.lib.validate(x, 425, 5, util.ValidateInternalField, this, m.kWrap, x.Str("SyntheticModule"))
		m.lib.validate(x, 426, 5, util.ValidateString, name, x.Str("name"))
		if st := m.wrapStatus(x, 427, 13, 21, this); x.Err == nil && st < m.kInstantiated {
			m.throw(x, 428, 13, "ERR_VM_MODULE_STATUS", "must be linked")
		}
		m.wrapCall(x, 430, 9, 17, this, "setExport", name, value)
		return js.Value{}
	})
}

// wrapJS is importModuleDynamicallyWrap(importModuleDynamically).
func (m *moduleLib) wrapJS(c js.FunctionCall) (js.Value, error) {
	return m.wrapImport(c.This, c.Argument(0))
}

// wrapImport is importModuleDynamicallyWrap(imd) called with this: its async arrow
// importModuleDynamicallyWrapper, which answers import() with the namespace of the vm.Module imd
// returns.
func (m *moduleLib) wrapImport(this, imd js.Value) (js.Value, error) {
	scope, err := m.l.Scope("importModuleDynamically", imd, "this", this)
	if err != nil {
		return js.Value{}, err
	}
	return m.l.AsyncClosure(&m.wrapperT, "importModuleDynamicallyWrapper", 0, m.wrapperJS, scope)
}

// wrapperJS is importModuleDynamicallyWrapper(...args).
func (m *moduleLib) wrapperJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	var imported js.Value
	_, err = m.l.In(m.f, "importModuleDynamicallyWrapper", 436, 21, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		imd, this := m.l.Var(c.Data, "importModuleDynamically"), m.l.Var(c.Data, "this")
		imported = x.Prim(436, 21, m.reflectApply, imd, this, x.Array(c.Arguments...))
		return js.Value{}
	})
	if err != nil {
		return p, goutil.Complete(r, p, js.Value{}, err)
	}
	return p, goutil.AwaitBound(r, imported, m.wrapperOK, m.reject, p)
}

// wrapperResumeJS is importModuleDynamicallyWrapper after its await: (promise, m).
func (m *moduleLib) wrapperResumeJS(c js.FunctionCall) (js.Value, error) {
	r := m.r
	p, mod := c.Argument(0), c.Argument(1)
	var ns js.Value
	_, err := m.l.In(m.f, "importModuleDynamicallyWrapper", 437, 9, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		if r.IsModuleNamespace(mod) {
			ns = mod
			return js.Value{}
		}
		if !m.isModule(x, 440, 10, mod) {
			m.throw(x, 441, 13, "ERR_VM_MODULE_NOT_MODULE")
			return js.Value{}
		}
		if is(x.Get(443, 11, mod, "status"), "errored") {
			e := x.Get(444, 15, mod, "error")
			x.Do(444, 7, func() (js.Value, error) { return js.Value{}, r.Throw(e) })
			return js.Value{}
		}
		ns = x.Get(446, 14, mod, "namespace")
		return js.Value{}
	})
	return js.Value{}, goutil.Complete(r, p, ns, err)
}
