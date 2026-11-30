package runtime

import (
	"sort"
	"strings"
	"unsafe"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/py/stdlib"
)

// Source locations of instructions (PEP 657): a function's PyFunc.Spans holds the source range
// each instruction comes from, which co_positions, tb_lasti and a traceback's carets read as
// CPython's line and column numbers (columns are UTF-8 byte offsets in their line). Each
// instruction is one code unit, two bytes of the offsets f_lasti and co_lines count.

// codeSource is the source function fi was compiled from, "" when warp has none.
func (r *Runtime) codeSource(fi int) string {
	if fi >= len(r.art.Funcs) {
		if u := r.unitOf(fi); u.art != nil {
			return u.art.Source
		}
		return ""
	}
	if fi < len(r.art.PyFuncs) && r.art.PyFuncs[fi].ModuleOf != 0 {
		pf := r.pyFunc(r.pyModuleFunc[r.art.PyFuncs[fi].ModuleOf-1])
		if pf.Source != "" {
			return pf.Source
		}
		s, _ := stdlib.FrozenSource(pf.Module)
		return s
	}
	return r.art.Source
}

// lineStarts is the byte offset each line of src starts at, made once a source.
func (r *Runtime) lineStarts(src string) []int {
	key := unsafe.StringData(src)
	if ls, ok := r.lineIndex[key]; ok {
		return ls
	}
	ls := []int{0}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			ls = append(ls, i+1)
		}
	}
	if r.lineIndex == nil {
		r.lineIndex = map[*byte][]int{}
	}
	r.lineIndex[key] = ls
	return ls
}

// instrCount is how many instructions function fi has.
func (r *Runtime) instrCount(fi int) int { return int(r.fn(fi).Length) / bytecode.InstrSize }

// spanAt is the source range of function fi's instruction pc, ok false when it has none.
func (r *Runtime) spanAt(fi, pc int) (bytecode.SpanEntry, bool) {
	spans := r.pyFunc(fi).Spans
	i := sort.Search(len(spans), func(i int) bool { return int(spans[i].IP) > pc }) - 1
	if i < 0 || spans[i].Start < 0 {
		return bytecode.SpanEntry{}, false
	}
	return spans[i], true
}

// position is co_positions' entry for instruction pc of function fi: its lines and columns, the
// columns -1 when it has no source range (None in co_positions).
func (r *Runtime) position(fi, pc int) (line, endLine, col, endCol int) {
	line = r.lineAt(fi, pc)
	sp, ok := r.spanAt(fi, pc)
	src := r.codeSource(fi)
	if !ok || src == "" {
		return line, line, -1, -1
	}
	if strings.IndexByte(src, '\r') >= 0 {
		src = parser.TranslateNewlines(src)
	}
	if int(sp.End) > len(src) || sp.Start > sp.End {
		return line, line, -1, -1
	}
	ls := r.lineStarts(src)
	at := func(off int) (int, int) {
		i := sort.SearchInts(ls, off+1) - 1
		return i + 1, off - ls[i]
	}
	line, col = at(int(sp.Start))
	endLine, endCol = at(int(sp.End))
	return line, endLine, col, endCol
}

// optInt is n, None when negative.
func optInt(n int) Value {
	if n < 0 {
		return None
	}
	return Int(int64(n))
}

// codePositions is code.co_positions(): an iterator of (line, end_line, column, end_column), one
// an instruction.
func codePositions(r *Runtime, args []Value) (Value, error) {
	if len(args) == 1 {
		if line, ok := r.emptyCodeLine(args[0]); ok {
			return r.emptyCodePositions(line)
		}
	}
	fi, ok := r.codeFunc(args[0])
	if !ok || len(args) != 1 {
		return Value{}, raise("TypeError", "co_positions() takes no arguments")
	}
	n := r.instrCount(fi)
	out := make([]Value, n)
	for pc := 0; pc < n; pc++ {
		l, el, c, ec := r.position(fi, pc)
		t, err := r.newTuple([]Value{optInt(l), optInt(el), optInt(c), optInt(ec)})
		if err != nil {
			return Value{}, err
		}
		out[pc] = r.held(t)
	}
	l, err := r.newList(out)
	if err != nil {
		return Value{}, err
	}
	return r.getIter(r.held(l))
}

// codeLines is code.co_lines(): an iterator of (start, end, line), the byte ranges of
// instructions on one line.
func codeLines(r *Runtime, args []Value) (Value, error) {
	if len(args) == 1 {
		if line, ok := r.emptyCodeLine(args[0]); ok {
			t, err := r.newTuple([]Value{Int(0), Int(6), Int(int64(line))})
			if err != nil {
				return Value{}, err
			}
			l, err := r.newList([]Value{t})
			if err != nil {
				return Value{}, err
			}
			return r.getIter(l)
		}
	}
	fi, ok := r.codeFunc(args[0])
	if !ok || len(args) != 1 {
		return Value{}, raise("TypeError", "co_lines() takes no arguments")
	}
	n := r.instrCount(fi)
	var out []Value
	start, line := 0, -2
	flush := func(end int) error {
		if line == -2 || end == start {
			return nil
		}
		t, err := r.newTuple([]Value{Int(int64(2 * start)), Int(int64(2 * end)), optInt(line)})
		if err != nil {
			return err
		}
		out = append(out, r.held(t))
		return nil
	}
	for pc := 0; pc < n; pc++ {
		if l := r.lineAt(fi, pc); l != line {
			if err := flush(pc); err != nil {
				return Value{}, err
			}
			start, line = pc, l
		}
	}
	if err := flush(n); err != nil {
		return Value{}, err
	}
	l, err := r.newList(out)
	if err != nil {
		return Value{}, err
	}
	return r.getIter(r.held(l))
}

// emptyCodePositions is co_positions() of a code object emptyCode made: its three code units at
// its line, without columns.
func (r *Runtime) emptyCodePositions(line int) (Value, error) {
	t, err := r.newTuple([]Value{Int(int64(line)), Int(int64(line)), None, None})
	if err != nil {
		return Value{}, err
	}
	l, err := r.newList([]Value{t, t, t})
	if err != nil {
		return Value{}, err
	}
	return r.getIter(l)
}
