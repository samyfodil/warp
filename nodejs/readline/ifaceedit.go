package readline

import (
	"math"
	"math/big"
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
)

// Interface.prototype's editing methods: words, deletion, the kill ring, undo, history, the
// cursor's display position.

func wordUnit(c uint16) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// run is how many units from i on are in class.
func runOf(u []uint16, i int, class func(uint16) bool) int {
	n := i
	for n < len(u) && class(u[n]) {
		n++
	}
	return n - i
}

func punct(c uint16) bool   { return !wordUnit(c) && !jsSpace(c) }
func nonWord(c uint16) bool { return !wordUnit(c) }

// wordBack is the match of /^\s*(?:[^\w\s]+|\w+)?/, which always matches.
func wordBack(u []uint16) int {
	n := runOf(u, 0, jsSpace)
	if n < len(u) {
		if punct(u[n]) {
			n += runOf(u, n, punct)
		} else {
			n += runOf(u, n, wordUnit)
		}
	}
	return n
}

// wordForward is the match of /^(?:\s+|[^\w\s]+|\w+)\s*/ (class punct) or /^(?:\s+|\W+|\w+)\s*/
// (class nonWord): ok is false for no match, on an empty string.
func wordForward(u []uint16, other func(uint16) bool) (int, bool) {
	if len(u) == 0 {
		return 0, false
	}
	var n int
	switch {
	case jsSpace(u[0]):
		n = runOf(u, 0, jsSpace)
	case other(u[0]):
		n = runOf(u, 0, other)
	default:
		n = runOf(u, 0, wordUnit)
	}
	return n + runOf(u, n, jsSpace), true
}

// reversed is ArrayPrototypeJoin(ArrayPrototypeReverse(ArrayFrom(s)), ”) of the string s, called
// at line: ArrayFrom at fromCol, reverse at revCol, join at joinCol.
func (x *run) reversed(line, joinCol, revCol, fromCol int, s js.Value) []uint16 {
	chars := x.prim(line+1, fromCol, x.m.prim.arrayFrom, s)
	chars = x.prim(line+1, revCol, x.m.prim.reverse, chars)
	return x.units(x.prim(line, joinCol, x.m.prim.join, chars, x.str("")))
}

// matchLength is match[0].length of a match n units long, or reading match[0] off null.
func (x *run) matchLength(line, col, n int, ok bool) js.Value {
	if !ok {
		x.getK(line, col, js.Value{}, x.number(0))
		return js.Value{}
	}
	return x.number(float64(n))
}

func (m *ifaceMod) wordLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_wordLeft]", 738, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.gt(738, 21, x.get(738, 14, this, "cursor"), x.number(0)) {
			return js.Value{}
		}
		leading := x.slice(741, 23, x.get(741, 49, this, "line"), x.number(0), x.get(741, 63, this, "cursor"))
		u := x.reversed(742, 24, 9, 31, leading)
		if x.err != nil {
			return js.Value{}
		}
		x.selfA(747, 11, 24, this, m.k.moveCursor, "kMoveCursor", func() []js.Value {
			return []js.Value{x.number(-float64(wordBack(u)))}
		})
		return js.Value{}
	})
}

func (m *ifaceMod) wordRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_wordRight]", 752, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.lt(752, 21, x.get(752, 14, this, "cursor"), x.length(752, 33, x.get(752, 28, this, "line"))) {
			return js.Value{}
		}
		trailing := x.slice(753, 24, x.get(753, 50, this, "line"), x.get(753, 61, this, "cursor"))
		if x.err != nil {
			return js.Value{}
		}
		n, ok := wordForward(x.units(trailing), punct)
		x.selfA(755, 11, 24, this, m.k.moveCursor, "kMoveCursor", func() []js.Value {
			return []js.Value{x.matchLength(755, 30, n, ok)}
		})
		return js.Value{}
	})
}

