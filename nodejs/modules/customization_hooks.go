package modules

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

const hooksScript = "node:internal/modules/customization_hooks"

func init() { register("internal/modules/customization_hooks", (*mod).hooksExports) }

// hooksMod is internal/modules/customization_hooks: the hooks module.registerHooks adds, and the
// chains of them resolveWithHooks and loadWithHooks run. The lists of hooks are the JS arrays node
// exports, which the loaders read and code with node's internals may change.
type hooksMod struct {
	m     *mod
	f     *frames
	debug *builtin.Debug

	resolveHooks, loadHooks js.Value
	hookID                  js.Value // kModuleHooksIdKey
	nextHookID              int

	hooksClass, resolveContext, loadContext js.Value

	// what node's module took when it loaded
	builtinModule, isAbsolute, pathToFileURL, fileURLToPath js.Value
	push, splice, findIndex, assign, freeze, startsWith     js.Value

	decoder js.Value // a TextDecoder, made for the first buffer a load hook returns

	stepT, findT                                                  *js.FunctionTemplate
	toURLFn, toFilenameFn, loadFn, registerFn, resolveFn, deregFn js.Value
}

// The validation a chain's result gets: validateResolve's or validateLoad's.
const (
	validateResolve = iota
	validateLoad
)

func (m *mod) hooksExports() (js.Value, error) {
	r := m.r
	h := &hooksMod{m: m, f: newFrames(r, hooksScript), debug: builtin.Debuglog(r, "module_hooks")}
	var err error
	if h.resolveHooks, err = r.NewArray(); err != nil {
		return js.Value{}, err
	}
	if h.loadHooks, err = r.NewArray(); err != nil {
		return js.Value{}, err
	}
	if h.hookID, err = r.NewSymbol("kModuleHooksIdKey"); err != nil {
		return js.Value{}, err
	}
	if err := h.loadDeps(); err != nil {
		return js.Value{}, err
	}
	if err := h.classes(); err != nil {
		return js.Value{}, err
	}
	if h.stepT, err = r.NewConstructorTemplate("nextStep", 2, h.nextStep); err != nil {
		return js.Value{}, err
	}
	if h.findT, err = r.NewFunctionTemplate("", 1, h.sameHook); err != nil {
		return js.Value{}, err
	}
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, e := range []struct {
		name   string
		length int
		fn     js.Func
		dst    *js.Value
		v      js.Value
	}{
		{"convertCJSFilenameToURL", 1, h.convertCJSFilenameToURL, &h.toURLFn, js.Value{}},
		{"convertURLToCJSFilename", 1, h.convertURLToCJSFilename, &h.toFilenameFn, js.Value{}},
		{"loadHooks", 0, nil, nil, h.loadHooks},
		{"loadWithHooks", 5, h.loadWithHooks, &h.loadFn, js.Value{}},
		{"registerHooks", 1, h.registerHooks, &h.registerFn, js.Value{}},
		{"resolveHooks", 0, nil, nil, h.resolveHooks},
		{"resolveWithHooks", 5, h.resolveWithHooks, &h.resolveFn, js.Value{}},
	} {
		v := e.v
		if e.fn != nil {
			if v, err = goutil.Function(r, e.name, e.length, e.fn); err != nil {
				return js.Value{}, err
			}
			*e.dst = v
		}
		if err := exports.Set(e.name, v); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

// loadDeps takes what node's module destructures from the modules it requires, and its primordials.
func (h *hooksMod) loadDeps() error {
	r := h.m.r
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	realm, err := builtin.Require(r, "internal/bootstrap/realm")
	if err != nil {
		return err
	}
	for _, g := range []struct {
		dst  *js.Value
		o    js.Value
		name string
	}{
		{&h.push, prim, "ArrayPrototypePush"},
		{&h.splice, prim, "ArrayPrototypeSplice"},
		{&h.findIndex, prim, "ArrayPrototypeFindIndex"},
		{&h.assign, prim, "ObjectAssign"},
		{&h.freeze, prim, "ObjectFreeze"},
		{&h.startsWith, prim, "StringPrototypeStartsWith"},
		{&h.builtinModule, realm, "BuiltinModule"},
		{&h.isAbsolute, h.m.path.Module(), "isAbsolute"},
		{&h.pathToFileURL, h.m.url, "pathToFileURL"},
		{&h.fileURLToPath, h.m.url, "fileURLToPath"},
	} {
		if *g.dst, err = g.o.Get(g.name); err != nil {
			return err
		}
	}
	return nil
}

// classes makes ModuleHooks, ModuleResolveContext and ModuleLoadContext.
func (h *hooksMod) classes() error {
	r := h.m.r
	var err error
	if h.hooksClass, err = goutil.Class(r, "ModuleHooks", 2, r.NewScopedFunction, h.newHooks); err != nil {
		return err
	}
	proto, err := h.hooksClass.Get("prototype")
	if err != nil {
		return err
	}
	if h.deregFn, err = r.NewScopedMethod("deregister", 0, h.deregister); err != nil {
		return err
	}
	if err := proto.DefineDataProperty("deregister", h.deregFn, true, false, true); err != nil {
		return err
	}
	for _, c := range []struct {
		dst   *js.Value
		name  string
		first string
	}{
		{&h.resolveContext, "ModuleResolveContext", "parentURL"},
		{&h.loadContext, "ModuleLoadContext", "format"},
	} {
		first := c.first
		if *c.dst, err = goutil.Class(r, c.name, 3, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
			for i, k := range [3]string{first, "importAttributes", "conditions"} {
				if err := c.This.Set(k, c.Argument(i)); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func (h *hooksMod) str(s string) js.Value {
	v, _ := h.m.r.ToValue(s)
	return v
}

// newHooks is the constructor of ModuleHooks(resolve, load): a frozen hook with its own id, in the
// lists of the hooks it has.
func (h *hooksMod) newHooks(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	this, resolve, load := c.This, c.Argument(0), c.Argument(1)
	const fn = "ModuleHooks"
	return js.Value{}, h.f.Construct(fn, 73, 20, this, func() error {
		id, err := r.NewSymbol("module-hook-" + strconv.Itoa(h.nextHookID))
		if err != nil {
			return err
		}
		h.nextHookID++
		if err := this.SetKeyValue(h.hookID, id); err != nil {
			return err
		}
		if err := this.Set("resolve", resolve); err != nil {
			return err
		}
		if err := this.Set("load", load); err != nil {
			return err
		}
		for _, l := range []struct {
			hook, list js.Value
			line       int
		}{{resolve, h.resolveHooks, 79}, {load, h.loadHooks, 82}} {
			if !l.hook.ToBoolean() {
				continue
			}
			h.f.ConstructAt(fn, l.line, 7)
			if _, err := r.Call(h.push, js.Value{}, l.list, this); err != nil {
				return err
			}
		}
		h.f.ConstructAt(fn, 85, 5)
		_, err = r.Call(h.freeze, js.Value{}, this)
		return err
	})
}

// deregister is ModuleHooks.prototype.deregister(): the hook out of the lists it is in.
func (h *hooksMod) deregister(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	const fn = "deregister"
	return js.Value{}, h.f.Method(fn, 95, 20, c.This, h.deregFn, func() error {
		id, err := goutil.Get(r, c.This, h.hookID)
		if err != nil {
			return err
		}
		for _, l := range []struct {
			list                      js.Value
			line, find, arrow, splice int
		}{{h.resolveHooks, 96, 17, 69, 7}, {h.loadHooks, 100, 13, 62, 7}} {
			data, err := r.NewArray(id, r.Number(float64(l.line)), r.Number(float64(l.arrow)))
			if err != nil {
				return err
			}
			same, err := h.findT.New(data)
			if err != nil {
				return err
			}
			h.f.At(fn, l.line, l.find)
			index, err := r.Call(h.findIndex, js.Value{}, l.list, same)
			if err != nil {
				return err
			}
			if index.StrictEquals(r.Number(-1)) {
				continue
			}
			h.f.At(fn, l.line+2, l.splice)
			if _, err := r.Call(h.splice, js.Value{}, l.list, index, r.Number(1)); err != nil {
				return err
			}
		}
		return nil
	})
}

// sameHook is deregister's (hook) => hook[hookId] === id; its data is id and where the arrow is.
func (h *hooksMod) sameHook(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	id, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	line, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	col, err := c.Data.GetIndex(2)
	if err != nil {
		return js.Value{}, err
	}
	l, _ := line.ToInteger()
	k, _ := col.ToInteger()
	var out js.Value
	err = h.f.In("", int(l), int(k), func() error {
		v, err := goutil.Get(r, c.Argument(0), h.hookID)
		out = r.Bool(v.StrictEquals(id))
		return err
	})
	return out, err
}

// registerHooks is node's registerHooks(hooks): a ModuleHooks of hooks' resolve and load.
func (h *hooksMod) registerHooks(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	const fn = "registerHooks"
	var out js.Value
	err := h.f.Method(fn, 113, 11, c.This, h.registerFn, func() error {
		hooks := c.Argument(0)
		resolve, err := goutil.Destructure(r, hooks, "resolve", "hooks")
		if err != nil {
			return err
		}
		load, err := hooks.Get("load")
		if err != nil {
			return err
		}
		for _, v := range []struct {
			hook js.Value
			name string
			line int
		}{{resolve, "hooks.resolve", 115}, {load, "hooks.load", 118}} {
			if !v.hook.ToBoolean() {
				continue
			}
			h.f.At(fn, v.line, 5)
			if _, err := util.Validate(r, util.ValidateFunction, v.hook, h.str(v.name)); err != nil {
				return err
			}
		}
		h.f.At(fn, 120, 10)
		out, err = r.New(h.hooksClass, resolve, load)
		return err
	})
	return out, err
}

// normalize is BuiltinModule.normalizeRequirableId(id).
func (h *hooksMod) normalize(id js.Value) (js.Value, error) {
	normalize, err := h.builtinModule.Get("normalizeRequirableId")
	if err != nil {
		return js.Value{}, err
	}
	return h.m.r.Call(normalize, h.builtinModule, id)
}

// hasPrefix is StringPrototypeStartsWith(s, prefix).
func (h *hooksMod) hasPrefix(s js.Value, prefix string) (bool, error) {
	if s.IsString() {
		return strings.HasPrefix(s.String(), prefix), nil
	}
	v, err := h.m.r.Call(h.startsWith, js.Value{}, s, h.str(prefix))
	return v.ToBoolean(), err
}

// convertCJSFilenameToURL is node's convertCJSFilenameToURL(filename): a builtin's node: URL, an
// absolute path's file URL, anything else as it is.
func (h *hooksMod) convertCJSFilenameToURL(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	const fn = "convertCJSFilenameToURL"
	var out js.Value
	err := h.f.Method(fn, 129, 35, c.This, h.toURLFn, func() error {
		filename := c.Argument(0)
		out = filename
		if !filename.ToBoolean() {
			return nil
		}
		id, err := h.normalize(filename)
		if err != nil {
			return err
		}
		if id.ToBoolean() {
			s, err := id.ToString()
			if err != nil {
				return err
			}
			out, err = r.ToValue("node:" + s)
			return err
		}
		h.f.At(fn, 135, 7)
		abs, err := r.Call(h.isAbsolute, js.Value{}, filename)
		if err != nil || !abs.ToBoolean() {
			return err
		}
		h.f.At(fn, 136, 12)
		u, err := r.Call(h.pathToFileURL, js.Value{}, filename)
		if err != nil {
			return err
		}
		h.f.At(fn, 136, 36)
		out, err = u.Get("href")
		return err
	})
	return out, err
}

// convertURLToCJSFilename is node's convertURLToCJSFilename(url): a builtin's id, a file URL's
// path, anything else as it is.
func (h *hooksMod) convertURLToCJSFilename(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	const fn = "convertURLToCJSFilename"
	var out js.Value
	err := h.f.Method(fn, 147, 35, c.This, h.toFilenameFn, func() error {
		url := c.Argument(0)
		out = url
		if !url.ToBoolean() {
			return nil
		}
		id, err := h.normalize(url)
		if err != nil {
			return err
		}
		if id.ToBoolean() {
			out = id
			return nil
		}
		h.f.At(fn, 151, 7)
		file, err := h.hasPrefix(url, "file://")
		if err != nil || !file {
			return err
		}
		h.f.At(fn, 152, 12)
		out, err = r.Call(h.fileURLToPath, js.Value{}, url)
		return err
	})
	return out, err
}

// buildHooks is node's buildHooks(hooks, name, defaultStep, validate, mergedContext): the last step
// of the chain, in which each hook's next is the step of the hook added before it, and the first
// hook's the default step.
func (h *hooksMod) buildHooks(hooks js.Value, name string, validate int, defaultStep, merged js.Value) (js.Value, error) {
	r := h.m.r
	const fn = "buildHooks"
	var last js.Value
	err := h.f.In(fn, 168, 28, func() error {
		n, err := hooks.Length()
		if err != nil {
			return err
		}
		// the chain's lastRunIndex, mergedContext, name and validation
		state, err := r.NewArray(r.Number(float64(n)), merged, h.str(name), r.Number(float64(validate)))
		if err != nil {
			return err
		}
		if last, err = h.wrapHook(state, 0, defaultStep, js.Value{}); err != nil {
			return err
		}
		for i := int64(0); ; i++ {
			if n, err = hooks.Length(); err != nil {
				return err
			}
			if i >= n {
				return nil
			}
			entry, err := hooks.GetIndex(i)
			if err != nil {
				return err
			}
			h.f.At(fn, 195, 49)
			hook, err := goutil.Get(r, entry, h.str(name))
			if err != nil {
				return err
			}
			if last, err = h.wrapHook(state, i+1, hook, last); err != nil {
				return err
			}
		}
	})
	return last, err
}

// wrapHook is node's wrapHook(index, userHookOrDefault, next): a nextStep whose data is the chain's
// state, index, the hook, next, and the step itself.
func (h *hooksMod) wrapHook(state js.Value, index int64, hook, next js.Value) (js.Value, error) {
	r := h.m.r
	data, err := r.NewArray(state, r.Number(float64(index)), hook, next, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	step, err := h.stepT.New(data)
	if err != nil {
		return js.Value{}, err
	}
	return step, data.SetIndex(4, step)
}

// nextStep is a step of a chain, nextStep(arg0, context): the hook (or the default step) run on arg0
// and the chain's context, with context merged into it, and its result validated. A hook that did
// not call next must have said so with shortCircuit: true.
func (h *hooksMod) nextStep(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	var d [5]js.Value
	for i := range d {
		v, err := c.Data.GetIndex(int64(i))
		if err != nil {
			return js.Value{}, err
		}
		d[i] = v
	}
	state, indexV, hook, next, self := d[0], d[1], d[2], d[3], d[4]
	merged, err := state.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	const fn = "nextStep"
	var out js.Value
	err = h.f.Method(fn, 181, 7, c.This, self, func() error {
		arg0, context := c.Argument(0), c.Argument(1)
		if err := state.SetIndex(0, indexV); err != nil {
			return err
		}
		if context.ToBoolean() && !context.StrictEquals(merged) {
			h.f.At(fn, 183, 9)
			if _, err := r.Call(h.assign, js.Value{}, merged, context); err != nil {
				return err
			}
		}
		h.f.At(fn, 185, 26)
		if !hook.IsFunction() {
			return r.ThrowTypeError("userHookOrDefault is not a function")
		}
		result, err := r.Call(hook, js.Value{}, arg0, merged, next)
		if err != nil {
			return err
		}
		lastV, err := state.GetIndex(0)
		if err != nil {
			return err
		}
		last, _ := lastV.ToNumber()
		index, _ := indexV.ToNumber()
		if last > 0 && last == index {
			h.f.At(fn, 186, 69)
			short, err := goutil.Get(r, result, h.str("shortCircuit"))
			if err != nil {
				return err
			}
			if !short.ToBoolean() {
				name, err := state.GetIndex(2)
				if err != nil {
					return err
				}
				h.f.At(fn, 188, 64)
				if short, err = result.Get("shortCircuit"); err != nil {
					return err
				}
				h.f.At(fn, 187, 15)
				return nerrors.ThrowNew(r, "", "ERR_INVALID_RETURN_PROPERTY_VALUE", "true", name, "shortCircuit", short)
			}
		}
		validate, err := state.GetIndex(3)
		if err != nil {
			return err
		}
		h.f.At(fn, 190, 14)
		if k, _ := validate.ToInteger(); k == validateLoad {
			out, err = h.validateLoad(arg0, result)
		} else {
			out, err = h.validateResolve(result)
		}
		return err
	})
	return out, err
}

// returned throws node's ERR_INVALID_RETURN_PROPERTY_VALUE for the property of a hook's result.
func (h *hooksMod) returned(want, hook, prop string, got js.Value) error {
	return nerrors.ThrowNew(h.m.r, "", "ERR_INVALID_RETURN_PROPERTY_VALUE", want, hook, prop, got)
}

// result is { __proto__: null, k0: v0, ... }.
func (h *hooksMod) result(kv ...any) (js.Value, error) {
	o, err := h.m.r.NewObjectWithPrototype(h.m.null)
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// validateResolve is node's validateResolve(specifier, context, result): the result's url, format and
// importAttributes, which must be a string, a string if any, and an object if any.
func (h *hooksMod) validateResolve(result js.Value) (js.Value, error) {
	r := h.m.r
	const fn = "validateResolve"
	var out js.Value
	err := h.f.In(fn, 217, 11, func() error {
		url, err := goutil.Destructure(r, result, "url", "result")
		if err != nil {
			return err
		}
		format, err := result.Get("format")
		if err != nil {
			return err
		}
		attrs, err := result.Get("importAttributes")
		if err != nil {
			return err
		}
		switch {
		case !url.IsString():
			h.f.At(fn, 219, 11)
			return h.returned("a URL string", "resolve", "url", url)
		case format.ToBoolean() && !format.IsString():
			h.f.At(fn, 228, 11)
			return h.returned("a string", "resolve", "format", format)
		case attrs.ToBoolean() && attrs.TypeOf() != "object":
			h.f.At(fn, 237, 11)
			return h.returned("an object", "resolve", "importAttributes", attrs)
		}
		out, err = h.result("url", url, "format", format, "importAttributes", attrs)
		return err
	})
	return out, err
}

// isAnyArrayBuffer is internal/util/types' isAnyArrayBuffer(v).
func (h *hooksMod) isAnyArrayBuffer(v js.Value) bool {
	if !v.IsObject() || v.IsArrayBufferView() {
		return false
	}
	r := h.m.r
	return r.InternalClass(v) == "ArrayBuffer" || r.IsSharedArrayBuffer(v)
}

// validateLoad is node's validateLoad(url, context, result): the result's format and source, which
// must be a string or undefined, and a string or buffer unless url is a builtin's.
func (h *hooksMod) validateLoad(url, result js.Value) (js.Value, error) {
	r := h.m.r
	const fn = "validateLoad"
	var out js.Value
	err := h.f.In(fn, 268, 11, func() error {
		source, err := goutil.Destructure(r, result, "source", "result")
		if err != nil {
			return err
		}
		format, err := result.Get("format")
		if err != nil {
			return err
		}
		h.f.At(fn, 272, 8)
		builtinURL, err := h.hasPrefix(url, "node:")
		if err != nil {
			return err
		}
		if !builtinURL {
			h.f.At(fn, 273, 19)
			again, err := result.Get("source")
			if err != nil {
				return err
			}
			if !again.IsString() && !h.isAnyArrayBuffer(source) && !source.IsArrayBufferView() {
				h.f.At(fn, 276, 11)
				return h.returned("a string, an ArrayBuffer, or a TypedArray", "load", "source", source)
			}
		}
		if !format.IsString() && !format.IsUndefined() {
			h.f.At(fn, 285, 11)
			return h.returned("a string", "load", "format", format)
		}
		out, err = h.result("format", format, "source", source)
		return err
	})
	return out, err
}

// textFormats are the formats whose buffer source loadWithHooks decodes, with undefined.
var textFormats = map[string]bool{
	"module": true, "commonjs": true, "json": true,
	"module-typescript": true, "commonjs-typescript": true, "typescript": true,
}

// withHooks is loadWithHooks' and resolveWithHooks' frame and start: the context, then the default
// step on it when there are no hooks, else the chain run.
func (h *hooksMod) withHooks(c js.FunctionCall, fn string, callee, ctxClass, hooks js.Value, validate int, lines [5][2]int, then func(js.Value) error) (js.Value, error) {
	r := h.m.r
	var out js.Value
	err := h.f.Method(fn, lines[0][0], lines[0][1], c.This, callee, func() error {
		arg0 := c.Argument(0)
		def := c.Argument(4)
		if h.debug.On() {
			args := []js.Value{h.str(fn), arg0, c.Argument(1), c.Argument(2)}
			if validate == validateLoad {
				args = args[:3]
			}
			if err := h.debug.Log(args...); err != nil {
				return err
			}
		}
		h.f.At(fn, lines[1][0], lines[1][1])
		context, err := r.New(ctxClass, c.Argument(1), c.Argument(2), c.Argument(3))
		if err != nil {
			return err
		}
		n, err := hooks.Length()
		if err != nil {
			return err
		}
		if n == 0 {
			h.f.At(fn, lines[2][0], lines[2][1])
			if !def.IsFunction() {
				name := "defaultResolve"
				if validate == validateLoad {
					name = "defaultLoad"
				}
				return r.ThrowTypeError("%s is not a function", name)
			}
			out, err = r.Call(def, js.Value{}, arg0, context)
			return err
		}
		name := "resolve"
		if validate == validateLoad {
			name = "load"
		}
		h.f.At(fn, lines[3][0], lines[3][1])
		runner, err := h.buildHooks(hooks, name, validate, def, context)
		if err != nil {
			return err
		}
		h.f.At(fn, lines[4][0], lines[4][1])
		if out, err = r.Call(runner, js.Value{}, arg0, context); err != nil {
			return err
		}
		if then != nil {
			return then(out)
		}
		return nil
	})
	return out, err
}

// loadWithHooks is node's loadWithHooks(url, originalFormat, importAttributes, conditions,
// defaultLoad): the module's source, through the load hooks; a text format's buffer decoded.
func (h *hooksMod) loadWithHooks(c js.FunctionCall) (js.Value, error) {
	r := h.m.r
	const fn = "loadWithHooks"
	lines := [5][2]int{{340, 3}, {341, 19}, {343, 12}, {346, 18}, {348, 18}}
	return h.withHooks(c, fn, h.loadFn, h.loadContext, h.loadHooks, validateLoad, lines, func(result js.Value) error {
		h.f.At(fn, 349, 11)
		source, err := goutil.Destructure(r, result, "source", "result")
		if err != nil {
			return err
		}
		format, err := result.Get("format")
		if err != nil {
			return err
		}
		if !h.isAnyArrayBuffer(source) && !source.IsArrayBufferView() {
			return nil
		}
		if !format.IsUndefined() && !(format.IsString() && textFormats[format.String()]) {
			return nil
		}
		if !h.decoder.IsObject() {
			h.f.At(fn, 363, 24)
			encoding, err := builtin.Require(r, "internal/encoding")
			if err != nil {
				return err
			}
			ctor, err := encoding.Get("TextDecoder")
			if err != nil {
				return err
			}
			h.f.At(fn, 363, 19)
			d, err := r.New(ctor)
			if err != nil {
				return err
			}
			h.decoder = d.Keep()
		}
		h.f.At(fn, 364, 23)
		decode, err := h.decoder.Get("decode")
		if err != nil {
			return err
		}
		text, err := r.Call(decode, h.decoder, source)
		if err != nil {
			return err
		}
		return result.Set("source", text)
	})
}

// resolveWithHooks is node's resolveWithHooks(specifier, parentURL, importAttributes, conditions,
// defaultResolve): the module's URL and format, through the resolve hooks.
func (h *hooksMod) resolveWithHooks(c js.FunctionCall) (js.Value, error) {
	lines := [5][2]int{{383, 3}, {384, 19}, {386, 12}, {389, 18}, {391, 10}}
	return h.withHooks(c, "resolveWithHooks", h.resolveFn, h.resolveContext, h.resolveHooks, validateResolve, lines, nil)
}
