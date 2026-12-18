package readline

import (
	"math"
	"strings"
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/util"
)

// Interface.prototype's methods, from the columns getter to the tab completer.

func (m *ifaceMod) columns(c js.FunctionCall) (js.Value, error) {
	return m.in("get columns", 353, 14, c.This, js.Value{}, func(x *run) js.Value {
		out := x.get(353, 14, c.This, "output")
		if !out.IsNullish() && x.get(353, 20, out, "columns").ToBoolean() {
			return x.get(353, 50, x.get(353, 43, c.This, "output"), "columns")
		}
		return x.number(math.Inf(1))
	})
}

func (m *ifaceMod) setPrompt(c js.FunctionCall) (js.Value, error) {
	return m.method("setPrompt", 363, 19, c, func(x *run) js.Value {
		x.setK(363, 19, c.This, m.k.prompt, c.Argument(0))
		return js.Value{}
	})
}

func (m *ifaceMod) getPrompt(c js.FunctionCall) (js.Value, error) {
	return m.method("getPrompt", 371, 16, c, func(x *run) js.Value {
		return x.getK(371, 16, c.This, m.k.prompt)
	})
}

func (m *ifaceMod) setRawMode(c js.FunctionCall) (js.Value, error) {
	return m.method("[_setRawMode]", 375, 31, c, func(x *run) js.Value {
		this := c.This
		was := x.get(375, 37, x.get(375, 31, this, "input"), "isRaw")
		if x.get(377, 27, x.get(377, 21, this, "input"), "setRawMode").IsFunction() {
			x.invoke(378, 18, x.get(378, 12, this, "input"), "setRawMode", "this.input.setRawMode", c.Argument(0))
		}
		return was
	})
}

func (m *ifaceMod) promptFn(c js.FunctionCall) (js.Value, error) {
	return m.method("prompt", 390, 14, c, func(x *run) js.Value {
		this := c.This
		if x.get(390, 14, this, "paused").ToBoolean() {
			x.invoke(390, 27, this, "resume", "this.resume")
		}
		if x.err == nil && x.get(391, 14, this, "terminal").ToBoolean() &&
			!is(x.get(391, 38, x.get(391, 34, m.process, "env"), "TERM"), "dumb") {
			if !c.Argument(0).ToBoolean() {
				x.set(392, 40, this, "cursor", x.number(0))
			}
			x.self(393, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		} else {
			x.selfA(395, 11, 27, this, m.k.writeToOutput, "kWriteToOutput", func() []js.Value {
				return []js.Value{x.getK(395, 32, this, m.k.prompt)}
			})
		}
		return js.Value{}
	})
}

func (m *ifaceMod) questionFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[kQuestion]", 400, 14, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if x.get(400, 14, this, "closed").ToBoolean() {
			x.do(401, 13, func() (js.Value, error) {
				return js.Value{}, errors.ThrowNew(m.r, "", "ERR_USE_AFTER_CLOSE", "readline")
			})
			return js.Value{}
		}
		if x.getK(403, 13, this, k.questionCallback).ToBoolean() {
			x.invoke(404, 12, this, "prompt", "this.prompt")
			return js.Value{}
		}
		x.setK(406, 24, this, k.oldPrompt, x.getK(406, 30, this, k.prompt))
		x.invoke(407, 12, this, "setPrompt", "this.setPrompt", c.Argument(0))
		x.setK(408, 31, this, k.questionCallback, c.Argument(1))
		x.invoke(409, 12, this, "prompt", "this.prompt")
		return js.Value{}
	})
}

func (m *ifaceMod) onLineFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_onLine]", 414, 13, c, func(x *run) js.Value {
		this, k, line := c.This, &m.k, c.Argument(0)
		if !x.getK(414, 13, this, k.questionCallback).ToBoolean() {
			x.emit(420, 12, this, "this.emit", x.str("line"), line)
			return js.Value{}
		}
		cb := x.getK(415, 22, this, k.questionCallback)
		x.setK(416, 31, this, k.questionCallback, x.null())
		fn := x.get(417, 12, this, "setPrompt")
		x.callFn(417, 12, fn, this, "this.setPrompt", x.getK(417, 26, this, k.oldPrompt))
		x.call(418, 7, cb, js.Value{}, "cb", line)
		return js.Value{}
	})
}

