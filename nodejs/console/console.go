// Package console is node's console: the Console class (lib/internal/console/constructor.js) and
// the global console (internal/console/global.js) over the console V8 gives every context, writing
// to process.stdout and process.stderr through their streams. Its state is where node keeps it, in
// properties of the console (_times, the counts, the color mode), so code that reads or replaces
// them sees what it would in node.
package console

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/require"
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

	bind, unshift, apply, repeat, slice, toFixed, padStart js.Value
	objectKeys, objectValues, ownKeys, hasOwn, isArray     js.Value
	getOwnPropertyDescriptor, arrayFrom, toStringTag       js.Value

	mods map[string]js.Value
}

type stateKey struct{}

func get(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	s := &state{r: r, sym: map[string]js.Value{}, mods: map[string]js.Value{}}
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
		{&s.padStart, []string{"String", "prototype", "padStart"}},
		{&s.toFixed, []string{"Number", "prototype", "toFixed"}},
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

// validate calls node's validator name from internal/validators.
func (s *state) validate(name string, args ...js.Value) error {
	f, err := s.fn("internal/validators", name)
	if err != nil {
		return err
	}
	_, err = f.Call(js.Value{}, args...)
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
		{"kFormatForStdout", 1, s.formatFor("_stdout")},
		{"kFormatForStderr", 1, s.formatFor("_stderr")},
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
		{"log", 0, s.logTo("console.log", true)},
		{"info", 0, s.logTo("console.info", true)},
		{"debug", 0, s.logTo("console.debug", true)},
		{"warn", 0, s.logTo("console.warn", false)},
		{"error", 0, s.logTo("console.error", false)},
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
		if err := s.proto.Set(m.name, f); err != nil {
			return err
		}
	}
	for alias, of := range map[string]string{"dirxml": "log", "groupCollapsed": "group"} {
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
	if err := s.validate("validateOneOf", colorMode, s.val("colorMode"), oneOf); err != nil {
		return js.Value{}, err
	}
	if g := opt["groupIndentation"]; !g.IsUndefined() {
		if err := s.validate("validateInteger", g, s.val("groupIndentation"), s.val(0), s.val(maxGroupIndentation)); err != nil {
			return js.Value{}, err
		}
	}
	if io := opt["inspectOptions"]; !io.IsUndefined() {
		if err := s.validate("validateObject", io, s.val("options.inspectOptions")); err != nil {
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
	stream, err := s.streamOf(instance, call.Argument(1))
	if err != nil || e.IsNull() {
		return js.Value{}, err
	}
	ws, err := stream.Get("_writableState")
	if err != nil {
		return js.Value{}, err
	}
	if ws.IsNullish() {
		return js.Value{}, s.r.ThrowTypeError("Cannot read properties of %s (reading 'errorEmitted')", ws.String())
	}
	emitted, err := ws.Get("errorEmitted")
	if err != nil || emitted.ToBoolean() {
		return js.Value{}, err
	}
	return js.Value{}, s.noopOnError(stream)
}

func (s *state) streamOf(instance, streamSymbol js.Value) (js.Value, error) {
	if streamSymbol.SameAs(s.sym["kUseStdout"]) {
		return instance.Get("_stdout")
	}
	return instance.Get("_stderr")
}

// noopOnError adds the noop 'error' listener when the stream has none.
func (s *state) noopOnError(stream js.Value) error {
	n, err := s.invoke(stream, "listenerCount", s.val("error"))
	if err != nil {
		return err
	}
	if x, _ := n.ToNumber(); x == 0 {
		_, err = s.invoke(stream, "once", s.val("error"), s.noop)
	}
	return err
}

func (s *state) writeToConsole(call js.FunctionCall) (js.Value, error) {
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
	stream, err := s.streamOf(this, call.Argument(0))
	if err != nil {
		return js.Value{}, err
	}
	handler := "_stderrErrorHandler"
	if useStdout {
		handler = "_stdoutErrorHandler"
	}
	errorHandler, err := this.Get(handler)
	if err != nil {
		return js.Value{}, err
	}
	str, err := call.Argument(1).ToString()
	if err != nil {
		return js.Value{}, err
	}
	if in := indent.String(); indent.IsString() && in != "" {
		str = in + replaceNewlines(str, "\n"+in)
	}
	str += "\n"
	if ignoreErrors.IsBool() && !ignoreErrors.ToBoolean() {
		return s.invoke(stream, "write", s.val(str))
	}
	if stream.IsNullish() {
		return js.Value{}, s.r.ThrowTypeError("Cannot read properties of %s (reading 'removeListener')", stream.String())
	}
	werr := func() error {
		if err := s.noopOnError(stream); err != nil {
			return err
		}
		_, err := s.invoke(stream, "write", s.val(str), errorHandler)
		return err
	}()
	if werr != nil {
		if ex, ok := werr.(*js.Exception); ok {
			overflow, err := s.fn("internal/errors", "isStackOverflowError")
			if err != nil {
				return js.Value{}, err
			}
			is, err := overflow.Call(js.Value{}, ex.Value())
			if err != nil {
				return js.Value{}, err
			}
			if !is.ToBoolean() {
				werr = nil
			}
		}
	}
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

func (s *state) getInspectOptions(call js.FunctionCall) (js.Value, error) {
	this := call.This
	color, err := this.GetKey(s.sym["kColorMode"])
	if err != nil {
		return js.Value{}, err
	}
	if color.IsString() && color.String() == "auto" {
		should, err := s.fn("internal/util/colors", "shouldColorize")
		if err != nil {
			return js.Value{}, err
		}
		if color, err = should.Call(js.Value{}, call.Argument(0)); err != nil {
			return js.Value{}, err
		}
	}
	options, err := this.GetPrivate(inspectOptions)
	if err != nil {
		return js.Value{}, err
	}
	if options.ToBoolean() {
		colors, err := options.Get("colors")
		if err != nil {
			return js.Value{}, err
		}
		if colors.IsUndefined() {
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
}

// formatFor is kFormatForStdout or kFormatForStderr: args with the stream's inspect options put
// first, formatted by formatWithOptions.
func (s *state) formatFor(stream string) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		this, args := call.This, call.Argument(0)
		st, err := this.Get(stream)
		if err != nil {
			return js.Value{}, err
		}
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
		return s.apply.Call(js.Value{}, format, js.Value{}, args)
	}
}

// ── the methods ─────────────────────────────────────────────────────────────────────────────────

// logTo is log, info, debug (to stdout), warn and error (to stderr), publishing their arguments on
// the diagnostics channel named ch first.
func (s *state) logTo(ch string, stdout bool) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		this := call.This
		args, err := s.r.NewArray(call.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		if err := s.publish(ch, args); err != nil {
			return js.Value{}, err
		}
		format, use := s.sym["kFormatForStderr"], s.sym["kUseStderr"]
		if stdout {
			format, use = s.sym["kFormatForStdout"], s.sym["kUseStdout"]
		}
		str, err := s.invoke(this, format, args)
		if err != nil {
			return js.Value{}, err
		}
		_, err = s.invoke(this, s.sym["kWriteToConsole"], use, str)
		return js.Value{}, err
	}
}

func (s *state) publish(name string, args js.Value) error {
	channel, err := s.fn("diagnostics_channel", "channel")
	if err != nil {
		return err
	}
	ch, err := channel.Call(js.Value{}, s.val(name))
	if err != nil {
		return err
	}
	has, err := ch.Get("hasSubscribers")
	if err != nil || !has.ToBoolean() {
		return err
	}
	_, err = s.invoke(ch, "publish", args)
	return err
}

func (s *state) dir(call js.FunctionCall) (js.Value, error) {
	this := call.This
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
	io, err := s.invoke(this, s.sym["kGetInspectOptions"], stdout)
	if err != nil {
		return js.Value{}, err
	}
	for _, src := range []js.Value{io, call.Argument(1)} {
		if err := s.spread(opts, src); err != nil {
			return js.Value{}, err
		}
	}
	inspect, err := s.fn("internal/util/inspect", "inspect")
	if err != nil {
		return js.Value{}, err
	}
	str, err := inspect.Call(js.Value{}, call.Argument(0), opts)
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(this, s.sym["kWriteToConsole"], s.sym["kUseStdout"], str)
	return js.Value{}, err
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
	formatted, err := s.formatTime(a*1000 + b/1e6)
	if err != nil {
		return false, err
	}
	args := append([]js.Value{s.val("%s: %s"), lv, s.val(formatted)}, data...)
	_, err = s.invoke(this, "log", args...)
	return true, err
}

func (s *state) fixed(x float64, digits int) (string, error) {
	v, err := s.toFixed.Call(s.val(x), s.val(digits))
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

func (s *state) pad(v string) (string, error) {
	p, err := s.padStart.Call(s.val(v), s.val(2), s.val("0"))
	if err != nil {
		return "", err
	}
	return p.String(), nil
}

// formatTime is debuglog.js's formatTime.
func (s *state) formatTime(ms float64) (string, error) {
	const second, minute, hour = 1000, 60 * 1000, 60 * 60 * 1000
	hours, minutes, seconds := 0.0, 0.0, 0.0
	if ms >= second {
		if ms >= minute {
			if ms >= hour {
				hours = float64(int64(ms / hour))
				ms = mod(ms, hour)
			}
			minutes = float64(int64(ms / minute))
			ms = mod(ms, minute)
		}
		seconds = ms / second
	}
	if hours != 0 || minutes != 0 {
		f, err := s.fixed(seconds, 3)
		if err != nil {
			return "", err
		}
		secPart, msPart := f, ""
		for i := 0; i < len(f); i++ {
			if f[i] == '.' {
				secPart, msPart = f[:i], f[i+1:]
				break
			}
		}
		res := s.val(minutes).String()
		unit := "m:ss.mmm"
		if hours != 0 {
			pm, err := s.pad(s.val(minutes).String())
			if err != nil {
				return "", err
			}
			res = s.val(hours).String() + ":" + pm
			unit = "h:mm:ss.mmm"
		}
		ps, err := s.pad(secPart)
		if err != nil {
			return "", err
		}
		return res + ":" + ps + "." + msPart + " (" + unit + ")", nil
	}
	if seconds != 0 {
		f, err := s.fixed(seconds, 3)
		return f + "s", err
	}
	f, err := s.fixed(ms, 3)
	if err != nil {
		return "", err
	}
	n, err := s.r.Call(s.numberCtor(), js.Value{}, s.val(f))
	if err != nil {
		return "", err
	}
	return n.String() + "ms", nil
}

func mod(a, b float64) float64 {
	return a - b*float64(int64(a/b))
}

func (s *state) numberCtor() js.Value {
	n, _ := s.r.Get("Number")
	return n
}

func (s *state) trace(call js.FunctionCall) (js.Value, error) {
	r := s.r
	this := call.This
	args, err := r.NewArray(call.Arguments...)
	if err != nil {
		return js.Value{}, err
	}
	msg, err := s.invoke(this, s.sym["kFormatForStderr"], args)
	if err != nil {
		return js.Value{}, err
	}
	e, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := e.Set("name", "Trace"); err != nil {
		return js.Value{}, err
	}
	if err := e.Set("message", msg); err != nil {
		return js.Value{}, err
	}
	errCtor, err := nodeutil.Error(r)
	if err != nil {
		return js.Value{}, err
	}
	// A host function is no frame of the stack, as a V8 API function is not, so the trace starts at
	// the caller with no constructorOpt to cut at.
	if _, err := s.invoke(errCtor, "captureStackTrace", e); err != nil {
		return js.Value{}, err
	}
	stack, err := e.Get("stack")
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.invoke(this, "error", stack)
	return js.Value{}, err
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
	warn, err := call.This.Get("warn")
	if err != nil {
		return js.Value{}, err
	}
	arr, err := s.r.NewArray(args...)
	if err != nil {
		return js.Value{}, err
	}
	_, err = s.apply.Call(js.Value{}, warn, call.This, arr)
	return js.Value{}, err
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
	if term.IsString() && term.String() == "dumb" {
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
	label, lv, err := s.label(raw)
	if err != nil {
		return js.Value{}, err
	}
	if !has.ToBoolean() {
		return js.Value{}, s.emitWarning("Count for '" + label + "' does not exist")
	}
	_, err = s.invoke(counts, "delete", lv)
	return js.Value{}, err
}

func (s *state) group(call js.FunctionCall) (js.Value, error) {
	this := call.This
	if len(call.Arguments) > 0 {
		log, err := this.Get("log")
		if err != nil {
			return js.Value{}, err
		}
		args, err := s.r.NewArray(call.Arguments...)
		if err != nil {
			return js.Value{}, err
		}
		if _, err := s.apply.Call(js.Value{}, log, this, args); err != nil {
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
