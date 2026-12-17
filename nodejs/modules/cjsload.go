package modules

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// wrapModuleLoadCall is the exported wrapModuleLoad(request, parent, isMain).
func (l *cjsMod) wrapModuleLoadCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("wrapModuleLoad", 235, 24, c.This, l.wrapLoadFn, func() (err error) {
		out, err = l.wrapModuleLoadBody(c.Argument(0), c.Argument(1), c.Argument(2))
		return err
	})
	return out, err
}

// wrapModuleLoad is node's wrapModuleLoad(request, parent, isMain), plainly called: Module._load
// through the module.require tracing channel, timed by NODE_DEBUG=module_timer.
func (l *cjsMod) wrapModuleLoad(request, parent, isMain js.Value) (js.Value, error) {
	var out js.Value
	err := l.f.in("wrapModuleLoad", 235, 24, func() (err error) {
		out, err = l.wrapModuleLoadBody(request, parent, isMain)
		return err
	})
	return out, err
}

func (l *cjsMod) wrapModuleLoadBody(request, parent, isMain js.Value) (js.Value, error) {
	const fn = "wrapModuleLoad"
	r := l.r
	var logLabel, traceLabel js.Value
	if l.timer.On() {
		id, err := parent.Get("id")
		if err != nil {
			return js.Value{}, err
		}
		if !id.ToBoolean() {
			id = l.str("")
		}
		for _, p := range []struct {
			dst  *js.Value
			a, b string
			v    js.Value
		}{{&logLabel, "[", "] [", id}, {&traceLabel, "require('", "", js.Value{}}} {
			s, err := goutil.Add(r, l.str(p.a), p.v)
			if p.v.IsUndefined() {
				s, err = goutil.Add(r, l.str(p.a), request)
				if err == nil {
					s, err = goutil.Add(r, s, l.str("')"))
				}
			} else if err == nil {
				if s, err = goutil.Add(r, s, l.str(p.b)); err == nil {
					if s, err = goutil.Add(r, s, request); err == nil {
						s, err = goutil.Add(r, s, l.str("]"))
					}
				}
			}
			if err != nil {
				return js.Value{}, err
			}
			*p.dst = s
		}
		if err := l.timers(); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 232, 3)
		if _, err := r.Call(l.startTimer, js.Value{}, logLabel, traceLabel); err != nil {
			return js.Value{}, err
		}
	}
	out, err := l.traceLoad(request, parent, isMain)
	if l.timer.On() {
		l.f.at(fn, 241, 5)
		if _, terr := r.Call(l.endTimer, js.Value{}, logLabel, traceLabel); terr != nil {
			return js.Value{}, terr
		}
	}
	return out, err
}

// traceLoad is onRequire().traceSync(Module._load, { parentFilename, id }, Module, request, parent,
// isMain).
func (l *cjsMod) traceLoad(request, parent, isMain js.Value) (js.Value, error) {
	const fn = "wrapModuleLoad"
	r := l.r
	if !l.onRequire.IsObject() {
		l.f.at(fn, 235, 12)
		dc, err := builtin.Require(r, "diagnostics_channel")
		if err != nil {
			return js.Value{}, err
		}
		ch, err := l.method(dc, "tracingChannel", l.str("module.require"))
		if err != nil {
			return js.Value{}, err
		}
		l.onRequire = ch.Keep()
	}
	l.f.at(fn, 235, 24)
	traceSync, err := l.onRequire.Get("traceSync")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 235, 41)
	load, err := l.module.Get("_load")
	if err != nil {
		return js.Value{}, err
	}
	ctx, err := r.NewObjectWithPrototype(l.m.null)
	if err != nil {
		return js.Value{}, err
	}
	parentFilename, err := parent.Get("filename")
	if err != nil {
		return js.Value{}, err
	}
	if err := ctx.Set("parentFilename", parentFilename); err != nil {
		return js.Value{}, err
	}
	if err := ctx.Set("id", request); err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 235, 24)
	return l.callFn(traceSync, "onRequire(...).traceSync", l.onRequire, load, ctx, l.module, request, parent, isMain)
}

// callFn is fn(...args) on this, or V8's TypeError naming what fn was read from, src, when fn is no
// function.
func (l *cjsMod) callFn(fn js.Value, src string, this js.Value, args ...js.Value) (js.Value, error) {
	if !fn.IsFunction() {
		return js.Value{}, l.r.ThrowTypeError("%s is not a function", src)
	}
	return l.r.Call(fn, this, args...)
}

// timers are debugWithTimer('module_timer')'s startTimer and endTimer, which replace themselves.
func (l *cjsMod) timers() error {
	if l.startTimer.IsFunction() {
		return nil
	}
	r := l.r
	debuglog, err := builtin.Require(r, "internal/util/debuglog")
	if err != nil {
		return err
	}
	set, err := r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		l.startTimer, l.endTimer = c.Argument(0).Keep(), c.Argument(1).Keep()
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	timers, err := l.method(debuglog, "debugWithTimer", l.str("module_timer"), set)
	if err != nil {
		return err
	}
	start, err := timers.Get("startTimer")
	if err != nil {
		return err
	}
	end, err := timers.Get("endTimer")
	if err != nil {
		return err
	}
	l.startTimer, l.endTimer = start.Keep(), end.Keep()
	return nil
}

// updateChildren is node's updateChildren(parent, child, scan): child added to parent's children,
// unless scan finds it there.
func (l *cjsMod) updateChildren(parent, child js.Value, scan bool) error {
	const fn = "updateChildren"
	return l.f.in(fn, 285, 26, func() error {
		children, err := parent.Get("children")
		if err != nil || !children.ToBoolean() {
			return err
		}
		if children.IsArray() {
			if scan {
				n, err := children.Length()
				if err != nil {
					return err
				}
				for i := int64(0); i < n; i++ {
					c, err := children.GetIndex(i)
					if err != nil {
						return err
					}
					if c.StrictEquals(child) {
						return nil
					}
				}
			}
			l.f.at(fn, 287, 5)
			return children.Push(child)
		}
		if scan {
			l.f.at(fn, 286, 29)
			has, err := l.primordial("ArrayPrototypeIncludes", children, child)
			if err != nil || has.ToBoolean() {
				return err
			}
		}
		l.f.at(fn, 287, 5)
		_, err = l.primordial("ArrayPrototypePush", children, child)
		return err
	})
}

// shouldReport is shouldReportRequiredModules(): WATCH_REPORT_DEPENDENCIES, read once.
func (l *cjsMod) shouldReport() bool {
	if l.reportRequired == 0 {
		l.reportRequired = 1
		if env, err := l.process.Get("env"); err == nil {
			if v, err := env.Get("WATCH_REPORT_DEPENDENCIES"); err == nil && v.ToBoolean() {
				l.reportRequired = 2
			}
		}
	}
	return l.reportRequired == 2
}

// watchSend is process.send({ 'watch:require': list }) when the watch mode asks and the process
// can send, in the frame of the reporting function name.
func (l *cjsMod) watchSend(name string, sendCol, callLine, callCol int, list func() (js.Value, error)) error {
	if !l.shouldReport() {
		return nil
	}
	return l.f.in(name, callLine-1, sendCol, func() error {
		send, err := l.process.Get("send")
		if err != nil || !send.ToBoolean() {
			return err
		}
		files, err := list()
		if err != nil {
			return err
		}
		msg, err := l.r.NewObject()
		if err != nil {
			return err
		}
		if err := msg.Set("watch:require", files); err != nil {
			return err
		}
		l.f.at(name, callLine, callCol)
		_, err = l.method(l.process, "send", msg)
		return err
	})
}

// reportRequired is reportModuleToWatchMode(filename).
func (l *cjsMod) reportRequiredModule(filename js.Value) error {
	return l.watchSend("reportModuleToWatchMode", 48, 297, 13, func() (js.Value, error) { return l.r.NewArray(filename) })
}

// reportNotFound is reportModuleNotFoundToWatchMode(basePath, extensions).
func (l *cjsMod) reportNotFound(basePath string, extensions []js.Value) error {
	return l.watchSend("reportModuleNotFoundToWatchMode", 48, 308, 13, func() (js.Value, error) {
		files := make([]js.Value, len(extensions))
		for i, ext := range extensions {
			p, err := goutil.Add(l.r, l.str(basePath), ext)
			if err != nil {
				return js.Value{}, err
			}
			resolved, err := l.m.path.ResolveValue(l.path, p)
			if err != nil {
				return js.Value{}, err
			}
			files[i] = l.str(resolved)
		}
		return l.r.NewArray(files...)
	})
}

