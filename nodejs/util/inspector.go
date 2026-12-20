package util

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/util/inspector", loadInspector) }

const (
	kMinPort = 1024
	kMaxPort = 65535
)

// inspectorLib is node's internal/util/inspector. warp is a build without the inspector, so
// internalBinding('config').hasInspector is false and there is no internalBinding('inspector'), as in
// node built --without-inspector: sendInspectorCommand calls its onError, and wrapConsole throws.
type inspectorLib struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	// node's module scope: the requires and primordials it takes, its two regular expressions, the
	// execArgv answers it keeps, debugPortOffset and the inspector session.
	process, validatePort, permission                                  js.Value
	weakMap, some, exec, pushApply, bind, defineProperty, keys, hasOwn js.Value
	argRegex, msgRegex, isArg, isUsing                                 js.Value
	debugPortOffset                                                    float64
	session                                                            js.Value
}

func loadInspector(r *js.Runtime, module js.Value) error {
	m := &inspectorLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/util/inspector"), debugPortOffset: 1}
	var safeWeakMap js.Value
	if err := builtin.Take(r, m.l,
		builtin.Prim(&m.pushApply, "ArrayPrototypePushApply"), builtin.Prim(&m.some, "ArrayPrototypeSome"),
		builtin.Prim(&m.bind, "FunctionPrototypeBind"), builtin.Prim(&m.defineProperty, "ObjectDefineProperty"),
		builtin.Prim(&m.keys, "ObjectKeys"), builtin.Prim(&m.hasOwn, "ObjectPrototypeHasOwnProperty"),
		builtin.Prim(&m.exec, "RegExpPrototypeExec"), builtin.Prim(&safeWeakMap, "SafeWeakMap"),
		builtin.Imp("internal/validators", &m.validatePort, "validatePort"),
		builtin.Imp("internal/process/permission", &m.permission),
		builtin.Imp("process", &m.process),
	); err != nil {
		return err
	}
	var err error
	if m.argRegex, err = r.RegExpLiteral(`--inspect(?:-brk|-port)?|--debug-port`, ""); err != nil {
		return err
	}
	if m.msgRegex, err = r.RegExpLiteral(`Debugger listening on ws:\/\/\[?(.+?)\]?:(\d+)\/|For help, see: https:\/\/nodejs\.org\/en\/docs\/inspector|Debugger attached|Waiting for the debugger to disconnect\.\.\.`, ""); err != nil {
		return err
	}
	if m.weakMap, err = r.Construct(safeWeakMap, safeWeakMap); err != nil {
		return err
	}
	if m.isArg, err = r.NewMethod("", 1, m.isInspectArg); err != nil {
		return err
	}
	m.argRegex, m.msgRegex, m.weakMap, m.isArg = m.argRegex.Keep(), m.msgRegex.Keep(), m.weakMap.Keep(), m.isArg.Keep()
	var port, install, message, send, wrap js.Value
	if err := m.l.Functions(
		goutil.Declare(&port, "getInspectPort", 1, m.getInspectPort),
		goutil.Declare(&install, "installConsoleExtensions", 1, m.installConsoleExtensions),
		goutil.Declare(&message, "isInspectorMessage", 1, m.isInspectorMessage),
		goutil.Declare(&m.isUsing, "isUsingInspector", 0, m.isUsingInspector),
		goutil.Declare(&send, "sendInspectorCommand", 2, m.sendInspectorCommand),
		goutil.Declare(&wrap, "wrapConsole", 1, m.wrapConsole),
	); err != nil {
		return err
	}
	m.isUsing = m.isUsing.Keep()
	exports, err := m.l.Scope("getInspectPort", port, "installConsoleExtensions", install, "isInspectorMessage", message,
		"isUsingInspector", m.isUsing, "sendInspectorCommand", send, "wrapConsole", wrap)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// isInspectArg is (arg) => RegExpPrototypeExec(kInspectArgRegex, arg) !== null.
func (m *inspectorLib) isInspectArg(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := m.f.In("", 26, 65, func() error {
		v, err := m.r.Call(m.exec, js.Value{}, m.argRegex, c.Argument(0))
		out = m.r.Bool(!v.IsNull())
		return err
	})
	return out, err
}

// isUsingInspector(execArgv = process.execArgv): whether an argument of execArgv, or NODE_OPTIONS,
// names an inspector option, kept per execArgv.
func (m *inspectorLib) isUsingInspector(c js.FunctionCall) (js.Value, error) {
	execArgv := c.Argument(0)
	return m.l.In(m.f, "isUsingInspector", 23, 46, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if execArgv.IsUndefined() {
			execArgv = x.Get(23, 46, m.process, "execArgv")
		}
		if !x.Invoke(24, 26, m.weakMap, "has", "_isUsingInspector.has", execArgv).ToBoolean() {
			set := x.Get(25, 23, m.weakMap, "set")
			using := x.Prim(26, 27, m.some, execArgv, m.isArg)
			if !using.ToBoolean() && x.Err == nil {
				options := x.Get(27, 57, x.Get(27, 53, m.process, "env"), "NODE_OPTIONS")
				using = x.Bool(!x.Prim(27, 7, m.exec, m.argRegex, options).IsNull())
			}
			x.CallFn(25, 23, set, m.weakMap, "_isUsingInspector.set", execArgv, using)
		}
		return x.Invoke(29, 28, m.weakMap, "get", "_isUsingInspector.get", execArgv)
	})
}

