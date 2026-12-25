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
		out := x.Get(353, 14, c.This, "output")
		if !out.IsNullish() && x.Get(353, 20, out, "columns").ToBoolean() {
			return x.Get(353, 50, x.Get(353, 43, c.This, "output"), "columns")
		}
		return x.Number(math.Inf(1))
	})
}

func (m *ifaceMod) setPrompt(c js.FunctionCall) (js.Value, error) {
	return m.method("setPrompt", 363, 19, c, func(x *run) js.Value {
		x.SetK(363, 19, c.This, m.k.prompt, c.Argument(0))
		return js.Value{}
	})
}

func (m *ifaceMod) getPrompt(c js.FunctionCall) (js.Value, error) {
	return m.method("getPrompt", 371, 16, c, func(x *run) js.Value {
		return x.GetK(371, 16, c.This, m.k.prompt)
	})
}

func (m *ifaceMod) setRawMode(c js.FunctionCall) (js.Value, error) {
	return m.method("[_setRawMode]", 375, 31, c, func(x *run) js.Value {
		this := c.This
		was := x.Get(375, 37, x.Get(375, 31, this, "input"), "isRaw")
		if x.Get(377, 27, x.Get(377, 21, this, "input"), "setRawMode").IsFunction() {
			x.Invoke(378, 18, x.Get(378, 12, this, "input"), "setRawMode", "this.input.setRawMode", c.Argument(0))
		}
		return was
	})
}

func (m *ifaceMod) promptFn(c js.FunctionCall) (js.Value, error) {
	return m.method("prompt", 390, 14, c, func(x *run) js.Value {
		this := c.This
		if x.Get(390, 14, this, "paused").ToBoolean() {
			x.Invoke(390, 27, this, "resume", "this.resume")
		}
		if x.Err == nil && x.Get(391, 14, this, "terminal").ToBoolean() &&
			!goutil.Is(x.Get(391, 38, x.Get(391, 34, m.process, "env"), "TERM"), "dumb") {
			if !c.Argument(0).ToBoolean() {
				x.Set(392, 40, this, "cursor", x.Number(0))
			}
			x.self(393, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		} else {
			x.selfA(395, 11, 27, this, m.k.writeToOutput, "kWriteToOutput", func() []js.Value {
				return []js.Value{x.GetK(395, 32, this, m.k.prompt)}
			})
		}
		return js.Value{}
	})
}

func (m *ifaceMod) questionFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[kQuestion]", 400, 14, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if x.Get(400, 14, this, "closed").ToBoolean() {
			x.Do(401, 13, func() (js.Value, error) {
				return js.Value{}, errors.ThrowNew(m.r, "", "ERR_USE_AFTER_CLOSE", "readline")
			})
			return js.Value{}
		}
		if x.GetK(403, 13, this, k.questionCallback).ToBoolean() {
			x.Invoke(404, 12, this, "prompt", "this.prompt")
			return js.Value{}
		}
		x.SetK(406, 24, this, k.oldPrompt, x.GetK(406, 30, this, k.prompt))
		x.Invoke(407, 12, this, "setPrompt", "this.setPrompt", c.Argument(0))
		x.SetK(408, 31, this, k.questionCallback, c.Argument(1))
		x.Invoke(409, 12, this, "prompt", "this.prompt")
		return js.Value{}
	})
}

