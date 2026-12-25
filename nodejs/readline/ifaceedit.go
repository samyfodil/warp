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
	chars := x.Prim(line+1, fromCol, x.m.prim.arrayFrom, s)
	chars = x.Prim(line+1, revCol, x.m.prim.reverse, chars)
	return x.units(x.Prim(line, joinCol, x.m.prim.join, chars, x.Str("")))
}

// matchLength is match[0].length of a match n units long, or reading match[0] off null.
func (x *run) matchLength(line, col, n int, ok bool) js.Value {
	if !ok {
		x.GetK(line, col, js.Value{}, x.Number(0))
		return js.Value{}
	}
	return x.Number(float64(n))
}

func (m *ifaceMod) wordLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_wordLeft]", 738, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Gt(738, 21, x.Get(738, 14, this, "cursor"), x.Number(0)) {
			return js.Value{}
		}
		leading := x.slice(741, 23, x.Get(741, 49, this, "line"), x.Number(0), x.Get(741, 63, this, "cursor"))
		u := x.reversed(742, 24, 9, 31, leading)
		if x.Err != nil {
			return js.Value{}
		}
		x.selfA(747, 11, 24, this, m.k.moveCursor, "kMoveCursor", func() []js.Value {
			return []js.Value{x.Number(-float64(wordBack(u)))}
		})
		return js.Value{}
	})
}

func (m *ifaceMod) wordRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_wordRight]", 752, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Lt(752, 21, x.Get(752, 14, this, "cursor"), x.Length(752, 33, x.Get(752, 28, this, "line"))) {
			return js.Value{}
		}
		trailing := x.slice(753, 24, x.Get(753, 50, this, "line"), x.Get(753, 61, this, "cursor"))
		if x.Err != nil {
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
	return x.Do(line, col, func() (js.Value, error) {
		var n int
		var err error
		if left {
			n, err = x.m.l.charLengthLeftOf(js.Value{}, str, i)
		} else {
			n, err = x.m.l.charLengthAtOf(js.Value{}, str, i)
		}
		return x.Number(float64(n)), err
	})
}

// beforeEdit is this[kBeforeEdit](this.line, this.cursor) at line: the method read at col.
func (x *run) beforeEdit(line, col int, this js.Value) {
	x.selfA(line, col, col+13, this, x.m.k.beforeEdit, "kBeforeEdit", func() []js.Value {
		return []js.Value{x.Get(line, col+19, this, "line"), x.Get(line, col+30, this, "cursor")}
	})
}