// charLength is charLengthLeft (left) or charLengthAt of str and i, called at line:col.
func (x *run) charLength(line, col int, left bool, str, i js.Value) js.Value {
	return x.do(line, col, func() (js.Value, error) {
		var n int
		var err error
		if left {
			n, err = x.m.l.charLengthLeftOf(js.Value{}, str, i)
		} else {
			n, err = x.m.l.charLengthAtOf(js.Value{}, str, i)
		}
		return x.number(float64(n)), err
	})
}

// beforeEdit is this[kBeforeEdit](this.line, this.cursor) at line: the method read at col.
func (x *run) beforeEdit(line, col int, this js.Value) {
	x.selfA(line, col, col+13, this, x.m.k.beforeEdit, "kBeforeEdit", func() []js.Value {
		return []js.Value{x.get(line, col+19, this, "line"), x.get(line, col+30, this, "cursor")}
	})
}

func (m *ifaceMod) deleteLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLeft]", 760, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.gt(760, 21, x.get(760, 14, this, "cursor"), x.number(0)) ||
			!x.gt(760, 45, x.length(760, 38, x.get(760, 33, this, "line")), x.number(0)) {
			return js.Value{}
		}
		x.beforeEdit(761, 11, this)
		size := x.charLength(763, 24, true, x.get(763, 44, this, "line"), x.get(763, 55, this, "cursor"))
		head := x.slice(765, 9, x.get(765, 35, this, "line"), x.number(0), x.sub(765, 56, x.get(765, 49, this, "cursor"), size))
		tail := x.slice(766, 9, x.get(766, 35, this, "line"), x.get(766, 46, this, "cursor"), x.length(766, 64, x.get(766, 59, this, "line")))
		x.set(764, 17, this, "line", x.add(765, 68, head, tail))
		cur := x.get(768, 12, this, "cursor")
		x.set(768, 19, this, "cursor", x.sub(768, 19, cur, size))
		x.self(769, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteRight]", 774, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.lt(774, 21, x.get(774, 14, this, "cursor"), x.length(774, 33, x.get(774, 28, this, "line"))) {
			return js.Value{}
		}
		x.beforeEdit(775, 11, this)
		size := x.charLength(777, 24, false, x.get(777, 42, this, "line"), x.get(777, 53, this, "cursor"))
		head := x.slice(779, 9, x.get(779, 35, this, "line"), x.number(0), x.get(779, 49, this, "cursor"))
		line := x.get(781, 16, this, "line")
		from := x.add(782, 23, x.get(782, 16, this, "cursor"), size)
		tail := x.slice(780, 9, line, from, x.length(783, 21, x.get(783, 16, this, "line")))
		x.set(778, 17, this, "line", x.add(779, 57, head, tail))
		x.self(785, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteWordLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteWordLeft]", 790, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.gt(790, 21, x.get(790, 14, this, "cursor"), x.number(0)) {
			return js.Value{}
		}
		x.beforeEdit(791, 11, this)
		leading := x.slice(794, 21, x.get(794, 47, this, "line"), x.number(0), x.get(794, 61, this, "cursor"))
		u := x.reversed(795, 24, 9, 31, leading)
		if x.err != nil {
			return js.Value{}
		}
		n := len(x.units(leading)) - wordBack(u)
		leading = x.slice(800, 17, leading, x.number(0), x.number(float64(n)))
		tail := x.slice(807, 9, x.get(807, 35, this, "line"), x.get(807, 46, this, "cursor"), x.length(807, 64, x.get(807, 59, this, "line")))
		x.set(805, 17, this, "line", x.add(806, 17, leading, tail))
		x.set(808, 19, this, "cursor", x.length(808, 29, leading))
		x.self(809, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteWordRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteWordRight]", 814, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.lt(814, 21, x.get(814, 14, this, "cursor"), x.length(814, 33, x.get(814, 28, this, "line"))) {
			return js.Value{}
		}
		x.beforeEdit(815, 11, this)
		trailing := x.slice(816, 24, x.get(816, 50, this, "line"), x.get(816, 61, this, "cursor"))
		if x.err != nil {
			return js.Value{}
		}
		n, ok := wordForward(x.units(trailing), nonWord)
		head := x.slice(819, 9, x.get(819, 35, this, "line"), x.number(0), x.get(819, 49, this, "cursor"))
		tail := x.slice(820, 9, trailing, x.matchLength(820, 45, n, ok))
		x.set(818, 17, this, "line", x.add(819, 57, head, tail))
		x.self(821, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteLineLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLineLeft]", 826, 9, c, func(x *run) js.Value {
		this := c.This
		x.beforeEdit(826, 9, this)
		del := x.slice(827, 17, x.get(827, 43, this, "line"), x.number(0), x.get(827, 57, this, "cursor"))
		x.set(828, 15, this, "line", x.slice(828, 17, x.get(828, 43, this, "line"), x.get(828, 54, this, "cursor")))
		x.set(829, 17, this, "cursor", x.number(0))
		x.self(830, 9, 26, this, m.k.pushToKillRing, "kPushToKillRing", del)
		x.self(831, 9, 23, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteLineRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLineRight]", 835, 9, c, func(x *run) js.Value {
		this := c.This
		x.beforeEdit(835, 9, this)
		del := x.slice(836, 17, x.get(836, 43, this, "line"), x.get(836, 54, this, "cursor"))
		x.set(837, 15, this, "line", x.slice(837, 17, x.get(837, 43, this, "line"), x.number(0), x.get(837, 57, this, "cursor")))
		x.self(838, 9, 26, this, m.k.pushToKillRing, "kPushToKillRing", del)
		x.self(839, 9, 23, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) pushToKillRing(c js.FunctionCall) (js.Value, error) {
	return m.method("[_pushToKillRing]", 843, 29, c, func(x *run) js.Value {
		this, k, del := c.This, &m.k, c.Argument(0)
		if !del.ToBoolean() || del.StrictEquals(x.getK(843, 40, x.getK(843, 29, this, k.killRing), x.number(0))) || x.err != nil {
			return js.Value{}
		}
		x.prim(844, 5, m.prim.unshift, x.getK(844, 31, this, k.killRing), del)
		x.setK(845, 27, this, k.killRingCursor, x.number(0))
		for x.err == nil && x.gt(846, 35, x.length(846, 28, x.getK(846, 16, this, k.killRing)), x.number(kMaxLengthOfKillRing)) {
			x.prim(847, 7, m.prim.pop, x.getK(847, 29, this, k.killRing))
		}
		return js.Value{}
	})
}