func (m *ifaceMod) beforeEdit(c js.FunctionCall) (js.Value, error) {
	return m.method("[_beforeEdit]", 425, 9, c, func(x *run) js.Value {
		x.self(425, 9, 27, c.This, m.k.pushToUndoStack, "kPushToUndoStack", c.Argument(0), c.Argument(1))
		return js.Value{}
	})
}

func (m *ifaceMod) questionCancelFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[kQuestionCancel]", 429, 13, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if x.getK(429, 13, this, k.questionCallback).ToBoolean() {
			x.setK(430, 31, this, k.questionCallback, x.null())
			fn := x.get(431, 12, this, "setPrompt")
			x.callFn(431, 12, fn, this, "this.setPrompt", x.getK(431, 26, this, k.oldPrompt))
			x.invoke(432, 12, this, "clearLine", "this.clearLine")
		}
		return js.Value{}
	})
}

func (m *ifaceMod) writeToOutput(c js.FunctionCall) (js.Value, error) {
	return m.method("[_writeToOutput]", 437, 5, c, func(x *run) js.Value {
		this, s := c.This, c.Argument(0)
		x.validate(437, 5, util.ValidateString, s, x.str("stringToWrite"))
		if x.err == nil && !x.get(439, 14, this, "output").IsNull() && !x.get(439, 38, this, "output").IsUndefined() {
			x.invoke(440, 19, x.get(440, 12, this, "output"), "write", "this.output.write", s)
		}
		return js.Value{}
	})
}

func (m *ifaceMod) addHistory(c js.FunctionCall) (js.Value, error) {
	return m.method("[_addHistory]", 445, 14, c, func(x *run) js.Value {
		this := c.This
		if zero(x.length(445, 19, x.get(445, 14, this, "line"))) {
			return x.str("")
		}
		if zero(x.get(448, 14, this, "historySize")) {
			return x.get(448, 45, this, "line")
		}
		if x.err == nil {
			line := x.get(451, 34, this, "line")
			var blank bool
			if line.IsString() {
				blank = allSpace(x.units(line))
			} else {
				blank = zero(x.length(451, 40, x.prim(451, 9, m.prim.trim, line)))
			}
			if blank {
				return x.get(451, 66, this, "line")
			}
		}
		if x.err != nil {
			return js.Value{}
		}
		if zero(x.length(453, 22, x.get(453, 14, this, "history"))) ||
			!x.getK(453, 50, x.get(453, 43, this, "history"), x.number(0)).StrictEquals(x.get(453, 63, this, "line")) {
			if x.get(454, 16, this, "removeHistoryDuplicates").ToBoolean() {
				dup := x.prim(456, 26, m.prim.indexOf, x.get(456, 53, this, "history"), x.get(456, 67, this, "line"))
				if x.err == nil && !dup.StrictEquals(x.number(-1)) {
					x.prim(457, 30, m.prim.splice, x.get(457, 56, this, "history"), dup, x.number(1))
				}
			}
			x.prim(460, 7, m.prim.unshift, x.get(460, 34, this, "history"), x.get(460, 48, this, "line"))
			if x.gt(463, 31, x.length(463, 24, x.get(463, 16, this, "history")), x.get(463, 38, this, "historySize")) {
				x.prim(464, 9, m.prim.pop, x.get(464, 32, this, "history"))
			}
		}
		x.set(467, 23, this, "historyIndex", x.number(-1))
		line := x.getK(472, 30, x.get(472, 23, this, "history"), x.number(0))
		emit := x.get(475, 10, this, "emit")
		x.callFn(475, 10, emit, this, "this.emit", x.str("history"), x.get(475, 31, this, "history"))
		return line
	})
}

// zero is v === 0.
func zero(v js.Value) bool {
	if !v.IsNumber() {
		return false
	}
	f, _ := v.ToNumber()
	return f == 0
}

// allSpace is whether StringPrototypeTrim leaves nothing of the units: each is white space or a
// line terminator.
func allSpace(u []uint16) bool {
	for _, c := range u {
		if !jsSpace(c) {
			return false
		}
	}
	return true
}

