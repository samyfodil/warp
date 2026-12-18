package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// [kTtyWrite](s, key): a keypress on a terminal, and Interface.prototype[Symbol.asyncIterator].

func (m *ifaceMod) ttyWrite(c js.FunctionCall) (js.Value, error) {
	return m.method("[_ttyWrite]", 1061, 29, c, func(x *run) js.Value {
		this, k, s, key := c.This, &m.k, c.Argument(0), c.Argument(1)
		previousKey := x.getK(1061, 29, this, k.previousKey)
		if !key.ToBoolean() {
			key = m.kEmptyObject
		}
		x.setK(1063, 24, this, k.previousKey, key)
		if !x.get(1065, 14, key, "meta").ToBoolean() || x.err == nil && !is(x.get(1065, 26, key, "name"), "y") {
			x.setK(1067, 22, this, k.yanking, x.bool(false))
		}
		if x.err != nil {
			return js.Value{}
		}
		upDown := is(x.get(1072, 12, key, "name"), "up") || x.err == nil && is(x.get(1072, 33, key, "name"), "down")
		if upDown && !x.get(1073, 12, key, "ctrl").ToBoolean() && !x.get(1074, 12, key, "meta").ToBoolean() &&
			!x.get(1075, 12, key, "shift").ToBoolean() && x.err == nil {
			if x.getK(1077, 15, this, m.kSubstringSearch).IsNull() && x.err == nil {
				search := x.slice(1078, 34, x.get(1079, 16, this, "line"), x.number(0), x.get(1081, 16, this, "cursor"))
				x.setK(1078, 32, this, m.kSubstringSearch, search)
			}
		} else if x.err == nil && !x.getK(1084, 20, this, m.kSubstringSearch).IsNull() && x.err == nil {
			x.setK(1085, 30, this, m.kSubstringSearch, x.null())
			if x.length(1087, 24, x.get(1087, 16, this, "history")).StrictEquals(x.get(1087, 40, this, "historyIndex")) && x.err == nil {
				x.set(1088, 27, this, "historyIndex", x.number(-1))
			}
		}
		if x.err != nil {
			return js.Value{}
		}
		if x.get(1093, 20, key, "sequence").IsString() {
			switch cp := x.codePointAt(1094, 15, x.get(1094, 46, key, "sequence"), x.number(0)); {
			case x.err != nil:
				return js.Value{}
			case cp.StrictEquals(x.number(0x1f)):
				x.self(1096, 15, 22, this, k.undo, "kUndo")
				return js.Value{}
			case cp.StrictEquals(x.number(0x1e)):
				x.self(1099, 15, 22, this, k.redo, "kRedo")
				return js.Value{}
			}
		}
		if is(x.get(1108, 13, key, "name"), "escape") || x.err != nil {
			return js.Value{}
		}
		if x.get(1110, 13, key, "ctrl").ToBoolean() && x.get(1110, 25, key, "shift").ToBoolean() {
			m.ctrlShift(x, this, x.get(1112, 19, key, "name"))
		} else if x.err == nil && x.get(1123, 20, key, "ctrl").ToBoolean() {
			m.ctrlKey(x, this, x.get(1126, 19, key, "name"))
		} else if x.err == nil && x.get(1237, 20, key, "meta").ToBoolean() {
			m.metaKey(x, this, x.get(1240, 19, key, "name"))
		} else if x.err == nil {
			m.plainKey(x, this, s, key, previousKey)
		}
		return js.Value{}
	})
}

func (m *ifaceMod) ctrlShift(x *run, this, name js.Value) {
	switch {
	case is(name, "backspace"):
		x.self(1116, 15, 32, this, m.k.deleteLineLeft, "kDeleteLineLeft")
	case is(name, "delete"):
		x.self(1120, 15, 33, this, m.k.deleteLineRight, "kDeleteLineRight")
	}
}

// moveBy is this[kMoveCursor](-charLengthLeft(this.line, this.cursor)) (left), or with
// +charLengthAt, at line.
func (x *run) moveBy(line int, left bool, this js.Value) {
	lineCol, cursorCol := 48, 59
	if left {
		lineCol, cursorCol = 50, 61
	}
	x.selfA(line, 15, 28, this, x.m.k.moveCursor, "kMoveCursor", func() []js.Value {
		n := x.charLength(line, 30, left, x.get(line, lineCol, this, "line"), x.get(line, cursorCol, this, "cursor"))
		if left && x.err == nil {
			f, _ := n.ToNumber()
			n = x.number(-f)
		}
		return []js.Value{n}
	})
}