// newCircularProxy is CircularRequirePrototypeWarningProxy: the prototype a module's exports have
// while it loads, which warns of a read of what they lack.
func (l *cjsMod) newCircularProxy() (js.Value, error) {
	r := l.r
	target, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	handler, err := r.NewObjectWithPrototype(l.m.null)
	if err != nil {
		return js.Value{}, err
	}
	var getFn, descFn js.Value
	if getFn, err = r.NewScopedMethod("get", 2, func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := l.f.method("get", 987, 65, c.This, getFn, func() error {
			target, prop := c.Argument(0), c.Argument(1)
			has, err := target.Has(prop)
			if err != nil {
				return err
			}
			if has || isString(prop, "__esModule") {
				out, err = target.GetKey(prop)
				return err
			}
			l.f.at("get", 988, 5)
			return l.emitCircularRequireWarning(prop)
		})
		return out, err
	}); err != nil {
		return js.Value{}, err
	}
	if descFn, err = r.NewScopedMethod("getOwnPropertyDescriptor", 2, func(c js.FunctionCall) (js.Value, error) {
		const fn = "getOwnPropertyDescriptor"
		var out js.Value
		err := l.f.method(fn, 993, 9, c.This, descFn, func() error {
			target, prop := c.Argument(0), c.Argument(1)
			own, err := l.primordial("ObjectPrototypeHasOwnProperty", target, prop)
			if err != nil {
				return err
			}
			if own.ToBoolean() || isString(prop, "__esModule") {
				l.f.at(fn, 994, 14)
				out, err = l.primordial("ObjectGetOwnPropertyDescriptor", target, prop)
				return err
			}
			l.f.at(fn, 996, 5)
			return l.emitCircularRequireWarning(prop)
		})
		return out, err
	}); err != nil {
		return js.Value{}, err
	}
	if err := handler.Set("get", getFn); err != nil {
		return js.Value{}, err
	}
	if err := handler.Set("getOwnPropertyDescriptor", descFn); err != nil {
		return js.Value{}, err
	}
	proxy, err := l.prim.Get("Proxy")
	if err != nil {
		return js.Value{}, err
	}
	return r.New(proxy, target, handler)
}

// emitCircularRequireWarning warns of a read of prop, which a loading module's exports lack.
func (l *cjsMod) emitCircularRequireWarning(prop js.Value) error {
	const fn = "emitCircularRequireWarning"
	return l.f.in(fn, 973, 41, func() error {
		str, err := l.prim.Get("String")
		if err != nil {
			return err
		}
		name, err := l.r.Call(str, js.Value{}, prop)
		if err != nil {
			return err
		}
		l.f.at(fn, 972, 11)
		msg := "Accessing non-existent property '" + name.String() + "' of module exports inside circular dependency"
		_, err = l.method(l.process, "emitWarning", l.str(msg))
		return err
	})
}

// getExportsForCircularRequire is the exports of a module a circular require reaches: with the
// warning proxy as their prototype, for plain exports.
func (l *cjsMod) getExportsForCircularRequire(module js.Value) (js.Value, error) {
	const fn = "getExportsForCircularRequire"
	return l.in(fn, 1008, 29, func() (js.Value, error) {
		r := l.r
		requiredESM, err := goutil.Get(r, module, l.kRequiredModule)
		if err != nil {
			return js.Value{}, err
		}
		if requiredESM.ToBoolean() {
			l.f.at(fn, 1009, 34)
			status, err := l.method(requiredESM, "getStatus")
			if err != nil {
				return js.Value{}, err
			}
			if !status.StrictEquals(l.kEvaluated) {
				l.f.at(fn, 1010, 56)
				id, err := l.get(module, l.kID)
				if err != nil {
					return js.Value{}, err
				}
				msg, err := goutil.Add(r, l.str("Cannot require() ES Module "), id)
				if err != nil {
					return js.Value{}, err
				}
				if msg, err = goutil.Add(r, msg, l.str(" in a cycle.")); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1011, 26)
				parent, err := goutil.Get(r, module, l.kModuleParent)
				if err != nil {
					return js.Value{}, err
				}
				if parent.ToBoolean() {
					l.f.at(fn, 1013, 35)
					filename, err := l.get(parent, l.kFilename)
					if err != nil {
						return js.Value{}, err
					}
					from, err := goutil.Add(r, l.str(" (from "), filename)
					if err != nil {
						return js.Value{}, err
					}
					if from, err = goutil.Add(r, from, l.str(")")); err != nil {
						return js.Value{}, err
					}
					if msg, err = goutil.Add(r, msg, from); err != nil {
						return js.Value{}, err
					}
				}
				l.f.at(fn, 1015, 11)
				return js.Value{}, nerrors.ThrowNew(r, "", "ERR_REQUIRE_CYCLE_MODULE", msg)
			}
		}
		exportsAt := func(line, col int) (js.Value, error) {
			l.f.at(fn, line, col)
			return l.get(module, l.kExports)
		}
		exports, err := exportsAt(1018, 14)
		if err != nil {
			return js.Value{}, err
		}
		if exports.ToBoolean() {
			if exports, err = exportsAt(1019, 23); err != nil {
				return js.Value{}, err
			}
			if !r.IsProxy(exports) {
				if exports, err = exportsAt(1020, 35); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1020, 7)
				proto, err := l.primordial("ObjectGetPrototypeOf", exports)
				if err != nil {
					return js.Value{}, err
				}
				objectProto, err := l.prim.Get("ObjectPrototype")
				if err != nil {
					return js.Value{}, err
				}
				if proto.StrictEquals(objectProto) {
					if exports, err = exportsAt(1025, 15); err != nil {
						return js.Value{}, err
					}
					l.f.at(fn, 1025, 23)
					esModule, err := goutil.Get(r, exports, l.str("__esModule"))
					if err != nil {
						return js.Value{}, err
					}
					if !esModule.ToBoolean() {
						if exports, err = exportsAt(1028, 14); err != nil {
							return js.Value{}, err
						}
						l.f.at(fn, 1027, 5)
						if _, err := l.primordial("ObjectSetPrototypeOf", exports, l.circularProxy); err != nil {
							return js.Value{}, err
						}
					}
				}
			}
		}
		return exportsAt(1031, 17)
	})
}

// resolveForCJSWithHooksCall is the exported resolveForCJSWithHooks(specifier, parent, isMain).
func (l *cjsMod) resolveForCJSWithHooksCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("resolveForCJSWithHooks", 1065, 21, c.This, l.resolveForCJSFn, func() error {
		res, err := l.resolveForCJSBody(c.Argument(0), c.Argument(1), c.Argument(2))
		if err != nil {
			return err
		}
		out, err = res.object(l)
		return err
	})
	return out, err
}

// cjsResolution is what resolveForCJSWithHooks returns.
type cjsResolution struct {
	url, format, filename, parentURL js.Value
	hooked                           bool
}