// jsSpace is whether c is in \s, ECMAScript's WhiteSpace and LineTerminator.
func jsSpace(c uint16) bool {
	switch {
	case c == '\t', c == '\n', c == '\v', c == '\f', c == '\r', c == ' ', c == 0xa0, c == 0x1680,
		c >= 0x2000 && c <= 0x200a, c == 0x2028, c == 0x2029, c == 0x202f, c == 0x205f, c == 0x3000, c == 0xfeff:
		return true
	}
	return false
}

func (m *ifaceMod) refreshLine(c js.FunctionCall) (js.Value, error) {
	return m.method("[_refreshLine]", 482, 22, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		line := x.add(482, 32, x.getK(482, 22, this, k.prompt), x.get(482, 39, this, "line"))
		pos := x.self(483, 25, 41, this, k.getDisplayPos, "kGetDisplayPos", line)
		lineCols := x.get(484, 30, pos, "cols")
		lineRows := x.get(485, 30, pos, "rows")
		cursorPos := x.invoke(488, 28, this, "getCursorPos", "this.getCursorPos")
		prevRows := x.get(491, 27, this, "prevRows")
		if x.err == nil && !prevRows.ToBoolean() {
			prevRows = x.number(0)
		}
		if x.gt(492, 18, prevRows, x.number(0)) {
			x.call(493, 7, m.moveCurs, js.Value{}, "moveCursor", x.get(493, 23, this, "output"), x.number(0), x.neg(493, 34, prevRows))
		}
		x.call(497, 5, m.cursorTo, js.Value{}, "cursorTo", x.get(497, 19, this, "output"), x.number(0))
		x.call(499, 5, m.clearScreenDown, js.Value{}, "clearScreenDown", x.get(499, 26, this, "output"))
		x.self(502, 9, 25, this, k.writeToOutput, "kWriteToOutput", line)
		if x.err == nil && lineCols.StrictEquals(x.number(0)) {
			x.self(506, 11, 27, this, k.writeToOutput, "kWriteToOutput", x.str(" "))
		}
		x.call(510, 5, m.cursorTo, js.Value{}, "cursorTo", x.get(510, 19, this, "output"), x.get(510, 37, cursorPos, "cols"))
		diff := x.sub(512, 27, lineRows, x.get(512, 39, cursorPos, "rows"))
		if x.gt(513, 14, diff, x.number(0)) {
			x.call(514, 7, m.moveCurs, js.Value{}, "moveCursor", x.get(514, 23, this, "output"), x.number(0), x.neg(514, 34, diff))
		}
		x.set(517, 19, this, "prevRows", x.get(517, 31, cursorPos, "rows"))
		return js.Value{}
	})
}

// neg is -v.
func (x *run) neg(line, col int, v js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return x.number(-f)
	}
	return x.sub(line, col, x.number(0), v)
}

func (m *ifaceMod) close(c js.FunctionCall) (js.Value, error) {
	return m.method("close", 525, 14, c, func(x *run) js.Value {
		this := c.This
		if x.get(525, 14, this, "closed").ToBoolean() {
			return js.Value{}
		}
		x.invoke(526, 10, this, "pause", "this.pause")
		if x.get(527, 14, this, "terminal").ToBoolean() {
			x.self(528, 11, 24, this, m.k.setRawMode, "kSetRawMode", x.bool(false))
		}
		x.set(530, 17, this, "closed", x.bool(true))
		x.emit(531, 10, this, "this.emit", x.str("close"))
		return js.Value{}
	})
}

func (m *ifaceMod) pause(c js.FunctionCall) (js.Value, error) {
	return m.method("pause", 539, 14, c, func(x *run) js.Value {
		this := c.This
		if x.get(539, 14, this, "paused").ToBoolean() {
			return js.Value{}
		}
		x.invoke(540, 16, x.get(540, 10, this, "input"), "pause", "this.input.pause")
		x.set(541, 17, this, "paused", x.bool(true))
		x.emit(542, 10, this, "this.emit", x.str("pause"))
		return this
	})
}

