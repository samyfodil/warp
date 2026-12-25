// Package console is node's console: the Console class (lib/internal/console/constructor.js) and
// the global console (internal/console/global.js) over the console V8 gives every context, writing
// to process.stdout and process.stderr through their streams. Its state is where node keeps it, in
// properties of the console (_times, the counts, the color mode), so code that reads or replaces
// them sees what it would in node.
package console

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/require"
	nutil "github.com/samyfodil/warp/nodejs/util"
)

const ModuleName = "console"

const (
	iterKey   = "(iteration index)"
	indexKey  = "(index)"
	keyKey    = "Key"
	valuesKey = "Values"

	maxGroupIndentation = 1000
)

// The console's privates: node's optionsMap and internalIndentationMap.
var (
	inspectOptions = js.NewPrivate("console inspectOptions")
	groupIndent    = js.NewPrivate("console groupIndent")
	lazyStream     = js.NewPrivate("console lazy stream")
)

// symbolNames are the module's symbols, by their descriptions.
var symbolNames = []string{"kBindStreamsEager", "kBindStreamsLazy", "kBindProperties", "kWriteToConsole",
	"kGetInspectOptions", "kFormatForStdout", "kFormatForStderr", "counts", "kColorMode", "kIsConsole",
	"kGroupIndentWidth", "kUseStdout", "kUseStderr"}

// state is one runtime's Console, its symbols and the intrinsics it calls.
type state struct {
	r *js.Runtime

	ctor, proto js.Value
	sym         map[string]js.Value

	noop, errorHandler, lazyGet, lazySet, consoleCall js.Value
	colorOpts, noColorOpts                            js.Value

	bind, unshift, apply, repeat, slice                js.Value
	objectKeys, objectValues, ownKeys, hasOwn, isArray js.Value
	getOwnPropertyDescriptor, arrayFrom, toStringTag   js.Value
	traceFn                                            js.Value

	// fr are constructor.js's frames, which the methods run their calls that can reach JS in.
	fr   *goutil.Frames
	mods map[string]js.Value
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	s := &state{r: r, sym: map[string]js.Value{}, mods: map[string]js.Value{},
		fr: goutil.NewFrames(r, "node:internal/console/constructor")}
	r.SetData(stateKey{}, s)
	if err := s.init(); err != nil {
		r.SetData(stateKey{}, nil)
		return nil, err
	}
	return s, nil
}

// mod is a module of node's lib the console calls into, loaded on first use.
func (s *state) mod(id string) (js.Value, error) {
	if m, ok := s.mods[id]; ok {
		return m, nil
	}
	m, err := builtin.Require(s.r, id)
	if err != nil {
		return js.Value{}, err
	}
	s.mods[id] = m
	return m, nil
}

// fn is export name of module id.
func (s *state) fn(id, name string) (js.Value, error) {
	m, err := s.mod(id)
	if err != nil {
		return js.Value{}, err
	}
	return m.Get(name)
}

func (s *state) val(x any) js.Value {
	v, err := s.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (s *state) init() error {
	r := s.r
	path := func(p ...string) (js.Value, error) {
		v, err := r.Get(p[0])
		for _, k := range p[1:] {
			if err != nil {
				return js.Value{}, err
			}
			v, err = v.Get(k)
		}
		return v, err
	}
	for _, in := range []struct {
		dst *js.Value
		p   []string
	}{
		{&s.bind, []string{"Function", "prototype", "bind"}},
		{&s.unshift, []string{"Array", "prototype", "unshift"}},
		{&s.apply, []string{"Reflect", "apply"}},
		{&s.ownKeys, []string{"Reflect", "ownKeys"}},
		{&s.getOwnPropertyDescriptor, []string{"Reflect", "getOwnPropertyDescriptor"}},
		{&s.repeat, []string{"String", "prototype", "repeat"}},
		{&s.slice, []string{"String", "prototype", "slice"}},
		{&s.objectKeys, []string{"Object", "keys"}},
		{&s.objectValues, []string{"Object", "values"}},
		{&s.hasOwn, []string{"Object", "hasOwn"}},
		{&s.isArray, []string{"Array", "isArray"}},
		{&s.arrayFrom, []string{"Array", "from"}},
	} {
		v, err := path(in.p...)
		if err != nil {
			return err
		}
		*in.dst = v
	}
	var err error
	if s.toStringTag, err = r.Symbol("toStringTag"); err != nil {
		return err
	}
	for _, name := range symbolNames {
		if s.sym[name], err = r.NewSymbol(name); err != nil {
			return err
		}
	}
	if s.colorOpts, err = r.NewObject(); err != nil {
		return err
	}
	if err := s.colorOpts.Set("colors", true); err != nil {
		return err
	}
	if s.noColorOpts, err = r.NewObject(); err != nil {
		return err
	}
	if s.noop, err = r.NewFunction("noop", func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }); err != nil {
		return err
	}
	for _, f := range []struct {
		dst *js.Value
		fn  js.Func
	}{
		{&s.errorHandler, s.writeErrorHandler},
		{&s.lazyGet, s.lazyStreamGet},
		{&s.lazySet, s.lazyStreamSet},
		{&s.consoleCall, s.consoleCallFn},
	} {
		if *f.dst, err = r.NewFunction("", f.fn); err != nil {
			return err
		}
	}
	return s.defineConsole()
}