// object is the resolution as node's function returns it, a null-prototype object.
func (res cjsResolution) object(l *cjsMod) (js.Value, error) {
	o, err := l.r.NewObjectWithPrototype(l.m.null)
	if err != nil {
		return js.Value{}, err
	}
	fields := []struct {
		name string
		v    js.Value
	}{{"url", res.url}, {"filename", res.filename}, {"format", res.format}}
	if res.hooked {
		fields = []struct {
			name string
			v    js.Value
		}{{"url", res.url}, {"format", res.format}, {"filename", res.filename}, {"parentURL", res.parentURL}}
	}
	for _, f := range fields {
		if err := o.Set(f.name, f.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// resolveForCJSWithHooks is node's resolveForCJSWithHooks(specifier, parent, isMain), plainly
// called: the filename specifier names for parent, through module.registerHooks' resolve hooks when
// there are any.
func (l *cjsMod) resolveForCJSWithHooks(specifier, parent, isMain js.Value) (cjsResolution, error) {
	var res cjsResolution
	err := l.f.in("resolveForCJSWithHooks", 1065, 21, func() (err error) {
		res, err = l.resolveForCJSBody(specifier, parent, isMain)
		return err
	})
	return res, err
}

func (l *cjsMod) resolveForCJSBody(specifier, parent, isMain js.Value) (cjsResolution, error) {
	const fn = "resolveForCJSWithHooks"
	r := l.r
	n, err := l.resolveHooks.Get("length")
	if err != nil {
		return cjsResolution{}, err
	}
	if !n.ToBoolean() {
		l.f.at(fn, 1066, 22)
		var res cjsResolution
		res.filename, res.url, res.format, err = l.defaultResolveImpl(specifier, parent, isMain, js.Value{})
		return res, err
	}
	var parentURL js.Value
	if parent.ToBoolean() {
		l.f.at(fn, 1073, 16)
		u, err := goutil.Get(r, parent, l.kURL)
		if err != nil {
			return cjsResolution{}, err
		}
		if !u.ToBoolean() {
			l.f.at(fn, 1073, 33)
			filename, err := l.get(parent, l.kFilename)
			if err != nil {
				return cjsResolution{}, err
			}
			if filename.ToBoolean() {
				l.f.at(fn, 1074, 53)
				if filename, err = l.get(parent, l.kFilename); err != nil {
					return cjsResolution{}, err
				}
				l.f.at(fn, 1074, 22)
				url, err := r.Call(l.toURL, js.Value{}, filename)
				if err != nil {
					return cjsResolution{}, err
				}
				l.f.at(fn, 1074, 20)
				if err := goutil.Set(r, parent, l.kURL, url); err != nil {
					return cjsResolution{}, err
				}
			}
		}
		l.f.at(fn, 1076, 23)
		if parentURL, err = goutil.Get(r, parent, l.kURL); err != nil {
			return cjsResolution{}, err
		}
	}
	// defaultResolve's closure state: parent, isMain, then defaultResolvedFilename,
	// defaultResolvedURL and format, which it sets
	state, err := r.NewArray(parent, isMain, js.Value{}, js.Value{}, js.Value{})
	if err != nil {
		return cjsResolution{}, err
	}
	defaultResolve, err := l.defaultResolveT.New(state)
	if err != nil {
		return cjsResolution{}, err
	}
	l.f.at(fn, 1093, 42)
	conditions, err := r.Call(l.getCjsConditions, js.Value{})
	if err != nil {
		return cjsResolution{}, err
	}
	l.f.at(fn, 1092, 25)
	result, err := r.Call(l.resolveWithHooks, js.Value{}, specifier, parentURL, js.Value{}, conditions, defaultResolve)
	if err != nil {
		return cjsResolution{}, err
	}
	l.f.at(fn, 1094, 9)
	url, err := goutil.Destructure(r, result, "url", "resolveResult")
	if err != nil {
		return cjsResolution{}, err
	}
	l.f.at(fn, 1095, 26)
	format, err := result.Get("format")
	if err != nil {
		return cjsResolution{}, err
	}
	resolvedURL, err := state.GetIndex(3)
	if err != nil {
		return cjsResolution{}, err
	}
	var filename js.Value
	if url.StrictEquals(resolvedURL) {
		if filename, err = state.GetIndex(2); err != nil {
			return cjsResolution{}, err
		}
	} else {
		l.f.at(fn, 1101, 16)
		if filename, err = r.Call(l.toFilename, js.Value{}, url); err != nil {
			return cjsResolution{}, err
		}
	}
	return cjsResolution{url: url, format: format, filename: filename, parentURL: parentURL, hooked: true}, nil
}

// defaultResolveImpl is node's defaultResolveImpl(specifier, parent, isMain, options): a node:
// builtin's id, else Module._resolveFilename's filename as a string; with the URL and format it
// sets for a builtin.
func (l *cjsMod) defaultResolveImpl(specifier, parent, isMain, options js.Value) (filename, url, format js.Value, err error) {
	const fn = "defaultResolveImpl"
	err = l.f.in(fn, 1052, 9, func() error {
		r := l.r
		node, err := l.startsWith(specifier, "node:")
		if err != nil {
			return err
		}
		if node {
			l.f.at(fn, 1053, 34)
			normalized, err := l.method(l.builtinModule, "normalizeRequirableId", specifier)
			if err != nil {
				return err
			}
			if !normalized.ToBoolean() {
				l.f.at(fn, 1055, 15)
				return nerrors.ThrowNew(r, "", "ERR_UNKNOWN_BUILTIN_MODULE", specifier)
			}
			filename, url, format = normalized, specifier, l.str("builtin")
			return nil
		}
		l.f.at(fn, 1061, 19)
		resolved, err := l.method(l.module, "_resolveFilename", specifier, parent, isMain, options)
		if err != nil {
			return err
		}
		l.f.at(fn, 1061, 72)
		filename, err = l.method(resolved, "toString")
		return err
	})
	return filename, url, format, err
}

// startsWith is StringPrototypeStartsWith(v, prefix).
func (l *cjsMod) startsWith(v js.Value, prefix string) (bool, error) {
	if v.IsString() {
		return strings.HasPrefix(v.String(), prefix), nil
	}
	b, err := l.primordial("StringPrototypeStartsWith", v, l.str(prefix))
	return b.ToBoolean(), err
}

// endsWith is StringPrototypeEndsWith(v, suffix).
func (l *cjsMod) endsWith(v js.Value, suffix string) (bool, error) {
	if v.IsString() {
		return strings.HasSuffix(v.String(), suffix), nil
	}
	b, err := l.primordial("StringPrototypeEndsWith", v, l.str(suffix))
	return b.ToBoolean(), err
}

// defaultResolve is the last nextResolve of the resolve hooks for one CommonJS resolution, its
// closure's state in c.Data: defaultResolveImpl with context.conditions, then the file's URL.
func (l *cjsMod) defaultResolve(c js.FunctionCall) (js.Value, error) {
	const fn = "defaultResolve"
	var out js.Value
	err := l.f.method(fn, 1085, 27, c.This, js.Value{}, func() error {
		r := l.r
		state := c.Data
		conditions, err := goutil.Get(r, c.Argument(1), l.str("conditions"))
		if err != nil {
			return err
		}
		options, err := r.NewObjectWithPrototype(l.m.null)
		if err != nil {
			return err
		}
		if err := options.Set("conditions", conditions); err != nil {
			return err
		}
		parent, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		isMain, err := state.GetIndex(1)
		if err != nil {
			return err
		}
		l.f.at(fn, 1083, 31)
		filename, url, format, err := l.defaultResolveImpl(c.Argument(0), parent, isMain, options)
		if err != nil {
			return err
		}
		if !url.IsUndefined() {
			if err := state.SetIndex(3, url); err != nil {
				return err
			}
			if err := state.SetIndex(4, format); err != nil {
				return err
			}
		}
		if err := state.SetIndex(2, filename); err != nil {
			return err
		}
		l.f.at(fn, 1088, 26)
		if url, err = r.Call(l.toURL, js.Value{}, filename); err != nil {
			return err
		}
		if err := state.SetIndex(3, url); err != nil {
			return err
		}
		if out, err = r.NewObjectWithPrototype(l.m.null); err != nil {
			return err
		}
		return out.Set("url", url)
	})
	return out, err
}

// defaultLoadImpl is node's defaultLoadImpl(filename, format): the file's text for a format the
// loader reads, null for a builtin, else ERR_UNKNOWN_MODULE_FORMAT.
func (l *cjsMod) defaultLoadImpl(filename, format js.Value) (js.Value, error) {
	const fn = "defaultLoadImpl"
	return l.in(fn, 1128, 17, func() (js.Value, error) {
		read := format.IsNullish()
		if format.IsString() {
			switch format.String() {
			case "module", "commonjs", "json", "module-typescript", "commonjs-typescript", "typescript":
				read = true
			case "builtin":
				return l.m.null, nil
			}
		}
		if read {
			return l.method(l.fs, "readFileSync", filename, l.str("utf8"))
		}
		l.f.at(fn, 1134, 51)
		url, err := l.r.Call(l.toURL, js.Value{}, filename)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1134, 13)
		return js.Value{}, nerrors.ThrowNew(l.r, "", "ERR_UNKNOWN_MODULE_FORMAT", format, url)
	})
}

// getDefaultLoad is node's getDefaultLoad(url, filename): the last nextLoad of the load hooks for
// the module at url.
func (l *cjsMod) getDefaultLoad(url, filename js.Value) (js.Value, error) {
	data, err := l.r.NewArray(url, filename)
	if err != nil {
		return js.Value{}, err
	}
	return l.defaultLoadT.New(data)
}

// defaultLoad is getDefaultLoad's function, its url and filename in c.Data: the source for the
// format the context names.
func (l *cjsMod) defaultLoad(c js.FunctionCall) (js.Value, error) {
	const fn = "defaultLoad"
	var out js.Value
	err := l.f.method(fn, 1149, 62, c.This, js.Value{}, func() error {
		r := l.r
		url, err := c.Data.GetIndex(0)
		if err != nil {
			return err
		}
		filename, err := c.Data.GetIndex(1)
		if err != nil {
			return err
		}
		urlFromHook, context := c.Argument(0), c.Argument(1)
		if !urlFromHook.StrictEquals(url) {
			l.f.at(fn, 1148, 67)
			if filename, err = r.Call(l.toFilename, js.Value{}, urlFromHook); err != nil {
				return err
			}
		}
		l.f.at(fn, 1149, 62)
		format, err := goutil.Get(r, context, l.str("format"))
		if err != nil {
			return err
		}
		l.f.at(fn, 1149, 20)
		source, err := l.defaultLoadImpl(filename, format)
		if err != nil {
			return err
		}
		l.f.at(fn, 1152, 22)
		if format, err = goutil.Get(r, context, l.str("format")); err != nil {
			return err
		}
		if out, err = r.NewObject(); err != nil {
			return err
		}
		if err := out.Set("source", source); err != nil {
			return err
		}
		return out.Set("format", format)
	})
	return out, err
}

// loadBuiltinWithHooks is node's loadBuiltinWithHooks(id, url, format): the builtin's exports,
// unless a load hook gave it another format (undefined then).
func (l *cjsMod) loadBuiltinWithHooks(id, url, format js.Value) (js.Value, error) {
	const fn = "loadBuiltinWithHooks"
	return l.in(fn, 1165, 17, func() (js.Value, error) {
		r := l.r
		n, err := l.loadHooks.Get("length")
		if err != nil {
			return js.Value{}, err
		}
		if n.ToBoolean() {
			if url.IsNullish() {
				if url, err = goutil.Add(r, l.str("node:"), id); err != nil {
					return js.Value{}, err
				}
			}
			if !format.ToBoolean() {
				format = l.str("builtin")
			}
			l.f.at(fn, 1169, 38)
			conditions, err := r.Call(l.getCjsConditions, js.Value{})
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1169, 58)
			defaultLoad, err := l.getDefaultLoad(url, id)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1168, 24)
			result, err := r.Call(l.loadWithHooks, js.Value{}, url, format, js.Value{}, conditions, defaultLoad)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1170, 20)
			f, err := goutil.Get(r, result, l.str("format"))
			if err != nil {
				return js.Value{}, err
			}
			if f.ToBoolean() {
				l.f.at(fn, 1170, 41)
				if f, err = goutil.Get(r, result, l.str("format")); err != nil {
					return js.Value{}, err
				}
				if !isString(f, "builtin") {
					return js.Value{}, nil
				}
			}
		}
		l.f.at(fn, 1177, 15)
		mod, err := r.Call(l.loadBuiltinModule, js.Value{}, id)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1178, 14)
		return l.get(mod, l.kExports)
	})
}

