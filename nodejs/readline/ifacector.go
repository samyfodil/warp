package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// construct is InterfaceConstructor(input, output, completer, terminal), constructed (new, or
// Interface's super) or called (readline.js's Interface calls it on its instance).
func (m *ifaceMod) construct(c js.FunctionCall) (js.Value, error) {
	x := &run{m: m, f: m.f, name: "InterfaceConstructor", ctor: !c.NewTarget.IsUndefined()}
	body := func() error {
		m.constructBody(x, c.This, c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3))
		return x.err
	}
	if x.ctor {
		return js.Value{}, m.f.Construct(x.name, 137, 22, c.This, body)
	}
	return js.Value{}, m.f.Method(x.name, 137, 22, c.This, m.ctor, body)
}

func (m *ifaceMod) constructBody(x *run, this, input, output, completer, terminal js.Value) {
	r, k := m.r, &m.k
	x.setK(137, 22, this, k.sawReturnAt, x.number(0))
	x.set(140, 28, this, "isCompletionEnabled", x.bool(true))
	x.setK(141, 22, this, k.sawKeyPress, x.bool(false))
	x.setK(142, 22, this, k.previousKey, x.null())
	x.set(143, 26, this, "escapeCodeTimeout", x.number(escapeCodeTimeout))
	x.set(144, 16, this, "tabSize", x.number(8))
	x.callFn(146, 3, m.eventEmitter, this, "EventEmitter")

	var history, historySize, signal, crlfDelay js.Value
	removeHistoryDuplicates := x.bool(false)
	prompt := x.str("> ")
	if !input.IsNullish() && x.get(155, 12, input, "input").ToBoolean() {
		output = x.get(157, 20, input, "output")
		completer = x.get(158, 23, input, "completer")
		terminal = x.get(159, 22, input, "terminal")
		history = x.get(160, 21, input, "history")
		historySize = x.get(161, 25, input, "historySize")
		signal = x.get(162, 20, input, "signal")
		if x.err == nil && !x.get(163, 15, input, "tabSize").IsUndefined() {
			x.validate(164, 7, util.ValidateUint32, x.get(164, 28, input, "tabSize"), x.str("tabSize"), x.bool(true))
			x.set(165, 20, this, "tabSize", x.get(165, 28, input, "tabSize"))
		}
		removeHistoryDuplicates = x.get(167, 37, input, "removeHistoryDuplicates")
		if x.err == nil && !x.get(168, 15, input, "prompt").IsUndefined() {
			prompt = x.get(169, 22, input, "prompt")
		}
		if x.err == nil && !x.get(171, 15, input, "escapeCodeTimeout").IsUndefined() {
			if t := x.get(172, 32, input, "escapeCodeTimeout"); x.err == nil && finite(t) {
				x.set(173, 32, this, "escapeCodeTimeout", x.get(173, 40, input, "escapeCodeTimeout"))
			} else if cur := x.get(177, 16, this, "escapeCodeTimeout"); x.err == nil {
				x.do(175, 15, func() (js.Value, error) {
					return js.Value{}, errors.ArgValue(r, "input.escapeCodeTimeout", cur, "")
				})
			}
		}
		if signal.ToBoolean() {
			x.validate(183, 7, util.ValidateAbortSignal, signal, x.str("options.signal"))
		}
		crlfDelay = x.get(186, 23, input, "crlfDelay")
		input = x.get(187, 19, input, "input")
	}
	if x.err != nil {
		return
	}
	if !completer.IsUndefined() && !completer.IsFunction() {
		x.do(191, 11, func() (js.Value, error) { return js.Value{}, errors.ArgValue(r, "completer", completer, "") })
	}
	if history.IsUndefined() {
		history = x.array()
	} else {
		x.validate(197, 5, util.ValidateArray, history, x.str("history"))
	}
	if historySize.IsUndefined() {
		historySize = x.number(kHistorySize)
	}
	x.validate(204, 3, util.ValidateNumber, historySize, x.str("historySize"), x.number(0))
	if x.err == nil && terminal.IsUndefined() && !output.IsNullish() {
		terminal = x.bool(x.get(209, 25, output, "isTTY").ToBoolean())
	}

	x.set(214, 13, this, "line", x.str(""))
	x.setK(215, 26, this, m.kSubstringSearch, x.null())
	x.set(216, 15, this, "output", output)
	x.set(217, 14, this, "input", input)
	x.setK(218, 20, this, k.undoStack, x.array())
	x.setK(219, 20, this, k.redoStack, x.array())
	x.set(220, 16, this, "history", history)
	x.set(221, 20, this, "historySize", historySize)
	x.setK(228, 19, this, k.killRing, x.array())
	x.setK(229, 25, this, k.killRingCursor, x.number(0))
	x.set(231, 32, this, "removeHistoryDuplicates", x.bool(removeHistoryDuplicates.ToBoolean()))
	delay := x.number(kMincrlfDelay)
	if crlfDelay.ToBoolean() {
		delay = x.prim(233, 5, m.prim.mathMax, x.number(kMincrlfDelay), crlfDelay)
	}
	x.set(232, 18, this, "crlfDelay", delay)
	x.set(235, 18, this, "completer", completer)
	x.invoke(237, 8, this, "setPrompt", "this.setPrompt", prompt)
	x.set(239, 17, this, "terminal", x.bool(terminal.ToBoolean()))

	scope := x.object("self", this, "input", input, "output", output)
	onerror := x.closure(&m.onerrorT, "onerror", 1, m.onerror, scope, true)
	ondata := x.closure(&m.ondataT, "ondata", 1, m.ondata, scope, true)
	onend := x.closure(&m.onendT, "onend", 0, m.onend, scope, true)
	ontermend := x.closure(&m.ontermendT, "ontermend", 0, m.ontermend, scope, true)
	onkeypress := x.closure(&m.onkeypressT, "onkeypress", 2, m.onkeypress, scope, true)
	onresize := x.closure(&m.onresizeT, "onresize", 0, m.onresize, scope, true)
	for _, p := range []struct {
		name string
		v    js.Value
	}{{"onerror", onerror}, {"ondata", ondata}, {"onend", onend}, {"ontermend", ontermend}, {"onkeypress", onkeypress}, {"onresize", onresize}} {
		if x.err == nil {
			x.fail(m.l.define(scope, p.name, p.v))
		}
	}

	x.setK(282, 27, this, k.lineObjectStream, js.Value{})
	x.invoke(284, 9, input, "on", "input.on", x.str("error"), onerror)
	if x.err != nil {
		return
	}
	if !x.get(286, 13, this, "terminal").ToBoolean() {
		onSelfClose := x.closure(&m.closeWithoutT, "onSelfCloseWithoutTerminal", 0, m.onSelfCloseWithoutTerminal, scope, true)
		x.invoke(293, 11, input, "on", "input.on", x.str("data"), ondata)
		x.invoke(294, 11, input, "on", "input.on", x.str("end"), onend)
		x.invoke(295, 10, this, "once", "self.once", x.str("close"), onSelfClose)
		x.setK(296, 20, this, k.decoder, x.construct(296, 22, m.stringDecoder, x.str("utf8")))
	} else {
		onSelfClose := x.closure(&m.closeWithT, "onSelfCloseWithTerminal", 0, m.onSelfCloseWithTerminal, scope, true)
		if x.err == nil && m.emitKeypressEvents.IsUndefined() {
			x.do(307, 28, func() (js.Value, error) {
				f, err := builtin.Require(r, "internal/readline/emitKeypressEvents")
				return js.Value{}, keep(&m.emitKeypressEvents, f, err)
			})
		}
		x.call(308, 5, m.emitKeypressEvents, js.Value{}, "emitKeypressEvents", input, this)
		x.invoke(311, 11, input, "on", "input.on", x.str("keypress"), onkeypress)
		x.invoke(312, 11, input, "on", "input.on", x.str("end"), ontermend)
		x.self(314, 9, 22, this, k.setRawMode, "kSetRawMode", x.bool(true))
		x.set(315, 19, this, "terminal", x.bool(true))
		x.set(318, 17, this, "cursor", x.number(0))
		x.set(320, 23, this, "historyIndex", x.number(-1))
		if !output.IsNullish() {
			x.invoke(323, 14, output, "on", "output.on", x.str("resize"), onresize)
		}
		x.invoke(325, 10, this, "once", "self.once", x.str("close"), onSelfClose)
	}
	if x.err == nil && signal.ToBoolean() {
		onAborted := x.closure(&m.onAbortedT, "onAborted", 0, m.onAborted, scope, false)
		if x.get(330, 16, signal, "aborted").ToBoolean() {
			x.invoke(331, 15, m.process, "nextTick", "process.nextTick", onAborted)
		} else if x.err == nil {
			disposable := x.call(333, 26, m.addAbortListener, js.Value{}, "addAbortListener", signal, onAborted)
			once := x.get(334, 12, this, "once")
			x.callFn(334, 12, once, this, "self.once", x.str("close"), x.getK(334, 36, disposable, m.prim.dispose))
		}
	}
	x.set(339, 13, this, "line", x.str(""))
	x.invoke(341, 9, input, "resume", "input.resume")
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
		return x.emit(243, 10, scoped(scope, "self"), "self.emit", x.str("error"), c.Argument(0))
	})
}

