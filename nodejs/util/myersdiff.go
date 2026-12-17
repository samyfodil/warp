package util

import (
	"encoding/binary"
	"math"
	"unicode/utf16"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/assert/myers_diff, node 23.11.1's lib/internal/assert/myers_diff.js in Go: the Myers
// shortest-edit-script diff behind assert's messages and util.diff, and the printers of its result.

const myersScript = "node:internal/assert/myers_diff"

const kNopLinesToCollapse = 5

func init() { builtin.RegisterInternal("internal/assert/myers_diff", loadMyersDiff) }

// myersMod is internal/assert/myers_diff in a Runtime.
type myersMod struct {
	r      *js.Runtime
	u      *internalUtil
	sites  map[siteKey]js.FrameSite
	colors js.Value
	int32  js.Value

	myersDiffFn, backtrackFn, areLinesEqualFn, printFn, printSimpleFn js.Value
}

func (m *myersMod) at(name string, line, col int) { m.r.MoveFrame(m.site(name, line, col)) }

func (m *myersMod) site(name string, line, col int) js.FrameSite {
	k := siteKey{name, line, col}
	s, ok := m.sites[k]
	if !ok {
		s = m.r.FrameSite(name, myersScript, line, col)
		m.sites[k] = s
	}
	return s
}

func loadMyersDiff(r *js.Runtime, module js.Value) error {
	u, err := of(r)
	if err != nil {
		return err
	}
	colors, err := builtin.Require(r, "internal/util/colors")
	if err != nil {
		return err
	}
	int32, err := u.primordial("Int32Array")
	if err != nil {
		return err
	}
	m := &myersMod{r: r, u: u, sites: map[siteKey]js.FrameSite{}, colors: colors.Keep(), int32: int32.Keep()}
	defs := []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&m.areLinesEqualFn, "areLinesEqual", 3, nil},
		{&m.myersDiffFn, "myersDiff", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.myersDiff(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
		}},
		{&m.backtrackFn, "backtrack", 4, nil},
		{&m.printSimpleFn, "printSimpleMyersDiff", 1, func(c js.FunctionCall) (js.Value, error) {
			return m.printSimple(c.This, c.Argument(0))
		}},
		{&m.printFn, "printMyersDiff", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.print(c.This, c.Argument(0), c.Argument(1))
		}},
	}
	for _, d := range defs {
		fn := d.fn
		if fn == nil {
			fn = func(js.FunctionCall) (js.Value, error) { return js.Value{}, nil }
		}
		v, err := goutil.ScopedFunction(r, d.name, d.length, fn)
		if err != nil {
			return err
		}
		*d.dst = v.Keep()
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		fn   js.Value
	}{{"myersDiff", m.myersDiffFn}, {"printMyersDiff", m.printFn}, {"printSimpleMyersDiff", m.printSimpleFn}} {
		if err := exports.Set(e.name, e.fn); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// lines is a diff input: a string primitive, read by code unit, or any other value, read by index
// and length as the JS does.
type lines struct {
	v     js.Value
	units []uint16
	str   bool
	n     float64
}

// get is v[f].
func (m *myersMod) get(l *lines, f float64) (js.Value, error) {
	if l.str {
		if f != math.Floor(f) || f < 0 || f >= l.n {
			return js.Value{}, nil
		}
		return m.r.StringFromUnits(l.units[int(f) : int(f)+1])
	}
	return l.v.GetKey(m.r.Number(f))
}

// areLinesEqual is the JS function of that name.
func (m *myersMod) areLinesEqual(a, b js.Value, check bool) (bool, error) {
	if a.StrictEquals(b) {
		return true, nil
	}
	if !check {
		return false, nil
	}
	eq := false
	err := m.u.in(m.site("areLinesEqual", 20, 3), js.Value{}, m.areLinesEqualFn, func() error {
		m.at("areLinesEqual", 23, 20)
		as, err := m.plusComma(a)
		if err != nil {
			return err
		}
		if as.StrictEquals(b) {
			eq = true
			return nil
		}
		m.at("areLinesEqual", 23, 64)
		bs, err := m.plusComma(b)
		if err != nil {
			return err
		}
		eq = a.StrictEquals(bs)
		return nil
	})
	return eq, err
}

// plusComma is v + ',': v through ToPrimitive, then its string joined with the comma.
func (m *myersMod) plusComma(v js.Value) (js.Value, error) {
	p, err := m.r.ToPrimitive(v)
	if err != nil {
		return js.Value{}, err
	}
	if !p.IsString() {
		s, err := p.ToString()
		if err != nil {
			return js.Value{}, err
		}
		if p, err = m.r.ToValue(s); err != nil {
			return js.Value{}, err
		}
	}
	return m.r.Concat(p, m.u.str(","))
}

// input reads the length of v, at line and column.
func (m *myersMod) input(name string, v js.Value, line, col int) (*lines, error) {
	l := &lines{v: v}
	if v.IsString() {
		units, err := v.AppendUnits(nil)
		if err != nil {
			return nil, err
		}
		l.str, l.units, l.n = true, units, float64(len(units))
		return l, nil
	}
	m.at(name, line, col)
	if v.IsNullish() {
		return nil, m.r.ThrowTypeError("Cannot read properties of %s (reading 'length')", v.String())
	}
	n, err := v.Get("length")
	if err != nil {
		return nil, err
	}
	if l.n, err = n.ToNumber(); err != nil {
		return nil, err
	}
	return l, nil
}

// snapshot is new Int32Array(v), pushed on the trace array.
func (m *myersMod) snapshot(trace js.Value, v []int32) (js.Value, error) {
	data := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(data[4*i:], uint32(x))
	}
	buf, err := m.r.NewArrayBuffer(data)
	if err != nil {
		return js.Value{}, err
	}
	m.at("myersDiff", 36, 31)
	arr, err := m.r.New(m.int32, buf)
	if err != nil {
		return js.Value{}, err
	}
	m.at("myersDiff", 36, 5)
	_, err = m.u.callPrimordial("ArrayPrototypePush", trace, arr)
	return arr, err
}