// load is Module._load(request, parent, isMain): a module's exports, from the cache, a builtin's,
// or the module's file loaded.
func (l *cjsMod) load(c js.FunctionCall) (js.Value, error) {
	const fn = "_load"
	return l.call(fn, 1215, 37, c, l.loadFn, func() (js.Value, error) {
		r := l.r
		request, parent, isMain := c.Argument(0), c.Argument(1), c.Argument(2)
		relKey := "undefined"
		if parent.ToBoolean() {
			if l.debug.On() {
				l.f.at(fn, 1195, 65)
				id, err := l.get(parent, l.kID)
				if err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1195, 5)
				if err := l.debug.Log(l.str("Module._load REQUEST %s parent: %s"), request, id); err != nil {
					return js.Value{}, err
				}
			}
			l.f.at(fn, 1199, 43)
			dir, err := l.get(parent, l.kPath)
			if err != nil {
				return js.Value{}, err
			}
			d, err := dir.ToString()
			if err != nil {
				return js.Value{}, err
			}
			req, err := request.ToString()
			if err != nil {
				return js.Value{}, err
			}
			relKey = d + "\x00" + req
			filename, cached := l.relativeResolveCache[relKey]
			fv := js.Value{}
			if cached {
				fv = l.str(filename)
			}
			l.f.at(fn, 1201, 5)
			if err := l.reportRequiredModule(fv); err != nil {
				return js.Value{}, err
			}
			if cached {
				l.f.at(fn, 1203, 35)
				cache, err := l.module.GetProp(l.kCache)
				if err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1203, 41)
				mod, err := goutil.Get(r, cache, fv)
				if err != nil {
					return js.Value{}, err
				}
				if !mod.IsUndefined() {
					l.f.at(fn, 1205, 9)
					if err := l.updateChildren(parent, mod, true); err != nil {
						return js.Value{}, err
					}
					l.f.at(fn, 1206, 27)
					loaded, err := l.get(mod, l.kLoaded)
					if err != nil {
						return js.Value{}, err
					}
					if !loaded.ToBoolean() {
						l.f.at(fn, 1207, 18)
						return l.getExportsForCircularRequire(mod)
					}
					l.f.at(fn, 1209, 29)
					return l.get(mod, l.kExports)
				}
				delete(l.relativeResolveCache, relKey)
			}
		}
		l.f.at(fn, 1215, 37)
		res, err := l.resolveForCJSWithHooks(request, parent, isMain)
		if err != nil {
			return js.Value{}, err
		}
		url, format, filename := res.url, res.format, res.filename
		node, err := l.startsWith(request, "node:")
		if err != nil {
			return js.Value{}, err
		}
		if node {
			l.f.at(fn, 1220, 20)
			result, err := l.loadBuiltinWithHooks(filename, url, format)
			if err != nil || result.ToBoolean() {
				return result, err
			}
		}
		l.f.at(fn, 1227, 31)
		cache, err := l.module.GetProp(l.kCache)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1227, 37)
		cachedModule, err := goutil.Get(r, cache, filename)
		if err != nil {
			return js.Value{}, err
		}
		if !cachedModule.IsUndefined() {
			l.f.at(fn, 1229, 5)
			if err := l.updateChildren(parent, cachedModule, true); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1230, 22)
			loaded, err := l.get(cachedModule, l.kLoaded)
			if err != nil {
				return js.Value{}, err
			}
			if loaded.ToBoolean() {
				l.f.at(fn, 1231, 27)
				return l.get(cachedModule, l.kExports)
			}
			l.f.at(fn, 1236, 22)
			byESM, err := goutil.Get(r, cachedModule, l.kIsCachedByESMLoader)
			if err != nil {
				return js.Value{}, err
			}
			if !byESM.ToBoolean() {
				l.f.at(fn, 1237, 14)
				return l.getExportsForCircularRequire(cachedModule)
			}
			l.f.at(fn, 1243, 21)
			visited, err := goutil.Get(r, cachedModule, l.kModuleCircularVisited)
			if err != nil {
				return js.Value{}, err
			}
			if visited.ToBoolean() {
				l.f.at(fn, 1244, 14)
				return l.getExportsForCircularRequire(cachedModule)
			}
			l.f.at(fn, 1247, 42)
			if err := goutil.Set(r, cachedModule, l.kModuleCircularVisited, l.bool(true)); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 1250, 21)
		can, err := l.method(l.builtinModule, "canBeRequiredWithoutScheme", filename)
		if err != nil {
			return js.Value{}, err
		}
		if can.ToBoolean() {
			l.f.at(fn, 1251, 20)
			result, err := l.loadBuiltinWithHooks(filename, url, format)
			if err != nil || result.ToBoolean() {
				return result, err
			}
		}
		module := cachedModule
		fresh := !cachedModule.ToBoolean()
		if fresh {
			l.f.at(fn, 1259, 34)
			if module, err = l.newModule(filename, parent); err != nil {
				return js.Value{}, err
			}
			if err := l.cacheNew(module, filename, url, format, isMain); err != nil {
				return js.Value{}, err
			}
		}
		if !parent.IsUndefined() {
			l.relativeResolveCache[relKey] = filename.String()
		}
		l.f.at(fn, 1286, 12)
		_, loadErr := l.method(module, "load", filename)
		if loadErr != nil {
			if err := l.unload(module, parent, filename, relKey); err != nil {
				return js.Value{}, err
			}
			return js.Value{}, loadErr
		}
		l.f.at(fn, 1301, 23)
		exports, err := l.get(module, l.kExports)
		if err != nil {
			return js.Value{}, err
		}
		if exports.ToBoolean() {
			l.f.at(fn, 1302, 32)
			if exports, err = l.get(module, l.kExports); err != nil {
				return js.Value{}, err
			}
			if !r.IsProxy(exports) {
				l.f.at(fn, 1303, 44)
				if exports, err = l.get(module, l.kExports); err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1303, 16)
				proto, err := l.primordial("ObjectGetPrototypeOf", exports)
				if err != nil {
					return js.Value{}, err
				}
				if proto.StrictEquals(l.circularProxy) {
					l.f.at(fn, 1305, 35)
					if exports, err = l.get(module, l.kExports); err != nil {
						return js.Value{}, err
					}
					objectProto, err := l.prim.Get("ObjectPrototype")
					if err != nil {
						return js.Value{}, err
					}
					l.f.at(fn, 1305, 7)
					if _, err := l.primordial("ObjectSetPrototypeOf", exports, objectProto); err != nil {
						return js.Value{}, err
					}
				}
			}
		}
		l.f.at(fn, 1309, 17)
		return l.get(module, l.kExports)
	})
}

// cacheNew is _load's bookkeeping of a module it made: the main module's ids, the cache entry, and
// the URL and format resolution gave it.
func (l *cjsMod) cacheNew(module, filename, url, format, isMain js.Value) error {
	const fn = "_load"
	r := l.r
	if isMain.ToBoolean() {
		l.f.at(fn, 1263, 7)
		if err := l.process.DefineDataProperty("mainModule", module, true, true, true); err != nil {
			return err
		}
		l.f.at(fn, 1264, 29)
		req, err := l.get(module, l.kRequire)
		if err != nil {
			return err
		}
		l.f.at(fn, 1264, 54)
		main, err := l.process.Get("mainModule")
		if err != nil {
			return err
		}
		l.f.at(fn, 1264, 7)
		if !req.IsObject() {
			return r.ThrowTypeError("Object.defineProperty called on non-object")
		}
		if err := req.DefineDataProperty("main", main, true, true, true); err != nil {
			return err
		}
		l.f.at(fn, 1265, 17)
		if err := l.set(module, l.kID, l.str(".")); err != nil {
			return err
		}
		l.f.at(fn, 1266, 29)
		if err := goutil.Set(r, module, l.kIsMain, l.bool(true)); err != nil {
			return err
		}
	} else {
		l.f.at(fn, 1268, 29)
		if err := goutil.Set(r, module, l.kIsMain, l.bool(false)); err != nil {
			return err
		}
	}
	l.f.at(fn, 1271, 5)
	if err := l.reportRequiredModule(filename); err != nil {
		return err
	}
	l.f.at(fn, 1272, 12)
	cache, err := l.module.GetProp(l.kCache)
	if err != nil {
		return err
	}
	l.f.at(fn, 1272, 29)
	if err := goutil.Set(r, cache, filename, module); err != nil {
		return err
	}
	for _, s := range []struct {
		key js.Value
		col int
		v   js.Value
	}{{l.kIsCachedByESMLoader, 34, l.bool(false)}, {l.kURL, 18, url}, {l.kFormat, 21, format}} {
		line := 1273
		switch {
		case s.key.SameAs(l.kURL):
			line = 1276
		case s.key.SameAs(l.kFormat):
			line = 1277
		}
		l.f.at(fn, line, s.col)
		if err := goutil.Set(r, module, s.key, s.v); err != nil {
			return err
		}
	}
	return nil
}