// in runs fn in the frame of node's function name called on this, at line:col, its first call that
// can reach JS; at moves the frame to another of its calls.
func (s *state) in(name string, line, col int, this js.Value, fn func() (js.Value, error)) (js.Value, error) {
	var v js.Value
	err := s.r.InFrame(s.fr.Site(name, line, col), this, func() error {
		var err error
		v, err = fn()
		return err
	})
	return v, err
}

func (s *state) at(name string, line, col int) { s.fr.At(name, line, col) }

// call calls f with this and args.
func (s *state) call(f, this js.Value, args ...js.Value) (js.Value, error) {
	return f.Call(this, args...)
}

// invoke calls the method named by key (a string or a symbol) on o.
func (s *state) invoke(o js.Value, key any, args ...js.Value) (js.Value, error) {
	var f js.Value
	var err error
	switch k := key.(type) {
	case string:
		f, err = o.Get(k)
	case js.Value:
		f, err = o.GetKey(k)
	}
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		name := ""
		if k, ok := key.(string); ok {
			name = k
		} else {
			name = s.r.NoSideEffectsToString(key.(js.Value))
		}
		return js.Value{}, s.r.ThrowTypeError("%s is not a function", name)
	}
	return f.Call(o, args...)
}

// throwCode throws new codes[code](args...) from node's internal/errors.
func (s *state) throwCode(code string, args ...js.Value) error {
	codes, err := s.fn("internal/errors", "codes")
	if err != nil {
		return err
	}
	ctor, err := codes.Get(code)
	if err != nil {
		return err
	}
	e, err := s.r.New(ctor, args...)
	if err != nil {
		return err
	}
	return s.r.Throw(e)
}

// validate calls internal/validators' v.
func (s *state) validate(v nutil.Validator, args ...js.Value) error {
	_, err := nutil.Validate(s.r, v, args...)
	return err
}

type method struct {
	name   string
	length int
	fn     js.Func
}

// defineConsole makes the Console function and its prototype as constructor.js does.
func (s *state) defineConsole() error {
	r := s.r
	ctor, err := r.NewConstructor("Console", s.construct)
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty("length", s.val(1), false, false, true); err != nil {
		return err
	}
	s.ctor = ctor
	if s.proto, err = ctor.Get("prototype"); err != nil {
		return err
	}
	// An instance is named by its constructor, as V8 names one new Console made (the global console
	// is no instance, so its @@toStringTag names it).
	if err := r.SetClassName(s.proto, "Console"); err != nil {
		return err
	}
	hasInstance, err := r.NewFunction("value", func(call js.FunctionCall) (js.Value, error) {
		inst := call.Argument(0)
		if inst.IsNullish() {
			return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading 'Symbol(kIsConsole)')", inst.String())
		}
		return inst.GetKey(s.sym["kIsConsole"])
	})
	if err != nil {
		return err
	}
	if err := hasInstance.DefineDataProperty("length", s.val(1), false, false, true); err != nil {
		return err
	}
	hi, err := r.Symbol("hasInstance")
	if err != nil {
		return err
	}
	if err := ctor.DefineDataProperty(hi, hasInstance, false, false, false); err != nil {
		return err
	}
	for _, m := range []method{
		{"kBindStreamsEager", 2, s.bindStreamsEager},
		{"kBindStreamsLazy", 1, s.bindStreamsLazy},
		{"kBindProperties", 2, s.bindProperties},
		{"kWriteToConsole", 2, s.writeToConsole},
		{"kGetInspectOptions", 1, s.getInspectOptions},
		{"kFormatForStdout", 1, s.formatFor("_stdout", 334)},
		{"kFormatForStderr", 1, s.formatFor("_stderr", 343)},
	} {
		f, err := s.newFunc("value", m.length, m.fn)
		if err != nil {
			return err
		}
		if err := s.proto.DefineDataProperty(s.sym[m.name], f, true, false, true); err != nil {
			return err
		}
	}
	for _, m := range []method{
		{"log", 0, s.logTo("log", 380, "console.log", true)},
		{"info", 0, s.logTo("info", 387, "console.info", true)},
		{"debug", 0, s.logTo("debug", 394, "console.debug", true)},
		{"warn", 0, s.logTo("warn", 401, "console.warn", false)},
		{"error", 0, s.logTo("error", 408, "console.error", false)},
		{"dir", 2, s.dir},
		{"time", 0, s.time},
		{"timeEnd", 0, s.timeEnd},
		{"timeLog", 0, s.timeLog},
		{"trace", 0, s.trace},
		{"assert", 1, s.assert},
		{"clear", 0, s.clear},
		{"count", 0, s.count},
		{"countReset", 0, s.countReset},
		{"group", 0, s.group},
		{"groupEnd", 0, s.groupEnd},
		{"table", 2, s.table},
	} {
		f, err := s.newFunc(m.name, m.length, m.fn)
		if err != nil {
			return err
		}
		if m.name == "trace" {
			s.traceFn = f
		}
		if err := s.proto.Set(m.name, f); err != nil {
			return err
		}
	}
	for _, a := range [][2]string{{"dirxml", "log"}, {"groupCollapsed", "group"}} {
		alias, of := a[0], a[1]
		f, err := s.proto.Get(of)
		if err != nil {
			return err
		}
		if err := s.proto.Set(alias, f); err != nil {
			return err
		}
	}
	return nil
}