func (m *ifaceMod) deleteLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLeft]", 760, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Gt(760, 21, x.Get(760, 14, this, "cursor"), x.Number(0)) ||
			!x.Gt(760, 45, x.Length(760, 38, x.Get(760, 33, this, "line")), x.Number(0)) {
			return js.Value{}
		}
		x.beforeEdit(761, 11, this)
		size := x.charLength(763, 24, true, x.Get(763, 44, this, "line"), x.Get(763, 55, this, "cursor"))
		head := x.slice(765, 9, x.Get(765, 35, this, "line"), x.Number(0), x.Sub(765, 56, x.Get(765, 49, this, "cursor"), size))
		tail := x.slice(766, 9, x.Get(766, 35, this, "line"), x.Get(766, 46, this, "cursor"), x.Length(766, 64, x.Get(766, 59, this, "line")))
		x.Set(764, 17, this, "line", x.Add(765, 68, head, tail))
		cur := x.Get(768, 12, this, "cursor")
		x.Set(768, 19, this, "cursor", x.Sub(768, 19, cur, size))
		x.self(769, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteRight]", 774, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Lt(774, 21, x.Get(774, 14, this, "cursor"), x.Length(774, 33, x.Get(774, 28, this, "line"))) {
			return js.Value{}
		}
		x.beforeEdit(775, 11, this)
		size := x.charLength(777, 24, false, x.Get(777, 42, this, "line"), x.Get(777, 53, this, "cursor"))
		head := x.slice(779, 9, x.Get(779, 35, this, "line"), x.Number(0), x.Get(779, 49, this, "cursor"))
		line := x.Get(781, 16, this, "line")
		from := x.Add(782, 23, x.Get(782, 16, this, "cursor"), size)
		tail := x.slice(780, 9, line, from, x.Length(783, 21, x.Get(783, 16, this, "line")))
		x.Set(778, 17, this, "line", x.Add(779, 57, head, tail))
		x.self(785, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteWordLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteWordLeft]", 790, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Gt(790, 21, x.Get(790, 14, this, "cursor"), x.Number(0)) {
			return js.Value{}
		}
		x.beforeEdit(791, 11, this)
		leading := x.slice(794, 21, x.Get(794, 47, this, "line"), x.Number(0), x.Get(794, 61, this, "cursor"))
		u := x.reversed(795, 24, 9, 31, leading)
		if x.Err != nil {
			return js.Value{}
		}
		n := len(x.units(leading)) - wordBack(u)
		leading = x.slice(800, 17, leading, x.Number(0), x.Number(float64(n)))
		tail := x.slice(807, 9, x.Get(807, 35, this, "line"), x.Get(807, 46, this, "cursor"), x.Length(807, 64, x.Get(807, 59, this, "line")))
		x.Set(805, 17, this, "line", x.Add(806, 17, leading, tail))
		x.Set(808, 19, this, "cursor", x.Length(808, 29, leading))
		x.self(809, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteWordRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteWordRight]", 814, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Lt(814, 21, x.Get(814, 14, this, "cursor"), x.Length(814, 33, x.Get(814, 28, this, "line"))) {
			return js.Value{}
		}
		x.beforeEdit(815, 11, this)
		trailing := x.slice(816, 24, x.Get(816, 50, this, "line"), x.Get(816, 61, this, "cursor"))
		if x.Err != nil {
			return js.Value{}
		}
		n, ok := wordForward(x.units(trailing), nonWord)
		head := x.slice(819, 9, x.Get(819, 35, this, "line"), x.Number(0), x.Get(819, 49, this, "cursor"))
		tail := x.slice(820, 9, trailing, x.matchLength(820, 45, n, ok))
		x.Set(818, 17, this, "line", x.Add(819, 57, head, tail))
		x.self(821, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteLineLeft(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLineLeft]", 826, 9, c, func(x *run) js.Value {
		this := c.This
		x.beforeEdit(826, 9, this)
		del := x.slice(827, 17, x.Get(827, 43, this, "line"), x.Number(0), x.Get(827, 57, this, "cursor"))
		x.Set(828, 15, this, "line", x.slice(828, 17, x.Get(828, 43, this, "line"), x.Get(828, 54, this, "cursor")))
		x.Set(829, 17, this, "cursor", x.Number(0))
		x.self(830, 9, 26, this, m.k.pushToKillRing, "kPushToKillRing", del)
		x.self(831, 9, 23, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) deleteLineRight(c js.FunctionCall) (js.Value, error) {
	return m.method("[_deleteLineRight]", 835, 9, c, func(x *run) js.Value {
		this := c.This
		x.beforeEdit(835, 9, this)
		del := x.slice(836, 17, x.Get(836, 43, this, "line"), x.Get(836, 54, this, "cursor"))
		x.Set(837, 15, this, "line", x.slice(837, 17, x.Get(837, 43, this, "line"), x.Number(0), x.Get(837, 57, this, "cursor")))
		x.self(838, 9, 26, this, m.k.pushToKillRing, "kPushToKillRing", del)
		x.self(839, 9, 23, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) pushToKillRing(c js.FunctionCall) (js.Value, error) {
	return m.method("[_pushToKillRing]", 843, 29, c, func(x *run) js.Value {
		this, k, del := c.This, &m.k, c.Argument(0)
		if !del.ToBoolean() || del.StrictEquals(x.GetK(843, 40, x.GetK(843, 29, this, k.killRing), x.Number(0))) || x.Err != nil {
			return js.Value{}
		}
		x.Prim(844, 5, m.prim.unshift, x.GetK(844, 31, this, k.killRing), del)
		x.SetK(845, 27, this, k.killRingCursor, x.Number(0))
		for x.Err == nil && x.Gt(846, 35, x.Length(846, 28, x.GetK(846, 16, this, k.killRing)), x.Number(kMaxLengthOfKillRing)) {
			x.Prim(847, 7, m.prim.pop, x.GetK(847, 29, this, k.killRing))
		}
		return js.Value{}
	})
}

func (m *ifaceMod) yank(c js.FunctionCall) (js.Value, error) {
	return m.method("[_yank]", 851, 13, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if !x.Gt(851, 32, x.Length(851, 25, x.GetK(851, 13, this, k.killRing)), x.Number(0)) {
			return js.Value{}
		}
		x.SetK(852, 22, this, k.yanking, x.Bool(true))
		x.selfA(853, 11, 26, this, k.insertString, "kInsertString", func() []js.Value {
			ring := x.GetK(853, 31, this, k.killRing)
			return []js.Value{x.GetK(853, 42, ring, x.GetK(853, 47, this, k.killRingCursor))}
		})
		return js.Value{}
	})
}

func (m *ifaceMod) yankPop(c js.FunctionCall) (js.Value, error) {
	return m.method("[_yankPop]", 858, 14, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		if !x.GetK(858, 14, this, k.yanking).ToBoolean() {
			return js.Value{}
		}
		if !x.Gt(861, 32, x.Length(861, 25, x.GetK(861, 13, this, k.killRing)), x.Number(1)) {
			return js.Value{}
		}
		ring := x.GetK(862, 28, this, k.killRing)
		lastYank := x.GetK(862, 39, ring, x.GetK(862, 44, this, k.killRingCursor))
		cur := x.GetK(863, 11, this, k.killRingCursor)
		x.SetK(863, 7, this, k.killRingCursor, x.inc(863, 7, cur))
		if x.Ge(864, 33, x.GetK(864, 15, this, k.killRingCursor), x.Length(864, 52, x.GetK(864, 40, this, k.killRing))) {
			x.SetK(865, 31, this, k.killRingCursor, x.Number(0))
		}
		ring = x.GetK(867, 31, this, k.killRing)
		currentYank := x.GetK(867, 42, ring, x.GetK(867, 47, this, k.killRingCursor))
		head := x.slice(869, 13, x.Get(869, 39, this, "line"), x.Number(0),
			x.Sub(869, 60, x.Get(869, 53, this, "cursor"), x.Length(869, 71, lastYank)))
		tail := x.slice(871, 13, x.Get(871, 39, this, "line"), x.Get(871, 50, this, "cursor"))
		x.Set(872, 17, this, "line", x.Add(872, 38, x.Add(872, 24, head, currentYank), tail))
		x.Set(873, 19, this, "cursor", x.Add(873, 33, x.Length(873, 26, head), x.Length(873, 47, currentYank)))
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
	if x.Err != nil {
		return js.Value{}
	}
	if v.IsNumber() {
		f, _ := v.ToNumber()
		return x.Number(f + float64(d))
	}
	return x.Do(line, col, func() (js.Value, error) {
		n, err := x.m.r.ToNumeric(v)
		if err != nil || !n.IsBigInt() {
			f, _ := n.ToNumber()
			return x.Number(f + float64(d)), err
		}
		return x.m.r.NewBigInt(new(big.Int).Add(n.ToBigInt(), big.NewInt(d)))
	})
}

func (m *ifaceMod) clearLine(c js.FunctionCall) (js.Value, error) {
	return m.method("clearLine", 879, 9, c, func(x *run) js.Value {
		this := c.This
		x.self(879, 9, 22, this, m.k.moveCursor, "kMoveCursor", x.Number(math.Inf(1)))
		x.self(880, 9, 25, this, m.k.writeToOutput, "kWriteToOutput", x.Str("\r\n"))
		x.Set(881, 15, this, "line", x.Str(""))
		x.Set(882, 17, this, "cursor", x.Number(0))
		x.Set(883, 19, this, "prevRows", x.Number(0))
		return js.Value{}
	})
}

func (m *ifaceMod) lineFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_line]", 887, 22, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		line := x.self(887, 22, 35, this, k.addHistory, "kAddHistory")
		x.SetK(888, 22, this, k.undoStack, x.Array())
		x.SetK(889, 22, this, k.redoStack, x.Array())
		x.Invoke(890, 10, this, "clearLine", "this.clearLine")
		x.self(891, 9, 18, this, k.onLine, "kOnLine", line)
		return js.Value{}
	})
}