func (m *ifaceMod) resume(c js.FunctionCall) (js.Value, error) {
	return m.method("resume", 551, 15, c, func(x *run) js.Value {
		this := c.This
		if !x.get(551, 15, this, "paused").ToBoolean() {
			return js.Value{}
		}
		x.invoke(552, 16, x.get(552, 10, this, "input"), "resume", "this.input.resume")
		x.set(553, 17, this, "paused", x.bool(false))
		x.emit(554, 10, this, "this.emit", x.str("resume"))
		return this
	})
}

func (m *ifaceMod) write(c js.FunctionCall) (js.Value, error) {
	return m.method("write", 571, 14, c, func(x *run) js.Value {
		this := c.This
		if x.get(571, 14, this, "paused").ToBoolean() {
			x.invoke(571, 27, this, "resume", "this.resume")
		}
		if x.get(572, 14, this, "terminal").ToBoolean() {
			x.self(573, 11, 22, this, m.k.ttyWrite, "kTtyWrite", c.Argument(0), c.Argument(1))
		} else {
			x.self(575, 11, 25, this, m.k.normalWrite, "kNormalWrite", c.Argument(0))
		}
		return js.Value{}
	})
}

// lineEnding is RegExpPrototypeExec(lineEnding, s) of node's /\r?\n|\r(?!\n)/g on the string s's
// units: the match's start and end, from the regexp's lastIndex, which a match moves to its end and
// a miss resets.
func (m *ifaceMod) lineEnding(u []uint16) (start, end int, ok bool) {
	from := m.lastIndex
	m.lastIndex = 0
	if from > len(u) {
		return 0, 0, false
	}
	for i := from; i < len(u); i++ {
		switch u[i] {
		case '\n':
			m.lastIndex = i + 1
			return i, i + 1, true
		case '\r':
			if i+1 < len(u) && u[i+1] == '\n' {
				m.lastIndex = i + 2
				return i, i + 2, true
			}
			m.lastIndex = i + 1
			return i, i + 1, true
		}
	}
	return 0, 0, false
}

// execLineEnding is RegExpPrototypeExec(lineEnding, s): s made a string, and its units.
func (x *run) execLineEnding(line, col int, s js.Value) (u []uint16, start, end int, ok bool) {
	s = x.toStr(line, col, s)
	if x.err != nil {
		return nil, 0, 0, false
	}
	u = x.units(s)
	start, end, ok = x.m.lineEnding(u)
	return u, start, end, ok
}

func (m *ifaceMod) normalWrite(c js.FunctionCall) (js.Value, error) {
	return m.method("[_normalWrite]", 583, 22, c, func(x *run) js.Value {
		this, k, b := c.This, &m.k, c.Argument(0)
		if b.IsUndefined() {
			return js.Value{}
		}
		str := x.invoke(583, 33, x.getK(583, 22, this, k.decoder), "write", "this[kDecoder].write", b)
		if x.getK(585, 11, this, k.sawReturnAt).ToBoolean() {
			now := x.prim(586, 7, m.prim.dateNow)
			if x.le(586, 38, x.sub(586, 17, now, x.getK(586, 23, this, k.sawReturnAt)), x.get(586, 46, this, "crlfDelay")) {
				if x.codePointAt(588, 11, str, js.Value{}).StrictEquals(x.number(10)) {
					str = x.slice(588, 63, str, x.number(1))
				}
				x.setK(589, 26, this, k.sawReturnAt, x.number(0))
			}
		}
		u, start, end, found := x.execLineEnding(593, 33, str)
		if x.err != nil {
			return js.Value{}
		}
		if found {
			if x.getK(595, 15, this, k.lineBuffer).ToBoolean() {
				str = x.add(596, 37, x.getK(596, 22, this, k.lineBuffer), str)
				x.setK(597, 28, this, k.lineBuffer, x.null())
				m.lastIndex = 0
				u, start, end, found = x.execLineEnding(599, 33, str)
				if x.err != nil {
					return js.Value{}
				}
			}
			var saw js.Value
			if x.endsWithCR(601, 28, str) {
				saw = x.prim(602, 9, m.prim.dateNow)
			} else {
				saw = x.number(0)
			}
			x.setK(601, 26, this, k.sawReturnAt, saw)
			if x.err != nil {
				return js.Value{}
			}
			indexes := []int{0, start, end}
			for {
				s, e, more := m.lineEnding(u)
				if !more {
					break
				}
				indexes = append(indexes, s, e)
			}
			last := len(indexes) - 1
			x.setK(612, 26, this, k.lineBuffer, x.sliceUnits(612, 28, str, u, indexes[last], len(u)))
			for i := 1; i < last && x.err == nil; i += 2 {
				x.selfA(614, 13, 22, this, k.onLine, "kOnLine", func() []js.Value {
					return []js.Value{x.sliceUnits(614, 23, str, u, indexes[i-1], indexes[i])}
				})
			}
			return js.Value{}
		}
		if str.ToBoolean() {
			if x.getK(618, 15, this, k.lineBuffer).ToBoolean() {
				x.setK(619, 28, this, k.lineBuffer, x.add(619, 28, x.getK(619, 13, this, k.lineBuffer), str))
			} else {
				x.setK(621, 28, this, k.lineBuffer, str)
			}
		}
		return js.Value{}
	})
}

