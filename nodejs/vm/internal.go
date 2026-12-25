// Package vm is node's vm module and internal/vm in Go, over the contextify binding.
package vm

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/vm, node 23.11.1's lib/internal/vm.js in Go: isContext, the host-defined option a
// script or context gets for its import(), the registration of a custom import(), and the
// functions that compile and run a script or compile a function through the contextify binding.

const internalVMScript = "node:internal/vm"

func init() { builtin.RegisterInternal("internal/vm", loadInternalVM) }

// vmLib is the package's modules in a Runtime, vm and internal/vm, with the frames of their files.
type vmLib struct {
	r       *js.Runtime
	l       *goutil.Lib
	fvm, fi *goutil.Frames

	// internal/vm's
	contextifyScript, runInContext, compileFunction      js.Value // the binding's
	importDefaultInternal, importMainDefault             js.Value // internalBinding('symbols')'s
	importNoCallback, importMissingFlag, contextSym      js.Value
	getOptionValue                                       js.Value
	getHostID, internalCompile, isContextI, makeScriptFn js.Value
	registerImport, runScriptFn                          js.Value

	vm *vmModule
}

type vmLibKey struct{}

func libOf(r *js.Runtime) *vmLib {
	if lib, ok := r.Data(vmLibKey{}).(*vmLib); ok {
		return lib
	}
	lib := &vmLib{r: r, l: goutil.NewLib(r), fvm: goutil.NewFrames(r, vmScript), fi: goutil.NewFrames(r, internalVMScript)}
	r.SetData(vmLibKey{}, lib)
	return lib
}

func loadInternalVM(r *js.Runtime, module js.Value) error {
	m := libOf(r)
	if err := builtin.Take(r, m.l,
		builtin.Prim(nil),
		builtin.Bind("contextify", &m.contextifyScript, "ContextifyScript"),
		builtin.Bind("contextify", &m.compileFunction, "compileFunction"),
		builtin.Bind("contextify", &m.runInContext, "ContextifyScript", "prototype", "runInContext"),
		builtin.Bind("symbols", &m.importDefaultInternal, "vm_dynamic_import_default_internal"),
		builtin.Bind("symbols", &m.importMainDefault, "vm_dynamic_import_main_context_default"),
		builtin.Bind("symbols", &m.importNoCallback, "vm_dynamic_import_no_callback"),
		builtin.Bind("symbols", &m.importMissingFlag, "vm_dynamic_import_missing_flag"),
		builtin.Imp("internal/validators", nil),
		builtin.Imp("internal/options", &m.getOptionValue, "getOptionValue"),
		builtin.Bind("util", &m.contextSym, "privateSymbols", "contextify_context_private_symbol"),
	); err != nil {
		return err
	}
	if err := m.l.Functions(
		goutil.Declare(&m.isContextI, "isContext", 1, m.isContextIJS),
		goutil.Declare(&m.getHostID, "getHostDefinedOptionId", 2, m.getHostIDJS),
		goutil.Declare(&m.registerImport, "registerImportModuleDynamically", 2, m.registerImportJS),
		goutil.Declare(&m.internalCompile, "internalCompileFunction", 11, m.internalCompileJS),
		goutil.Declare(&m.makeScriptFn, "makeContextifyScript", 9, m.makeScriptJS),
		goutil.Declare(&m.runScriptFn, "runScriptInThisContext", 3, m.runScriptJS),
	); err != nil {
		return err
	}
	exports, err := m.l.Scope("getHostDefinedOptionId", m.getHostID, "internalCompileFunction", m.internalCompile,
		"isContext", m.isContextI, "makeContextifyScript", m.makeScriptFn,
		"registerImportModuleDynamically", m.registerImport, "runScriptInThisContext", m.runScriptFn)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// contextified is internal/vm's isContext(object) for an object, which reads no property a
// script sees and throws nothing.
func (m *vmLib) contextified(object js.Value) (bool, error) {
	v, err := goutil.Get(m.r, object, m.contextSym)
	return err == nil && !v.IsUndefined(), err
}

func (m *vmLib) isContextIJS(c js.FunctionCall) (js.Value, error) {
	object := c.Argument(0)
	return m.l.In(m.fi, "isContext", 40, 16, c.This, m.isContextI, func(x *goutil.Run) js.Value {
		return x.Bool(!x.GetK(40, 16, object, m.contextSym).IsUndefined())
	})
}

// hostDefinedOptionID is getHostDefinedOptionId(importModuleDynamically, hint) called at line:col.
func (m *vmLib) hostDefinedOptionID(x *goutil.Run, line, col int, imd, hint js.Value) js.Value {
	switch {
	case x.Err != nil:
		return js.Value{}
	case imd.StrictEquals(m.importMainDefault) || imd.StrictEquals(m.importDefaultInternal):
		return imd
	case imd.IsUndefined():
		return m.importNoCallback
	}
	return x.Do(line, col, func() (js.Value, error) {
		return m.l.In(m.fi, "getHostDefinedOptionId", 60, 5, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return m.hostDefinedOptionIDBody(y, imd, hint)
		})
	})
}

