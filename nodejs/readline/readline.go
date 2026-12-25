package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// node 23.11.1's lib/readline.js in Go: Interface, the legacy class, a function that new or a plain
// call runs, over internal/readline/interface's class; its question and question's promisified
// form; the accessors and underscore aliases that keep the old internal names working, the callback
// completer and the dumb terminal; and createInterface. Its functions run in node's frames.

func init() {
	builtin.RegisterInternal("readline", loadReadline)
	builtin.CoreModule("readline", "readline")
}

const readlineScript = "node:readline"

// rlMod is readline's state in a Runtime.
type rlMod struct {
	m *ifaceMod
	f *goutil.Frames

	fn, question, custom, createFn, tabComplete, ttyWriteDumb js.Value
	bind, promise, promiseReject                              js.Value

	wrapInputT, wrapT, onAbortT, cbT, execT, onAbortPT, cbPT, tabDoneT *js.FunctionTemplate
}

func loadReadline(r *js.Runtime, module js.Value) error {
	var callbacks, keypress, promises js.Value
	for _, q := range []struct {
		dst *js.Value
		id  string
	}{
		{&callbacks, "internal/readline/callbacks"}, {&keypress, "internal/readline/emitKeypressEvents"},
		{&promises, "readline/promises"},
	} {
		v, err := builtin.Require(r, q.id)
		if err != nil {
			return err
		}
		*q.dst = v
	}
	m, err := ifaceOf(r)
	if err != nil {
		return err
	}
	p := &rlMod{m: m, f: goutil.NewFrames(r, readlineScript)}
	prims, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, x := range []struct {
		dst  *js.Value
		name string
	}{{&p.bind, "FunctionPrototypeBind"}, {&p.promise, "Promise"}, {&p.promiseReject, "PromiseReject"}} {
		v, err := prims.Get(x.name)
		if err := keep(x.dst, v, err); err != nil {
			return err
		}
	}
	if err := p.makeInterface(); err != nil {
		return err
	}
	createFn, err := goutil.Function(r, "createInterface", 4, p.createInterface)
	if err := keep(&p.createFn, createFn, err); err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		from js.Value
	}{
		{"Interface", js.Value{}}, {"clearLine", callbacks}, {"clearScreenDown", callbacks},
		{"createInterface", js.Value{}}, {"cursorTo", callbacks}, {"emitKeypressEvents", js.Value{}},
		{"moveCursor", callbacks}, {"promises", js.Value{}},
	} {
		var v js.Value
		switch e.name {
		case "Interface":
			v = p.fn
		case "createInterface":
			v = p.createFn
		case "emitKeypressEvents":
			v = keypress
		case "promises":
			v = promises
		default:
			if v, err = m.l.Get(e.from, e.name); err != nil {
				return err
			}
		}
		if err := exports.Set(e.name, v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// in runs body as the function name of readline.js called on this, at line:col.
func (p *rlMod) in(name string, line, col int, this, callee js.Value, body func(x *run) js.Value) (js.Value, error) {
	return p.m.inF(p.f, name, line, col, this, callee, body)
}

// makeInterface makes Interface, its prototype's question, accessors and aliases, and
// _ttyWriteDumb.
func (p *rlMod) makeInterface() error {
	m, r, k := p.m, p.m.r, &p.m.k
	t, err := r.NewConstructorTemplate("Interface", 4, p.construct)
	if err != nil {
		return err
	}
	data, err := r.NewObject()
	if err != nil {
		return err
	}
	fn, err := t.New(data)
	if err := keep(&p.fn, fn, err); err != nil {
		return err
	}
	proto, err := p.fn.Get("prototype")
	if err != nil {
		return err
	}
	if err := proto.SetPrototype(m.proto); err != nil {
		return err
	}
	if err := p.fn.SetPrototype(m.class); err != nil {
		return err
	}
	question, err := goutil.Function(r, "question", 3, p.questionFn)
	if err := keep(&p.question, question, err); err != nil {
		return err
	}
	if err := m.addBody(p.question, p.questionFn); err != nil {
		return err
	}
	if err := proto.Set("question", p.question); err != nil {
		return err
	}
	custom, err := goutil.Function(r, "question", 2, p.questionCustom)
	if err := keep(&p.custom, custom, err); err != nil {
		return err
	}
	internalUtil, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	promisify, err := m.l.Get(internalUtil, "promisify")
	if err != nil {
		return err
	}
	customKey, err := m.l.Get(promisify, "custom")
	if err != nil {
		return err
	}
	if err := goutil.Set(r, p.question, customKey, p.custom); err != nil {
		return err
	}
	if err := p.defineAccessors(proto); err != nil {
		return err
	}
	for _, a := range []struct {
		name string
		key  any
	}{
		{"_setRawMode", k.setRawMode}, {"_onLine", k.onLine}, {"_writeToOutput", k.writeToOutput},
		{"_addHistory", k.addHistory}, {"_refreshLine", k.refreshLine}, {"_normalWrite", k.normalWrite},
		{"_insertString", k.insertString}, {"_tabComplete", nil}, {"_wordLeft", k.wordLeft},
		{"_wordRight", k.wordRight}, {"_deleteLeft", k.deleteLeft}, {"_deleteRight", k.deleteRight},
		{"_deleteWordLeft", k.deleteWordLeft}, {"_deleteWordRight", k.deleteWordRight},
		{"_deleteLineLeft", k.deleteLineLeft}, {"_deleteLineRight", k.deleteLineRight}, {"_line", k.line},
		{"_historyNext", k.historyNext}, {"_historyPrev", k.historyPrev}, {"_getDisplayPos", k.getDisplayPos},
		{"_getCursorPos", "getCursorPos"}, {"_moveCursor", k.moveCursor}, {"_ttyWrite", k.ttyWrite},
	} {
		var v js.Value
		switch key := a.key.(type) {
		case nil:
			tab, err := goutil.Function(r, "", 1, p.tabCompleteFn)
			if err := keep(&p.tabComplete, tab, err); err != nil {
				return err
			}
			if err := m.addBody(p.tabComplete, p.tabCompleteFn); err != nil {
				return err
			}
			v = p.tabComplete
		case string:
			if v, err = m.l.Get(m.proto, key); err != nil {
				return err
			}
		case js.Value:
			if v, err = goutil.Get(r, m.proto, key); err != nil {
				return err
			}
		}
		if err := proto.Set(a.name, v); err != nil {
			return err
		}
	}
	dumb, err := goutil.Function(r, "_ttyWriteDumb", 2, p.ttyWriteDumbFn)
	return keep(&p.ttyWriteDumb, dumb, err)
}

// defineAccessors is readline.js's ObjectDefineProperties of Interface.prototype: the underscore
// names of the instance's state, read and written through its symbols, and the symbols of the
// internal methods, read through their underscore names.
func (p *rlMod) defineAccessors(proto js.Value) error {
	r, k := p.m.r, &p.m.k
	for _, a := range []struct {
		name          string
		key           js.Value
		line, setLine int
		setCol        int
	}{
		{"_decoder", k.decoder, 356, 359, 22}, {"_line_buffer", k.lineBuffer, 365, 368, 26},
		{"_oldPrompt", k.oldPrompt, 374, 377, 24}, {"_previousKey", k.previousKey, 383, 386, 26},
		{"_prompt", k.prompt, 392, 395, 21}, {"_questionCallback", k.questionCallback, 401, 404, 31},
		{"_sawKeyPress", k.sawKeyPress, 410, 413, 26}, {"_sawReturnAt", k.sawReturnAt, 419, 422, 26},
	} {
		get, err := r.NewMethod("get", 0, func(c js.FunctionCall) (js.Value, error) {
			return p.in("get", a.line, 18, c.This, js.Value{}, func(x *run) js.Value {
				return x.GetK(a.line, 18, c.This, a.key)
			})
		})
		if err != nil {
			return err
		}
		set, err := r.NewMethod("set", 1, func(c js.FunctionCall) (js.Value, error) {
			return p.in("set", a.setLine, a.setCol, c.This, js.Value{}, func(x *run) js.Value {
				x.SetK(a.setLine, a.setCol, c.This, a.key, c.Argument(0))
				return js.Value{}
			})
		})
		if err != nil {
			return err
		}
		if err := proto.DefineAccessorProperty(a.name, get, set, false, false); err != nil {
			return err
		}
	}
	for _, a := range []struct {
		key  js.Value
		name string
		line int
	}{
		{k.setRawMode, "_setRawMode", 221}, {k.onLine, "_onLine", 227}, {k.writeToOutput, "_writeToOutput", 233},
		{k.addHistory, "_addHistory", 239}, {k.refreshLine, "_refreshLine", 245}, {k.normalWrite, "_normalWrite", 251},
		{k.insertString, "_insertString", 257}, {k.tabComplete, "_tabComplete", 263}, {k.wordLeft, "_wordLeft", 269},
		{k.wordRight, "_wordRight", 275}, {k.deleteLeft, "_deleteLeft", 281}, {k.deleteRight, "_deleteRight", 287},
		{k.deleteWordLeft, "_deleteWordLeft", 293}, {k.deleteWordRight, "_deleteWordRight", 299},
		{k.deleteLineLeft, "_deleteLineLeft", 305}, {k.deleteLineRight, "_deleteLineRight", 311},
		{k.line, "_line", 317}, {k.historyNext, "_historyNext", 323}, {k.historyPrev, "_historyPrev", 329},
		{k.getDisplayPos, "_getDisplayPos", 335}, {k.moveCursor, "_moveCursor", 341}, {k.ttyWrite, "_ttyWrite", 347},
	} {
		name, ok := p.m.l.Prop(a.name)
		if !ok {
			return r.ThrowTypeError("readline: no property key %s", a.name)
		}
		// A data property up the chain answers with no code run, so no frame need show.
		get, err := r.NewRawMethod("get", 0, func(c js.RawCall) (js.Raw, error) {
			if v, ok := r.DataProperty(c.This(), name); ok {
				return v, nil
			}
			this := c.Lend(c.This())
			v, err := p.in("get", a.line, 19, this, js.Value{}, func(x *run) js.Value {
				return x.Get(a.line, 19, this, a.name)
			})
			return v.Raw(), err
		})
		if err != nil {
			return err
		}
		if err := proto.DefineAccessorProperty(a.key, get, js.Value{}, false, false); err != nil {
			return err
		}
	}
	return nil
}

// construct is function Interface(input, output, completer, terminal), which new or a plain call
// runs.
func (p *rlMod) construct(c js.FunctionCall) (out js.Value, err error) {
	x := p.m.newRun(p.f, "Interface", !c.NewTarget.IsUndefined())
	body := func() error {
		out = p.constructBody(x, c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		return x.Err
	}
	if x.Ctor {
		return out, p.f.Construct(x.Name, 102, 14, c.This, body)
	}
	return out, p.f.Method(x.Name, 102, 14, c.This, p.fn, body)
}

func (p *rlMod) constructBody(x *run, this, input, output, completer, terminal js.Value) js.Value {
	if !x.InstanceOf(102, 14, this, p.fn) {
		return x.Construct(103, 12, p.fn, input, output, completer, terminal)
	}
	wrapInput := false
	if !input.IsNullish() && x.Get(106, 14, input, "input").ToBoolean() && x.Get(107, 20, input, "completer").IsFunction() {
		wrapInput = !goutil.IsNumber(x.Get(107, 64, x.Get(107, 54, input, "completer"), "length"), 2)
	}
	if x.Err != nil {
		return js.Value{}
	}
	if wrapInput {
		real := x.Get(108, 11, input, "completer")
		x.Set(109, 21, input, "completer", x.Closure(&p.wrapInputT, "", 2, p.wrappedInput, x.Object("completer", real), false))
	} else if completer.IsFunction() && !goutil.IsNumber(x.Get(110, 59, completer, "length"), 2) && x.Err == nil {
		completer = x.Closure(&p.wrapT, "completer", 2, p.wrapped, x.Object("realCompleter", completer), false)
	}
	x.Do(115, 3, func() (js.Value, error) {
		return p.m.construct(js.FunctionCall{This: this, Arguments: []js.Value{input, output, completer, terminal}})
	})
	if goutil.Is(x.Get(118, 19, x.Get(118, 15, p.m.process, "env"), "TERM"), "dumb") {
		bound := x.Prim(119, 22, p.bind, p.ttyWriteDumb, this)
		x.Set(119, 20, this, "_ttyWrite", bound)
	}
	return js.Value{}
}

// wrappedInput is (v, cb) => cb(null, completer(v)), options.completer of one argument.
func (p *rlMod) wrappedInput(c js.FunctionCall) (js.Value, error) {
	return p.in("input.completer", 109, 43, c.This, js.Value{}, func(x *run) js.Value {
		v := x.Call(109, 43, goutil.Scoped(c.Data, "completer"), js.Value{}, "completer", c.Argument(0))
		return x.Call(109, 34, c.Argument(1), js.Value{}, "cb", x.Null(), v)
	})
}

// wrapped is (v, cb) => cb(null, realCompleter(v)), a completer of one argument.
func (p *rlMod) wrapped(c js.FunctionCall) (js.Value, error) {
	return p.in("completer", 112, 37, c.This, js.Value{}, func(x *run) js.Value {
		v := x.Call(112, 37, goutil.Scoped(c.Data, "realCompleter"), js.Value{}, "realCompleter", c.Argument(0))
		return x.Call(112, 28, c.Argument(1), js.Value{}, "cb", x.Null(), v)
	})
}

// questionFn is Interface.prototype.question(query, options, cb).
func (p *rlMod) questionFn(c js.FunctionCall) (js.Value, error) {
	this, query, options, cb := c.This, c.Argument(0), c.Argument(1), c.Argument(2)
	return p.in("question", 139, 15, this, p.question, func(x *run) js.Value {
		if options.IsFunction() {
			cb = options
		}
		if goutil.NotObject(options) {
			options = p.m.kEmptyObject
		}
		if x.Get(139, 15, options, "signal").ToBoolean() {
			x.validate(140, 5, util.ValidateAbortSignal, x.Get(140, 33, options, "signal"), x.Str("options.signal"))
			if x.Get(141, 24, x.Get(141, 17, options, "signal"), "aborted").ToBoolean() || x.Err != nil {
				return js.Value{}
			}
			onAbort := x.Closure(&p.onAbortT, "onAbort", 0, p.onAbort, x.Object("self", this), false)
			disposable := x.Call(149, 24, p.m.addAbortListener, js.Value{}, "addAbortListener", x.Get(149, 49, options, "signal"), onAbort)
			if cb.IsFunction() {
				cb = x.Closure(&p.cbT, "cb", 1, p.answer, x.Object("disposable", disposable, "originalCb", cb), false)
			} else {
				cb = x.GetK(154, 19, disposable, p.m.prim.dispose)
			}
		}
		if x.Err == nil && cb.IsFunction() {
			x.self(158, 9, 20, this, p.m.k.question, "kQuestion", query, cb)
		}
		return js.Value{}
	})
}

// onAbort is question's () => { this[kQuestionCancel](); }.
func (p *rlMod) onAbort(c js.FunctionCall) (js.Value, error) {
	return p.in("onAbort", 146, 11, c.This, js.Value{}, func(x *run) js.Value {
		x.self(146, 11, 28, goutil.Scoped(c.Data, "self"), p.m.k.questionCancel, "kQuestionCancel")
		return js.Value{}
	})
}

// answer is question's cb with a signal: it disposes of the abort listener and calls the caller's.
func (p *rlMod) answer(c js.FunctionCall) (js.Value, error) {
	return p.in("cb", 152, 17, c.This, js.Value{}, func(x *run) js.Value {
		x.CallK(152, 17, 32, goutil.Scoped(c.Data, "disposable"), p.m.prim.dispose, "disposable[SymbolDispose]")
		return x.Call(153, 14, goutil.Scoped(c.Data, "originalCb"), js.Value{}, "originalCb", c.Argument(0))
	})
}

// questionCustom is question[promisify.custom](query, options).
func (p *rlMod) questionCustom(c js.FunctionCall) (js.Value, error) {
	this, query, options := c.This, c.Argument(0), c.Argument(1)
	return p.in("question", 166, 15, this, p.custom, func(x *run) js.Value {
		if goutil.NotObject(options) {
			options = p.m.kEmptyObject
		}
		if signal := x.Get(166, 15, options, "signal"); !signal.IsNullish() && x.Get(166, 23, signal, "aborted").ToBoolean() {
			cause := x.Get(168, 57, x.Get(168, 50, options, "signal"), "reason")
			e := x.Construct(168, 7, p.m.abortError, js.Value{}, x.Object("cause", cause))
			return x.Prim(167, 12, p.promiseReject, e)
		}
		if x.Err != nil {
			return js.Value{}
		}
		exec := x.Closure(&p.execT, "", 2, p.executor, x.Object("self", this, "query", query, "options", options), false)
		return x.Construct(171, 10, p.promise, exec)
	})
}

// executor is the promisified question's promise's executor.
func (p *rlMod) executor(c js.FunctionCall) (js.Value, error) {
	resolve, reject := c.Argument(0), c.Argument(1)
	self, options := goutil.Scoped(c.Data, "self"), goutil.Scoped(c.Data, "options")
	return p.in("", 174, 17, c.This, js.Value{}, func(x *run) js.Value {
		cb := resolve
		if x.Get(174, 17, options, "signal").ToBoolean() {
			onAbort := x.Closure(&p.onAbortPT, "onAbort", 0, p.onAbortPromisified, x.Object("reject", reject, "options", options), false)
			disposable := x.Call(179, 26, p.m.addAbortListener, js.Value{}, "addAbortListener", x.Get(179, 51, options, "signal"), onAbort)
			cb = x.Closure(&p.cbPT, "cb", 1, p.answerPromisified, x.Object("disposable", disposable, "resolve", resolve), false)
		}
		x.Invoke(186, 10, self, "question", "this.question", goutil.Scoped(c.Data, "query"), options, cb)
		return js.Value{}
	})
}

// onAbortPromisified is the promisified question's onAbort: it rejects with an AbortError.
func (p *rlMod) onAbortPromisified(c js.FunctionCall) (js.Value, error) {
	return p.in("onAbort", 176, 59, c.This, js.Value{}, func(x *run) js.Value {
		cause := x.Get(176, 66, x.Get(176, 59, goutil.Scoped(c.Data, "options"), "signal"), "reason")
		e := x.Construct(176, 16, p.m.abortError, js.Value{}, x.Object("cause", cause))
		return x.Call(176, 9, goutil.Scoped(c.Data, "reject"), js.Value{}, "reject", e)
	})
}

// answerPromisified is the promisified question's cb with a signal.
func (p *rlMod) answerPromisified(c js.FunctionCall) (js.Value, error) {
	return p.in("cb", 181, 19, c.This, js.Value{}, func(x *run) js.Value {
		x.CallK(181, 19, 34, goutil.Scoped(c.Data, "disposable"), p.m.prim.dispose, "disposable[SymbolDispose]")
		x.Call(182, 9, goutil.Scoped(c.Data, "resolve"), js.Value{}, "resolve", c.Argument(0))
		return js.Value{}
	})
}

// createInterface is createInterface(input, output, completer, terminal).
func (p *rlMod) createInterface(c js.FunctionCall) (js.Value, error) {
	return p.in("createInterface", 212, 10, c.This, p.createFn, func(x *run) js.Value {
		return x.Construct(212, 10, p.fn, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
	})
}

// tabCompleteFn is Interface.prototype._tabComplete(lastKeypressWasTab), whose completer takes a
// callback.
func (p *rlMod) tabCompleteFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return p.in("Interface._tabComplete", 438, 8, this, p.tabComplete, func(x *run) js.Value {
		x.Invoke(438, 8, this, "pause", "this.pause")
		str := x.slice(439, 18, x.Get(439, 44, this, "line"), x.Number(0), x.Get(439, 58, this, "cursor"))
		completer := x.Get(440, 8, this, "completer")
		done := x.Closure(&p.tabDoneT, "", 2, p.tabDone, x.Object("self", this, "lastKeypressWasTab", c.Argument(0)), false)
		x.CallFn(440, 8, completer, this, "this.completer", str, done)
		return js.Value{}
	})
}

// tabDone is _tabComplete's completer callback (err, value).
func (p *rlMod) tabDone(c js.FunctionCall) (js.Value, error) {
	self, err, value := goutil.Scoped(c.Data, "self"), c.Argument(0), c.Argument(1)
	return p.in("", 441, 10, c.This, js.Value{}, func(x *run) js.Value {
		x.Invoke(441, 10, self, "resume", "this.resume")
		if x.Err == nil && err.ToBoolean() {
			s := x.ToStr(444, 52, x.Call(444, 52, p.m.inspect, js.Value{}, "inspect", err))
			x.Invoke(444, 12, self, "_writeToOutput", "this._writeToOutput", x.Add(444, 32, x.Text("Tab completion error: "), s))
			return js.Value{}
		}
		x.self(448, 9, 24, self, p.m.k.tabCompleter, "kTabCompleter", goutil.Scoped(c.Data, "lastKeypressWasTab"), value)
		return js.Value{}
	})
}

// ttyWriteDumbFn is _ttyWriteDumb(s, key), the _ttyWrite of an Interface on a dumb terminal.
func (p *rlMod) ttyWriteDumbFn(c js.FunctionCall) (js.Value, error) {
	this, s, key := c.This, c.Argument(0), c.Argument(1)
	k := &p.m.k
	return p.in("_ttyWriteDumb", 468, 7, this, p.ttyWriteDumb, func(x *run) js.Value {
		if !key.ToBoolean() {
			key = p.m.kEmptyObject
		}
		if goutil.Is(x.Get(469, 11, key, "name"), "escape") {
			return js.Value{}
		}
		if x.GetK(471, 11, this, k.sawReturnAt).ToBoolean() && !goutil.Is(x.Get(471, 33, key, "name"), "enter") {
			x.SetK(472, 24, this, k.sawReturnAt, x.Number(0))
		}
		if x.Get(474, 11, key, "ctrl").ToBoolean() {
			if goutil.Is(x.Get(475, 13, key, "name"), "c") {
				n := x.Invoke(476, 16, this, "listenerCount", "this.listenerCount", x.Str("SIGINT"))
				if x.Gt(476, 40, n, x.Number(0)) {
					x.Emit(477, 14, this, "this.emit", x.Str("SIGINT"))
				} else {
					x.Invoke(480, 14, this, "close", "this.close")
				}
				return js.Value{}
			}
			if goutil.Is(x.Get(484, 20, key, "name"), "d") {
				x.Invoke(485, 12, this, "close", "this.close")
				return js.Value{}
			}
		}
		name := x.Get(490, 15, key, "name")
		switch {
		case x.Err != nil:
		case goutil.Is(name, "return"):
			x.SetK(492, 26, this, k.sawReturnAt, x.Prim(492, 28, p.m.prim.dateNow))
			x.Invoke(493, 12, this, "_line", "this._line")
		case goutil.Is(name, "enter"):
			if goutil.IsNumber(x.GetK(498, 15, this, k.sawReturnAt), 0) ||
				x.Gt(499, 42, x.Sub(499, 21, x.Prim(499, 11, p.m.prim.dateNow), x.GetK(499, 27, this, k.sawReturnAt)), x.Get(499, 49, this, "crlfDelay")) {
				x.Invoke(500, 14, this, "_line", "this._line")
			}
			x.SetK(502, 26, this, k.sawReturnAt, x.Number(0))
		default:
			if s.IsString() && !s.EqualsString("") {
				x.Set(507, 19, this, "line", x.Add(507, 22, x.Get(507, 14, this, "line"), s))
				x.Set(508, 21, this, "cursor", x.Add(508, 26, x.Get(508, 14, this, "cursor"), x.Length(508, 26, s)))
				x.Invoke(509, 14, this, "_writeToOutput", "this._writeToOutput", s)
			}
		}
		return js.Value{}
	})
}