// getInspectPort(inspectPort): the port a child's inspector takes: what a function gives, process's
// debugPort plus an offset that grows with each port it picks, wrapped past kMaxPort, or the given
// port, which validatePort checks.
func (m *inspectorLib) getInspectPort(c js.FunctionCall) (js.Value, error) {
	port := c.Argument(0)
	return m.l.In(m.f, "getInspectPort", 35, 19, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		switch {
		case port.IsFunction():
			port = x.Call(35, 19, port, js.Value{}, "inspectPort")
		case port.IsNullish():
			port = x.Add(37, 37, x.Get(37, 27, m.process, "debugPort"), x.Number(m.debugPortOffset))
			if x.Gt(38, 21, port, x.Number(kMaxPort)) {
				port = x.Sub(39, 55, x.Add(39, 44, x.Sub(39, 33, port, x.Number(kMaxPort)), x.Number(kMinPort)), x.Number(1))
			}
			if x.Err == nil {
				m.debugPortOffset++
			}
		}
		x.Call(42, 3, m.validatePort, js.Value{}, "validatePort", port)
		return port
	})
}

// sendInspectorCommand(cb, onError): cb(session) on a connected inspector session, or onError() in
// a build without the inspector or under the permission model.
func (m *inspectorLib) sendInspectorCommand(c js.FunctionCall) (js.Value, error) {
	cb, onError := c.Argument(0), c.Argument(1)
	return m.l.In(m.f, "sendInspectorCommand", 49, 28, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		config := x.Do(49, 28, func() (js.Value, error) { return builtin.Binding(m.r, "config") })
		if !x.Get(49, 11, config, "hasInspector").ToBoolean() {
			return x.Call(50, 29, onError, js.Value{}, "onError")
		}
		if x.Invoke(54, 18, m.permission, "isEnabled", "permission.isEnabled").ToBoolean() {
			return x.Call(54, 38, onError, js.Value{}, "onError")
		}
		inspector := x.Do(55, 21, func() (js.Value, error) { return builtin.Require(m.r, "inspector") })
		if m.session.IsUndefined() {
			if s := x.Construct(56, 40, x.Get(56, 54, inspector, "Session")); x.Err == nil {
				m.session = s.Keep()
			}
		}
		x.Invoke(57, 11, m.session, "connect", "session.connect")
		if x.Err != nil {
			return js.Value{}
		}
		out := x.Call(59, 12, cb, js.Value{}, "cb", m.session)
		if _, thrown := goutil.Thrown(x.Err); x.Err == nil || thrown {
			err := x.Err
			x.Err = nil
			x.Invoke(61, 13, m.session, "disconnect", "session.disconnect")
			x.Fail(err)
		}
		return out
	})
}