func (m *vmLib) hostDefinedOptionIDBody(x *goutil.Run, imd, hint js.Value) js.Value {
	if imd.StrictEquals(m.importMainDefault) || imd.StrictEquals(m.importDefaultInternal) {
		return imd
	}
	if imd.IsUndefined() {
		return m.importNoCallback
	}
	x.Do(60, 5, func() (js.Value, error) {
		return util.Validate(m.r, util.ValidateFunction, imd, x.Str("options.importModuleDynamically"))
	})
	if !x.Call(75, 8, m.getOptionValue, js.Value{}, "getOptionValue", x.Str("--experimental-vm-modules")).ToBoolean() {
		return m.importMissingFlag
	}
	return x.Do(79, 10, func() (js.Value, error) {
		s, err := hint.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return m.r.NewSymbol(s)
	})
}

func (m *vmLib) getHostIDJS(c js.FunctionCall) (js.Value, error) {
	imd, hint := c.Argument(0), c.Argument(1)
	return m.l.In(m.fi, "getHostDefinedOptionId", 52, 3, c.This, m.getHostID, func(x *goutil.Run) js.Value {
		return m.hostDefinedOptionIDBody(x, imd, hint)
	})
}

// registerImportModuleDynamically is registerImportModuleDynamically(referrer,
// importModuleDynamically) called at line:col.
func (m *vmLib) registerImportModuleDynamically(x *goutil.Run, line, col int, referrer, imd js.Value) {
	if x.Err != nil || !m.customImport(imd) {
		return
	}
	x.Do(line, col, func() (js.Value, error) {
		return m.l.In(m.fi, "registerImportModuleDynamically", 96, 43, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			m.registerImportBody(y, referrer, imd)
			return js.Value{}
		})
	})
}

// customImport is whether importModuleDynamically is a script's own import(), which needs
// registering.
func (m *vmLib) customImport(imd js.Value) bool {
	return !imd.IsUndefined() && !imd.StrictEquals(m.importMainDefault) && !imd.StrictEquals(m.importDefaultInternal)
}

func (m *vmLib) registerImportBody(x *goutil.Run, referrer, imd js.Value) {
	if !m.customImport(imd) {
		return
	}
	module := x.Do(96, 43, func() (js.Value, error) { return builtin.Require(m.r, "internal/vm/module") })
	wrap := x.Get(96, 11, module, "importModuleDynamicallyWrap")
	utils := x.Do(97, 30, func() (js.Value, error) { return builtin.Require(m.r, "internal/modules/esm/utils") })
	registerModule := x.Get(97, 11, utils, "registerModule")
	wrapped := x.Call(101, 7, wrap, js.Value{}, "importModuleDynamicallyWrap", imd)
	if x.Err != nil {
		return
	}
	null := x.Null()
	opts := x.Do(98, 28, func() (js.Value, error) {
		k, _ := m.l.Prop("importModuleDynamically")
		return m.r.NewObjectWith(null, []js.PropKey{k}, []js.Value{wrapped})
	})
	x.Call(98, 3, registerModule, js.Value{}, "registerModule", referrer, opts)
}