// unload is _load's finally after a load threw: the module out of the cache and its parent's
// children.
func (l *cjsMod) unload(module, parent, filename js.Value, relKey string) error {
	const fn = "_load"
	l.f.at(fn, 1290, 21)
	cache, err := l.module.GetProp(l.kCache)
	if err != nil {
		return err
	}
	if err := cache.DeleteKey(filename); err != nil {
		return err
	}
	if parent.IsUndefined() {
		return nil
	}
	delete(l.relativeResolveCache, relKey)
	l.f.at(fn, 1293, 34)
	children, err := parent.Get("children")
	if err != nil || !children.IsArray() {
		return err
	}
	l.f.at(fn, 1295, 25)
	index, err := l.primordial("ArrayPrototypeIndexOf", children, module)
	if err != nil {
		return err
	}
	if isNumber(index, -1) {
		return nil
	}
	l.f.at(fn, 1297, 13)
	_, err = l.primordial("ArrayPrototypeSplice", children, index, l.num(1))
	return err
}

// protoLoad is Module.prototype.load(filename): the module's file loaded by the handler of its
// longest registered extension.
func (l *cjsMod) protoLoad(c js.FunctionCall) (js.Value, error) {
	const fn = "load"
	return l.call(fn, 1457, 3, c, l.protoLoadFn, func() (js.Value, error) {
		r := l.r
		this, filename := c.This, c.Argument(0)
		if l.debug.On() {
			l.f.at(fn, 1455, 49)
			id, err := l.get(this, l.kID)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1455, 3)
			if err := l.debug.Log(l.str("load %j for module %j"), filename, id); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 1457, 3)
		loaded, err := l.get(this, l.kLoaded)
		if err != nil {
			return js.Value{}, err
		}
		if loaded.ToBoolean() {
			return js.Value{}, l.assertion()
		}
		l.f.at(fn, 1458, 8)
		own, err := l.get(this, l.kFilename)
		if err != nil {
			return js.Value{}, err
		}
		if own.IsNullish() {
			l.f.at(fn, 1458, 17)
			if err := l.set(this, l.kFilename, filename); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 1459, 8)
		paths, err := l.get(this, l.kPaths)
		if err != nil {
			return js.Value{}, err
		}
		if paths.IsNullish() {
			l.f.at(fn, 1459, 47)
			dir, err := l.dirname(filename)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1459, 25)
			if paths, err = l.method(l.module, "_nodeModulePaths", dir); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1459, 14)
			if err := l.set(this, l.kPaths, paths); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 1461, 21)
		var extension js.Value
		if err := l.f.in("findLongestRegisteredExtension", 573, 21, func() (err error) {
			extension, err = l.findLongestExtension(filename)
			return err
		}); err != nil {
			return js.Value{}, err
		}
		if on, _ := builtin.OptionValue("--experimental-strip-types").(bool); on {
			l.f.at(fn, 1464, 9)
			mts, err := l.endsWith(filename, ".mts")
			if err != nil {
				return js.Value{}, err
			}
			if mts {
				l.f.at(fn, 1464, 62)
				exts, err := l.module.GetProp(l.kExtensions)
				if err != nil {
					return js.Value{}, err
				}
				l.f.at(fn, 1464, 73)
				handler, err := goutil.Get(r, exts, l.str(".mts"))
				if err != nil {
					return js.Value{}, err
				}
				if !handler.ToBoolean() {
					l.f.at(fn, 1465, 13)
					return js.Value{}, nerrors.ThrowNew(r, "", "ERR_REQUIRE_ESM", filename, l.bool(true))
				}
			}
		}
		l.f.at(fn, 1469, 10)
		exts, err := l.module.GetProp(l.kExtensions)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1469, 21)
		handler, err := goutil.Get(r, exts, extension)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1469, 32)
		if _, err := l.callFn(handler, "Module._extensions[extension]", exts, this, filename); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1470, 15)
		if err := l.set(this, l.kLoaded, l.bool(true)); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1473, 24)
		exports, err := l.get(this, l.kExports)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1475, 23)
		return js.Value{}, goutil.Set(r, this, l.kModuleExport, exports)
	})
}

// protoRequire is Module.prototype.require(id): the exports of the module id names for this one.
func (l *cjsMod) protoRequire(c js.FunctionCall) (js.Value, error) {
	const fn = "require"
	return l.call(fn, 1484, 3, c, l.protoRequireFn, func() (js.Value, error) {
		r := l.r
		id := c.Argument(0)
		if err := nerrors.ValidateString(r, id, "id"); err != nil {
			return js.Value{}, err
		}
		if id.String() == "" {
			l.f.at(fn, 1486, 11)
			return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_ARG_VALUE", "id", id, "must be a non-empty string")
		}
		l.requireDepth++
		defer func() { l.requireDepth-- }()
		l.f.at(fn, 1491, 12)
		return l.wrapModuleLoad(id, c.This, l.bool(false))
	})
}

// loadESMFromCJS is node's loadESMFromCJS(mod, filename, format, source): an ES module require()d,
// evaluated synchronously, its namespace (or the facade with __esModule) as mod.exports; the main
// module through the ESM loader.
func (l *cjsMod) loadESMFromCJS(mod, filename, source js.Value) error {
	const fn = "loadESMFromCJS"
	return l.f.in(fn, 1506, 26, func() error {
		r := l.r
		esmLoader, err := builtin.Require(r, "internal/modules/esm/loader")
		if err != nil {
			return err
		}
		l.f.at(fn, 1506, 65)
		cascadedLoader, err := l.method(esmLoader, "getOrInitializeCascadedLoader")
		if err != nil {
			return err
		}
		l.f.at(fn, 1507, 21)
		isMain, err := goutil.Get(r, mod, l.kIsMain)
		if err != nil {
			return err
		}
		if isMain.ToBoolean() {
			return l.runMainESM(filename)
		}
		l.f.at(fn, 1516, 23)
		parent, err := goutil.Get(r, mod, l.kModuleParent)
		if err != nil {
			return err
		}
		if l.requireModuleWarningMode.IsNullish() {
			l.f.at(fn, 1518, 34)
			mode, err := r.ToValue(builtin.OptionValue("--trace-require-module"))
			if err != nil {
				return err
			}
			l.requireModuleWarningMode = mode.Keep()
		}
		if l.requireModuleWarningMode.ToBoolean() {
			if err := l.requireModuleWarning(mod, parent); err != nil {
				return err
			}
		}
		l.f.at(fn, 1565, 24)
		res, err := l.method(cascadedLoader, "importSyncForRequire", mod, filename, source, isMain, parent)
		if err != nil {
			return err
		}
		l.f.at(fn, 1562, 11)
		wrap, err := goutil.Destructure(r, res, "wrap", "cascadedLoader.importSyncForRequire(...)")
		if err != nil {
			return err
		}
		namespace, err := res.Get("namespace")
		if err != nil {
			return err
		}
		hasOwn := func(col int, key string) (bool, error) {
			l.f.at(fn, 1607, col)
			v, err := l.primordial("ObjectHasOwn", namespace, l.str(key))
			return v.ToBoolean(), err
		}
		own, err := hasOwn(9, "module.exports")
		if err != nil {
			return err
		}
		if own {
			l.f.at(fn, 1608, 30)
			exports, err := goutil.Get(r, namespace, l.str("module.exports"))
			if err != nil {
				return err
			}
			l.f.at(fn, 1608, 19)
			return l.set(mod, l.kExports, exports)
		}
		l.f.at(fn, 1609, 17)
		hasDefault, err := l.primordial("ObjectHasOwn", namespace, l.str("default"))
		if err != nil {
			return err
		}
		plain := !hasDefault.ToBoolean()
		if !plain {
			l.f.at(fn, 1609, 55)
			esModule, err := l.primordial("ObjectHasOwn", namespace, l.str("__esModule"))
			if err != nil {
				return err
			}
			plain = esModule.ToBoolean()
		}
		if plain {
			l.f.at(fn, 1610, 19)
			return l.set(mod, l.kExports, namespace)
		}
		l.f.at(fn, 1612, 21)
		facade, err := r.Call(l.moduleFacade, js.Value{}, wrap)
		if err != nil {
			return err
		}
		l.f.at(fn, 1612, 19)
		return l.set(mod, l.kExports, facade)
	})
}

// runMainESM is loadESMFromCJS for the main module: run through the ESM loader, with no
// process.mainModule.
func (l *cjsMod) runMainESM(filename js.Value) error {
	const fn = "loadESMFromCJS"
	r := l.r
	l.f.at(fn, 1509, 5)
	runMain, err := builtin.Require(r, "internal/modules/run_main")
	if err != nil {
		return err
	}
	main, err := r.NewScopedFunction("", func(c js.FunctionCall) (js.Value, error) {
		var out js.Value
		err := l.f.in("", 1510, 23, func() error {
			url, err := r.Call(l.pathToFileURL, js.Value{}, filename)
			if err != nil {
				return err
			}
			l.f.at("", 1510, 47)
			href, err := goutil.Get(r, url, l.str("href"))
			if err != nil {
				return err
			}
			opts, err := r.NewObjectWithPrototype(l.m.null)
			if err != nil {
				return err
			}
			l.f.at("", 1511, 29)
			out, err = l.method(c.Argument(0), "import", href, js.Value{}, opts, l.bool(true))
			return err
		})
		return out, err
	})
	if err != nil {
		return err
	}
	l.f.at(fn, 1509, 42)
	if _, err := l.method(runMain, "runEntryPointWithESMLoader", main); err != nil {
		return err
	}
	l.f.at(fn, 1514, 5)
	return l.process.DefineDataProperty("mainModule", js.Value{}, true, true, true)
}