func (m *ifaceMod) onLineFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_onLine]", 414, 13, c, func(x *run) js.Value {
		this, k, line := c.This, &m.k, c.Argument(0)
		if !x.GetK(414, 13, this, k.questionCallback).ToBoolean() {
			x.Emit(420, 12, this, "this.emit", x.Str("line"), line)
			return js.Value{}
		}
		cb := x.GetK(415, 22, this, k.questionCallback)
		x.SetK(416, 31, this, k.questionCallback, x.Null())
		fn := x.Get(417, 12, this, "setPrompt")
		x.CallFn(417, 12, fn, this, "this.setPrompt", x.GetK(417, 26, this, k.oldPrompt))
		x.Call(418, 7, cb, js.Value{}, "cb", line)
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
		if x.GetK(429, 13, this, k.questionCallback).ToBoolean() {
			x.SetK(430, 31, this, k.questionCallback, x.Null())
			fn := x.Get(431, 12, this, "setPrompt")
			x.CallFn(431, 12, fn, this, "this.setPrompt", x.GetK(431, 26, this, k.oldPrompt))
			x.Invoke(432, 12, this, "clearLine", "this.clearLine")
		}
		return js.Value{}
	})
}

func (m *ifaceMod) writeToOutput(c js.FunctionCall) (js.Value, error) {
	return m.method("[_writeToOutput]", 437, 5, c, func(x *run) js.Value {
		this, s := c.This, c.Argument(0)
		x.validate(437, 5, util.ValidateString, s, x.Str("stringToWrite"))
		if x.Err == nil && !x.Get(439, 14, this, "output").IsNull() && !x.Get(439, 38, this, "output").IsUndefined() {
			x.Invoke(440, 19, x.Get(440, 12, this, "output"), "write", "this.output.write", s)
		}
		return js.Value{}
	})
}

func (m *ifaceMod) addHistory(c js.FunctionCall) (js.Value, error) {
	return m.method("[_addHistory]", 445, 14, c, func(x *run) js.Value {
		this := c.This
		if zero(x.Length(445, 19, x.Get(445, 14, this, "line"))) {
			return x.Str("")
		}
		if zero(x.Get(448, 14, this, "historySize")) {
			return x.Get(448, 45, this, "line")
		}
		if x.Err == nil {
			line := x.Get(451, 34, this, "line")
			var blank bool
			if line.IsString() {
				blank = allSpace(x.units(line))
			} else {
				blank = zero(x.Length(451, 40, x.Prim(451, 9, m.prim.trim, line)))
			}
			if blank {
				return x.Get(451, 66, this, "line")
			}
		}
		if x.Err != nil {
			return js.Value{}
		}
		if zero(x.Length(453, 22, x.Get(453, 14, this, "history"))) ||
			!x.GetK(453, 50, x.Get(453, 43, this, "history"), x.Number(0)).StrictEquals(x.Get(453, 63, this, "line")) {
			if x.Get(454, 16, this, "removeHistoryDuplicates").ToBoolean() {
				dup := x.Prim(456, 26, m.prim.indexOf, x.Get(456, 53, this, "history"), x.Get(456, 67, this, "line"))
				if x.Err == nil && !dup.StrictEquals(x.Number(-1)) {
					x.Prim(457, 30, m.prim.splice, x.Get(457, 56, this, "history"), dup, x.Number(1))
				}
			}
			x.Prim(460, 7, m.prim.unshift, x.Get(460, 34, this, "history"), x.Get(460, 48, this, "line"))
			if x.Gt(463, 31, x.Length(463, 24, x.Get(463, 16, this, "history")), x.Get(463, 38, this, "historySize")) {
				x.Prim(464, 9, m.prim.pop, x.Get(464, 32, this, "history"))
			}
		}
		x.Set(467, 23, this, "historyIndex", x.Number(-1))
		line := x.GetK(472, 30, x.Get(472, 23, this, "history"), x.Number(0))
		emit := x.Get(475, 10, this, "emit")
		x.CallFn(475, 10, emit, this, "this.emit", x.Str("history"), x.Get(475, 31, this, "history"))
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
		line := x.Add(482, 32, x.GetK(482, 22, this, k.prompt), x.Get(482, 39, this, "line"))
		pos := x.self(483, 25, 41, this, k.getDisplayPos, "kGetDisplayPos", line)
		lineCols := x.Get(484, 30, pos, "cols")
		lineRows := x.Get(485, 30, pos, "rows")
		cursorPos := x.Invoke(488, 28, this, "getCursorPos", "this.getCursorPos")
		prevRows := x.Get(491, 27, this, "prevRows")
		if x.Err == nil && !prevRows.ToBoolean() {
			prevRows = x.Number(0)
		}
		if x.Gt(492, 18, prevRows, x.Number(0)) {
			x.Call(493, 7, m.moveCurs, js.Value{}, "moveCursor", x.Get(493, 23, this, "output"), x.Number(0), x.neg(493, 34, prevRows))
		}
		x.Call(497, 5, m.cursorTo, js.Value{}, "cursorTo", x.Get(497, 19, this, "output"), x.Number(0))
		x.Call(499, 5, m.clearScreenDown, js.Value{}, "clearScreenDown", x.Get(499, 26, this, "output"))
		x.self(502, 9, 25, this, k.writeToOutput, "kWriteToOutput", line)
		if x.Err == nil && lineCols.StrictEquals(x.Number(0)) {
			x.self(506, 11, 27, this, k.writeToOutput, "kWriteToOutput", x.Str(" "))
		}
		x.Call(510, 5, m.cursorTo, js.Value{}, "cursorTo", x.Get(510, 19, this, "output"), x.Get(510, 37, cursorPos, "cols"))
		diff := x.Sub(512, 27, lineRows, x.Get(512, 39, cursorPos, "rows"))
		if x.Gt(513, 14, diff, x.Number(0)) {
			x.Call(514, 7, m.moveCurs, js.Value{}, "moveCursor", x.Get(514, 23, this, "output"), x.Number(0), x.neg(514, 34, diff))
		}
		x.Set(517, 19, this, "prevRows", x.Get(517, 31, cursorPos, "rows"))
		return js.Value{}
	})
}