// endsWithCR is StringPrototypeEndsWith(s, '\r').
func (x *run) endsWithCR(line, col int, s js.Value) bool {
	if x.err != nil {
		return false
	}
	if s.IsString() {
		u := x.units(s)
		return len(u) > 0 && u[len(u)-1] == '\r'
	}
	return x.prim(line, col, x.m.prim.endsWith, s, x.str("\r")).ToBoolean()
}

func (m *ifaceMod) insertString(c js.FunctionCall) (js.Value, error) {
	return m.method("[_insertString]", 627, 9, c, func(x *run) js.Value {
		this, k, s := c.This, &m.k, c.Argument(0)
		x.selfA(627, 9, 22, this, k.beforeEdit, "kBeforeEdit", func() []js.Value {
			return []js.Value{x.get(627, 28, this, "line"), x.get(627, 39, this, "cursor")}
		})
		if x.lt(628, 21, x.get(628, 14, this, "cursor"), x.length(628, 33, x.get(628, 28, this, "line"))) {
			beg := x.slice(629, 19, x.get(629, 45, this, "line"), x.number(0), x.get(629, 59, this, "cursor"))
			end := x.slice(630, 19, x.get(631, 14, this, "line"), x.get(632, 14, this, "cursor"), x.length(633, 19, x.get(633, 14, this, "line")))
			x.set(635, 17, this, "line", x.add(635, 27, x.add(635, 23, beg, s), end))
			cur := x.get(636, 12, this, "cursor")
			x.set(636, 19, this, "cursor", x.add(636, 19, cur, x.length(636, 24, s)))
			x.self(637, 11, 25, this, k.refreshLine, "kRefreshLine")
			return js.Value{}
		}
		oldPos := x.invoke(639, 27, this, "getCursorPos", "this.getCursorPos")
		x.set(640, 17, this, "line", x.add(640, 17, x.get(640, 12, this, "line"), s))
		cur := x.get(641, 12, this, "cursor")
		x.set(641, 19, this, "cursor", x.add(641, 19, cur, x.length(641, 24, s)))
		newPos := x.invoke(642, 27, this, "getCursorPos", "this.getCursorPos")
		if x.lt(644, 23, x.get(644, 18, oldPos, "rows"), x.get(644, 32, newPos, "rows")) {
			x.self(645, 13, 27, this, k.refreshLine, "kRefreshLine")
		} else {
			x.self(647, 13, 29, this, k.writeToOutput, "kWriteToOutput", s)
		}
		return js.Value{}
	})
}