// myersDiff is the function of that name: the edit script from actual to expected as pairs of an
// operation (-1 delete, 0 keep, 1 insert) and a value, last edit first; nothing when both are empty.
func (m *myersMod) myersDiff(this, actual, expected, checkArg js.Value) (js.Value, error) {
	const name = "myersDiff"
	return m.u.inV(m.site(name, 29, 31), this, m.myersDiffFn, func() (js.Value, error) {
		check := checkArg.ToBoolean()
		if checkArg.IsUndefined() {
			check = false
		}
		a, err := m.input(name, actual, 29, 31)
		if err != nil {
			return js.Value{}, err
		}
		e, err := m.input(name, expected, 30, 35)
		if err != nil {
			return js.Value{}, err
		}
		fmax := a.n + e.n
		m.at(name, 32, 13)
		if _, err := m.r.New(m.int32, m.r.Number(2*fmax+1)); err != nil {
			return js.Value{}, err
		}
		trace, err := m.r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		if fmax != math.Floor(fmax) || fmax < 0 {
			// No integer index is ever read or written, so no level finishes.
			v := make([]int32, max(int(2*fmax+1), 0))
			for d := 0; float64(d) <= fmax; d++ {
				if _, err := m.snapshot(trace, v); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}
		max := int(fmax)
		v := make([]int32, 2*max+1)
		var snaps []js.Value
		for d := 0; d <= max; d++ {
			s, err := m.snapshot(trace, v)
			if err != nil {
				return js.Value{}, err
			}
			snaps = append(snaps, s)
			if max == 0 {
				break
			}
			for k := -d; k <= d; k += 2 {
				off := k + max
				var x int
				if k == -d || (k != d && v[off-1] < v[off+1]) {
					x = int(v[off+1])
				} else {
					x = int(v[off-1]) + 1
				}
				y := x - k
				for float64(x) < a.n && float64(y) < e.n {
					eq, err := m.equalAt(a, e, x, y, check)
					if err != nil {
						return js.Value{}, err
					}
					if !eq {
						break
					}
					x++
					y++
				}
				v[off] = int32(x)
				if float64(x) >= a.n && float64(y) >= e.n {
					return m.backtrack(snaps, a, e, check)
				}
			}
		}
		return js.Value{}, nil
	})
}

// equalAt is areLinesEqual(actual[x], expected[y], check), reading the elements at their sites.
func (m *myersMod) equalAt(a, e *lines, x, y int, check bool) (bool, error) {
	if a.str && e.str && !check {
		return a.units[x] == e.units[y], nil
	}
	if !a.str {
		m.at("myersDiff", 50, 29)
	}
	av, err := m.get(a, float64(x))
	if err != nil {
		return false, err
	}
	if !e.str {
		m.at("myersDiff", 50, 42)
	}
	ev, err := m.get(e, float64(y))
	if err != nil {
		return false, err
	}
	m.at("myersDiff", 50, 9)
	return m.areLinesEqual(av, ev, check)
}

// levelAt is t[f] of a trace level as a number, NaN for undefined.
func (m *myersMod) levelAt(t js.Value, f float64) (float64, error) {
	x, err := t.GetKey(m.r.Number(f))
	if err != nil || x.IsUndefined() {
		return math.NaN(), err
	}
	return x.ToNumber()
}

// backtrack is the function of that name: the pairs of the shortest path the trace records.
func (m *myersMod) backtrack(trace []js.Value, a, e *lines, check bool) (js.Value, error) {
	const name = "backtrack"
	return m.u.inV(m.site(name, 65, 1), js.Value{}, m.backtrackFn, func() (js.Value, error) {
		la, err := m.input(name, a.v, 66, 31)
		if err != nil {
			return js.Value{}, err
		}
		le, err := m.input(name, e.v, 67, 35)
		if err != nil {
			return js.Value{}, err
		}
		max := la.n + le.n
		x, y := la.n, le.n
		result, err := m.r.NewArray()
		if err != nil {
			return js.Value{}, err
		}
		push := func(line, col, op int, value js.Value) error {
			p, err := m.r.NewArray(m.r.Number(float64(op)), value)
			if err != nil {
				return err
			}
			m.at(name, line, col)
			_, err = m.u.callPrimordial("ArrayPrototypePush", result, p)
			return err
		}
		for d := len(trace) - 1; d >= 0; d-- {
			t := trace[d]
			fd := float64(d)
			k := x - y
			off := k + max
			var prevK float64
			cond := k == -fd
			if !cond && k != fd {
				lo, err := m.levelAt(t, off-1)
				if err != nil {
					return js.Value{}, err
				}
				hi, err := m.levelAt(t, off+1)
				if err != nil {
					return js.Value{}, err
				}
				cond = lo < hi
			}
			if cond {
				prevK = k + 1
			} else {
				prevK = k - 1
			}
			prevX, err := m.levelAt(t, prevK+max)
			if err != nil {
				return js.Value{}, err
			}
			prevY := prevX - prevK
			for x > prevX && y > prevY {
				m.at(name, 93, 32)
				item, err := m.get(a, x-1)
				if err != nil {
					return js.Value{}, err
				}
				value := item
				if check {
					m.at(name, 94, 45)
					ends, err := m.u.callPrimordial("StringPrototypeEndsWith", item, m.u.str(","))
					if err != nil {
						return js.Value{}, err
					}
					if !ends.ToBoolean() {
						m.at(name, 94, 96)
						if value, err = m.get(e, y-1); err != nil {
							return js.Value{}, err
						}
					}
				}
				if err := push(95, 7, 0, value); err != nil {
					return js.Value{}, err
				}
				x--
				y--
			}
			if d > 0 {
				if x > prevX {
					x--
					m.at(name, 102, 64)
					v, err := m.get(a, x)
					if err != nil {
						return js.Value{}, err
					}
					if err := push(102, 9, 1, v); err != nil {
						return js.Value{}, err
					}
				} else {
					y--
					m.at(name, 104, 66)
					v, err := m.get(e, y)
					if err != nil {
						return js.Value{}, err
					}
					if err := push(104, 9, -1, v); err != nil {
						return js.Value{}, err
					}
				}
			}
		}
		return result, nil
	})
}

// msg is a string built from template parts, in code units, for the function name.
type msg struct {
	m     *myersMod
	name  string
	units []uint16
}

// text appends the string `${v}` converted at line and column, as a template literal of an assignment
// converts.
func (b *msg) text(line, col int, v js.Value) error {
	if v.IsString() {
		var err error
		b.units, err = v.AppendUnits(b.units)
		return err
	}
	b.m.at(b.name, line, col)
	s, err := v.ToString()
	if err != nil {
		return err
	}
	b.units = append(b.units, utf16.Encode([]rune(s))...)
	return nil
}

// lit appends s.
func (b *msg) lit(s string) { b.units = append(b.units, utf16.Encode([]rune(s))...) }

// color appends `${colors.key}`.
func (b *msg) color(line, col int, key string) error {
	b.m.at(b.name, line, col+7)
	c, err := b.m.colors.Get(key)
	if err != nil {
		return err
	}
	return b.text(line, col, c)
}

// destructure is the pair {0: operation, 1: value} of diff[i].
func (m *myersMod) destructure(name string, diff js.Value, i int64, line, col int) (op, value js.Value, err error) {
	m.at(name, line, col)
	e, err := diff.GetIndex(i)
	if err != nil {
		return
	}
	if e.IsNullish() {
		m.at(name, line, 16)
		err = m.r.ThrowTypeError("Cannot destructure property '0' of 'diff[diffIdx]' as it is %s.", e.String())
		return
	}
	m.at(name, line, 16)
	if op, err = e.GetIndex(0); err != nil {
		return
	}
	m.at(name, line, 30)
	value, err = e.GetIndex(1)
	return
}

// length is diff.length, read at line and column.
func (m *myersMod) length(name string, diff js.Value, line, col int) (int64, error) {
	m.at(name, line, col)
	if diff.IsNullish() {
		return 0, m.r.ThrowTypeError("Cannot read properties of %s (reading 'length')", diff.String())
	}
	n, err := diff.Get("length")
	if err != nil {
		return 0, err
	}
	f, err := n.ToNumber()
	return int64(f), err
}

// printSimple is printSimpleMyersDiff: the diff as one string, inserts green and deletes red.
func (m *myersMod) printSimple(this, diff js.Value) (js.Value, error) {
	const name = "printSimpleMyersDiff"
	return m.u.inV(m.site(name, 114, 3), this, m.printSimpleFn, func() (js.Value, error) {
		b := &msg{m: m, name: name}
		n, err := m.length(name, diff, 115, 27)
		if err != nil {
			return js.Value{}, err
		}
		for i := n - 1; i >= 0; i-- {
			op, value, err := m.destructure(name, diff, i, 116, 44)
			if err != nil {
				return js.Value{}, err
			}
			m.at(name, 117, 24)
			color, err := m.colors.Get("white")
			if err != nil {
				return js.Value{}, err
			}
			if op.StrictEquals(m.r.Number(1)) {
				m.at(name, 120, 22)
				color, err = m.colors.Get("green")
			} else if op.StrictEquals(m.r.Number(-1)) {
				m.at(name, 122, 22)
				color, err = m.colors.Get("red")
			}
			if err != nil {
				return js.Value{}, err
			}
			if err := b.text(125, 19, color); err != nil {
				return js.Value{}, err
			}
			if err := b.text(125, 27, value); err != nil {
				return js.Value{}, err
			}
			if err := b.color(125, 35, "white"); err != nil {
				return js.Value{}, err
			}
		}
		out := &msg{m: m, name: name}
		out.lit("\n")
		out.units = append(out.units, b.units...)
		return m.r.StringFromUnits(out.units)
	})
}

// pairAt is diff[i][k], its two keyed reads at line and the columns col and col2.
func (m *myersMod) pairAt(name string, diff js.Value, i int64, k int, line, col, col2 int) (js.Value, error) {
	m.at(name, line, col)
	e, err := diff.GetIndex(i)
	if err != nil {
		return js.Value{}, err
	}
	m.at(name, line, col2)
	if e.IsNullish() {
		return js.Value{}, m.r.ThrowTypeError("Cannot read properties of %s (reading '%d')", e.String(), k)
	}
	return e.GetIndex(int64(k))
}

// print is printMyersDiff: the diff as lines, long runs of unchanged lines collapsed, and whether any
// run was.
func (m *myersMod) print(this, diff, operator js.Value) (js.Value, error) {
	const name = "printMyersDiff"
	return m.u.inV(m.site(name, 131, 3), this, m.printFn, func() (js.Value, error) {
		b := &msg{m: m, name: name}
		skipped := false
		nopCount := 0
		nop := m.r.Number(0)
		n, err := m.length(name, diff, 136, 27)
		if err != nil {
			return js.Value{}, err
		}
		for i := n - 1; i >= 0; i-- {
			op, value, err := m.destructure(name, diff, i, 137, 44)
			if err != nil {
				return js.Value{}, err
			}
			prev := js.Value{}
			hasPrev := false
			cur, err := m.length(name, diff, 138, 46)
			if err != nil {
				return js.Value{}, err
			}
			if i < cur-1 {
				if prev, err = m.pairAt(name, diff, i+1, 0, 138, 63, 76); err != nil {
					return js.Value{}, err
				}
				hasPrev = true
			}
			if hasPrev && prev.StrictEquals(nop) && !op.StrictEquals(prev) {
				switch {
				case nopCount == kNopLinesToCollapse+1:
					if err := m.collapse(b, diff, i, 143, 1); err != nil {
						return js.Value{}, err
					}
				case nopCount == kNopLinesToCollapse+2:
					if err := m.collapse(b, diff, i, 145, 2); err != nil {
						return js.Value{}, err
					}
					if err := m.collapse(b, diff, i, 146, 1); err != nil {
						return js.Value{}, err
					}
				case nopCount >= kNopLinesToCollapse+3:
					if err := b.color(148, 23, "blue"); err != nil {
						return js.Value{}, err
					}
					b.lit("...")
					if err := b.color(148, 40, "white"); err != nil {
						return js.Value{}, err
					}
					b.lit("\n")
					if err := m.collapse(b, diff, i, 149, 1); err != nil {
						return js.Value{}, err
					}
					skipped = true
				}
				nopCount = 0
			}
			switch {
			case op.StrictEquals(m.r.Number(1)):
				if operator.StrictEquals(m.u.str("partialDeepStrictEqual")) {
					if err := b.color(157, 23, "gray"); err != nil {
						return js.Value{}, err
					}
					m.at(name, 157, 44)
					has, err := m.colors.Get("hasColors")
					if err != nil {
						return js.Value{}, err
					}
					if has.ToBoolean() {
						b.lit(" ")
					} else {
						b.lit("+")
					}
					b.lit(" ")
					if err := b.text(157, 69, value); err != nil {
						return js.Value{}, err
					}
					if err := b.color(157, 78, "white"); err != nil {
						return js.Value{}, err
					}
					b.lit("\n")
				} else {
					if err := b.color(159, 23, "green"); err != nil {
						return js.Value{}, err
					}
					b.lit("+")
					if err := b.color(159, 39, "white"); err != nil {
						return js.Value{}, err
					}
					b.lit(" ")
					if err := b.text(159, 55, value); err != nil {
						return js.Value{}, err
					}
					b.lit("\n")
				}
			case op.StrictEquals(m.r.Number(-1)):
				if err := b.color(162, 21, "red"); err != nil {
					return js.Value{}, err
				}
				b.lit("-")
				if err := b.color(162, 35, "white"); err != nil {
					return js.Value{}, err
				}
				b.lit(" ")
				if err := b.text(162, 51, value); err != nil {
					return js.Value{}, err
				}
				b.lit("\n")
			case op.StrictEquals(nop):
				if nopCount < kNopLinesToCollapse {
					if err := b.color(165, 23, "white"); err != nil {
						return js.Value{}, err
					}
					b.lit("  ")
					if err := b.text(165, 40, value); err != nil {
						return js.Value{}, err
					}
					b.lit("\n")
				}
				nopCount++
			}
		}
		whole, err := m.r.StringFromUnits(b.units)
		if err != nil {
			return js.Value{}, err
		}
		m.at(name, 171, 21)
		trimEnd, err := whole.Get("trimEnd")
		if err != nil {
			return js.Value{}, err
		}
		trimmed, err := m.r.Call(trimEnd, whole)
		if err != nil {
			return js.Value{}, err
		}
		text := &msg{m: m, name: name}
		text.lit("\n")
		if err := text.text(173, 21, trimmed); err != nil {
			return js.Value{}, err
		}
		s, err := m.r.StringFromUnits(text.units)
		if err != nil {
			return js.Value{}, err
		}
		res, err := m.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		if err := res.DefineDataProperty("message", s, true, true, true); err != nil {
			return js.Value{}, err
		}
		return res, res.DefineDataProperty("skipped", m.r.Bool(skipped), true, true, true)
	})
}

// collapse appends `${colors.white}  ${diff[i + back][1]}\n`.
func (m *myersMod) collapse(b *msg, diff js.Value, i int64, line, back int) error {
	if err := b.color(line, 23, "white"); err != nil {
		return err
	}
	b.lit("  ")
	v, err := m.pairAt(b.name, diff, i+int64(back), 1, line, 44, 57)
	if err != nil {
		return err
	}
	if err := b.text(line, 40, v); err != nil {
		return err
	}
	b.lit("\n")
	return nil
}