func (s *state) newFunc(name string, length int, fn js.Func) (js.Value, error) {
	f, err := s.r.NewFunction(name, fn)
	if err != nil {
		return js.Value{}, err
	}
	return f, f.DefineDataProperty("length", s.val(length), false, false, true)
}

// construct is the Console function: new Console(options) or (stdout, stderr, ignoreErrors).
func (s *state) construct(call js.FunctionCall) (js.Value, error) {
	r := s.r
	if call.NewTarget.IsUndefined() {
		return r.Construct(s.ctor, js.Value{}, call.Arguments...)
	}
	this := call.This
	options := call.Argument(0)
	write := js.Value{}
	if options.ToBoolean() {
		var err error
		if write, err = options.Get("write"); err != nil {
			return js.Value{}, err
		}
	}
	if !options.ToBoolean() || write.IsFunction() {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i, k := range []string{"stdout", "stderr", "ignoreErrors"} {
			if err := o.Set(k, call.Argument(i)); err != nil {
				return js.Value{}, err
			}
		}
		options = o
	}
	opt := map[string]js.Value{}
	for _, k := range []string{"stdout", "stderr", "ignoreErrors", "colorMode", "inspectOptions", "groupIndentation"} {
		v, err := options.Get(k)
		if err != nil {
			return js.Value{}, err
		}
		opt[k] = v
	}
	stdout := opt["stdout"]
	stderr := opt["stderr"]
	if stderr.IsUndefined() {
		stderr = stdout
	}
	ignoreErrors := opt["ignoreErrors"]
	if ignoreErrors.IsUndefined() {
		ignoreErrors = s.val(true)
	}
	colorMode := opt["colorMode"]
	if colorMode.IsUndefined() {
		colorMode = s.val("auto")
	}
	for _, st := range []struct {
		name string
		v    js.Value
	}{{"stdout", stdout}, {"stderr", stderr}} {
		ok := st.v.ToBoolean()
		if ok {
			w, err := st.v.Get("write")
			if err != nil {
				return js.Value{}, err
			}
			ok = w.IsFunction()
		}
		if !ok {
			return js.Value{}, s.throwCode("ERR_CONSOLE_WRITABLE_STREAM", s.val(st.name))
		}
	}
	oneOf, err := r.NewArray(s.val("auto"), s.val(true), s.val(false))
	if err != nil {
		return js.Value{}, err
	}
	if err := s.validate(nutil.ValidateOneOf, colorMode, s.val("colorMode"), oneOf); err != nil {
		return js.Value{}, err
	}
	if g := opt["groupIndentation"]; !g.IsUndefined() {
		if err := s.validate(nutil.ValidateInteger, g, s.val("groupIndentation"), s.val(0), s.val(maxGroupIndentation)); err != nil {
			return js.Value{}, err
		}
	}
	if io := opt["inspectOptions"]; !io.IsUndefined() {
		if err := s.validate(nutil.ValidateObject, io, s.val("options.inspectOptions")); err != nil {
			return js.Value{}, err
		}
		colors, err := io.Get("colors")
		if err != nil {
			return js.Value{}, err
		}
		cm, err := options.Get("colorMode")
		if err != nil {
			return js.Value{}, err
		}
		if !colors.IsUndefined() && !cm.IsUndefined() {
			return js.Value{}, s.throwCode("ERR_INCOMPATIBLE_OPTION_PAIR", s.val("options.inspectOptions.color"), s.val("colorMode"))
		}
		if err := this.SetPrivate(inspectOptions, io); err != nil {
			return js.Value{}, err
		}
	}
	keys, err := s.objectKeys.Call(js.Value{}, s.proto)
	if err != nil {
		return js.Value{}, err
	}
	names, err := r.Iterate(keys)
	if err != nil {
		return js.Value{}, err
	}
	for _, k := range names {
		f, err := this.GetKey(k)
		if err != nil {
			return js.Value{}, err
		}
		bound, err := s.bind.Call(f, this)
		if err != nil {
			return js.Value{}, err
		}
		if err := this.SetKey(k, bound); err != nil {
			return js.Value{}, err
		}
		if err := bound.DefineDataProperty("name", k, false, false, true); err != nil {
			return js.Value{}, err
		}
	}
	if _, err := s.invoke(this, s.sym["kBindStreamsEager"], stdout, stderr); err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(this, s.sym["kBindProperties"], ignoreErrors, colorMode, opt["groupIndentation"])
	return js.Value{}, err
}