func (m *ifaceMod) ctrlKey(x *run, this, name js.Value) {
	k := &m.k
	switch {
	case is(name, "c"):
		n := x.invoke(1128, 20, this, "listenerCount", "this.listenerCount", x.str("SIGINT"))
		if x.gt(1128, 44, n, x.number(0)) {
			x.emit(1129, 18, this, "this.emit", x.str("SIGINT"))
		} else if x.err == nil {
			x.invoke(1132, 18, this, "close", "this.close")
			m.questionReject(x, 1133, this, "Aborted with Ctrl+C")
		}
	case is(name, "h"):
		x.self(1138, 15, 28, this, k.deleteLeft, "kDeleteLeft")
	case is(name, "d"):
		if zero(x.get(1142, 20, this, "cursor")) && zero(x.length(1142, 46, x.get(1142, 41, this, "line"))) {
			x.invoke(1144, 18, this, "close", "this.close")
			m.questionReject(x, 1145, this, "Aborted with Ctrl+D")
		} else if x.err == nil && x.lt(1146, 34, x.get(1146, 27, this, "cursor"), x.length(1146, 46, x.get(1146, 41, this, "line"))) {
			x.self(1147, 17, 31, this, k.deleteRight, "kDeleteRight")
		}
	case is(name, "u"):
		x.self(1152, 15, 32, this, k.deleteLineLeft, "kDeleteLineLeft")
	case is(name, "k"):
		x.self(1156, 15, 33, this, k.deleteLineRight, "kDeleteLineRight")
	case is(name, "a"):
		x.self(1160, 15, 28, this, k.moveCursor, "kMoveCursor", x.number(math.Inf(-1)))
	case is(name, "e"):
		x.self(1164, 15, 28, this, k.moveCursor, "kMoveCursor", x.number(math.Inf(1)))
	case is(name, "b"):
		x.moveBy(1168, true, this)
	case is(name, "f"):
		x.moveBy(1172, false, this)
	case is(name, "l"):
		x.call(1176, 11, m.cursorTo, js.Value{}, "cursorTo", x.get(1176, 25, this, "output"), x.number(0), x.number(0))
		x.call(1177, 11, m.clearScreenDown, js.Value{}, "clearScreenDown", x.get(1177, 32, this, "output"))
		x.self(1178, 15, 29, this, k.refreshLine, "kRefreshLine")
	case is(name, "n"):
		x.self(1182, 15, 29, this, k.historyNext, "kHistoryNext")
	case is(name, "p"):
		x.self(1186, 15, 29, this, k.historyPrev, "kHistoryPrev")
	case is(name, "y"):
		x.self(1190, 15, 22, this, k.yank, "kYank")
	case is(name, "z"):
		m.suspend(x, this)
	case is(name, "w"), is(name, "backspace"):
		x.self(1222, 15, 32, this, k.deleteWordLeft, "kDeleteWordLeft")
	case is(name, "delete"):
		x.self(1226, 15, 33, this, k.deleteWordRight, "kDeleteWordRight")
	case is(name, "left"):
		x.self(1230, 15, 26, this, k.wordLeft, "kWordLeft")
	case is(name, "right"):
		x.self(1234, 15, 27, this, k.wordRight, "kWordRight")
	}
}

// questionReject is this[kQuestionReject]?.(new AbortError(message)), at line.
func (m *ifaceMod) questionReject(x *run, line int, this js.Value, message string) {
	reject := x.getK(line, 17, this, m.k.questionReject)
	if x.err != nil || reject.IsNullish() {
		return
	}
	e := x.construct(line, 37, m.abortError, x.str(message))
	x.callFn(line, 36, reject, this, "this[kQuestionReject]", e)
}

// suspend is Ctrl+Z: SIGTSTP to the listeners, or to the process, which SIGCONT resumes.
func (m *ifaceMod) suspend(x *run, this js.Value) {
	if is(x.get(1194, 23, m.process, "platform"), "win32") || x.err != nil {
		return
	}
	n := x.invoke(1195, 20, this, "listenerCount", "this.listenerCount", x.str("SIGTSTP"))
	if x.gt(1195, 45, n, x.number(0)) {
		x.emit(1196, 18, this, "this.emit", x.str("SIGTSTP"))
		return
	}
	if x.err != nil {
		return
	}
	cont := x.closure(&m.sigcontT, "", 0, m.onSigcont, x.object("self", this), false)
	x.invoke(1198, 21, m.process, "once", "process.once", x.str("SIGCONT"), cont)
	x.self(1212, 17, 30, this, m.k.setRawMode, "kSetRawMode", x.bool(false))
	kill := x.get(1213, 21, m.process, "kill")
	x.callFn(1213, 21, kill, m.process, "process.kill", x.get(1213, 34, m.process, "pid"), x.str("SIGTSTP"))
}