// tabComplete is the async [kTabComplete](lastKeypressWasTab): the completer's answer for the line
// up to the cursor, awaited with the input paused, handed to [kTabCompleter].
func (m *ifaceMod) tabComplete(c js.FunctionCall) (js.Value, error) {
	r, this, wasTab := m.r, c.This, c.Argument(0)
	const name = "[_tabComplete]"
	callee := m.methods[name].v
	p, err := r.NewPendingPromise()
	if err != nil {
		return js.Value{}, err
	}
	finish := func(err error) error {
		if err == nil {
			return r.ResolvePromise(p, js.Value{})
		}
		if v, ok := goutil.Thrown(err); ok {
			return r.RejectPromise(p, v)
		}
		return err
	}
	var value js.Value
	pending := false
	_, err = m.in(name, 653, 10, this, callee, func(x *run) js.Value {
		x.invoke(653, 10, this, "pause", "this.pause")
		str := x.slice(654, 20, x.get(654, 46, this, "line"), x.number(0), x.get(654, 60, this, "cursor"))
		if x.err != nil {
			return js.Value{}
		}
		v := x.invoke(657, 26, this, "completer", "this.completer", str)
		if x.err == nil {
			value, pending = v, true
			return js.Value{}
		}
		thrown, ok := goutil.Thrown(x.err)
		if !ok {
			return js.Value{}
		}
		x.err = nil
		m.tabCompleteTail(x, this, wasTab, js.Value{}, true, thrown)
		return js.Value{}
	})
	if !pending {
		if err := finish(err); err != nil {
			return js.Value{}, err
		}
		return p, nil
	}
	resume := func(v js.Value, failed bool) error {
		_, err := m.in(name, 664, 24, this, callee, func(x *run) js.Value {
			m.tabCompleteTail(x, this, wasTab, v, failed, v)
			return js.Value{}
		})
		return finish(err)
	}
	if err := goutil.Await(r, value,
		func(v js.Value) error { return resume(v, false) },
		func(e js.Value) error { return resume(e, true) }); err != nil {
		return js.Value{}, err
	}
	return p, nil
}

// tabCompleteTail is the rest of [kTabComplete] once the completer answered value, or failed with
// thrown: the catch's write of the error, the finally's resume, and [kTabCompleter].
func (m *ifaceMod) tabCompleteTail(x *run, this, wasTab, value js.Value, failed bool, thrown js.Value) {
	var caught error
	if failed {
		x.selfA(659, 11, 27, this, m.k.writeToOutput, "kWriteToOutput", func() []js.Value {
			s := x.call(659, 53, m.inspect, js.Value{}, "inspect", thrown)
			return []js.Value{x.add(659, 27, x.str("Tab completion error: "), x.toStr(659, 53, s))}
		})
		caught, x.err = x.err, nil
	}
	x.invoke(662, 12, this, "resume", "this.resume")
	if x.err != nil {
		return
	}
	if failed {
		x.err = caught
		return
	}
	x.self(664, 9, 24, this, m.k.tabCompleter, "kTabCompleter", wasTab, value)
}