// ── the prototype's symbol-keyed methods ────────────────────────────────────────────────────────

func (s *state) bindStreamsEager(call js.FunctionCall) (js.Value, error) {
	this := call.This
	if err := this.DefineDataProperty("_stdout", call.Argument(0), true, false, true); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.DefineDataProperty("_stderr", call.Argument(1), true, false, true)
}

// bindStreamsLazy defines _stdout and _stderr as accessors reading object's stdout and stderr on
// first use, a setter replacing what they return.
func (s *state) bindStreamsLazy(call js.FunctionCall) (js.Value, error) {
	r := s.r
	object := call.Argument(0)
	for _, name := range []string{"stdout", "stderr"} {
		holder, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		getter, err := r.Bind(s.lazyGet, 0, holder, object, s.val(name))
		if err != nil {
			return js.Value{}, err
		}
		if err := getter.DefineDataProperty("name", s.val("get"), false, false, true); err != nil {
			return js.Value{}, err
		}
		setter, err := r.Bind(s.lazySet, 1, holder)
		if err != nil {
			return js.Value{}, err
		}
		if err := setter.DefineDataProperty("name", s.val("set"), false, false, true); err != nil {
			return js.Value{}, err
		}
		if err := call.This.DefineAccessorProperty("_"+name, getter, setter, false, true); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, nil
}

// lazyStreamGet(holder, object, name) is `return stream ||= object[name]`.
func (s *state) lazyStreamGet(call js.FunctionCall) (js.Value, error) {
	holder := call.Argument(0)
	v, err := holder.GetPrivate(lazyStream)
	if err != nil || v.ToBoolean() {
		return v, err
	}
	if v, err = call.Argument(1).Get(call.Argument(2).String()); err != nil {
		return js.Value{}, err
	}
	return v, holder.SetPrivate(lazyStream, v)
}

// lazyStreamSet(holder, value) is `stream = value`.
func (s *state) lazyStreamSet(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, call.Argument(0).SetPrivate(lazyStream, call.Argument(1))
}

func (s *state) bindProperties(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	groupIndentation := call.Argument(2)
	if groupIndentation.IsUndefined() {
		groupIndentation = s.val(2)
	}
	safeMap, err := s.safeMap()
	if err != nil {
		return js.Value{}, err
	}
	props := []struct {
		key any
		val func() (js.Value, error)
	}{
		{"_stdoutErrorHandler", func() (js.Value, error) { return r.Bind(s.errorHandler, 1, this, s.sym["kUseStdout"]) }},
		{"_stderrErrorHandler", func() (js.Value, error) { return r.Bind(s.errorHandler, 1, this, s.sym["kUseStderr"]) }},
		{"_ignoreErrors", func() (js.Value, error) { return s.val(call.Argument(0).ToBoolean()), nil }},
		{"_times", func() (js.Value, error) { return r.New(safeMap) }},
		{s.sym["counts"], func() (js.Value, error) { return r.New(safeMap) }},
		{s.sym["kColorMode"], func() (js.Value, error) { return call.Argument(1), nil }},
		{s.sym["kIsConsole"], func() (js.Value, error) { return s.val(true), nil }},
		{s.sym["kGroupIndentWidth"], func() (js.Value, error) { return groupIndentation, nil }},
	}
	for _, p := range props {
		v, err := p.val()
		if err != nil {
			return js.Value{}, err
		}
		if err := this.DefineDataProperty(p.key, v, true, false, true); err != nil {
			return js.Value{}, err
		}
	}
	return js.Value{}, this.DefineDataProperty(s.toStringTag, s.val("console"), false, false, true)
}

func (s *state) safeMap() (js.Value, error) {
	p, err := builtin.Primordials(s.r)
	if err != nil {
		return js.Value{}, err
	}
	return p.Get("SafeMap")
}

// writeErrorHandler(instance, streamSymbol, err) is createWriteErrorHandler's callback: an error
// not yet emitted gets a noop listener, so it is not an uncaught exception.
func (s *state) writeErrorHandler(call js.FunctionCall) (js.Value, error) {
	instance, e := call.Argument(0), call.Argument(2)
	col := 35
	if call.Argument(1).SameAs(s.sym["kUseStdout"]) {
		col = 16
	}
	return s.in("", 357, col, js.Value{}, func() (js.Value, error) {
		stream, err := s.streamOf(instance, call.Argument(1))
		if err != nil || e.IsNull() {
			return js.Value{}, err
		}
		s.at("", 358, 33)
		ws, err := stream.Get("_writableState")
		if err != nil {
			return js.Value{}, err
		}
		s.at("", 358, 48)
		if ws.IsNullish() {
			return js.Value{}, s.r.ThrowTypeError("Cannot read properties of %s (reading 'errorEmitted')", ws.String())
		}
		emitted, err := ws.Get("errorEmitted")
		if err != nil || emitted.ToBoolean() {
			return js.Value{}, err
		}
		return js.Value{}, s.noopOnError(stream, "", 364, 18, 16)
	})
}

func (s *state) streamOf(instance, streamSymbol js.Value) (js.Value, error) {
	if streamSymbol.SameAs(s.sym["kUseStdout"]) {
		return instance.Get("_stdout")
	}
	return instance.Get("_stderr")
}

// noopOnError adds the noop 'error' listener when the stream has none: node's function name asks at
// line:countCol, and adds it on the next line at onceCol.
func (s *state) noopOnError(stream js.Value, name string, line, countCol, onceCol int) error {
	s.at(name, line, countCol)
	n, err := s.invoke(stream, "listenerCount", s.val("error"))
	if err != nil {
		return err
	}
	if x, _ := n.ToNumber(); x == 0 {
		s.at(name, line+1, onceCol)
		_, err = s.invoke(stream, "once", s.val("error"), s.noop)
	}
	return err
}

// writeToConsole is kWriteToConsole, the function "value" of node's.
func (s *state) writeToConsole(call js.FunctionCall) (js.Value, error) {
	return s.in("value", 271, 33, call.This, func() (js.Value, error) { return s.writeToConsoleIn(call) })
}

func (s *state) writeToConsoleIn(call js.FunctionCall) (js.Value, error) {
	this := call.This
	ignoreErrors, err := this.Get("_ignoreErrors")
	if err != nil {
		return js.Value{}, err
	}
	indent, err := this.GetPrivate(groupIndent)
	if err != nil {
		return js.Value{}, err
	}
	useStdout := call.Argument(0).SameAs(s.sym["kUseStdout"])
	streamCol, handler, handlerCol := 54, "_stderrErrorHandler", 41
	if useStdout {
		streamCol, handler, handlerCol = 39, "_stdoutErrorHandler", 14
	}
	s.at("value", 275, streamCol)
	stream, err := s.streamOf(this, call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	s.at("value", 277, handlerCol)
	errorHandler, err := this.Get(handler)
	if err != nil {
		return js.Value{}, err
	}
	s.at("value", 285, 14)
	str, err := call.Argument(1).ToString()
	if err != nil {
		return js.Value{}, err
	}
	if in := indent.String(); indent.IsString() && in != "" {
		str = in + replaceNewlines(str, "\n"+in)
	}
	str += "\n"
	if ignoreErrors.IsBool() && !ignoreErrors.ToBoolean() {
		s.at("value", 287, 49)
		return s.invoke(stream, "write", s.val(str))
	}
	if stream.IsNullish() {
		s.at("value", 306, 16)
		return js.Value{}, s.r.ThrowTypeError("Cannot read properties of %s (reading 'removeListener')", stream.String())
	}
	werr := func() error {
		if err := s.noopOnError(stream, "value", 295, 20, 18); err != nil {
			return err
		}
		s.at("value", 298, 16)
		_, err := s.invoke(stream, "write", s.val(str), errorHandler)
		return err
	}()
	if werr != nil {
		if ex, ok := werr.(*js.Exception); ok {
			overflow, err := s.fn("internal/errors", "isStackOverflowError")
			if err != nil {
				return js.Value{}, err
			}
			s.at("value", 302, 13)
			is, err := overflow.Call(js.Value{}, ex.Value())
			if err != nil {
				return js.Value{}, err
			}
			if !is.ToBoolean() {
				werr = nil
			}
		}
	}
	s.at("value", 306, 16)
	if _, err := s.invoke(stream, "removeListener", s.val("error"), s.noop); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, werr
}

func replaceNewlines(s, with string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, with...)
			continue
		}
		out = append(out, s[i])
	}
	return string(out)
}