// isInspectorMessage(string): whether string is a message of the inspector's, when it is in use.
func (m *inspectorLib) isInspectorMessage(c js.FunctionCall) (js.Value, error) {
	s := c.Argument(0)
	return m.l.In(m.f, "isInspectorMessage", 66, 10, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		using := x.Call(66, 10, m.isUsing, js.Value{}, "isUsingInspector")
		if !using.ToBoolean() {
			return using
		}
		return x.Bool(!x.Prim(66, 32, m.exec, m.msgRegex, s).IsNull())
	})
}

// installConsoleExtensions(commandLineApi): the inspector console's require, unless it has one: a
// module's require from the working directory's node_modules paths and the global paths.
func (m *inspectorLib) installConsoleExtensions(c js.FunctionCall) (js.Value, error) {
	api := c.Argument(0)
	return m.l.In(m.f, "installConsoleExtensions", 71, 22, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if x.Get(71, 22, api, "require").ToBoolean() {
			return js.Value{}
		}
		require := func(line, col int, id string) js.Value {
			return x.Do(line, col, func() (js.Value, error) { return builtin.Require(m.r, id) })
		}
		tryGetCwd := x.Get(72, 11, require(72, 25, "internal/process/execution"), "tryGetCwd")
		cjs := x.Get(73, 60, require(73, 21, "internal/modules/cjs/loader"), "Module")
		makeRequire := x.Get(74, 11, require(74, 35, "internal/modules/helpers"), "makeRequireFunction")
		mod := x.Construct(75, 28, cjs, x.Str("<inspector console>"))
		cwd := x.Call(76, 15, tryGetCwd, js.Value{}, "tryGetCwd")
		x.Set(77, 26, mod, "paths", x.Array())
		paths := x.Get(78, 44, mod, "paths")
		x.Prim(78, 3, m.pushApply, paths, x.Invoke(78, 61, cjs, "_nodeModulePaths", "CJSModule._nodeModulePaths", cwd))
		paths = x.Get(79, 44, mod, "paths")
		x.Prim(79, 3, m.pushApply, paths, x.Get(79, 61, cjs, "globalPaths"))
		x.Set(80, 26, api, "require", x.Call(80, 28, makeRequire, js.Value{}, "makeRequireFunction", mod))
		return js.Value{}
	})
}

// wrapConsole(consoleFromNode): each method of the inspector's console that consoleFromNode has
// too, bound to the binding's consoleCall with both, under the method's name; each other method put
// on consoleFromNode as it is.
func (m *inspectorLib) wrapConsole(c js.FunctionCall) (js.Value, error) {
	node := c.Argument(0)
	return m.l.In(m.f, "wrapConsole", 85, 51, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		binding := x.Do(85, 51, func() (js.Value, error) { return builtin.Binding(m.r, "inspector") })
		consoleCall := x.Get(85, 11, binding, "consoleCall")
		vm := x.Get(85, 24, binding, "console")
		keys := x.Prim(86, 21, m.keys, vm)
		x.Do(86, 18, func() (js.Value, error) {
			return js.Value{}, m.r.ForOf(keys, func(key js.Value) error {
				if !x.Prim(90, 9, m.hasOwn, node, key).ToBoolean() {
					x.SetK(103, 28, node, key, x.GetK(103, 43, vm, key))
					return x.Err
				}
				x.SetK(91, 28, node, key, x.Prim(91, 30, m.bind, consoleCall, node, x.GetK(94, 22, vm, key), x.GetK(95, 24, node, key)))
				desc := x.Do(98, 5, func() (js.Value, error) {
					value, err := m.r.PropKey("value")
					if err != nil {
						return js.Value{}, err
					}
					return m.r.NewObjectWith(x.Null(), []js.PropKey{value}, []js.Value{key})
				})
				x.Prim(97, 7, m.defineProperty, x.GetK(97, 43, node, key), x.Str("name"), desc)
				return x.Err
			})
		})
		return js.Value{}
	})
}