// onSigcont is the SIGCONT listener of suspend.
func (m *ifaceMod) onSigcont(c js.FunctionCall) (js.Value, error) {
	return m.in("", 1200, 25, js.Value{}, js.Value{}, func(x *run) js.Value {
		self := scoped(c.Data, "self")
		if !x.get(1200, 25, self, "paused").ToBoolean() && x.err == nil {
			x.invoke(1203, 22, self, "pause", "this.pause")
			x.emit(1204, 22, self, "this.emit", x.str("SIGCONT"))
		}
		x.self(1209, 19, 32, self, m.k.setRawMode, "kSetRawMode", x.bool(true))
		x.self(1210, 19, 33, self, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) metaKey(x *run, this, name js.Value) {
	k := &m.k
	switch {
	case is(name, "b"):
		x.self(1242, 15, 26, this, k.wordLeft, "kWordLeft")
	case is(name, "f"):
		x.self(1246, 15, 27, this, k.wordRight, "kWordRight")
	case is(name, "d"), is(name, "delete"):
		x.self(1251, 15, 33, this, k.deleteWordRight, "kDeleteWordRight")
	case is(name, "backspace"):
		x.self(1255, 15, 32, this, k.deleteWordLeft, "kDeleteWordLeft")
	case is(name, "y"):
		x.self(1259, 15, 25, this, k.yankPop, "kYankPop")
	}
}

func (m *ifaceMod) plainKey(x *run, this, s, key, previousKey js.Value) {
	k := &m.k
	if x.getK(1266, 15, this, k.sawReturnAt).ToBoolean() && x.err == nil && !is(x.get(1266, 37, key, "name"), "enter") {
		x.setK(1266, 74, this, k.sawReturnAt, x.number(0))
	}
	name := x.get(1268, 19, key, "name")
	if x.err != nil {
		return
	}
	switch {
	case is(name, "return"):
		x.setK(1270, 30, this, k.sawReturnAt, x.prim(1270, 32, m.prim.dateNow))
		x.self(1271, 15, 22, this, k.line, "kLine")
		return
	case is(name, "enter"):
		if zero(x.getK(1277, 17, this, k.sawReturnAt)) ||
			x.gt(1278, 44, x.sub(1278, 23, x.prim(1278, 13, m.prim.dateNow), x.getK(1278, 29, this, k.sawReturnAt)), x.get(1278, 51, this, "crlfDelay")) {
			x.self(1280, 17, 24, this, k.line, "kLine")
		}
		x.setK(1282, 30, this, k.sawReturnAt, x.number(0))
		return
	case is(name, "backspace"):
		x.self(1286, 15, 28, this, k.deleteLeft, "kDeleteLeft")
		return
	case is(name, "delete"):
		x.self(1290, 15, 29, this, k.deleteRight, "kDeleteRight")
		return
	case is(name, "left"):
		x.moveBy(1295, true, this)
		return
	case is(name, "right"):
		x.moveBy(1299, false, this)
		return
	case is(name, "home"):
		x.self(1303, 15, 28, this, k.moveCursor, "kMoveCursor", x.number(math.Inf(-1)))
		return
	case is(name, "end"):
		x.self(1307, 15, 28, this, k.moveCursor, "kMoveCursor", x.number(math.Inf(1)))
		return
	case is(name, "up"):
		x.self(1311, 15, 29, this, k.historyPrev, "kHistoryPrev")
		return
	case is(name, "down"):
		x.self(1315, 15, 29, this, k.historyNext, "kHistoryNext")
		return
	case is(name, "tab"):
		if x.get(1321, 25, this, "completer").IsFunction() && x.get(1322, 18, this, "isCompletionEnabled").ToBoolean() {
			wasTab := previousKey
			if previousKey.ToBoolean() {
				wasTab = x.bool(is(x.get(1325, 42, previousKey, "name"), "tab"))
			}
			x.self(1326, 17, 31, this, k.tabComplete, "kTabComplete", wasTab)
			return
		}
		if x.err != nil {
			return
		}
	}
	if !s.IsString() || !s.ToBoolean() {
		return
	}
	u := x.units(s)
	m.lastIndex = 0
	last := 0
	for x.err == nil {
		start, _, ok := m.lineEnding(u)
		if !ok {
			break
		}
		x.selfA(1338, 19, 34, this, k.insertString, "kInsertString", func() []js.Value {
			return []js.Value{x.fromUnits(u[last:start])}
		})
		last = m.lastIndex
		x.self(1340, 19, 26, this, k.line, "kLine")
		m.lastIndex = last
	}
	x.selfA(1346, 17, 32, this, k.insertString, "kInsertString", func() []js.Value {
		return []js.Value{x.fromUnits(u[last:])}
	})
}

func (m *ifaceMod) asyncIterator(c js.FunctionCall) (js.Value, error) {
	return m.method("[Symbol.asyncIterator]", 1362, 13, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if x.getK(1362, 13, this, k.lineObjectStream).IsUndefined() && x.err == nil {
			if m.kFirstEventParam.IsUndefined() {
				x.do(1363, 28, func() (js.Value, error) {
					mod, err := builtin.Require(m.r, "internal/events/symbols")
					if err != nil {
						return js.Value{}, err
					}
					v, err := m.l.get(mod, "kFirstEventParam")
					return js.Value{}, keep(&m.kFirstEventParam, v, err)
				})
			}
			opts := x.object("close", x.array(x.str("close")), "highWaterMark", x.number(1024))
			if x.err == nil {
				x.fail(opts.DefineDataProperty(m.kFirstEventParam, x.bool(true), true, true, true))
			}
			on := x.get(1364, 46, m.eventEmitter, "on")
			x.setK(1364, 31, this, k.lineObjectStream, x.call(1364, 46, on, m.eventEmitter, "EventEmitter.on", this, x.str("line"), opts))
		}
		return x.getK(1371, 16, this, k.lineObjectStream)
	})
}