// getInspectOptions is kGetInspectOptions, the function "value" of node's.
func (s *state) getInspectOptions(call js.FunctionCall) (js.Value, error) {
	this := call.This
	return s.in("value", 314, 23, this, func() (js.Value, error) {
		color, err := this.GetKey(s.sym["kColorMode"])
		if err != nil {
			return js.Value{}, err
		}
		if color.EqualsString("auto") {
			should, err := s.fn("internal/util/colors", "shouldColorize")
			if err != nil {
				return js.Value{}, err
			}
			s.at("value", 316, 34)
			if color, err = should.Call(js.Value{}, call.Argument(0)); err != nil {
				return js.Value{}, err
			}
		}
		options, err := this.GetPrivate(inspectOptions)
		if err != nil {
			return js.Value{}, err
		}
		if options.ToBoolean() {
			s.at("value", 321, 21)
			colors, err := options.Get("colors")
			if err != nil {
				return js.Value{}, err
			}
			if colors.IsUndefined() {
				s.at("value", 322, 26)
				if err := options.Set("colors", color); err != nil {
					return js.Value{}, err
				}
			}
			return options, nil
		}
		if color.ToBoolean() {
			return s.colorOpts, nil
		}
		return s.noColorOpts, nil
	})
}

// formatFor is kFormatForStdout or kFormatForStderr, the function "value" of node's at line: args
// with the stream's inspect options put first, formatted by formatWithOptions.
func (s *state) formatFor(stream string, line int) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		this, args := call.This, call.Argument(0)
		return s.in("value", line, 50, this, func() (js.Value, error) {
			st, err := this.Get(stream)
			if err != nil {
				return js.Value{}, err
			}
			s.at("value", line, 44)
			opts, err := s.invoke(this, s.sym["kGetInspectOptions"], st)
			if err != nil {
				return js.Value{}, err
			}
			if _, err := s.unshift.Call(args, opts); err != nil {
				return js.Value{}, err
			}
			format, err := s.fn("internal/util/inspect", "formatWithOptions")
			if err != nil {
				return js.Value{}, err
			}
			s.at("value", line+2, 14)
			return s.apply.Call(js.Value{}, format, js.Value{}, args)
		})
	}
}