// requireModuleWarning is loadESMFromCJS's warning of a require() of an ES module under
// --trace-require-module.
func (l *cjsMod) requireModuleWarning(mod, parent js.Value) error {
	const fn = "loadESMFromCJS"
	r := l.r
	emit := true
	if isString(l.requireModuleWarningMode, "no-node-modules") {
		emit = false
		if parent.ToBoolean() {
			l.f.at(fn, 1524, 58)
			filename, err := l.get(parent, l.kFilename)
			if err != nil {
				return err
			}
			l.f.at(fn, 1524, 32)
			under, err := r.Call(l.isUnderNodeModules, js.Value{}, filename)
			if err != nil {
				return err
			}
			emit = !under.ToBoolean()
		} else {
			byESM, err := goutil.Get(r, mod, l.kIsCachedByESMLoader)
			if err != nil {
				return err
			}
			if byESM.ToBoolean() {
				l.f.at(fn, 1530, 32)
				inside, err := r.Call(l.isInsideNodeModules, js.Value{}, l.num(100), l.bool(true))
				if err != nil {
					return err
				}
				emit = !inside.ToBoolean()
			}
		}
	}
	if !emit {
		return nil
	}
	var prefix js.Value
	if parent.ToBoolean() {
		l.f.at(fn, 1539, 29)
		from, err := l.get(parent, l.kFilename)
		if err != nil {
			return err
		}
		if !from.ToBoolean() {
			l.f.at(fn, 1539, 48)
			if from, err = l.get(parent, l.kID); err != nil {
				return err
			}
		}
		l.f.at(fn, 1541, 26)
		to, err := l.get(mod, l.kID)
		if err != nil {
			return err
		}
		if !to.ToBoolean() {
			l.f.at(fn, 1541, 36)
			if to, err = l.get(mod, l.kFilename); err != nil {
				return err
			}
		}
		switch {
		case isString(from, "internal/preload"):
			from = l.str("--require")
		case isString(from, "<repl>"):
			from = l.str("The REPL")
		case isString(from, "."):
			from = l.str("The entry point")
		case from.ToBoolean():
			if from, err = goutil.Add(r, l.str("CommonJS module "), from); err != nil {
				return err
			}
		}
		if from.ToBoolean() && to.ToBoolean() {
			s, err := goutil.Add(r, from, l.str(" is loading ES Module "))
			if err == nil {
				if s, err = goutil.Add(r, s, to); err == nil {
					s, err = goutil.Add(r, s, l.str(" using require().\n"))
				}
			}
			if err != nil {
				return err
			}
			prefix = s
		}
	}
	l.f.at(fn, 1558, 41)
	req, err := parent.Get("require")
	if err != nil {
		return err
	}
	l.f.at(fn, 1555, 9)
	if _, err := r.Call(l.emitExperimentalWarning, js.Value{}, l.str("Support for loading ES Module in require()"), prefix, js.Value{}, req); err != nil {
		return err
	}
	l.requireModuleWarningMode = l.bool(true)
	return nil
}

// wrapSafeCall is the exported wrapSafe(filename, content, cjsModuleInstance, format).
func (l *cjsMod) wrapSafeCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("wrapSafe", 1666, 18, c.This, l.wrapSafeFn, func() (err error) {
		out, err = l.wrapSafeBody(c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		return err
	})
	return out, err
}

// wrapSafe is node's wrapSafe(filename, content, cjsModuleInstance, format), plainly called: the
// module's source compiled as the function its code runs in, through Module.wrap once a program
// patched it.
func (l *cjsMod) wrapSafe(filename, content, mod, format js.Value) (js.Value, error) {
	var out js.Value
	err := l.f.in("wrapSafe", 1666, 18, func() (err error) {
		out, err = l.wrapSafeBody(filename, content, mod, format)
		return err
	})
	return out, err
}

func (l *cjsMod) wrapSafeBody(filename, content, mod, format js.Value) (js.Value, error) {
	const fn = "wrapSafe"
	r := l.r
	if isString(format, "module") {
		l.f.at(fn, 1625, 3)
		return js.Value{}, l.assertion(l.str("ESM should be handled in loadESMFromCJS()"))
	}
	if l.patched {
		return l.wrapPatched(filename, content, mod)
	}
	detect := false
	if !isString(format, "commonjs") {
		l.f.at(fn, 1657, 28)
		isMain, err := mod.Get(l.kIsMain.String())
		if !mod.IsNullish() {
			isMain, err = goutil.Get(r, mod, l.kIsMain)
		}
		if err != nil {
			return js.Value{}, err
		}
		flag := "--experimental-require-module"
		if isMain.ToBoolean() {
			flag = "--experimental-detect-module"
		}
		detect, _ = builtin.OptionValue(flag).(bool)
	}
	l.f.at(fn, 1666, 18)
	result, err := r.Call(l.compileForCJS, js.Value{}, content, filename, l.bool(false), l.bool(detect))
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1669, 14)
	url, err := goutil.Get(r, result, l.str("sourceMapURL"))
	if err != nil {
		return js.Value{}, err
	}
	if url.ToBoolean() {
		l.f.at(fn, 1670, 88)
		if url, err = goutil.Get(r, result, l.str("sourceMapURL")); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1670, 5)
		if err := l.cacheSourceMap(filename, content, mod, url); err != nil {
			return js.Value{}, err
		}
	}
	return result, nil
}

// cacheSourceMap is maybeCacheSourceMap(filename, content, cjsModuleInstance, false, undefined,
// sourceMapURL).
func (l *cjsMod) cacheSourceMap(filename, content, mod, url js.Value) error {
	cache, err := builtin.Require(l.r, "internal/source_map/source_map_cache")
	if err != nil {
		return err
	}
	maybe, err := cache.Get("maybeCacheSourceMap")
	if err != nil {
		return err
	}
	_, err = l.r.Call(maybe, js.Value{}, filename, content, mod, l.bool(false), js.Value{}, url)
	return err
}

// wrapPatched is wrapSafe once Module.wrap or Module.wrapper changed: Module.wrap(content) run as a
// script whose value is the function.
func (l *cjsMod) wrapPatched(filename, content, mod js.Value) (js.Value, error) {
	const fn = "wrapSafe"
	r := l.r
	l.f.at(fn, 1629, 28)
	wrapped, err := l.method(l.module, "wrap", content)
	if err != nil {
		return js.Value{}, err
	}
	vm, err := builtin.Require(r, "internal/vm")
	if err != nil {
		return js.Value{}, err
	}
	makeScript, err := vm.Get("makeContextifyScript")
	if err != nil {
		return js.Value{}, err
	}
	runScript, err := vm.Get("runScriptInThisContext")
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1630, 20)
	script, err := r.Call(makeScript, js.Value{}, wrapped, filename, l.num(0), l.num(0), js.Value{}, l.bool(false), js.Value{},
		l.dynamicImportDefault, l.dynamicImportDefault)
	if err != nil {
		return js.Value{}, err
	}
	l.f.at(fn, 1643, 11)
	url, err := goutil.Destructure(r, script, "sourceMapURL", "script")
	if err != nil {
		return js.Value{}, err
	}
	if url.ToBoolean() {
		l.f.at(fn, 1645, 7)
		if err := l.cacheSourceMap(filename, content, mod, url); err != nil {
			return js.Value{}, err
		}
	}
	l.f.at(fn, 1650, 17)
	function, err := r.Call(runScript, js.Value{}, script, l.bool(true), l.bool(false))
	if err != nil {
		return js.Value{}, err
	}
	out, err := r.NewObjectWithPrototype(l.m.null)
	if err != nil {
		return js.Value{}, err
	}
	if err := out.Set("function", function); err != nil {
		return js.Value{}, err
	}
	return out, out.Set("sourceMapURL", url)
}