func (m *ifaceMod) yank(c js.FunctionCall) (js.Value, error) {
	return m.method("[_yank]", 851, 13, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if !x.gt(851, 32, x.length(851, 25, x.getK(851, 13, this, k.killRing)), x.number(0)) {
			return js.Value{}
		}
		x.setK(852, 22, this, k.yanking, x.bool(true))
		x.selfA(853, 11, 26, this, k.insertString, "kInsertString", func() []js.Value {
			ring := x.getK(853, 31, this, k.killRing)
			return []js.Value{x.getK(853, 42, ring, x.getK(853, 47, this, k.killRingCursor))}
		})
		return js.Value{}
	})
}

func (m *ifaceMod) yankPop(c js.FunctionCall) (js.Value, error) {
	return m.method("[_yankPop]", 858, 14, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if !x.getK(858, 14, this, k.yanking).ToBoolean() {
			return js.Value{}
		}
		if !x.gt(861, 32, x.length(861, 25, x.getK(861, 13, this, k.killRing)), x.number(1)) {
			return js.Value{}
		}
		ring := x.getK(862, 28, this, k.killRing)
		lastYank := x.getK(862, 39, ring, x.getK(862, 44, this, k.killRingCursor))
		cur := x.getK(863, 11, this, k.killRingCursor)
		x.setK(863, 7, this, k.killRingCursor, x.inc(863, 7, cur))
		if x.ge(864, 33, x.getK(864, 15, this, k.killRingCursor), x.length(864, 52, x.getK(864, 40, this, k.killRing))) {
			x.setK(865, 31, this, k.killRingCursor, x.number(0))
		}
		ring = x.getK(867, 31, this, k.killRing)
		currentYank := x.getK(867, 42, ring, x.getK(867, 47, this, k.killRingCursor))
		head := x.slice(869, 13, x.get(869, 39, this, "line"), x.number(0),
			x.sub(869, 60, x.get(869, 53, this, "cursor"), x.length(869, 71, lastYank)))
		tail := x.slice(871, 13, x.get(871, 39, this, "line"), x.get(871, 50, this, "cursor"))
		x.set(872, 17, this, "line", x.add(872, 38, x.add(872, 24, head, currentYank), tail))
		x.set(873, 19, this, "cursor", x.add(873, 33, x.length(873, 26, head), x.length(873, 47, currentYank)))
		x.self(874, 11, 25, this, k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

// inc is v++'s new value.
func (x *run) inc(line, col int, v js.Value) js.Value { return x.step(line, col, v, 1) }

// dec is v--'s new value.
func (x *run) dec(line, col int, v js.Value) js.Value { return x.step(line, col, v, -1) }

// step is v plus d, a numeric update's.
func (x *run) step(line, col int, v js.Value, d int64) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return x.number(f + float64(d))
	}
	return x.do(line, col, func() (js.Value, error) {
		n, err := x.m.r.ToNumeric(v)
		if err != nil || !n.IsBigInt() {
			f, _ := n.ToNumber()
			return x.number(f + float64(d)), err
		}
		return x.m.r.NewBigInt(new(big.Int).Add(n.ToBigInt(), big.NewInt(d)))
	})
}

func (m *ifaceMod) clearLine(c js.FunctionCall) (js.Value, error) {
	return m.method("clearLine", 879, 9, c, func(x *run) js.Value {
		this := c.This
		x.self(879, 9, 22, this, m.k.moveCursor, "kMoveCursor", x.number(math.Inf(1)))
		x.self(880, 9, 25, this, m.k.writeToOutput, "kWriteToOutput", x.str("\r\n"))
		x.set(881, 15, this, "line", x.str(""))
		x.set(882, 17, this, "cursor", x.number(0))
		x.set(883, 19, this, "prevRows", x.number(0))
		return js.Value{}
	})
}

func (m *ifaceMod) lineFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_line]", 887, 22, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		line := x.self(887, 22, 35, this, k.addHistory, "kAddHistory")
		x.setK(888, 22, this, k.undoStack, x.array())
		x.setK(889, 22, this, k.redoStack, x.array())
		x.invoke(890, 10, this, "clearLine", "this.clearLine")
		x.self(891, 9, 18, this, k.onLine, "kOnLine", line)
		return js.Value{}
	})
}