// ── the methods ─────────────────────────────────────────────────────────────────────────────────

// logTo is log, info, debug (to stdout), warn and error (to stderr), node's method name at line:
// their arguments published on the diagnostics channel named ch first.
func (s *state) logTo(name string, line int, ch string, stdout bool) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		args, err := s.r.NewArray(call.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		return s.in(name, line+1, len(name)+12, this, func() (js.Value, error) {
			if err := s.publish(name, line, ch, args); err != nil {
				return js.Value{}, err
			}
			format, use := s.sym["kFormatForStderr"], s.sym["kUseStderr"]
			if stdout {
				format, use = s.sym["kFormatForStdout"], s.sym["kUseStdout"]
			}
			s.at(name, line+4, 61)
			str, err := s.invoke(this, format, args)
			if err != nil {
				return js.Value{}, err
			}
			s.at(name, line+4, 26)
			_, err = s.invoke(this, s.sym["kWriteToConsole"], use, str)
			return js.Value{}, err
		})
	}
}

// publish publishes args on the channel named ch when it has subscribers, as node's method name at
// line does on the next two lines (onLog.hasSubscribers, onLog.publish).
func (s *state) publish(name string, line int, ch string, args js.Value) error {
	channel, err := s.fn("diagnostics_channel", "channel")
	if err != nil {
		return err
	}
	c, err := channel.Call(js.Value{}, s.val(ch))
	if err != nil {
		return err
	}
	has, err := c.Get("hasSubscribers")
	if err != nil || !has.ToBoolean() {
		return err
	}
	s.at(name, line+2, len(name)+10)
	_, err = s.invoke(c, "publish", args)
	return err
}

func (s *state) dir(call js.FunctionCall) (js.Value, error) {
	this := call.This
	return s.in("dir", 418, 40, this, func() (js.Value, error) {
		opts, err := s.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := opts.Set("customInspect", false); err != nil {
			return js.Value{}, err
		}
		stdout, err := this.Get("_stdout")
		if err != nil {
			return js.Value{}, err
		}
		s.at("dir", 418, 34)
		io, err := s.invoke(this, s.sym["kGetInspectOptions"], stdout)
		if err != nil {
			return js.Value{}, err
		}
		for i, src := range []js.Value{io, call.Argument(1)} {
			s.at("dir", 418+i, 7)
			if err := s.spread(opts, src); err != nil {
				return js.Value{}, err
			}
		}
		inspect, err := s.fn("internal/util/inspect", "inspect")
		if err != nil {
			return js.Value{}, err
		}
		s.at("dir", 416, 39)
		str, err := inspect.Call(js.Value{}, call.Argument(0), opts)
		if err != nil {
			return js.Value{}, err
		}
		s.at("dir", 416, 26)
		_, err = s.invoke(this, s.sym["kWriteToConsole"], s.sym["kUseStdout"], str)
		return js.Value{}, err
	})
}