func (m *ifaceMod) ondata(c js.FunctionCall) (js.Value, error) {
	return m.closure("ondata", 247, 9, c, func(x *run, scope js.Value) js.Value {
		x.self(247, 9, 23, scoped(scope, "self"), m.k.normalWrite, "kNormalWrite", c.Argument(0))
		return js.Value{}
	})
}

func (m *ifaceMod) onend(c js.FunctionCall) (js.Value, error) {
	return m.closure("onend", 252, 18, c, func(x *run, scope js.Value) js.Value {
		self, k := scoped(scope, "self"), &m.k
		if x.getK(252, 18, self, k.lineBuffer).IsString() &&
			x.gt(253, 35, x.length(253, 28, x.getK(253, 13, self, k.lineBuffer)), x.number(0)) {
			emit := x.get(255, 12, self, "emit")
			x.callFn(255, 12, emit, self, "self.emit", x.str("line"), x.getK(255, 29, self, k.lineBuffer))
		}
		x.invoke(257, 10, self, "close", "self.close")
		return js.Value{}
	})
}

func (m *ifaceMod) ontermend(c js.FunctionCall) (js.Value, error) {
	return m.closure("ontermend", 261, 14, c, func(x *run, scope js.Value) js.Value {
		self := scoped(scope, "self")
		if x.get(261, 21, self, "line").IsString() &&
			x.gt(261, 59, x.length(261, 52, x.get(261, 47, self, "line")), x.number(0)) {
			emit := x.get(262, 12, self, "emit")
			x.callFn(262, 12, emit, self, "self.emit", x.str("line"), x.get(262, 30, self, "line"))
		}
		x.invoke(264, 10, self, "close", "self.close")
		return js.Value{}
	})
}