// neg is -v.
func (x *run) neg(line, col int, v js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return x.Number(-f)
	}
	return x.Sub(line, col, x.Number(0), v)
}

func (m *ifaceMod) close(c js.FunctionCall) (js.Value, error) {
	return m.method("close", 525, 14, c, func(x *run) js.Value {
		this := c.This
		if x.Get(525, 14, this, "closed").ToBoolean() {
			return js.Value{}
		}
		x.Invoke(526, 10, this, "pause", "this.pause")
		if x.Get(527, 14, this, "terminal").ToBoolean() {
			x.self(528, 11, 24, this, m.k.setRawMode, "kSetRawMode", x.Bool(false))
		}
		x.Set(530, 17, this, "closed", x.Bool(true))
		x.Emit(531, 10, this, "this.emit", x.Str("close"))
		return js.Value{}
	})
}

func (m *ifaceMod) pause(c js.FunctionCall) (js.Value, error) {
	return m.method("pause", 539, 14, c, func(x *run) js.Value {
		this := c.This
		if x.Get(539, 14, this, "paused").ToBoolean() {
			return js.Value{}
		}
		x.Invoke(540, 16, x.Get(540, 10, this, "input"), "pause", "this.input.pause")
		x.Set(541, 17, this, "paused", x.Bool(true))
		x.Emit(542, 10, this, "this.emit", x.Str("pause"))
		return this
	})
}

func (m *ifaceMod) resume(c js.FunctionCall) (js.Value, error) {
	return m.method("resume", 551, 15, c, func(x *run) js.Value {
		this := c.This
		if !x.Get(551, 15, this, "paused").ToBoolean() {
			return js.Value{}
		}
		x.Invoke(552, 16, x.Get(552, 10, this, "input"), "resume", "this.input.resume")
		x.Set(553, 17, this, "paused", x.Bool(false))
		x.Emit(554, 10, this, "this.emit", x.Str("resume"))
		return this
	})
}