// spread copies src's own enumerable properties onto dst, as {...src} does.
func (s *state) spread(dst, src js.Value) error {
	if src.IsNullish() {
		return nil
	}
	if !src.IsObject() && !src.IsString() {
		return nil
	}
	if src.IsString() {
		obj, err := s.r.Call(s.objectCtor(), js.Value{}, src)
		if err != nil {
			return err
		}
		src = obj
	}
	keys, err := s.ownKeys.Call(js.Value{}, src)
	if err != nil {
		return err
	}
	list, err := s.r.Iterate(keys)
	if err != nil {
		return err
	}
	for _, k := range list {
		d, err := s.getOwnPropertyDescriptor.Call(js.Value{}, src, k)
		if err != nil {
			return err
		}
		if d.IsUndefined() {
			continue
		}
		en, err := d.Get("enumerable")
		if err != nil {
			return err
		}
		if !en.ToBoolean() {
			continue
		}
		v, err := src.GetKey(k)
		if err != nil {
			return err
		}
		if err := dst.DefineDataProperty(k, v, true, true, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *state) objectCtor() js.Value {
	o, _ := s.r.Get("Object")
	return o
}

// label is a time or count label: the argument, 'default' when undefined, as a string.
func (s *state) label(v js.Value) (string, js.Value, error) {
	if v.IsUndefined() {
		return "default", s.val("default"), nil
	}
	if v.IsSymbol() {
		return "", js.Value{}, s.r.ThrowTypeError("Cannot convert a Symbol value to a string")
	}
	str, err := v.ToString()
	if err != nil {
		return "", js.Value{}, err
	}
	return str, s.val(str), nil
}

func (s *state) emitWarning(msg string) error {
	process, err := s.r.Get("process")
	if err != nil {
		return err
	}
	_, err = s.invoke(process, "emitWarning", s.val(msg))
	return err
}

func (s *state) time(call js.FunctionCall) (js.Value, error) {
	label, lv, err := s.label(call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	times, err := call.This.Get("_times")
	if err != nil {
		return js.Value{}, err
	}
	has, err := s.invoke(times, "has", lv)
	if err != nil {
		return js.Value{}, err
	}
	if has.ToBoolean() {
		return js.Value{}, s.emitWarning("Label '" + label + "' already exists for console.time()")
	}
	process, err := s.r.Get("process")
	if err != nil {
		return js.Value{}, err
	}
	now, err := s.invoke(process, "hrtime")
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(times, "set", lv, now)
	return js.Value{}, err
}

func (s *state) timeEnd(call js.FunctionCall) (js.Value, error) {
	label, lv, err := s.label(call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	found, err := s.timeLogImpl(call.This, label, lv, "console.timeEnd()", nil)
	if err != nil || !found {
		return js.Value{}, err
	}
	times, err := call.This.Get("_times")
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(times, "delete", lv)
	return js.Value{}, err
}

func (s *state) timeLog(call js.FunctionCall) (js.Value, error) {
	label, lv, err := s.label(call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	data := []js.Value{}
	if len(call.Arguments) > 1 {
		data = call.Arguments[1:]
	}
	_, err = s.timeLogImpl(call.This, label, lv, "console.timeLog()", data)
	return js.Value{}, err
}

// timeLogImpl logs label's elapsed time as debuglog.js's timeLogImpl does, reporting whether the
// label was found.
func (s *state) timeLogImpl(this js.Value, label string, lv js.Value, implementation string, data []js.Value) (bool, error) {
	times, err := this.Get("_times")
	if err != nil {
		return false, err
	}
	start, err := s.invoke(times, "get", lv)
	if err != nil {
		return false, err
	}
	if start.IsUndefined() {
		return false, s.emitWarning("No such label '" + label + "' for " + implementation)
	}
	process, err := s.r.Get("process")
	if err != nil {
		return false, err
	}
	d, err := s.invoke(process, "hrtime", start)
	if err != nil {
		return false, err
	}
	sec, err := d.Get("0")
	if err != nil {
		return false, err
	}
	nsec, err := d.Get("1")
	if err != nil {
		return false, err
	}
	a, _ := sec.ToNumber()
	b, _ := nsec.ToNumber()
	formatted, err := nutil.FormatTime(s.r, a*1000+b/1e6)
	if err != nil {
		return false, err
	}
	args := append([]js.Value{s.val("%s: %s"), lv, s.val(formatted)}, data...)
	_, err = s.invoke(this, "log", args...)
	return true, err
}

// trace runs in its own frame, which captureStackTrace(err, trace) leaves out with those above it.
func (s *state) trace(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	args, err := r.NewArray(call.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, r.InFrameOf(s.fr.Site("trace", 438, 38), this, s.traceFn, func() error {
		msg, err := s.invoke(this, s.sym["kFormatForStderr"], args)
		if err != nil {
			return err
		}
		e, err := r.NewObject()
		if err != nil {
			return err
		}
		if err := e.Set("name", "Trace"); err != nil {
			return err
		}
		if err := e.Set("message", msg); err != nil {
			return err
		}
		errCtor, err := nodeutil.Error(r)
		if err != nil {
			return err
		}
		s.at("trace", 440, 5)
		if _, err := s.invoke(errCtor, "captureStackTrace", e, s.traceFn); err != nil {
			return err
		}
		s.at("trace", 441, 20)
		stack, err := e.Get("stack")
		if err != nil {
			return err
		}
		s.at("trace", 441, 10)
		_, err = s.invoke(this, "error", stack)
		return err
	})
}

func (s *state) assert(call js.FunctionCall) (js.Value, error) {
	if call.Argument(0).ToBoolean() {
		return js.Value{}, nil
	}
	var args []js.Value
	if len(call.Arguments) > 1 {
		args = append(args, call.Arguments[1:]...)
	}
	if len(args) > 0 && args[0].IsString() {
		args[0] = s.val("Assertion failed: " + args[0].String())
	} else {
		args = append([]js.Value{s.val("Assertion failed")}, args...)
	}
	arr, err := s.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	return s.in("assert", 453, 25, call.This, func() (js.Value, error) {
		warn, err := call.This.Get("warn")
		if err != nil {
			return js.Value{}, err
		}
		s.at("assert", 453, 7)
		_, err = s.apply.Call(js.Value{}, warn, call.This, arr)
		return js.Value{}, err
	})
}

func (s *state) clear(call js.FunctionCall) (js.Value, error) {
	stdout, err := call.This.Get("_stdout")
	if err != nil {
		return js.Value{}, err
	}
	tty, err := stdout.Get("isTTY")
	if err != nil || !tty.ToBoolean() {
		return js.Value{}, err
	}
	process, err := s.r.Get("process")
	if err != nil {
		return js.Value{}, err
	}
	env, err := process.Get("env")
	if err != nil {
		return js.Value{}, err
	}
	term, err := env.Get("TERM")
	if err != nil {
		return js.Value{}, err
	}
	if term.EqualsString("dumb") {
		return js.Value{}, nil
	}
	// readline's cursorTo(stream, 0, 0) and clearScreenDown(stream).
	if _, err := s.invoke(stdout, "write", s.val("\x1b[1;1H"), js.Value{}); err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(stdout, "write", s.val("\x1b[0J"), js.Value{})
	return js.Value{}, err
}

func (s *state) count(call js.FunctionCall) (js.Value, error) {
	return s.in("count", 477, 13, call.This, func() (js.Value, error) { return s.countIn(call) })
}

func (s *state) countIn(call js.FunctionCall) (js.Value, error) {
	label, lv, err := s.label(call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	counts, err := call.This.GetKey(s.sym["counts"])
	if err != nil {
		return js.Value{}, err
	}
	c, err := s.invoke(counts, "get", lv)
	if err != nil {
		return js.Value{}, err
	}
	n := 1.0
	if !c.IsUndefined() {
		x, err := c.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		n = x + 1
	}
	if _, err := s.invoke(counts, "set", lv, s.val(n)); err != nil {
		return js.Value{}, err
	}
	s.at("count", 486, 10)
	_, err = s.invoke(call.This, "log", s.val(label+": "+s.val(n).String()))
	return js.Value{}, err
}

func (s *state) countReset(call js.FunctionCall) (js.Value, error) {
	raw := call.Argument(0)
	if raw.IsUndefined() {
		raw = s.val("default")
	}
	counts, err := call.This.GetKey(s.sym["counts"])
	if err != nil {
		return js.Value{}, err
	}
	has, err := s.invoke(counts, "has", raw)
	if err != nil {
		return js.Value{}, err
	}
	line, col := 497, 19
	if !has.ToBoolean() {
		line, col = 493, 27
	}
	return s.in("countReset", line, col, call.This, func() (js.Value, error) {
		label, lv, err := s.label(raw)
		if err != nil {
			return js.Value{}, err
		}
		if !has.ToBoolean() {
			s.at("countReset", 493, 15)
			return js.Value{}, s.emitWarning("Count for '" + label + "' does not exist")
		}
		_, err = s.invoke(counts, "delete", lv)
		return js.Value{}, err
	})
}

func (s *state) group(call js.FunctionCall) (js.Value, error) {
	this := call.This
	if len(call.Arguments) > 0 {
		args, err := s.r.NewArray(call.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := s.in("group", 502, 25, this, func() (js.Value, error) {
			log, err := this.Get("log")
			if err != nil {
				return js.Value{}, err
			}
			s.at("group", 502, 7)
			return s.apply.Call(js.Value{}, log, this, args)
		}); err != nil {
			return js.Value{}, err
		}
	}
	cur, err := s.indent(this)
	if err != nil {
		return js.Value{}, err
	}
	width, err := this.GetKey(s.sym["kGroupIndentWidth"])
	if err != nil {
		return js.Value{}, err
	}
	add, err := s.repeat.Call(s.val(" "), width)
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetPrivate(groupIndent, s.val(cur+add.String()))
}

func (s *state) groupEnd(call js.FunctionCall) (js.Value, error) {
	this := call.This
	cur, err := s.indent(this)
	if err != nil {
		return js.Value{}, err
	}
	width, err := this.GetKey(s.sym["kGroupIndentWidth"])
	if err != nil {
		return js.Value{}, err
	}
	w, err := width.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	next, err := s.slice.Call(s.val(cur), s.val(0), s.val(float64(len([]rune(cur)))-w))
	if err != nil {
		return js.Value{}, err
	}
	return js.Value{}, this.SetPrivate(groupIndent, next)
}

func (s *state) indent(this js.Value) (string, error) {
	v, err := this.GetPrivate(groupIndent)
	if err != nil || !v.IsString() {
		return "", err
	}
	return v.String(), nil
}

// consoleCallFn(vmMethod, nodeMethod, ...args) is the inspector's consoleCall, which the global
// console's methods are bound over: with no inspector session it calls the node method alone.
func (s *state) consoleCallFn(call js.FunctionCall) (js.Value, error) {
	var args []js.Value
	if len(call.Arguments) > 2 {
		args = call.Arguments[2:]
	}
	_, err := call.Argument(1).Call(call.This, args...)
	return js.Value{}, err
}

func init() {
	require.RegisterCoreModule(ModuleName, func(r *js.Runtime, module js.Value) error {
		g, err := Global(r)
		if err != nil {
			return err
		}
		return module.Set("exports", g)
	})
}
