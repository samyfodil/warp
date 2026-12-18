package readline

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// [kTtyWrite](s, key): a keypress on a terminal, and Interface.prototype[Symbol.asyncIterator].

func (m *ifaceMod) ttyWrite(c js.FunctionCall) (js.Value, error) {
	return m.method("[_ttyWrite]", 1061, 29, c, func(x *run) js.Value {
		this, k, s, key := c.This, &m.k, c.Argument(0), c.Argument(1)
		previousKey := x.GetK(1061, 29, this, k.previousKey)
		if !key.ToBoolean() {
			key = m.kEmptyObject
		}
		x.SetK(1063, 24, this, k.previousKey, key)
		if !x.Get(1065, 14, key, "meta").ToBoolean() || x.Err == nil && !goutil.Is(x.Get(1065, 26, key, "name"), "y") {
			x.SetK(1067, 22, this, k.yanking, x.Bool(false))
		}
		if x.Err != nil {
			return js.Value{}
		}
		upDown := goutil.Is(x.Get(1072, 12, key, "name"), "up") || x.Err == nil && goutil.Is(x.Get(1072, 33, key, "name"), "down")
		if upDown && !x.Get(1073, 12, key, "ctrl").ToBoolean() && !x.Get(1074, 12, key, "meta").ToBoolean() &&
			!x.Get(1075, 12, key, "shift").ToBoolean() && x.Err == nil {
			if x.GetK(1077, 15, this, m.kSubstringSearch).IsNull() && x.Err == nil {
				search := x.slice(1078, 34, x.Get(1079, 16, this, "line"), x.Number(0), x.Get(1081, 16, this, "cursor"))
				x.SetK(1078, 32, this, m.kSubstringSearch, search)
			}
		} else if x.Err == nil && !x.GetK(1084, 20, this, m.kSubstringSearch).IsNull() && x.Err == nil {
			x.SetK(1085, 30, this, m.kSubstringSearch, x.Null())
			if x.Length(1087, 24, x.Get(1087, 16, this, "history")).StrictEquals(x.Get(1087, 40, this, "historyIndex")) && x.Err == nil {
				x.Set(1088, 27, this, "historyIndex", x.Number(-1))
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if x.Get(1093, 20, key, "sequence").IsString() {
			switch cp := x.codePointAt(1094, 15, x.Get(1094, 46, key, "sequence"), x.Number(0)); {
			case x.Err != nil:
				return js.Value{}
			case cp.StrictEquals(x.Number(0x1f)):
				x.self(1096, 15, 22, this, k.undo, "kUndo")
				return js.Value{}
			case cp.StrictEquals(x.Number(0x1e)):
				x.self(1099, 15, 22, this, k.redo, "kRedo")
				return js.Value{}
			}
		}
		if goutil.Is(x.Get(1108, 13, key, "name"), "escape") || x.Err != nil {
			return js.Value{}
		}
		if x.Get(1110, 13, key, "ctrl").ToBoolean() && x.Get(1110, 25, key, "shift").ToBoolean() {
			m.ctrlShift(x, this, x.Get(1112, 19, key, "name"))
		} else if x.Err == nil && x.Get(1123, 20, key, "ctrl").ToBoolean() {
			m.ctrlKey(x, this, x.Get(1126, 19, key, "name"))
		} else if x.Err == nil && x.Get(1237, 20, key, "meta").ToBoolean() {
			m.metaKey(x, this, x.Get(1240, 19, key, "name"))
		} else if x.Err == nil {
			m.plainKey(x, this, s, key, previousKey)
		}
		return js.Value{}
	})
}

func (m *ifaceMod) ctrlShift(x *run, this, name js.Value) {
	switch {
	case goutil.Is(name, "backspace"):
		x.self(1116, 15, 32, this, m.k.deleteLineLeft, "kDeleteLineLeft")
	case goutil.Is(name, "delete"):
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
		n := x.charLength(line, 30, left, x.Get(line, lineCol, this, "line"), x.Get(line, cursorCol, this, "cursor"))
		if left && x.Err == nil {
			f, _ := n.ToNumber()
			n = x.Number(-f)
		}
		return []js.Value{n}
	})
}

func (m *ifaceMod) ctrlKey(x *run, this, name js.Value) {
	k := &m.k
	switch {
	case goutil.Is(name, "c"):
		n := x.Invoke(1128, 20, this, "listenerCount", "this.listenerCount", x.Str("SIGINT"))
		if x.Gt(1128, 44, n, x.Number(0)) {
			x.Emit(1129, 18, this, "this.emit", x.Str("SIGINT"))
		} else if x.Err == nil {
			x.Invoke(1132, 18, this, "close", "this.close")
			m.questionReject(x, 1133, this, "Aborted with Ctrl+C")
		}
	case goutil.Is(name, "h"):
		x.self(1138, 15, 28, this, k.deleteLeft, "kDeleteLeft")
	case goutil.Is(name, "d"):
		if zero(x.Get(1142, 20, this, "cursor")) && zero(x.Length(1142, 46, x.Get(1142, 41, this, "line"))) {
			x.Invoke(1144, 18, this, "close", "this.close")
			m.questionReject(x, 1145, this, "Aborted with Ctrl+D")
		} else if x.Err == nil && x.Lt(1146, 34, x.Get(1146, 27, this, "cursor"), x.Length(1146, 46, x.Get(1146, 41, this, "line"))) {
			x.self(1147, 17, 31, this, k.deleteRight, "kDeleteRight")
		}
	case goutil.Is(name, "u"):
		x.self(1152, 15, 32, this, k.deleteLineLeft, "kDeleteLineLeft")
	case goutil.Is(name, "k"):
		x.self(1156, 15, 33, this, k.deleteLineRight, "kDeleteLineRight")
	case goutil.Is(name, "a"):
		x.self(1160, 15, 28, this, k.moveCursor, "kMoveCursor", x.Number(math.Inf(-1)))
	case goutil.Is(name, "e"):
		x.self(1164, 15, 28, this, k.moveCursor, "kMoveCursor", x.Number(math.Inf(1)))
	case goutil.Is(name, "b"):
		x.moveBy(1168, true, this)
	case goutil.Is(name, "f"):
		x.moveBy(1172, false, this)
	case goutil.Is(name, "l"):
		x.Call(1176, 11, m.cursorTo, js.Value{}, "cursorTo", x.Get(1176, 25, this, "output"), x.Number(0), x.Number(0))
		x.Call(1177, 11, m.clearScreenDown, js.Value{}, "clearScreenDown", x.Get(1177, 32, this, "output"))
		x.self(1178, 15, 29, this, k.refreshLine, "kRefreshLine")
	case goutil.Is(name, "n"):
		x.self(1182, 15, 29, this, k.historyNext, "kHistoryNext")
	case goutil.Is(name, "p"):
		x.self(1186, 15, 29, this, k.historyPrev, "kHistoryPrev")
	case goutil.Is(name, "y"):
		x.self(1190, 15, 22, this, k.yank, "kYank")
	case goutil.Is(name, "z"):
		m.suspend(x, this)
	case goutil.Is(name, "w"), goutil.Is(name, "backspace"):
		x.self(1222, 15, 32, this, k.deleteWordLeft, "kDeleteWordLeft")
	case goutil.Is(name, "delete"):
		x.self(1226, 15, 33, this, k.deleteWordRight, "kDeleteWordRight")
	case goutil.Is(name, "left"):
		x.self(1230, 15, 26, this, k.wordLeft, "kWordLeft")
	case goutil.Is(name, "right"):
		x.self(1234, 15, 27, this, k.wordRight, "kWordRight")
	}
}

// questionReject is this[kQuestionReject]?.(new AbortError(message)), at line.
func (m *ifaceMod) questionReject(x *run, line int, this js.Value, message string) {
	reject := x.GetK(line, 17, this, m.k.questionReject)
	if x.Err != nil || reject.IsNullish() {
		return
	}
	e := x.Construct(line, 37, m.abortError, x.Str(message))
	x.CallFn(line, 36, reject, this, "this[kQuestionReject]", e)
}

// suspend is Ctrl+Z: SIGTSTP to the listeners, or to the process, which SIGCONT resumes.
func (m *ifaceMod) suspend(x *run, this js.Value) {
	if goutil.Is(x.Get(1194, 23, m.process, "platform"), "win32") || x.Err != nil {
		return
	}
	n := x.Invoke(1195, 20, this, "listenerCount", "this.listenerCount", x.Str("SIGTSTP"))
	if x.Gt(1195, 45, n, x.Number(0)) {
		x.Emit(1196, 18, this, "this.emit", x.Str("SIGTSTP"))
		return
	}
	if x.Err != nil {
		return
	}
	cont := x.Closure(&m.sigcontT, "", 0, m.onSigcont, x.Object("self", this), false)
	x.Invoke(1198, 21, m.process, "once", "process.once", x.Str("SIGCONT"), cont)
	x.self(1212, 17, 30, this, m.k.setRawMode, "kSetRawMode", x.Bool(false))
	kill := x.Get(1213, 21, m.process, "kill")
	x.CallFn(1213, 21, kill, m.process, "process.kill", x.Get(1213, 34, m.process, "pid"), x.Str("SIGTSTP"))
}

// onSigcont is the SIGCONT listener of suspend.
func (m *ifaceMod) onSigcont(c js.FunctionCall) (js.Value, error) {
	return m.in("", 1200, 25, c.This, js.Value{}, func(x *run) js.Value {
		self := goutil.Scoped(c.Data, "self")
		if !x.Get(1200, 25, self, "paused").ToBoolean() && x.Err == nil {
			x.Invoke(1203, 22, self, "pause", "this.pause")
			x.Emit(1204, 22, self, "this.emit", x.Str("SIGCONT"))
		}
		x.self(1209, 19, 32, self, m.k.setRawMode, "kSetRawMode", x.Bool(true))
		x.self(1210, 19, 33, self, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) metaKey(x *run, this, name js.Value) {
	k := &m.k
	switch {
	case goutil.Is(name, "b"):
		x.self(1242, 15, 26, this, k.wordLeft, "kWordLeft")
	case goutil.Is(name, "f"):
		x.self(1246, 15, 27, this, k.wordRight, "kWordRight")
	case goutil.Is(name, "d"), goutil.Is(name, "delete"):
		x.self(1251, 15, 33, this, k.deleteWordRight, "kDeleteWordRight")
	case goutil.Is(name, "backspace"):
		x.self(1255, 15, 32, this, k.deleteWordLeft, "kDeleteWordLeft")
	case goutil.Is(name, "y"):
		x.self(1259, 15, 25, this, k.yankPop, "kYankPop")
	}
}

func (m *ifaceMod) plainKey(x *run, this, s, key, previousKey js.Value) {
	k := &m.k
	if x.GetK(1266, 15, this, k.sawReturnAt).ToBoolean() && x.Err == nil && !goutil.Is(x.Get(1266, 37, key, "name"), "enter") {
		x.SetK(1266, 74, this, k.sawReturnAt, x.Number(0))
	}
	name := x.Get(1268, 19, key, "name")
	if x.Err != nil {
		return
	}
	switch {
	case goutil.Is(name, "return"):
		x.SetK(1270, 30, this, k.sawReturnAt, x.Prim(1270, 32, m.prim.dateNow))
		x.self(1271, 15, 22, this, k.line, "kLine")
		return
	case goutil.Is(name, "enter"):
		if zero(x.GetK(1277, 17, this, k.sawReturnAt)) ||
			x.Gt(1278, 44, x.Sub(1278, 23, x.Prim(1278, 13, m.prim.dateNow), x.GetK(1278, 29, this, k.sawReturnAt)), x.Get(1278, 51, this, "crlfDelay")) {
			x.self(1280, 17, 24, this, k.line, "kLine")
		}
		x.SetK(1282, 30, this, k.sawReturnAt, x.Number(0))
		return
	case goutil.Is(name, "backspace"):
		x.self(1286, 15, 28, this, k.deleteLeft, "kDeleteLeft")
		return
	case goutil.Is(name, "delete"):
		x.self(1290, 15, 29, this, k.deleteRight, "kDeleteRight")
		return
	case goutil.Is(name, "left"):
		x.moveBy(1295, true, this)
		return
	case goutil.Is(name, "right"):
		x.moveBy(1299, false, this)
		return
	case goutil.Is(name, "home"):
		x.self(1303, 15, 28, this, k.moveCursor, "kMoveCursor", x.Number(math.Inf(-1)))
		return
	case goutil.Is(name, "end"):
		x.self(1307, 15, 28, this, k.moveCursor, "kMoveCursor", x.Number(math.Inf(1)))
		return
	case goutil.Is(name, "up"):
		x.self(1311, 15, 29, this, k.historyPrev, "kHistoryPrev")
		return
	case goutil.Is(name, "down"):
		x.self(1315, 15, 29, this, k.historyNext, "kHistoryNext")
		return
	case goutil.Is(name, "tab"):
		if x.Get(1321, 25, this, "completer").IsFunction() && x.Get(1322, 18, this, "isCompletionEnabled").ToBoolean() {
			wasTab := previousKey
			if previousKey.ToBoolean() {
				wasTab = x.Bool(goutil.Is(x.Get(1325, 42, previousKey, "name"), "tab"))
			}
			x.self(1326, 17, 31, this, k.tabComplete, "kTabComplete", wasTab)
			return
		}
		if x.Err != nil {
			return
		}
	}
	if !s.IsString() || !s.ToBoolean() {
		return
	}
	u := x.units(s)
	m.lastIndex = 0
	last := 0
	for x.Err == nil {
		start, _, ok := m.lineEnding(u)
		if !ok {
			break
		}
		x.selfA(1338, 19, 34, this, k.insertString, "kInsertString", func() []js.Value {
			return []js.Value{x.substring(s, last, start)}
		})
		last = m.lastIndex
		x.self(1340, 19, 26, this, k.line, "kLine")
		m.lastIndex = last
	}
	x.selfA(1346, 17, 32, this, k.insertString, "kInsertString", func() []js.Value {
		return []js.Value{x.substring(s, last, len(u))}
	})
}

func (m *ifaceMod) asyncIterator(c js.FunctionCall) (js.Value, error) {
	return m.method("[Symbol.asyncIterator]", 1362, 13, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if x.GetK(1362, 13, this, k.lineObjectStream).IsUndefined() && x.Err == nil {
			if m.kFirstEventParam.IsUndefined() {
				x.Do(1363, 28, func() (js.Value, error) {
					mod, err := builtin.Require(m.r, "internal/events/symbols")
					if err != nil {
						return js.Value{}, err
					}
					v, err := m.l.Get(mod, "kFirstEventParam")
					return js.Value{}, keep(&m.kFirstEventParam, v, err)
				})
			}
			opts := x.Object("close", x.Array(x.Str("close")), "highWaterMark", x.Number(1024))
			if x.Err == nil {
				x.Fail(opts.DefineDataProperty(m.kFirstEventParam, x.Bool(true), true, true, true))
			}
			on := x.Get(1364, 46, m.eventEmitter, "on")
			x.SetK(1364, 31, this, k.lineObjectStream, x.Call(1364, 46, on, m.eventEmitter, "EventEmitter.on", this, x.Str("line"), opts))
		}
		return x.GetK(1371, 16, this, k.lineObjectStream)
	})
}