// protoCompile is Module.prototype._compile(content, filename, format): the module's code run in
// its wrapper with exports, require, module, __filename and __dirname; an ES module's through
// loadESMFromCJS.
func (l *cjsMod) protoCompile(c js.FunctionCall) (js.Value, error) {
	const fn = "_compile"
	return l.call(fn, 1708, 20, c, l.protoCompileFn, func() (js.Value, error) {
		r := l.r
		this, content, filename, format := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
		if format.IsString() {
			switch f := format.String(); f {
			case "commonjs-typescript", "module-typescript", "typescript":
				l.f.at(fn, 1686, 15)
				var err error
				if content, err = r.Call(l.stripTSModuleTypes, js.Value{}, content, filename); err != nil {
					return js.Value{}, err
				}
				switch f {
				case "commonjs-typescript":
					format = l.str("commonjs")
				case "module-typescript":
					format = l.str("module")
				default:
					format = js.Value{}
				}
			}
		}
		var wrapper js.Value
		if !isString(format, "module") {
			l.f.at(fn, 1708, 20)
			result, err := l.wrapSafe(filename, content, this, format)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1709, 30)
			if wrapper, err = goutil.Get(r, result, l.str("function")); err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1710, 16)
			esm, err := goutil.Get(r, result, l.str("canParseAsESM"))
			if err != nil {
				return js.Value{}, err
			}
			if esm.ToBoolean() {
				format = l.str("module")
			}
		}
		if isString(format, "module") {
			l.f.at(fn, 1716, 5)
			return js.Value{}, l.loadESMFromCJS(this, filename, content)
		}
		l.f.at(fn, 1720, 22)
		dirname, err := l.dirname(filename)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1721, 19)
		require, err := r.Call(l.makeRequireFunction, js.Value{}, this, js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1723, 24)
		exports, err := l.get(this, l.kExports)
		if err != nil {
			return js.Value{}, err
		}
		if l.requireDepth == 0 {
			l.statCache = map[string]float64{}
		}
		l.f.at(fn, 1727, 3)
		if _, err := r.Call(l.setStartedCJS, js.Value{}); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1728, 22)
		if err := goutil.Set(r, this, l.kIsExecuting, l.bool(true)); err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1729, 11)
		isMain, err := goutil.Get(r, this, l.kIsMain)
		if err != nil {
			return js.Value{}, err
		}
		var result js.Value
		if brk, _ := builtin.OptionValue("--inspect-brk").(bool); isMain.ToBoolean() && brk {
			inspector, err := builtin.Binding(r, "inspector")
			if err != nil {
				return js.Value{}, err
			}
			pause, err := inspector.Get("callAndPauseOnStart")
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1731, 14)
			if result, err = r.Call(pause, js.Value{}, wrapper, exports, exports, require, this, filename, dirname); err != nil {
				return js.Value{}, err
			}
		} else {
			l.f.at(fn, 1734, 14)
			if !wrapper.IsFunction() {
				args, err := r.NewArray(exports, require, this, filename, dirname)
				if err != nil {
					return js.Value{}, err
				}
				return l.primordial("ReflectApply", wrapper, exports, args)
			}
			if result, err = r.Call(wrapper, exports, exports, require, this, filename, dirname); err != nil {
				return js.Value{}, err
			}
		}
		l.f.at(fn, 1737, 22)
		if err := goutil.Set(r, this, l.kIsExecuting, l.bool(false)); err != nil {
			return js.Value{}, err
		}
		if l.requireDepth == 0 {
			l.statCache = nil
		}
		return result, nil
	})
}

// loadSourceCall is the exported loadSourceForCJSWithHooks(mod, filename, formatFromNode).
func (l *cjsMod) loadSourceCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := l.f.method("loadSource", 1751, 10, c.This, l.loadSourceFn, func() error {
		source, format, err := l.loadSourceBody(c.Argument(0), c.Argument(1), c.Argument(2))
		if err != nil {
			return err
		}
		out, err = l.sourceObject(source, format)
		return err
	})
	return out, err
}

// sourceObject is { source, format }.
func (l *cjsMod) sourceObject(source, format js.Value) (js.Value, error) {
	o, err := l.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("source", source); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("format", format)
}

// loadSource is node's loadSource(mod, filename, formatFromNode), plainly called: the module's
// source and format, cached on it, through the load hooks when there are any.
func (l *cjsMod) loadSource(mod, filename, formatFromNode js.Value) (source, format js.Value, err error) {
	err = l.f.in("loadSource", 1751, 10, func() error {
		source, format, err = l.loadSourceBody(mod, filename, formatFromNode)
		return err
	})
	return source, format, err
}

func (l *cjsMod) loadSourceBody(mod, filename, formatFromNode js.Value) (js.Value, js.Value, error) {
	const fn = "loadSource"
	r := l.r
	at := func(line, col int, key js.Value) (js.Value, error) {
		l.f.at(fn, line, col)
		return goutil.Get(r, mod, key)
	}
	f, err := at(1751, 10, l.kFormat)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if f.IsUndefined() {
		l.f.at(fn, 1752, 18)
		if err := goutil.Set(r, mod, l.kFormat, formatFromNode); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	src, err := at(1755, 10, l.kModuleSource)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if !src.IsUndefined() {
		if src, err = at(1756, 25, l.kModuleSource); err != nil {
			return js.Value{}, js.Value{}, err
		}
		f, err := at(1756, 53, l.kFormat)
		return src, f, err
	}
	l.f.at(fn, 1760, 18)
	n, err := l.loadHooks.Get("length")
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if !n.ToBoolean() {
		l.f.at(fn, 1761, 20)
		source, err := l.defaultLoadImpl(filename, formatFromNode)
		return source, formatFromNode, err
	}
	u, err := at(1765, 10, l.kURL)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if u.IsUndefined() {
		l.f.at(fn, 1766, 17)
		url, err := r.Call(l.toURL, js.Value{}, filename)
		if err != nil {
			return js.Value{}, js.Value{}, err
		}
		l.f.at(fn, 1766, 15)
		if err := goutil.Set(r, mod, l.kURL, url); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	url, err := at(1769, 39, l.kURL)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	format, err := at(1769, 50, l.kFormat)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.at(fn, 1769, 95)
	conditions, err := r.Call(l.getCjsConditions, js.Value{})
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	loadURL, err := at(1770, 54, l.kURL)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.at(fn, 1770, 36)
	defaultLoad, err := l.getDefaultLoad(loadURL, filename)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.at(fn, 1769, 22)
	result, err := r.Call(l.loadWithHooks, js.Value{}, url, format, js.Value{}, conditions, defaultLoad)
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.at(fn, 1773, 18)
	resultFormat, err := goutil.Get(r, result, l.str("format"))
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if !resultFormat.IsUndefined() {
		l.f.at(fn, 1774, 31)
		if resultFormat, err = goutil.Get(r, result, l.str("format")); err != nil {
			return js.Value{}, js.Value{}, err
		}
		l.f.at(fn, 1774, 18)
		if err := goutil.Set(r, mod, l.kFormat, resultFormat); err != nil {
			return js.Value{}, js.Value{}, err
		}
	}
	l.f.at(fn, 1776, 35)
	source, err := goutil.Get(r, result, l.str("source"))
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.at(fn, 1776, 22)
	if err := goutil.Set(r, mod, l.kModuleSource, source); err != nil {
		return js.Value{}, js.Value{}, err
	}
	if source, err = at(1777, 23, l.kModuleSource); err != nil {
		return js.Value{}, js.Value{}, err
	}
	f, err = at(1777, 51, l.kFormat)
	return source, f, err
}

// compileLoaded is mod._compile(source, filename, format), a TypeScript or .js handler's last step.
func (l *cjsMod) compileLoaded(fn string, line, col int, mod, source, filename, format js.Value) error {
	l.f.at(fn, line, col)
	_, err := l.method(mod, "_compile", source, filename, format)
	return err
}

// loadTypeScript is loadMTS and loadCTS: the source as format, then compiled.
func (l *cjsMod) loadTypeScript(fn string, line int, c js.FunctionCall, callee js.Value, format string) (js.Value, error) {
	return l.call(fn, line, 22, c, callee, func() (js.Value, error) {
		mod, filename := c.Argument(0), c.Argument(1)
		source, f, err := l.loadSource(mod, filename, l.str(format))
		if err != nil {
			return js.Value{}, err
		}
		col := 7
		if fn == "loadCTS" {
			col = 10
		}
		return js.Value{}, l.compileLoaded(fn, line+1, col, mod, source, filename, f)
	})
}

// loadMTS is the handler of .mts files.
func (l *cjsMod) loadMTS(c js.FunctionCall) (js.Value, error) {
	return l.loadTypeScript("loadMTS", 1786, c, l.loadMTSFn, "module-typescript")
}

// loadCTS is the handler of .cts files.
func (l *cjsMod) loadCTS(c js.FunctionCall) (js.Value, error) {
	return l.loadTypeScript("loadCTS", 1796, c, l.loadCTSFn, "commonjs-typescript")
}

// packageType is pkg?.data.type of the nearest package.json's reader result.
func (l *cjsMod) packageType(fn string, line, dataCol, typeCol int, pkg js.Value) (js.Value, error) {
	if pkg.IsNullish() {
		return js.Value{}, nil
	}
	return l.pkgField(pkg, "type", dataCol, typeCol, fn, line)
}

// loadTS is the handler of .ts files: TypeScript of the format its package.json's type gives.
func (l *cjsMod) loadTS(c js.FunctionCall) (js.Value, error) {
	const fn = "loadTS"
	return l.call(fn, 1806, 33, c, l.loadTSFn, func() (js.Value, error) {
		r := l.r
		module, filename := c.Argument(0), c.Argument(1)
		pkg, err := l.method(l.pjson, "getNearestParentPackageJSON", filename)
		if err != nil {
			return js.Value{}, err
		}
		typ, err := l.packageType(fn, 1807, 30, 35, pkg)
		if err != nil {
			return js.Value{}, err
		}
		format := "typescript"
		switch {
		case isString(typ, "module"):
			format = "module-typescript"
		case isString(typ, "commonjs"):
			format = "commonjs-typescript"
		}
		l.f.at(fn, 1817, 22)
		source, loaded, err := l.loadSource(module, filename, l.str(format))
		if err != nil {
			return js.Value{}, err
		}
		if requireModule, _ := builtin.OptionValue("--experimental-require-module").(bool); isString(typ, "module") && !requireModule {
			l.f.at(fn, 1821, 17)
			e, err := l.getRequireESMError(module, pkg, source, filename)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1822, 5)
			return js.Value{}, r.Throw(e)
		}
		l.f.at(fn, 1825, 19)
		if err := goutil.Set(r, module, l.kFormat, loaded); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, l.compileLoaded(fn, 1826, 10, module, source, filename, loaded)
	})
}

var errLineRe = regexp.MustCompile(`(\d+):(\d+)\)`)

// reconstructErrorStack is node's reconstructErrorStack(err, parentPath, parentSource): the arrow
// message of err pointing at the require in the parent's source.
func (l *cjsMod) reconstructErrorStack(e, parentPath, parentSource js.Value) error {
	const fn = "reconstructErrorStack"
	return l.f.in(fn, 1831, 30, func() error {
		r := l.r
		stack, err := goutil.Get(r, e, l.str("stack"))
		if err != nil {
			return err
		}
		if !stack.IsString() {
			l.f.at(fn, 1831, 37)
			if _, err := l.primordial("StringPrototypeIndexOf", stack, l.str("    at ")); err != nil {
				return err
			}
		}
		s, err := stack.ToString()
		if err != nil {
			return err
		}
		if i := strings.Index(s, "    at "); i >= 0 {
			s = s[i:]
		} else {
			s = s[len(s)-1:]
		}
		errLine, _, _ := strings.Cut(s, "\n")
		m := errLineRe.FindStringSubmatch(errLine)
		if m == nil {
			return nil
		}
		line, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2])
		src, err := parentSource.ToString()
		if err != nil {
			return err
		}
		lines := strings.SplitN(src, "\n", line+1)
		srcLine := "undefined"
		if line >= 1 && line <= len(lines) {
			srcLine = lines[line-1]
		}
		if col < 1 {
			l.f.at(fn, 1837, 57)
			_, err := l.primordial("StringPrototypeRepeat", l.str(" "), l.num(float64(col-1)))
			return err
		}
		p, err := parentPath.ToString()
		if err != nil {
			return err
		}
		frame := p + ":" + m[1] + "\n" + srcLine + "\n" + strings.Repeat(" ", col-1) + "^\n"
		errors, err := builtin.Require(r, "internal/errors")
		if err != nil {
			return err
		}
		l.f.at(fn, 1838, 5)
		_, err = l.method(errors, "setArrowMessage", e, l.str(frame))
		return err
	})
}