func (m *ifaceMod) tabCompleter(c js.FunctionCall) (js.Value, error) {
	return m.method("[_tabCompleter]", 667, 44, c, func(x *run) js.Value {
		this, k, wasTab, arg := c.This, &m.k, c.Argument(0), c.Argument(1)
		completions := x.do(667, 44, func() (js.Value, error) { return goutil.Destructure(m.r, arg, "0", "") })
		completeOn := x.do(667, 44, func() (js.Value, error) { return goutil.Destructure(m.r, arg, "1", "") })
		if x.err != nil || !completions.ToBoolean() || zero(x.length(670, 37, completions)) {
			return js.Value{}
		}
		nonEmpty := x.closure(&m.notEmptyT, "", 1, m.notEmpty, m.noScope, false)
		filtered := x.prim(676, 7, m.prim.filter, completions, nonEmpty)
		prefix := x.do(675, 20, func() (js.Value, error) { return m.l.commonPrefixFn(js.FunctionCall{Arguments: []js.Value{filtered}}) })
		if x.startsWith(678, 9, prefix, completeOn) && x.gt(679, 23, x.length(679, 16, prefix), x.length(679, 36, completeOn)) {
			x.selfA(680, 11, 26, this, k.insertString, "kInsertString", func() []js.Value {
				return []js.Value{x.slice(680, 27, prefix, x.length(680, 67, completeOn))}
			})
			return js.Value{}
		}
		if x.err == nil && !x.startsWith(682, 17, completeOn, prefix) {
			head := x.slice(683, 19, x.get(683, 45, this, "line"), x.number(0),
				x.sub(685, 52, x.get(685, 45, this, "cursor"), x.length(685, 65, completeOn)))
			head = x.add(685, 73, head, prefix)
			tail := x.slice(687, 19, x.get(687, 45, this, "line"), x.get(688, 45, this, "cursor"), x.length(689, 50, x.get(689, 45, this, "line")))
			x.set(683, 17, this, "line", x.add(686, 26, head, tail))
			cur := x.sub(690, 33, x.get(690, 26, this, "cursor"), x.length(690, 46, completeOn))
			x.set(690, 19, this, "cursor", x.add(690, 53, cur, x.length(690, 62, prefix)))
			x.self(691, 11, 25, this, k.refreshLine, "kRefreshLine")
			return js.Value{}
		}
		if x.err != nil || !wasTab.ToBoolean() {
			return js.Value{}
		}
		x.selfA(699, 9, 22, this, k.beforeEdit, "kBeforeEdit", func() []js.Value {
			return []js.Value{x.get(699, 28, this, "line"), x.get(699, 39, this, "cursor")}
		})
		widthOf := x.closure(&m.widthT, "", 1, m.completionWidth, m.noScope, false)
		widths := x.prim(702, 30, m.prim.mapFn, completions, widthOf)
		width := x.add(705, 50, x.prim(705, 19, m.prim.mathMaxApply, widths), x.number(2))
		cols := x.get(706, 37, this, "columns")
		maxColumns := math.Floor(x.num(706, 45, cols) / x.num(706, 45, width))
		if math.IsNaN(maxColumns) || maxColumns == 0 {
			maxColumns = 1
		}
		if math.IsInf(maxColumns, 1) {
			maxColumns = 1
		}
		output := x.str("\r\n")
		lineIndex, whitespace := 0.0, x.number(0)
		for i := 0; x.err == nil && x.lt(713, 23, x.number(float64(i)), x.length(713, 37, completions)); i++ {
			completion := x.getK(714, 37, completions, x.number(float64(i)))
			if is(completion, "") || lineIndex == maxColumns {
				output = x.add(716, 16, output, x.str("\r\n"))
				lineIndex, whitespace = 0, x.number(0)
			} else {
				output = x.add(720, 16, output, x.repeat(720, 19, whitespace))
			}
			if !is(completion, "") {
				output = x.add(723, 16, output, completion)
				whitespace = x.sub(724, 28, width, x.getK(724, 44, widths, x.number(float64(i))))
				lineIndex++
			} else {
				output = x.add(727, 16, output, x.str("\r\n"))
			}
		}
		if lineIndex != 0 {
			output = x.add(731, 14, output, x.str("\r\n\r\n"))
		}
		x.self(733, 9, 25, this, k.writeToOutput, "kWriteToOutput", output)
		x.self(734, 9, 23, this, k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

// repeat is StringPrototypeRepeat(' ', n).
func (x *run) repeat(line, col int, n js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if f, ok := intNumber(n); ok && f >= 0 && f < 1<<20 {
		return x.text(strings.Repeat(" ", int(f)))
	}
	return x.prim(line, col, x.m.prim.repeat, x.str(" "), n)
}

// intNumber is n when it is an integral Number.
func intNumber(v js.Value) (float64, bool) {
	if !v.IsNumber() {
		return 0, false
	}
	f, _ := v.ToNumber()
	return f, f == math.Trunc(f) && !math.IsInf(f, 0)
}

// notEmpty is the filter (e) => e !== ”.
func (m *ifaceMod) notEmpty(c js.FunctionCall) (js.Value, error) {
	return m.r.Bool(!is(c.Argument(0), "")), nil
}

// completionWidth is the map (e) => getStringWidth(e).
func (m *ifaceMod) completionWidth(c js.FunctionCall) (js.Value, error) {
	e := c.Argument(0)
	if e.IsString() {
		return m.r.Number(float64(util.GetStringWidth(e.String(), true))), nil
	}
	return m.in("", 703, 7, js.Value{}, js.Value{}, func(x *run) js.Value {
		return x.call(703, 7, m.getStringWidth, js.Value{}, "getStringWidth", c.Argument(0))
	})
}

// stringWidth is getStringWidth(s, false) of a string of one code point's units.
func stringWidth(u []uint16) int {
	if len(u) == 1 && u[0] < 127 {
		if u[0] >= 32 {
			return 1
		}
		return 0
	}
	return util.GetStringWidth(string(utf16.Decode(u)), false)
}
