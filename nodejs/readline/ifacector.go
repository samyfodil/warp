package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// construct is InterfaceConstructor(input, output, completer, terminal), constructed (new, or
// Interface's super) or called (readline.js's Interface calls it on its instance).
func (m *ifaceMod) construct(c js.FunctionCall) (js.Value, error) {
	x := m.newRun(m.f, "InterfaceConstructor", !c.NewTarget.IsUndefined())
	body := func() error {
		m.constructBody(x, c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		return x.Err
	}
	if x.Ctor {
		return js.Value{}, m.f.Construct(x.Name, 137, 22, c.This, body)
	}
	return js.Value{}, m.f.Method(x.Name, 137, 22, c.This, m.ctor, body)
}

func (m *ifaceMod) constructBody(x *run, this, input, output, completer, terminal js.Value) {
	r, k := m.r, &m.k
	x.SetK(137, 22, this, k.sawReturnAt, x.Number(0))
	x.Set(140, 28, this, "isCompletionEnabled", x.Bool(true))
	x.SetK(141, 22, this, k.sawKeyPress, x.Bool(false))
	x.SetK(142, 22, this, k.previousKey, x.Null())
	x.Set(143, 26, this, "escapeCodeTimeout", x.Number(escapeCodeTimeout))
	x.Set(144, 16, this, "tabSize", x.Number(8))
	x.CallFn(146, 3, m.eventEmitter, this, "EventEmitter")

	var history, historySize, signal, crlfDelay js.Value
	removeHistoryDuplicates := x.Bool(false)
	prompt := x.Str("> ")
	if !input.IsNullish() && x.Get(155, 12, input, "input").ToBoolean() {
		output = x.Get(157, 20, input, "output")
		completer = x.Get(158, 23, input, "completer")
		terminal = x.Get(159, 22, input, "terminal")
		history = x.Get(160, 21, input, "history")
		historySize = x.Get(161, 25, input, "historySize")
		signal = x.Get(162, 20, input, "signal")
		if x.Err == nil && !x.Get(163, 15, input, "tabSize").IsUndefined() {
			x.validate(164, 7, util.ValidateUint32, x.Get(164, 28, input, "tabSize"), x.Str("tabSize"), x.Bool(true))
			x.Set(165, 20, this, "tabSize", x.Get(165, 28, input, "tabSize"))
		}
		removeHistoryDuplicates = x.Get(167, 37, input, "removeHistoryDuplicates")
		if x.Err == nil && !x.Get(168, 15, input, "prompt").IsUndefined() {
			prompt = x.Get(169, 22, input, "prompt")
		}
		if x.Err == nil && !x.Get(171, 15, input, "escapeCodeTimeout").IsUndefined() {
			if t := x.Get(172, 32, input, "escapeCodeTimeout"); x.Err == nil && finite(t) {
				x.Set(173, 32, this, "escapeCodeTimeout", x.Get(173, 40, input, "escapeCodeTimeout"))
			} else if cur := x.Get(177, 16, this, "escapeCodeTimeout"); x.Err == nil {
				x.Do(175, 15, func() (js.Value, error) {
					return js.Value{}, errors.ArgValue(r, "input.escapeCodeTimeout", cur, "")
				})
			}
		}
		if signal.ToBoolean() {
			x.validate(183, 7, util.ValidateAbortSignal, signal, x.Str("options.signal"))
		}
		crlfDelay = x.Get(186, 23, input, "crlfDelay")
		input = x.Get(187, 19, input, "input")
	}
	if x.Err != nil {
		return
	}
	if !completer.IsUndefined() && !completer.IsFunction() {
		x.Do(191, 11, func() (js.Value, error) { return js.Value{}, errors.ArgValue(r, "completer", completer, "") })
	}
	if history.IsUndefined() {
		history = x.Array()
	} else {
		x.validate(197, 5, util.ValidateArray, history, x.Str("history"))
	}
	if historySize.IsUndefined() {
		historySize = x.Number(kHistorySize)
	}
	x.validate(204, 3, util.ValidateNumber, historySize, x.Str("historySize"), x.Number(0))
	if x.Err == nil && terminal.IsUndefined() && !output.IsNullish() {
		terminal = x.Bool(x.Get(209, 25, output, "isTTY").ToBoolean())
	}

	x.Set(214, 13, this, "line", x.Str(""))
	x.SetK(215, 26, this, m.kSubstringSearch, x.Null())
	x.Set(216, 15, this, "output", output)
	x.Set(217, 14, this, "input", input)
	x.SetK(218, 20, this, k.undoStack, x.Array())
	x.SetK(219, 20, this, k.redoStack, x.Array())
	x.Set(220, 16, this, "history", history)
	x.Set(221, 20, this, "historySize", historySize)
	x.SetK(228, 19, this, k.killRing, x.Array())
	x.SetK(229, 25, this, k.killRingCursor, x.Number(0))
	x.Set(231, 32, this, "removeHistoryDuplicates", x.Bool(removeHistoryDuplicates.ToBoolean()))
	delay := x.Number(kMincrlfDelay)
	if crlfDelay.ToBoolean() {
		delay = x.Prim(233, 5, m.prim.mathMax, x.Number(kMincrlfDelay), crlfDelay)
	}
	x.Set(232, 18, this, "crlfDelay", delay)
	x.Set(235, 18, this, "completer", completer)
	x.Invoke(237, 8, this, "setPrompt", "this.setPrompt", prompt)
	x.Set(239, 17, this, "terminal", x.Bool(terminal.ToBoolean()))

	scope := x.Object("self", this, "input", input, "output", output)
	onerror := x.Closure(&m.onerrorT, "onerror", 1, m.onerror, scope, true)
	ondata := x.Closure(&m.ondataT, "ondata", 1, m.ondata, scope, true)
	onend := x.Closure(&m.onendT, "onend", 0, m.onend, scope, true)
	ontermend := x.Closure(&m.ontermendT, "ontermend", 0, m.ontermend, scope, true)
	onkeypress := x.Closure(&m.onkeypressT, "onkeypress", 2, m.onkeypress, scope, true)
	onresize := x.Closure(&m.onresizeT, "onresize", 0, m.onresize, scope, true)
	for _, p := range []struct {
		name string
		v    js.Value
	}{{"onerror", onerror}, {"ondata", ondata}, {"onend", onend}, {"ontermend", ontermend}, {"onkeypress", onkeypress}, {"onresize", onresize}} {
		if x.Err == nil {
			x.Fail(m.l.Define(scope, p.name, p.v))
		}
	}

	x.SetK(282, 27, this, k.lineObjectStream, js.Value{})
	x.Invoke(284, 9, input, "on", "input.on", x.Str("error"), onerror)
	if x.Err != nil {
		return
	}
	if !x.Get(286, 13, this, "terminal").ToBoolean() {
		onSelfClose := x.Closure(&m.closeWithoutT, "onSelfCloseWithoutTerminal", 0, m.onSelfCloseWithoutTerminal, scope, true)
		x.Invoke(293, 11, input, "on", "input.on", x.Str("data"), ondata)
		x.Invoke(294, 11, input, "on", "input.on", x.Str("end"), onend)
		x.Invoke(295, 10, this, "once", "self.once", x.Str("close"), onSelfClose)
		x.SetK(296, 20, this, k.decoder, x.Construct(296, 22, m.stringDecoder, x.Str("utf8")))
	} else {
		onSelfClose := x.Closure(&m.closeWithT, "onSelfCloseWithTerminal", 0, m.onSelfCloseWithTerminal, scope, true)
		if x.Err == nil && m.emitKeypressEvents.IsUndefined() {
			x.Do(307, 28, func() (js.Value, error) {
				f, err := builtin.Require(r, "internal/readline/emitKeypressEvents")
				return js.Value{}, keep(&m.emitKeypressEvents, f, err)
			})
		}
		x.Call(308, 5, m.emitKeypressEvents, js.Value{}, "emitKeypressEvents", input, this)
		x.Invoke(311, 11, input, "on", "input.on", x.Str("keypress"), onkeypress)
		x.Invoke(312, 11, input, "on", "input.on", x.Str("end"), ontermend)
		x.self(314, 9, 22, this, k.setRawMode, "kSetRawMode", x.Bool(true))
		x.Set(315, 19, this, "terminal", x.Bool(true))
		x.Set(318, 17, this, "cursor", x.Number(0))
		x.Set(320, 23, this, "historyIndex", x.Number(-1))
		if !output.IsNullish() {
			x.Invoke(323, 14, output, "on", "output.on", x.Str("resize"), onresize)
		}
		x.Invoke(325, 10, this, "once", "self.once", x.Str("close"), onSelfClose)
	}
	if x.Err == nil && signal.ToBoolean() {
		onAborted := x.Closure(&m.onAbortedT, "onAborted", 0, m.onAborted, scope, false)
		if x.Get(330, 16, signal, "aborted").ToBoolean() {
			x.Invoke(331, 15, m.process, "nextTick", "process.nextTick", onAborted)
		} else if x.Err == nil {
			disposable := x.Call(333, 26, m.addAbortListener, js.Value{}, "addAbortListener", signal, onAborted)
			once := x.Get(334, 12, this, "once")
			x.CallFn(334, 12, once, this, "self.once", x.Str("close"), x.GetK(334, 36, disposable, m.prim.dispose))
		}
	}
	x.Set(339, 13, this, "line", x.Str(""))
	x.Invoke(341, 9, input, "resume", "input.resume")
}

// finite is NumberIsFinite(v).
func finite(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

// closure is the body of one of the constructor's closures, with the scope it made.
func (m *ifaceMod) closure(name string, line, col int, c js.FunctionCall, body func(x *run, scope js.Value) js.Value) (js.Value, error) {
	return m.in(name, line, col, c.This, js.Value{}, func(x *run) js.Value { return body(x, c.Data) })
}

func (m *ifaceMod) onerror(c js.FunctionCall) (js.Value, error) {
	return m.closure("onerror", 243, 10, c, func(x *run, scope js.Value) js.Value {
		return x.Emit(243, 10, goutil.Scoped(scope, "self"), "self.emit", x.Str("error"), c.Argument(0))
	})
}

func (m *ifaceMod) ondata(c js.FunctionCall) (js.Value, error) {
	return m.closure("ondata", 247, 9, c, func(x *run, scope js.Value) js.Value {
		x.self(247, 9, 23, goutil.Scoped(scope, "self"), m.k.normalWrite, "kNormalWrite", c.Argument(0))
		return js.Value{}
	})
}

func (m *ifaceMod) onend(c js.FunctionCall) (js.Value, error) {
	return m.closure("onend", 252, 18, c, func(x *run, scope js.Value) js.Value {
		self, k := goutil.Scoped(scope, "self"), &m.k
		if x.GetK(252, 18, self, k.lineBuffer).IsString() &&
			x.Gt(253, 35, x.Length(253, 28, x.GetK(253, 13, self, k.lineBuffer)), x.Number(0)) {
			emit := x.Get(255, 12, self, "emit")
			x.CallFn(255, 12, emit, self, "self.emit", x.Str("line"), x.GetK(255, 29, self, k.lineBuffer))
		}
		x.Invoke(257, 10, self, "close", "self.close")
		return js.Value{}
	})
}

func (m *ifaceMod) ontermend(c js.FunctionCall) (js.Value, error) {
	return m.closure("ontermend", 261, 14, c, func(x *run, scope js.Value) js.Value {
		self := goutil.Scoped(scope, "self")
		if x.Get(261, 21, self, "line").IsString() &&
			x.Gt(261, 59, x.Length(261, 52, x.Get(261, 47, self, "line")), x.Number(0)) {
			emit := x.Get(262, 12, self, "emit")
			x.CallFn(262, 12, emit, self, "self.emit", x.Str("line"), x.Get(262, 30, self, "line"))
		}
		x.Invoke(264, 10, self, "close", "self.close")
		return js.Value{}
	})
}

func (m *ifaceMod) onkeypress(c js.FunctionCall) (js.Value, error) {
	return m.closure("onkeypress", 268, 9, c, func(x *run, scope js.Value) js.Value {
		self, key := goutil.Scoped(scope, "self"), c.Argument(1)
		x.self(268, 9, 20, self, m.k.ttyWrite, "kTtyWrite", c.Argument(0), key)
		if x.Err != nil || key.IsNullish() || !x.Get(269, 12, key, "sequence").ToBoolean() {
			return js.Value{}
		}
		ch := x.codePointAt(273, 18, x.Get(273, 49, key, "sequence"), x.Number(0))
		if x.Ge(274, 14, ch, x.Number(0xd800)) && x.Le(274, 30, ch, x.Number(0xdfff)) {
			x.self(274, 45, 59, self, m.k.refreshLine, "kRefreshLine")
		}
		return js.Value{}
	})
}

func (m *ifaceMod) onresize(c js.FunctionCall) (js.Value, error) {
	return m.closure("onresize", 279, 9, c, func(x *run, scope js.Value) js.Value {
		x.self(279, 9, 23, goutil.Scoped(scope, "self"), m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) onSelfCloseWithoutTerminal(c js.FunctionCall) (js.Value, error) {
	return m.closure("onSelfCloseWithoutTerminal", 288, 13, c, func(x *run, scope js.Value) js.Value {
		input := goutil.Scoped(scope, "input")
		x.Invoke(288, 13, input, "removeListener", "input.removeListener", x.Str("data"), goutil.Scoped(scope, "ondata"))
		x.Invoke(289, 13, input, "removeListener", "input.removeListener", x.Str("error"), goutil.Scoped(scope, "onerror"))
		x.Invoke(290, 13, input, "removeListener", "input.removeListener", x.Str("end"), goutil.Scoped(scope, "onend"))
		return js.Value{}
	})
}

func (m *ifaceMod) onSelfCloseWithTerminal(c js.FunctionCall) (js.Value, error) {
	return m.closure("onSelfCloseWithTerminal", 299, 13, c, func(x *run, scope js.Value) js.Value {
		input, output := goutil.Scoped(scope, "input"), goutil.Scoped(scope, "output")
		x.Invoke(299, 13, input, "removeListener", "input.removeListener", x.Str("keypress"), goutil.Scoped(scope, "onkeypress"))
		x.Invoke(300, 13, input, "removeListener", "input.removeListener", x.Str("error"), goutil.Scoped(scope, "onerror"))
		x.Invoke(301, 13, input, "removeListener", "input.removeListener", x.Str("end"), goutil.Scoped(scope, "ontermend"))
		if !output.IsNullish() {
			x.Invoke(303, 16, output, "removeListener", "output.removeListener", x.Str("resize"), goutil.Scoped(scope, "onresize"))
		}
		return js.Value{}
	})
}

func (m *ifaceMod) onAborted(c js.FunctionCall) (js.Value, error) {
	return m.in("onAborted", 329, 34, c.This, js.Value{}, func(x *run) js.Value {
		return x.Invoke(329, 34, goutil.Scoped(c.Data, "self"), "close", "self.close")
	})
}