func (m *ifaceMod) pushToUndoStack(c js.FunctionCall) (js.Value, error) {
	return m.method("[_pushToUndoStack]", 895, 32, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		stack := x.getK(895, 32, this, k.undoStack)
		n := x.prim(895, 9, m.prim.push, stack, x.object("text", c.Argument(0), "cursor", c.Argument(1)))
		if x.gt(895, 64, n, x.number(kMaxUndoRedoStackSize)) {
			x.prim(897, 7, m.prim.shift, x.getK(897, 31, this, k.undoStack))
		}
		return js.Value{}
	})
}

// undoRedo is [kUndo] (from the undo stack to the redo stack) or [kRedo], at line.
func (m *ifaceMod) undoRedo(name string, line int, from, to js.Value, c js.FunctionCall) (js.Value, error) {
	return m.method(name, line, 13, c, func(x *run) js.Value {
		this := c.This
		if x.le(line, 33, x.length(line, 26, x.getK(line, 13, this, from)), x.number(0)) || x.err != nil {
			return js.Value{}
		}
		stack := x.getK(line+3, 11, this, to)
		entry := x.object("text", x.get(line+4, 20, this, "line"), "cursor", x.get(line+4, 39, this, "cursor"))
		x.prim(line+2, 5, m.prim.push, stack, entry)
		entry = x.prim(line+7, 19, m.prim.pop, x.getK(line+7, 41, this, from))
		x.set(line+8, 15, this, "line", x.get(line+8, 23, entry, "text"))
		x.set(line+9, 17, this, "cursor", x.get(line+9, 25, entry, "cursor"))
		x.self(line+11, 9, 23, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) undo(c js.FunctionCall) (js.Value, error) {
	return m.undoRedo("[_undo]", 902, m.k.undoStack, m.k.redoStack, c)
}

func (m *ifaceMod) redo(c js.FunctionCall) (js.Value, error) {
	return m.undoRedo("[_redo]", 917, m.k.redoStack, m.k.undoStack, c)
}

// skipHistory is the loop condition of [kHistoryNext] and [kHistoryPrev] past the bound: whether
// this.history[index] does not start with search, or is the line, at line.
func (x *run) skipHistory(line int, this, index, search js.Value) bool {
	entry := x.getK(line, 49, x.get(line, 42, this, "history"), index)
	if !x.startsWith(line, 11, entry, search) {
		return x.err == nil
	}
	cur := x.get(line+1, 16, this, "line")
	return cur.StrictEquals(x.getK(line+1, 37, x.get(line+1, 30, this, "history"), index))
}

func (m *ifaceMod) historyNext(c js.FunctionCall) (js.Value, error) {
	return m.method("[_historyNext]", 939, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.ge(939, 27, x.get(939, 14, this, "historyIndex"), x.number(0)) {
			return js.Value{}
		}
		x.beforeEdit(940, 11, this)
		search := x.getK(941, 26, this, m.kSubstringSearch)
		if !search.ToBoolean() {
			search = x.str("")
		}
		index := x.sub(942, 37, x.get(942, 24, this, "historyIndex"), x.number(1))
		for x.ge(944, 15, index, x.number(0)) && x.skipHistory(945, this, index, search) {
			index = x.dec(948, 9, index)
		}
		if x.err != nil {
			return js.Value{}
		}
		if index.StrictEquals(x.number(-1)) {
			x.set(951, 19, this, "line", search)
		} else {
			x.set(953, 19, this, "line", x.getK(953, 33, x.get(953, 26, this, "history"), index))
		}
		x.set(955, 25, this, "historyIndex", index)
		x.set(956, 19, this, "cursor", x.length(956, 31, x.get(956, 26, this, "line")))
		x.self(957, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) historyPrev(c js.FunctionCall) (js.Value, error) {
	return m.method("[_historyPrev]", 962, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.lt(962, 27, x.get(962, 14, this, "historyIndex"), x.length(962, 42, x.get(962, 34, this, "history"))) ||
			!x.length(962, 65, x.get(962, 57, this, "history")).ToBoolean() || x.err != nil {
			return js.Value{}
		}
		x.beforeEdit(963, 11, this)
		search := x.getK(964, 26, this, m.kSubstringSearch)
		if !search.ToBoolean() {
			search = x.str("")
		}
		index := x.add(965, 37, x.get(965, 24, this, "historyIndex"), x.number(1))
		for x.lt(967, 15, index, x.length(967, 30, x.get(967, 22, this, "history"))) && x.skipHistory(968, this, index, search) {
			index = x.inc(971, 9, index)
		}
		if x.err != nil {
			return js.Value{}
		}
		if index.StrictEquals(x.length(973, 34, x.get(973, 26, this, "history"))) {
			x.set(974, 19, this, "line", search)
		} else {
			x.set(976, 19, this, "line", x.getK(976, 33, x.get(976, 26, this, "history"), index))
		}
		x.set(978, 25, this, "historyIndex", index)
		x.set(979, 19, this, "cursor", x.length(979, 31, x.get(979, 26, this, "line")))
		x.self(980, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

// getDisplayPos is [kGetDisplayPos](str): the position past str's last character on a screen this
// many columns wide, its tabs aligned to this.tabSize.
func (m *ifaceMod) getDisplayPos(c js.FunctionCall) (js.Value, error) {
	return m.method("[_getDisplayPos]", 987, 22, c, func(x *run) js.Value {
		this, str := c.This, c.Argument(0)
		colV := x.get(987, 22, this, "columns")
		var colF float64
		colNum := colV.IsNumber()
		if colNum {
			colF, _ = colV.ToNumber()
		}
		col := func(line, c int) float64 {
			if colNum {
				return colF
			}
			return x.num(line, c, colV)
		}
		if !str.IsString() || hasEscape(x.units(str)) {
			str = x.call(989, 11, m.stripVT, js.Value{}, "stripVTControlCharacters", str)
		}
		if x.err != nil {
			return js.Value{}
		}
		u := x.units(str)
		offset, rows := 0.0, 0.0
		for i := 0; i < len(u) && x.err == nil; {
			n := 1
			if utf16.IsSurrogate(rune(u[i])) && i+1 < len(u) && u[i] < 0xdc00 && u[i+1] >= 0xdc00 && u[i+1] < 0xe000 {
				n = 2
			}
			ch := u[i : i+n]
			i += n
			switch {
			case n == 1 && ch[0] == '\n':
				r := math.Ceil(offset / col(993, 33))
				if math.IsNaN(r) || r == 0 {
					r = 1
				}
				rows += r
				offset = 0
			case n == 1 && ch[0] == '\t':
				t1 := x.get(999, 24, this, "tabSize")
				mod := math.Mod(offset, x.num(999, 42, x.get(999, 49, this, "tabSize")))
				offset += x.num(999, 32, t1) - mod
			default:
				if w := stringWidth(ch); w == 0 || w == 1 {
					offset += float64(w)
				} else {
					if math.Mod(offset+1, col(1007, 26)) == 0 {
						offset++
					}
					offset += 2
				}
			}
		}
		cols := math.Mod(offset, col(1013, 25))
		rows += (offset - cols) / col(1014, 29)
		return x.object("cols", x.number(cols), "rows", x.number(rows))
	})
}

// hasEscape is whether stripVTControlCharacters may change the units: they have an ESC or a CSI.
func hasEscape(u []uint16) bool {
	for _, c := range u {
		if c == 0x1b || c == 0x9b {
			return true
		}
	}
	return false
}

func (m *ifaceMod) getCursorPos(c js.FunctionCall) (js.Value, error) {
	return m.method("getCursorPos", 1028, 11, c, func(x *run) js.Value {
		this := c.This
		prompt := x.getK(1028, 11, this, m.k.prompt)
		before := x.add(1028, 21, prompt, x.slice(1028, 23, x.get(1028, 49, this, "line"), x.number(0), x.get(1028, 63, this, "cursor")))
		return x.self(1029, 16, 32, this, m.k.getDisplayPos, "kGetDisplayPos", before)
	})
}

func (m *ifaceMod) moveCursorFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_moveCursor]", 1035, 12, c, func(x *run) js.Value {
		this, dx := c.This, c.Argument(0)
		if zero(dx) {
			return js.Value{}
		}
		oldPos := x.invoke(1038, 25, this, "getCursorPos", "this.getCursorPos")
		cur := x.get(1039, 10, this, "cursor")
		x.set(1039, 17, this, "cursor", x.add(1039, 17, cur, dx))
		if x.lt(1042, 21, x.get(1042, 14, this, "cursor"), x.number(0)) {
			x.set(1043, 19, this, "cursor", x.number(0))
		} else if x.gt(1044, 28, x.get(1044, 21, this, "cursor"), x.length(1044, 40, x.get(1044, 35, this, "line"))) {
			x.set(1045, 19, this, "cursor", x.length(1045, 31, x.get(1045, 26, this, "line")))
		}
		newPos := x.invoke(1048, 25, this, "getCursorPos", "this.getCursorPos")
		if x.get(1051, 16, oldPos, "rows").StrictEquals(x.get(1051, 32, newPos, "rows")) && x.err == nil {
			diff := x.sub(1052, 37, x.get(1052, 32, newPos, "cols"), x.get(1052, 46, oldPos, "cols"))
			x.call(1053, 7, m.moveCurs, js.Value{}, "moveCursor", x.get(1053, 23, this, "output"), diff, x.number(0))
		} else {
			x.self(1055, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		}
		return js.Value{}
	})
}