func (m *ifaceMod) write(c js.FunctionCall) (js.Value, error) {
	return m.method("write", 571, 14, c, func(x *run) js.Value {
		this := c.This
		if x.Get(571, 14, this, "paused").ToBoolean() {
			x.Invoke(571, 27, this, "resume", "this.resume")
		}
		if x.Get(572, 14, this, "terminal").ToBoolean() {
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
	s = x.ToStr(line, col, s)
	if x.Err != nil {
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
		str := x.Invoke(583, 33, x.GetK(583, 22, this, k.decoder), "write", "this[kDecoder].write", b)
		if x.GetK(585, 11, this, k.sawReturnAt).ToBoolean() {
			now := x.Prim(586, 7, m.prim.dateNow)
			if x.Le(586, 38, x.Sub(586, 17, now, x.GetK(586, 23, this, k.sawReturnAt)), x.Get(586, 46, this, "crlfDelay")) {
				if x.codePointAt(588, 11, str, js.Value{}).StrictEquals(x.Number(10)) {
					str = x.slice(588, 63, str, x.Number(1))
				}
				x.SetK(589, 26, this, k.sawReturnAt, x.Number(0))
			}
		}
		u, start, end, found := x.execLineEnding(593, 33, str)
		if x.Err != nil {
			return js.Value{}
		}
		if found {
			if x.GetK(595, 15, this, k.lineBuffer).ToBoolean() {
				str = x.Add(596, 37, x.GetK(596, 22, this, k.lineBuffer), str)
				x.SetK(597, 28, this, k.lineBuffer, x.Null())
				m.lastIndex = 0
				u, start, end, found = x.execLineEnding(599, 33, str)
				if x.Err != nil {
					return js.Value{}
				}
			}
			var saw js.Value
			if x.endsWithCR(601, 28, str, u) {
				saw = x.Prim(602, 9, m.prim.dateNow)
			} else {
				saw = x.Number(0)
			}
			x.SetK(601, 26, this, k.sawReturnAt, saw)
			if x.Err != nil {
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
			x.SetK(612, 26, this, k.lineBuffer, x.sliceUnits(612, 28, str, u, indexes[last], len(u)))
			for i := 1; i < last && x.Err == nil; i += 2 {
				x.selfA(614, 13, 22, this, k.onLine, "kOnLine", func() []js.Value {
					return []js.Value{x.sliceUnits(614, 23, str, u, indexes[i-1], indexes[i])}
				})
			}
			return js.Value{}
		}
		if str.ToBoolean() {
			if x.GetK(618, 15, this, k.lineBuffer).ToBoolean() {
				x.SetK(619, 28, this, k.lineBuffer, x.Add(619, 28, x.GetK(619, 13, this, k.lineBuffer), str))
			} else {
				x.SetK(621, 28, this, k.lineBuffer, str)
			}
		}
		return js.Value{}
	})
}

// endsWithCR is StringPrototypeEndsWith(s, '\r'), u the units of s when it is a string.
func (x *run) endsWithCR(line, col int, s js.Value, u []uint16) bool {
	if x.Err != nil {
		return false
	}
	if s.IsString() {
		return len(u) > 0 && u[len(u)-1] == '\r'
	}
	return x.Prim(line, col, x.m.prim.endsWith, s, x.Str("\r")).ToBoolean()
}

func (m *ifaceMod) insertString(c js.FunctionCall) (js.Value, error) {
	return m.method("[_insertString]", 627, 9, c, func(x *run) js.Value {
		this, k, s := c.This, &m.k, c.Argument(0)
		x.selfA(627, 9, 22, this, k.beforeEdit, "kBeforeEdit", func() []js.Value {
			return []js.Value{x.Get(627, 28, this, "line"), x.Get(627, 39, this, "cursor")}
		})
		if x.Lt(628, 21, x.Get(628, 14, this, "cursor"), x.Length(628, 33, x.Get(628, 28, this, "line"))) {
			beg := x.slice(629, 19, x.Get(629, 45, this, "line"), x.Number(0), x.Get(629, 59, this, "cursor"))
			end := x.slice(630, 19, x.Get(631, 14, this, "line"), x.Get(632, 14, this, "cursor"), x.Length(633, 19, x.Get(633, 14, this, "line")))
			x.Set(635, 17, this, "line", x.Add(635, 27, x.Add(635, 23, beg, s), end))
			cur := x.Get(636, 12, this, "cursor")
			x.Set(636, 19, this, "cursor", x.Add(636, 19, cur, x.Length(636, 24, s)))
			x.self(637, 11, 25, this, k.refreshLine, "kRefreshLine")
			return js.Value{}
		}
		oldPos := x.Invoke(639, 27, this, "getCursorPos", "this.getCursorPos")
		x.Set(640, 17, this, "line", x.Add(640, 17, x.Get(640, 12, this, "line"), s))
		cur := x.Get(641, 12, this, "cursor")
		x.Set(641, 19, this, "cursor", x.Add(641, 19, cur, x.Length(641, 24, s)))
		newPos := x.Invoke(642, 27, this, "getCursorPos", "this.getCursorPos")
		if x.Lt(644, 23, x.Get(644, 18, oldPos, "rows"), x.Get(644, 32, newPos, "rows")) {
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
		x.Invoke(653, 10, this, "pause", "this.pause")
		str := x.slice(654, 20, x.Get(654, 46, this, "line"), x.Number(0), x.Get(654, 60, this, "cursor"))
		if x.Err != nil {
			return js.Value{}
		}
		v := x.Invoke(657, 26, this, "completer", "this.completer", str)
		if x.Err == nil {
			value, pending = v, true
			return js.Value{}
		}
		thrown, ok := goutil.Thrown(x.Err)
		if !ok {
			return js.Value{}
		}
		x.Err = nil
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
			s := x.Call(659, 53, m.inspect, js.Value{}, "inspect", thrown)
			return []js.Value{x.Add(659, 27, x.Str("Tab completion error: "), x.ToStr(659, 53, s))}
		})
		caught, x.Err = x.Err, nil
	}
	x.Invoke(662, 12, this, "resume", "this.resume")
	if x.Err != nil {
		return
	}
	if failed {
		x.Err = caught
		return
	}
	x.self(664, 9, 24, this, m.k.tabCompleter, "kTabCompleter", wasTab, value)
}

func (m *ifaceMod) tabCompleter(c js.FunctionCall) (js.Value, error) {
	return m.method("[_tabCompleter]", 667, 44, c, func(x *run) js.Value {
		this, k, wasTab, arg := c.This, &m.k, c.Argument(0), c.Argument(1)
		completions := x.Do(667, 44, func() (js.Value, error) { return goutil.Destructure(m.r, arg, "0", "") })
		completeOn := x.Do(667, 44, func() (js.Value, error) { return goutil.Destructure(m.r, arg, "1", "") })
		if x.Err != nil || !completions.ToBoolean() || zero(x.Length(670, 37, completions)) {
			return js.Value{}
		}
		nonEmpty := x.Closure(&m.notEmptyT, "", 1, m.notEmpty, m.noScope, false)
		filtered := x.Prim(676, 7, m.prim.filter, completions, nonEmpty)
		prefix := x.Do(675, 20, func() (js.Value, error) { return m.l.commonPrefixFn(js.FunctionCall{Arguments: []js.Value{filtered}}) })
		if x.startsWith(678, 9, prefix, completeOn) && x.Gt(679, 23, x.Length(679, 16, prefix), x.Length(679, 36, completeOn)) {
			x.selfA(680, 11, 26, this, k.insertString, "kInsertString", func() []js.Value {
				return []js.Value{x.slice(680, 27, prefix, x.Length(680, 67, completeOn))}
			})
			return js.Value{}
		}
		if x.Err == nil && !x.startsWith(682, 17, completeOn, prefix) {
			head := x.slice(683, 19, x.Get(683, 45, this, "line"), x.Number(0),
				x.Sub(685, 52, x.Get(685, 45, this, "cursor"), x.Length(685, 65, completeOn)))
			head = x.Add(685, 73, head, prefix)
			tail := x.slice(687, 19, x.Get(687, 45, this, "line"), x.Get(688, 45, this, "cursor"), x.Length(689, 50, x.Get(689, 45, this, "line")))
			x.Set(683, 17, this, "line", x.Add(686, 26, head, tail))
			cur := x.Sub(690, 33, x.Get(690, 26, this, "cursor"), x.Length(690, 46, completeOn))
			x.Set(690, 19, this, "cursor", x.Add(690, 53, cur, x.Length(690, 62, prefix)))
			x.self(691, 11, 25, this, k.refreshLine, "kRefreshLine")
			return js.Value{}
		}
		if x.Err != nil || !wasTab.ToBoolean() {
			return js.Value{}
		}
		x.selfA(699, 9, 22, this, k.beforeEdit, "kBeforeEdit", func() []js.Value {
			return []js.Value{x.Get(699, 28, this, "line"), x.Get(699, 39, this, "cursor")}
		})
		widthOf := x.Closure(&m.widthT, "", 1, m.completionWidth, m.noScope, false)
		widths := x.Prim(702, 30, m.prim.mapFn, completions, widthOf)
		width := x.Add(705, 50, x.Prim(705, 19, m.prim.mathMaxApply, widths), x.Number(2))
		cols := x.Get(706, 37, this, "columns")
		maxColumns := math.Floor(x.Num(706, 45, cols) / x.Num(706, 45, width))
		if math.IsNaN(maxColumns) || maxColumns == 0 {
			maxColumns = 1
		}
		if math.IsInf(maxColumns, 1) {
			maxColumns = 1
		}
		output := x.Str("\r\n")
		lineIndex, whitespace := 0.0, x.Number(0)
		for i := 0; x.Err == nil && x.Lt(713, 23, x.Number(float64(i)), x.Length(713, 37, completions)); i++ {
			completion := x.GetK(714, 37, completions, x.Number(float64(i)))
			if goutil.Is(completion, "") || lineIndex == maxColumns {
				output = x.Add(716, 16, output, x.Str("\r\n"))
				lineIndex, whitespace = 0, x.Number(0)
			} else {
				output = x.Add(720, 16, output, x.repeat(720, 19, whitespace))
			}
			if !goutil.Is(completion, "") {
				output = x.Add(723, 16, output, completion)
				whitespace = x.Sub(724, 28, width, x.GetK(724, 44, widths, x.Number(float64(i))))
				lineIndex++
			} else {
				output = x.Add(727, 16, output, x.Str("\r\n"))
			}
		}
		if lineIndex != 0 {
			output = x.Add(731, 14, output, x.Str("\r\n\r\n"))
		}
		x.self(733, 9, 25, this, k.writeToOutput, "kWriteToOutput", output)
		x.self(734, 9, 23, this, k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

// repeat is StringPrototypeRepeat(' ', n).
func (x *run) repeat(line, col int, n js.Value) js.Value {
	if x.Err != nil {
		return js.Value{}
	}
	if f, ok := intNumber(n); ok && f >= 0 && f < 1<<20 {
		return x.Text(strings.Repeat(" ", int(f)))
	}
	return x.Prim(line, col, x.m.prim.repeat, x.Str(" "), n)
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
	return m.r.Bool(!goutil.Is(c.Argument(0), "")), nil
}

// completionWidth is the map (e) => getStringWidth(e).
func (m *ifaceMod) completionWidth(c js.FunctionCall) (js.Value, error) {
	e := c.Argument(0)
	if e.IsString() {
		return m.r.Number(float64(util.GetStringWidth(e.String(), true))), nil
	}
	return m.in("", 703, 7, js.Value{}, js.Value{}, func(x *run) js.Value {
		return x.Call(703, 7, m.getStringWidth, js.Value{}, "getStringWidth", c.Argument(0))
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