func (m *ifaceMod) pushToUndoStack(c js.FunctionCall) (js.Value, error) {
	return m.method("[_pushToUndoStack]", 895, 32, c, func(x *run) js.Value {
		this, k := c.This, &m.k
		stack := x.GetK(895, 32, this, k.undoStack)
		n := x.Prim(895, 9, m.prim.push, stack, x.Object("text", c.Argument(0), "cursor", c.Argument(1)))
		if x.Gt(895, 64, n, x.Number(kMaxUndoRedoStackSize)) {
			x.Prim(897, 7, m.prim.shift, x.GetK(897, 31, this, k.undoStack))
		}
		return js.Value{}
	})
}

// undoRedo is [kUndo] (from the undo stack to the redo stack) or [kRedo], at line.
func (m *ifaceMod) undoRedo(name string, line int, from, to js.Value, c js.FunctionCall) (js.Value, error) {
	return m.method(name, line, 13, c, func(x *run) js.Value {
		this := c.This
		if x.Le(line, 33, x.Length(line, 26, x.GetK(line, 13, this, from)), x.Number(0)) || x.Err != nil {
			return js.Value{}
		}
		stack := x.GetK(line+3, 11, this, to)
		entry := x.Object("text", x.Get(line+4, 20, this, "line"), "cursor", x.Get(line+4, 39, this, "cursor"))
		x.Prim(line+2, 5, m.prim.push, stack, entry)
		entry = x.Prim(line+7, 19, m.prim.pop, x.GetK(line+7, 41, this, from))
		x.Set(line+8, 15, this, "line", x.Get(line+8, 23, entry, "text"))
		x.Set(line+9, 17, this, "cursor", x.Get(line+9, 25, entry, "cursor"))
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
	entry := x.GetK(line, 49, x.Get(line, 42, this, "history"), index)
	if !x.startsWith(line, 11, entry, search) {
		return x.Err == nil
	}
	cur := x.Get(line+1, 16, this, "line")
	return cur.StrictEquals(x.GetK(line+1, 37, x.Get(line+1, 30, this, "history"), index))
}

func (m *ifaceMod) historyNext(c js.FunctionCall) (js.Value, error) {
	return m.method("[_historyNext]", 939, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Ge(939, 27, x.Get(939, 14, this, "historyIndex"), x.Number(0)) {
			return js.Value{}
		}
		x.beforeEdit(940, 11, this)
		search := x.GetK(941, 26, this, m.kSubstringSearch)
		if !search.ToBoolean() {
			search = x.Str("")
		}
		index := x.Sub(942, 37, x.Get(942, 24, this, "historyIndex"), x.Number(1))
		for x.Ge(944, 15, index, x.Number(0)) && x.skipHistory(945, this, index, search) {
			index = x.dec(948, 9, index)
		}
		if x.Err != nil {
			return js.Value{}
		}
		if index.StrictEquals(x.Number(-1)) {
			x.Set(951, 19, this, "line", search)
		} else {
			x.Set(953, 19, this, "line", x.GetK(953, 33, x.Get(953, 26, this, "history"), index))
		}
		x.Set(955, 25, this, "historyIndex", index)
		x.Set(956, 19, this, "cursor", x.Length(956, 31, x.Get(956, 26, this, "line")))
		x.self(957, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

func (m *ifaceMod) historyPrev(c js.FunctionCall) (js.Value, error) {
	return m.method("[_historyPrev]", 962, 14, c, func(x *run) js.Value {
		this := c.This
		if !x.Lt(962, 27, x.Get(962, 14, this, "historyIndex"), x.Length(962, 42, x.Get(962, 34, this, "history"))) ||
			!x.Length(962, 65, x.Get(962, 57, this, "history")).ToBoolean() || x.Err != nil {
			return js.Value{}
		}
		x.beforeEdit(963, 11, this)
		search := x.GetK(964, 26, this, m.kSubstringSearch)
		if !search.ToBoolean() {
			search = x.Str("")
		}
		index := x.Add(965, 37, x.Get(965, 24, this, "historyIndex"), x.Number(1))
		for x.Lt(967, 15, index, x.Length(967, 30, x.Get(967, 22, this, "history"))) && x.skipHistory(968, this, index, search) {
			index = x.inc(971, 9, index)
		}
		if x.Err != nil {
			return js.Value{}
		}
		if index.StrictEquals(x.Length(973, 34, x.Get(973, 26, this, "history"))) {
			x.Set(974, 19, this, "line", search)
		} else {
			x.Set(976, 19, this, "line", x.GetK(976, 33, x.Get(976, 26, this, "history"), index))
		}
		x.Set(978, 25, this, "historyIndex", index)
		x.Set(979, 19, this, "cursor", x.Length(979, 31, x.Get(979, 26, this, "line")))
		x.self(980, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		return js.Value{}
	})
}

// getDisplayPos is [kGetDisplayPos](str): the position past str's last character on a screen this
// many columns wide, its tabs aligned to this.tabSize.
func (m *ifaceMod) getDisplayPos(c js.FunctionCall) (js.Value, error) {
	return m.method("[_getDisplayPos]", 987, 22, c, func(x *run) js.Value {
		this, str := c.This, c.Argument(0)
		colV := x.Get(987, 22, this, "columns")
		var colF float64
		colNum := colV.IsNumber()
		if colNum {
			colF, _ = colV.ToNumber()
		}
		col := func(line, c int) float64 {
			if colNum {
				return colF
			}
			return x.Num(line, c, colV)
		}
		if !str.IsString() || hasEscape(x.units(str)) {
			str = x.Call(989, 11, m.stripVT, js.Value{}, "stripVTControlCharacters", str)
		}
		if x.Err != nil {
			return js.Value{}
		}
		u := x.units(str)
		offset, rows := 0.0, 0.0
		for i := 0; i < len(u) && x.Err == nil; {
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
				t1 := x.Get(999, 24, this, "tabSize")
				mod := math.Mod(offset, x.Num(999, 42, x.Get(999, 49, this, "tabSize")))
				offset += x.Num(999, 32, t1) - mod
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
		return x.Object("cols", x.Number(cols), "rows", x.Number(rows))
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
		prompt := x.GetK(1028, 11, this, m.k.prompt)
		before := x.Add(1028, 21, prompt, x.slice(1028, 23, x.Get(1028, 49, this, "line"), x.Number(0), x.Get(1028, 63, this, "cursor")))
		return x.self(1029, 16, 32, this, m.k.getDisplayPos, "kGetDisplayPos", before)
	})
}

func (m *ifaceMod) moveCursorFn(c js.FunctionCall) (js.Value, error) {
	return m.method("[_moveCursor]", 1035, 12, c, func(x *run) js.Value {
		this, dx := c.This, c.Argument(0)
		if zero(dx) {
			return js.Value{}
		}
		oldPos := x.Invoke(1038, 25, this, "getCursorPos", "this.getCursorPos")
		cur := x.Get(1039, 10, this, "cursor")
		x.Set(1039, 17, this, "cursor", x.Add(1039, 17, cur, dx))
		if x.Lt(1042, 21, x.Get(1042, 14, this, "cursor"), x.Number(0)) {
			x.Set(1043, 19, this, "cursor", x.Number(0))
		} else if x.Gt(1044, 28, x.Get(1044, 21, this, "cursor"), x.Length(1044, 40, x.Get(1044, 35, this, "line"))) {
			x.Set(1045, 19, this, "cursor", x.Length(1045, 31, x.Get(1045, 26, this, "line")))
		}
		newPos := x.Invoke(1048, 25, this, "getCursorPos", "this.getCursorPos")
		if x.Get(1051, 16, oldPos, "rows").StrictEquals(x.Get(1051, 32, newPos, "rows")) && x.Err == nil {
			diff := x.Sub(1052, 37, x.Get(1052, 32, newPos, "cols"), x.Get(1052, 46, oldPos, "cols"))
			x.Call(1053, 7, m.moveCurs, js.Value{}, "moveCursor", x.Get(1053, 23, this, "output"), diff, x.Number(0))
		} else {
			x.self(1055, 11, 25, this, m.k.refreshLine, "kRefreshLine")
		}
		return js.Value{}
	})
}