// getRequireESMError is node's getRequireESMError(mod, pkg, content, filename): ERR_REQUIRE_ESM for
// a require of an ES module with require(esm) off, its arrow at the parent's require.
func (l *cjsMod) getRequireESMError(mod, pkg, content, filename js.Value) (js.Value, error) {
	const fn = "getRequireESMError"
	return l.in(fn, 1852, 21, func() (js.Value, error) {
		r := l.r
		parent, err := goutil.Get(r, mod, l.kModuleParent)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1853, 30)
		parentPath, err := parent.Get("filename")
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1854, 32)
		pjsonPath, err := pkg.Get("path")
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1855, 19)
		usesESM, err := r.Call(l.containsESM, js.Value{}, content, filename)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1856, 15)
		e, err := nerrors.New(r, "", "ERR_REQUIRE_ESM", filename, usesESM, parentPath, pjsonPath)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1859, 31)
		cache, err := l.module.GetProp(l.kCache)
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1859, 37)
		parentModule, err := goutil.Get(r, cache, parentPath)
		if err != nil || !parentModule.ToBoolean() {
			return e, err
		}
		l.f.at(fn, 1863, 35)
		parentSource, _, err := l.loadSource(parentModule, parentPath, js.Value{})
		if err != nil {
			if _, ok := thrown(err); !ok {
				return js.Value{}, err
			}
			parentSource = js.Value{}
		}
		if parentSource.ToBoolean() {
			l.f.at(fn, 1869, 7)
			if err := l.reconstructErrorStack(e, parentPath, parentSource); err != nil {
				return js.Value{}, err
			}
		}
		return e, nil
	})
}

// extensionHandlers are Module._extensions' .js, .json and .node.
func (l *cjsMod) extensionHandlers() error {
	exts, err := l.module.GetProp(l.kExtensions)
	if err != nil {
		return err
	}
	for _, h := range []struct {
		dst *js.Value
		ext string
		fn  js.Func
	}{{&l.loadJSFn, ".js", l.loadJS}, {&l.loadJSONFn, ".json", l.loadJSON}, {&l.loadNodeFn, ".node", l.loadNode}} {
		if *h.dst, err = goutil.ScopedFunction(l.r, "", 2, h.fn); err != nil {
			return err
		}
		if err := exts.Set(h.ext, *h.dst); err != nil {
			return err
		}
	}
	return nil
}

// loadJS is Module._extensions['.js'](module, filename): CommonJS, or an ES module by its extension
// or its package.json's type.
func (l *cjsMod) loadJS(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._extensions['.js'], anonymous
	return l.call(fn, 1882, 7, c, l.loadJSFn, func() (js.Value, error) {
		r := l.r
		module, filename := c.Argument(0), c.Argument(1)
		var format, pkg js.Value
		cjs, err := l.endsWith(filename, ".cjs")
		if err != nil {
			return js.Value{}, err
		}
		if cjs {
			format = l.str("commonjs")
		} else {
			l.f.at(fn, 1884, 14)
			mjs, err := l.endsWith(filename, ".mjs")
			if err != nil {
				return js.Value{}, err
			}
			if mjs {
				format = l.str("module")
			} else {
				l.f.at(fn, 1886, 14)
				js_, err := l.endsWith(filename, ".js")
				if err != nil {
					return js.Value{}, err
				}
				if js_ {
					l.f.at(fn, 1887, 29)
					if pkg, err = l.method(l.pjson, "getNearestParentPackageJSON", filename); err != nil {
						return js.Value{}, err
					}
					typ, err := l.packageType(fn, 1888, 32, 37, pkg)
					if err != nil {
						return js.Value{}, err
					}
					if isString(typ, "module") || isString(typ, "commonjs") || !typ.ToBoolean() {
						format = typ
					}
				}
			}
		}
		l.f.at(fn, 1893, 44)
		source, loaded, err := l.loadSource(module, filename, format)
		if err != nil {
			return js.Value{}, err
		}
		if requireModule, _ := builtin.OptionValue("--experimental-require-module").(bool); isString(loaded, "module") && !requireModule {
			l.f.at(fn, 1896, 17)
			e, err := l.getRequireESMError(module, pkg, source, filename)
			if err != nil {
				return js.Value{}, err
			}
			l.f.at(fn, 1897, 5)
			return js.Value{}, r.Throw(e)
		}
		return js.Value{}, l.compileLoaded(fn, 1899, 10, module, source, filename, loaded)
	})
}

// loadJSON is Module._extensions['.json'](module, filename): the parsed file as module.exports, a
// parse error's message prefixed by the file.
func (l *cjsMod) loadJSON(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._extensions['.json'], anonymous
	return l.call(fn, 1908, 31, c, l.loadJSONFn, func() (js.Value, error) {
		r := l.r
		module, filename := c.Argument(0), c.Argument(1)
		content, _, err := l.loadSource(module, filename, l.str("json"))
		if err != nil {
			return js.Value{}, err
		}
		err = func() error {
			l.f.at(fn, 1911, 49)
			stripped, err := r.Call(l.stripBOM, js.Value{}, content)
			if err != nil {
				return err
			}
			l.f.at(fn, 1911, 39)
			parsed, err := r.Call(l.m.jsonParse, js.Value{}, stripped)
			if err != nil {
				return err
			}
			l.f.at(fn, 1911, 5)
			if !module.IsObject() {
				return r.ThrowTypeError("Object.defineProperty called on non-object")
			}
			return module.DefineDataProperty("exports", parsed, true, true, true)
		}()
		if err == nil {
			return js.Value{}, nil
		}
		e, ok := thrown(err)
		if !ok {
			return js.Value{}, err
		}
		l.f.at(fn, 1913, 41)
		msg, gerr := goutil.Get(r, e, l.str("message"))
		if gerr != nil {
			return js.Value{}, gerr
		}
		prefixed, gerr := goutil.Add(r, filename, l.str(": "))
		if gerr == nil {
			prefixed, gerr = goutil.Add(r, prefixed, msg)
		}
		if gerr != nil {
			return js.Value{}, gerr
		}
		l.f.at(fn, 1913, 17)
		if gerr := goutil.Set(r, e, l.str("message"), prefixed); gerr != nil {
			return js.Value{}, gerr
		}
		l.f.at(fn, 1914, 5)
		return js.Value{}, err
	})
}

// loadNode is Module._extensions['.node'](module, filename): process.dlopen of the addon.
func (l *cjsMod) loadNode(c js.FunctionCall) (js.Value, error) {
	const fn = "" // Module._extensions['.node'], anonymous
	return l.call(fn, 1925, 38, c, l.loadNodeFn, func() (js.Value, error) {
		p, err := l.m.path.ToNamespacedPath(c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		l.f.at(fn, 1925, 18)
		return l.method(l.process, "dlopen", c.Argument(0), p)
	})
}