func (m *vmLib) registerImportJS(c js.FunctionCall) (js.Value, error) {
	referrer, imd := c.Argument(0), c.Argument(1)
	if !m.customImport(imd) {
		return js.Value{}, nil
	}
	return m.l.In(m.fi, "registerImportModuleDynamically", 96, 43, c.This, m.registerImport, func(x *goutil.Run) js.Value {
		m.registerImportBody(x, referrer, imd)
		return js.Value{}
	})
}

// internalCompileFunctionBody is internalCompileFunction(code, filename, lineOffset, columnOffset,
// cachedData, produceCachedData, parsingContext, contextExtensions, params, hostDefinedOptionId,
// importModuleDynamically) in its frame x: the binding's result.
func (m *vmLib) internalCompileFunctionBody(x *goutil.Run, args []js.Value) js.Value {
	result := x.Call(128, 18, m.compileFunction, js.Value{}, "compileFunction", args[:10]...)
	if x.Err != nil {
		return js.Value{}
	}
	if args[5].ToBoolean() {
		f := x.Get(142, 12, result, "function")
		x.Set(142, 40, f, "cachedDataProduced", x.Get(142, 49, result, "cachedDataProduced"))
	}
	if x.Get(145, 14, result, "cachedData").ToBoolean() {
		f := x.Get(146, 12, result, "function")
		x.Set(146, 32, f, "cachedData", x.Get(146, 41, result, "cachedData"))
	}
	if x.Get(149, 21, result, "cachedDataRejected").IsBool() {
		f := x.Get(150, 12, result, "function")
		x.Set(150, 40, f, "cachedDataRejected", x.Get(150, 49, result, "cachedDataRejected"))
	}
	if m.customImport(args[10]) {
		m.registerImportModuleDynamically(x, 153, 3, x.Get(153, 42, result, "function"), args[10])
	}
	return result
}

// internalCompileFunction is internalCompileFunction(...args) called at line:col.
func (m *vmLib) internalCompileFunction(x *goutil.Run, line, col int, args []js.Value) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		return m.l.In(m.fi, "internalCompileFunction", 128, 18, js.Value{}, js.Value{}, func(y *goutil.Run) js.Value {
			return m.internalCompileFunctionBody(y, args)
		})
	})
}

func (m *vmLib) internalCompileJS(c js.FunctionCall) (js.Value, error) {
	var args [11]js.Value
	for i := range args {
		args[i] = c.Argument(i)
	}
	return m.l.In(m.fi, "internalCompileFunction", 128, 18, c.This, m.internalCompile, func(x *goutil.Run) js.Value {
		return m.internalCompileFunctionBody(x, args[:])
	})
}

// makeScriptJS is makeContextifyScript(code, filename, lineOffset, columnOffset, cachedData,
// produceCachedData, parsingContext, hostDefinedOptionId, importModuleDynamically).
func (m *vmLib) makeScriptJS(c js.FunctionCall) (js.Value, error) {
	var args [8]js.Value
	for i := range args {
		args[i] = c.Argument(i)
	}
	imd := c.Argument(8)
	return m.l.In(m.fi, "makeContextifyScript", 185, 14, c.This, m.makeScriptFn, func(x *goutil.Run) js.Value {
		script := x.Construct(185, 14, m.contextifyScript, args[:]...)
		m.registerImportModuleDynamically(x, 197, 3, script, imd)
		return script
	})
}

// runScriptJS is runScriptInThisContext(script, displayErrors, breakOnFirstLine).
func (m *vmLib) runScriptJS(c js.FunctionCall) (js.Value, error) {
	script, displayErrors, breakOnFirstLine := c.Argument(0), c.Argument(1), c.Argument(2)
	return m.l.In(m.fi, "runScriptInThisContext", 209, 10, c.This, m.runScriptFn, func(x *goutil.Run) js.Value {
		return x.Call(209, 10, m.runInContext, script, "runInContext", x.Null(), x.Number(-1), displayErrors, x.Bool(false),
			breakOnFirstLine)
	})
}