func (m *ifaceMod) onkeypress(c js.FunctionCall) (js.Value, error) {
	return m.closure("onkeypress", 268, 9, c, func(x *run, scope js.Value) js.Value {
		self, key := scoped(scope, "self"), c.Argument(1)
		x.self(268, 9, 20, self, m.k.ttyWrite, "kTtyWrite", c.Argument(0), key)
		if x.err != nil || key.IsNullish() || !x.get(269, 12, key, "sequence").ToBoolean() {
			return js.Value{}
		}
		ch := x.codePointAt(273, 18, x.get(273, 49, key, "sequence"), x.number(0))
		if x.ge(274, 14, ch, x.number(0xd800)) && x.le(274, 30, ch, x.number(0xdfff)) {
			x.self(274, 45, 59, self, m.k.refreshLine, "kRefreshLine")
		}
		return js.Value{}
	})
}

func (m *ifaceMod) onresize(c js.FunctionCall) (js.Value, error) {
	return m.closure("onresize", 279, 9, c, func(x *run, scope js.Value) js.Value {
		x.self(279, 9, 23, scoped(scope, "self"), m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) onSelfCloseWithoutTerminal(c js.FunctionCall) (js.Value, error) {
	return m.closure("onSelfCloseWithoutTerminal", 288, 13, c, func(x *run, scope js.Value) js.Value {
		input := scoped(scope, "input")
		x.invoke(288, 13, input, "removeListener", "input.removeListener", x.str("data"), scoped(scope, "ondata"))
		x.invoke(289, 13, input, "removeListener", "input.removeListener", x.str("error"), scoped(scope, "onerror"))
		x.invoke(290, 13, input, "removeListener", "input.removeListener", x.str("end"), scoped(scope, "onend"))
		return js.Value{}
	})
}

func (m *ifaceMod) onSelfCloseWithTerminal(c js.FunctionCall) (js.Value, error) {
	return m.closure("onSelfCloseWithTerminal", 299, 13, c, func(x *run, scope js.Value) js.Value {
		input, output := scoped(scope, "input"), scoped(scope, "output")
		x.invoke(299, 13, input, "removeListener", "input.removeListener", x.str("keypress"), scoped(scope, "onkeypress"))
		x.invoke(300, 13, input, "removeListener", "input.removeListener", x.str("error"), scoped(scope, "onerror"))
		x.invoke(301, 13, input, "removeListener", "input.removeListener", x.str("end"), scoped(scope, "ontermend"))
		if !output.IsNullish() {
			x.invoke(303, 16, output, "removeListener", "output.removeListener", x.str("resize"), scoped(scope, "onresize"))
		}
		return js.Value{}
	})
}

func (m *ifaceMod) onAborted(c js.FunctionCall) (js.Value, error) {
	return m.in("onAborted", 329, 34, c.This, js.Value{}, func(x *run) js.Value {
		return x.invoke(329, 34, scoped(c.Data, "self"), "close", "self.close")
	})
}
