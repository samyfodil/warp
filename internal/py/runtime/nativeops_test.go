//go:build arm64 || amd64

package runtime

import (
	"encoding/binary"
	"math"
	"math/big"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyHeader is an arena's header alone, its kind table (mem.HdrPyCounted) filled as the runtime
// fills it, and the kernel table, for a template run without an arena.
func pyHeader() []byte {
	h := make([]byte, mem.HeaderSize)
	binary.LittleEndian.PutUint64(h[mem.HdrJitCore:], jitcore.Table())
	for k := range mem.PyCountedBytes {
		h[mem.HdrPyCounted+k] = model.KindBits(uint64(k))
	}
	return h
}

// opValues is the operands the template tests try: small ints at the edges of the fast paths, floats
// with their signed zeros, infinities and NaN, and kinds the templates hand off.
func opValues(t *testing.T, r *Runtime) []Value {
	vs := []Value{}
	for _, n := range []int64{0, 1, -1, 2, -2, 3, -3, 7, -7, 10, 1 << 31, -(1 << 31), 1<<32 + 1, 3037000499, -3037000499,
		1<<53 - 1, -(1<<53 - 1), 1 << 53, -(1 << 53), 1 << 61, -(1 << 61), model.MaxSmall, model.MinSmall,
		model.MaxSmall - 1, model.MinSmall + 1, 1 << 31 * 3, 62, 63, 64, 100} {
		vs = append(vs, Int(n))
	}
	for _, f := range []float64{0, math.Copysign(0, -1), 1.5, -2.5, 3, 0.1, 1e308, -1e308, 5e-324, math.Inf(1),
		math.Inf(-1), math.NaN(), 1 << 53, -7} {
		vs = append(vs, Float(f))
	}
	s, err := r.newStr("ab")
	if err != nil {
		t.Fatal(err)
	}
	return append(vs, Bool(true), Bool(false), None, s, Value{})
}

func slotBytes(w []byte, i int, v Value) {
	binary.LittleEndian.PutUint64(w[16*i:], v.Kind)
	binary.LittleEndian.PutUint64(w[16*i+8:], v.Payload)
}

func slotOf(w []byte, i int) Value {
	return Value{Kind: binary.LittleEndian.Uint64(w[16*i:]), Payload: binary.LittleEndian.Uint64(w[16*i+8:])}
}

func smallMag(v Value, bound int64) bool {
	n := int64(v.Payload)
	return n > -bound && n < bound
}

// TestPyTemplatesBinary: each arithmetic and comparison template, run on every pair of opValues, either
// writes what the interpreter's step writes (vm.go) or hands off, and it runs natively exactly where it
// covers the operands: two small ints whose result is small, an int or float pair as floats for + - * /,
// two ints or two floats compared. Over a counted value it always hands off.
func TestPyTemplatesBinary(t *testing.T) {
	r := newOpsRuntime(t)
	var vs []Value
	for _, v := range opValues(t, r) {
		if v.Kind != value.KindString { // "ab" * 2**62 is no test of a template
			vs = append(vs, v)
		}
	}
	isNum := func(v Value) bool { return v.Kind == model.KInt || v.Kind == model.KFloat }
	ops := []bytecode.Op{bytecode.OpPyAdd, bytecode.OpPySub, bytecode.OpPyMul, bytecode.OpPyTrueDiv,
		bytecode.OpPyFloorDiv, bytecode.OpPyMod, bytecode.OpPyLt, bytecode.OpPyLe, bytecode.OpPyGt,
		bytecode.OpPyGe, bytecode.OpPyEq, bytecode.OpPyNe, bytecode.OpPyInPlaceAdd, bytecode.OpPyInPlaceSub,
		bytecode.OpPyInPlaceMul, bytecode.OpPyInPlaceTrueDiv, bytecode.OpPyInPlaceFloorDiv, bytecode.OpPyInPlaceMod,
		bytecode.OpPyAnd, bytecode.OpPyOr, bytecode.OpPyXor, bytecode.OpPyLShift, bytecode.OpPyRShift,
		bytecode.OpPyInPlaceAnd, bytecode.OpPyInPlaceOr, bytecode.OpPyInPlaceXor, bytecode.OpPyInPlaceLShift,
		bytecode.OpPyInPlaceRShift}
	window := make([]byte, 16*4)
	natives := 0
	for _, op := range ops {
		compare := op >= bytecode.OpPyLt && op <= bytecode.OpPyNe
		bop, inPlace := bytecode.PyInPlaceBinary[op]
		if !inPlace {
			bop = op
		}
		for i, x := range vs {
			for j, y := range vs {
				if bop == bytecode.OpPyLShift && y.Kind == model.KInt && int64(y.Payload) > 1000 {
					continue // the interpreter would build an int of a billion bits: no test of a template
				}
				var want Value
				var err error
				switch {
				case compare:
					var b bool
					b, err = r.compare(op, x, y)
					want = Bool(b)
				case inPlace:
					want, err = r.inPlace(op, x, y)
				default:
					want, err = r.binary(op, x, y)
				}
				native := false
				// +, -, * and / take a bool for the int of its payload, as int's arithmetic does.
				arith := bop == bytecode.OpPyAdd || bop == bytecode.OpPySub || bop == bytecode.OpPyMul || bop == bytecode.OpPyTrueDiv
				ix, iy := x, y
				if arith {
					ix, iy = boolAsInt(x), boolAsInt(y)
				}
				switch {
				case err != nil:
				case compare:
					// An int beside a float compares natively where a double holds it exactly.
					exact := func(v Value) bool {
						return v.Kind == model.KFloat || v.Kind == model.KInt && int64(v.Payload) > -(1<<53) && int64(v.Payload) <= 1<<53
					}
					native = x.Kind == model.KInt && y.Kind == model.KInt || isNum(x) && isNum(y) && exact(x) && exact(y)
					// == and != of None with None, or of unlike kinds identity decides (not two numbers).
					if op == bytecode.OpPyEq || op == bytecode.OpPyNe {
						byIdentity := func(v Value) bool { return isNum(v) || v.Kind == model.KBool || v.Kind == model.KNone }
						num := func(v Value) bool { return isNum(v) || v.Kind == model.KBool }
						native = native || x.Kind == model.KNone && y.Kind == model.KNone ||
							x.Kind != y.Kind && byIdentity(x) && byIdentity(y) && !(num(x) && num(y))
					}
				case ix.Kind == model.KInt && iy.Kind == model.KInt:
					native = want.Kind == model.KInt
					switch n, k := int64(ix.Payload), int64(iy.Payload); bop {
					case bytecode.OpPyTrueDiv:
						native = smallMag(ix, 1<<53) && smallMag(iy, 1<<53)
					case bytecode.OpPyLShift:
						native = k >= 0 && k <= 62 && n<<k>>k == n && model.IsSmall(n<<k)
					}
				case arith:
					native = isNum(ix) && isNum(iy)
				}
				// Slot c dies at every other pair: a native run unbinds it, a handoff leaves it.
				var deaths []uint16
				if (i+j)%2 == 1 {
					deaths = []uint16{3}
				}
				old := Int(99)
				slotBytes(window, 1, old)
				slotBytes(window, 2, x)
				slotBytes(window, 3, y)
				got := runTemplate(t, op, 1, 2, 3, deaths, window, nil)
				wantY := y
				if got != 0 && deaths != nil {
					wantY = Value{}
				}
				if slotOf(window, 2) != x || slotOf(window, 3) != wantY {
					t.Fatalf("%v %v %v: operands %v %v after exit %d", op, x, y, slotOf(window, 2), slotOf(window, 3), got)
				}
				switch {
				case got == 0 && native:
					t.Errorf("%v %#x %#x: handed off, want %#x natively", op, x, y, want)
				case got == 0:
					if slotOf(window, 1) != old {
						t.Errorf("%v %#x %#x: handed off after writing %#x", op, x, y, slotOf(window, 1))
					}
				case got != 1:
					t.Errorf("%v %#x %#x: exit %d", op, x, y, got)
				case !native:
					t.Errorf("%v %#x %#x: ran natively to %#x, want a handoff (interpreter %#x, %v)", op, x, y,
						slotOf(window, 1), want, err)
				case slotOf(window, 1) != want:
					t.Errorf("%v %#x %#x: %#x, want %#x", op, x, y, slotOf(window, 1), want)
				default:
					natives++
				}
			}
		}
		for _, held := range []Value{{Kind: model.KList, Payload: 64}, {Kind: value.KindObject, Payload: 64}, {Kind: model.KTuple, Payload: 64}, {Kind: model.KType, Payload: 1}} {
			slotBytes(window, 1, held)
			slotBytes(window, 2, Int(1))
			slotBytes(window, 3, Int(2))
			if got := runTemplate(t, op, 1, 2, 3, nil, window, nil); got != 0 || slotOf(window, 1) != held {
				t.Errorf("%v over %#x: exit %d, slot %#x: want a handoff", op, held, got, slotOf(window, 1))
			}
		}
	}
	if natives == 0 {
		t.Fatal("no template ran natively")
	}
}

// TestPyTemplatesTruth: the conditional jumps, not and the unbound-local check follow the interpreter's
// truth natively for unbound, None, bools, ints, floats (NaN is true), strs, lists and tuples (a dying
// one is counted: it hands off), and hand off for the rest.
func TestPyTemplatesTruth(t *testing.T) {
	r := newOpsRuntime(t)
	window := make([]byte, 16*4)
	vs := opValues(t, r)
	for _, n := range []int{0, 1, 3} {
		l, _ := r.newList(make([]Value, n))
		tu, _ := r.newTuple(make([]Value, n))
		vs = append(vs, l, tu)
	}
	empty, _ := r.newList(nil)
	r.listAppend(mem.Ref(empty.Payload), Int(1))
	r.setListLen(mem.Ref(empty.Payload), 0) // emptied, its capacity kept
	vs = append(vs, empty)
	none, _ := r.newStr("")
	vs = append(vs, none)
	arena := r.m.Bytes()
	for _, x := range vs {
		truth, err := r.truth(x)
		if err != nil {
			t.Fatal(err)
		}
		seq := x.Kind == model.KList || x.Kind == model.KTuple
		native := x.Kind == model.KUnbound || x.Kind == model.KNone || x.Kind == model.KBool || x.Kind == model.KInt ||
			x.Kind == model.KFloat || x.Kind == value.KindString || seq
		for _, when := range []bool{true, false} {
			op := bytecode.OpPyJumpIfFalse
			if when {
				op = bytecode.OpPyJumpIfTrue
			}
			for _, deaths := range [][]uint16{nil, {2}} {
				slotBytes(window, 2, x)
				got := runTemplate(t, op, 0, 2, 0, deaths, window, arena)
				want, slot := uint64(1), x
				if truth == when {
					want = 2
				}
				if deaths != nil {
					slot = Value{}
				}
				if !native || seq && deaths != nil && countOf(r, x) >= 0 { // a dying counted list or tuple
					want, slot = 0, x
				}
				if got != want || slotOf(window, 2) != slot {
					t.Errorf("%v %#x deaths %v: exit %d, slot %#x: want %d, %#x", op, x, deaths, got,
						slotOf(window, 2), want, slot)
				}
			}
		}
		slotBytes(window, 1, None)
		slotBytes(window, 2, x)
		got := runTemplate(t, bytecode.OpPyNot, 1, 2, 0, nil, window, arena)
		switch {
		case !native && (got != 0 || slotOf(window, 1) != None):
			t.Errorf("not %#x: exit %d, slot %#x: want a handoff", x, got, slotOf(window, 1))
		case native && (got != 1 || slotOf(window, 1) != Bool(!truth)):
			t.Errorf("not %#x: exit %d, slot %#x: want %#x", x, got, slotOf(window, 1), Bool(!truth))
		}
		want := uint64(1)
		if x.Kind == model.KUnbound {
			want = 0
		}
		if got := runTemplate(t, bytecode.OpPyCheckBound, 2, 0, 0, nil, window, arena); got != want {
			t.Errorf("check bound %#x: exit %d, want %d", x, got, want)
		}
	}
}

// TestUncountedKinds: model.UncountedKinds, the kinds machine code writes over without counts, are the
// kinds below 64 counted calls uncounted.
func TestUncountedKinds(t *testing.T) {
	for k := range uint64(64) {
		_, isCounted := counted(Value{Kind: k, Payload: 64})
		if uncounted := model.UncountedKinds>>k&1 != 0; uncounted && isCounted {
			t.Errorf("kind %#x is in model.UncountedKinds but counted", k)
		}
	}
}

// TestPyTemplatesDeaths: a template lets go of its instruction's deaths as the interpreter's loop does,
// unbinding each, when they hold uncounted values; with a counted one it runs the instruction and
// leaves the deaths to Go at an owed exit, or a jump, which goes on at one of two instructions, hands
// the instruction off untouched.
func TestPyTemplatesDeaths(t *testing.T) {
	window := make([]byte, 16*6)
	list := Value{Kind: model.KList, Payload: 64}
	for _, c := range []struct {
		name   string
		op     bytecode.Op
		a, b   uint16
		deaths []uint16
		held   Value // slot 4's
		exit   uint64
		want   []Value // slots 0 to 4 after
	}{
		{"add, other int dies", bytecode.OpPyAdd, 1, 2, []uint16{4}, Int(9), 1,
			[]Value{Int(1), Int(5), Int(2), Int(3), {}}},
		{"add, result dies", bytecode.OpPyAdd, 1, 2, []uint16{1}, Int(9), 1,
			[]Value{Int(1), {}, Int(2), Int(3), Int(9)}},
		{"add, a list dies", bytecode.OpPyAdd, 1, 2, []uint16{4}, list, owedExit,
			[]Value{Int(1), Int(5), Int(2), Int(3), list}},
		{"lt, both operands die", bytecode.OpPyLt, 1, 2, []uint16{2, 3}, Int(9), 1,
			[]Value{Int(1), Bool(true), {}, {}, Int(9)}},
		{"jump, a list dies", bytecode.OpPyJumpIfFalse, 0, 2, []uint16{2, 4}, list, 0,
			[]Value{Int(1), Int(0), Int(2), Int(3), list}},
		{"check bound, an int dies", bytecode.OpPyCheckBound, 2, 0, []uint16{4}, Int(9), 1,
			[]Value{Int(1), Int(0), Int(2), Int(3), {}}},
		{"check bound, a list dies", bytecode.OpPyCheckBound, 2, 0, []uint16{4}, list, owedExit,
			[]Value{Int(1), Int(0), Int(2), Int(3), list}},
	} {
		for i, v := range []Value{Int(1), Int(0), Int(2), Int(3), c.held} {
			slotBytes(window, i, v)
		}
		got := runTemplate(t, c.op, c.a, c.b, 3, c.deaths, window, nil)
		if got != c.exit {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.exit)
		}
		for i, v := range c.want {
			if slotOf(window, i) != v {
				t.Errorf("%s: slot %d %#x, want %#x", c.name, i, slotOf(window, i), v)
			}
		}
	}
}

// countOf is v's reference count, -1 for an uncounted value or an immortal object.
func countOf(r *Runtime, v Value) int {
	if n, ok := r.refCount(v); ok {
		return int(n)
	}
	return -1
}

// TestPyTemplatesItems: a list's or a tuple's item at a small int index (negative from the end) runs
// natively, the element counted one reference more as the interpreter's slot write counts it; a list
// item stored counts the new value up and the old one down as setSlot does. Anything else hands off
// untouched: another container or index, an index out of range, an old element whose count would
// reach zero, a dead new value.
func TestPyTemplatesItems(t *testing.T) {
	r := newOpsRuntime(t)
	inner, err := r.newList([]Value{Int(1)})
	if err != nil {
		t.Fatal(err)
	}
	pair, _ := r.newTuple([]Value{Int(5), Float(2.5)})
	immortal, _ := r.newTuple([]Value{None})
	*r.m.CellPrefixWord(mem.Ref(immortal.Payload)) |= rcImmortal
	str, _ := r.newStr("x")
	elems := []Value{Int(7), str, Float(1.5), None, inner, pair, immortal, Bool(true)}
	list, _ := r.newList(elems)
	tuple, _ := r.newTuple(elems)
	window := make([]byte, 16*5)
	arena := r.m.Bytes()
	for _, seq := range []Value{list, tuple, str, None} {
		for i := int64(-10); i <= 10; i++ {
			for _, key := range []Value{Int(i), Bool(i == 1), Float(float64(i))} {
				want, err := r.getItem(seq, key)
				native := err == nil && key.Kind == model.KInt && (seq.Kind == model.KList || seq.Kind == model.KTuple || seq.Kind == value.KindString)
				before := countOf(r, want)
				slotBytes(window, 1, Int(0))
				slotBytes(window, 2, seq)
				slotBytes(window, 3, key)
				got := runTemplate(t, bytecode.OpPyGetItem, 1, 2, 3, nil, window, arena)
				switch {
				case !native && (got != 0 || slotOf(window, 1) != Int(0)):
					t.Errorf("%#x[%#x]: exit %d, slot %#x: want a handoff", seq, key, got, slotOf(window, 1))
				case native && seq.Kind == value.KindString:
					// A str's item is a fresh str of its one character.
					if got != 1 || slotOf(window, 1).Kind != value.KindString || r.str(slotOf(window, 1)) != r.str(want) {
						t.Errorf("%#x[%#x]: exit %d, slot %#x: want %q", seq, key, got, slotOf(window, 1), r.str(want))
					}
				case native && (got != 1 || slotOf(window, 1) != want):
					t.Errorf("%#x[%#x]: exit %d, slot %#x: want %#x", seq, key, got, slotOf(window, 1), want)
				case native && before >= 0 && countOf(r, want) != before+1:
					t.Errorf("%#x[%#x]: count %d, want %d", seq, key, countOf(r, want), before+1)
				case native:
					r.decRef(want)
				}
			}
		}
	}
	// Over a counted destination, the item counts the old value one fewer; a result that dies at once
	// hands off.
	before := countOf(r, inner)
	slotBytes(window, 1, inner)
	slotBytes(window, 2, list)
	slotBytes(window, 3, Int(5))
	if got := runTemplate(t, bytecode.OpPyGetItem, 1, 2, 3, []uint16{1}, window, arena); got != 0 || slotOf(window, 1) != inner {
		t.Errorf("an item that dies at once: exit %d: want a handoff", got)
	}
	if got := runTemplate(t, bytecode.OpPyGetItem, 1, 2, 3, nil, window, arena); got != 1 || slotOf(window, 1) != pair ||
		countOf(r, inner) != before-1 {
		t.Errorf("item over a list: exit %d, slot %#x, old count %d: want %#x, %d", got, slotOf(window, 1), countOf(r, inner),
			pair, before-1)
	}
	r.incRef(inner)
	r.decRef(pair)

	lonely, _ := r.newList(nil)
	target, _ := r.newList([]Value{Int(1), inner, immortal, lonely, Float(2)})
	r.decRef(lonely) // only target holds it now: storing over it would free it
	arena = r.m.Bytes()
	for i := int64(-6); i <= 6; i++ {
		for _, v := range []Value{Int(9), pair, immortal, str, inner} {
			old, err := r.getItem(target, Int(i))
			native := err == nil && (countOf(r, old) == -1 || countOf(r, old) >= 2)
			beforeOld, beforeNew := countOf(r, old), countOf(r, v)
			slotBytes(window, 1, target)
			slotBytes(window, 2, Int(i))
			slotBytes(window, 3, v)
			got := runTemplate(t, bytecode.OpPySetItem, 1, 2, 3, nil, window, arena)
			now, _ := r.getItem(target, Int(i))
			switch {
			case !native && (got != 0 || now != old || countOf(r, old) != beforeOld || countOf(r, v) != beforeNew):
				t.Errorf("target[%d] = %#x: exit %d: want a handoff, nothing changed", i, v, got)
			case native && (got != 1 || now != v):
				t.Errorf("target[%d] = %#x: exit %d, item %#x", i, v, got, now)
			case native && old != v && ((beforeOld >= 0 && countOf(r, old) != beforeOld-1) ||
				(beforeNew >= 0 && countOf(r, v) != beforeNew+1)):
				t.Errorf("target[%d] = %#x: counts old %d new %d, want %d %d", i, v, countOf(r, old), countOf(r, v),
					beforeOld-1, beforeNew+1)
			case native && old == v && countOf(r, v) != beforeNew:
				t.Errorf("target[%d] = itself: count %d, want %d", i, countOf(r, v), beforeNew)
			case native:
				if err := r.setItem(target, Int(i), old); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	// A dead new value hands off: incRef revives it.
	w := r.m.CellPrefixWord(mem.Ref(pair.Payload))
	saved := *w
	*w |= rcDead
	slotBytes(window, 1, target)
	slotBytes(window, 2, Int(0))
	slotBytes(window, 3, pair)
	if got := runTemplate(t, bytecode.OpPySetItem, 1, 2, 3, nil, window, arena); got != 0 || *w != saved|rcDead {
		t.Errorf("storing a dead value: exit %d: want a handoff", got)
	}
	*w = saved
}

// TestCountedKinds: model.CountedLow and model.CountedHigh, the kinds machine code counts, are the
// kinds counted counts.
func TestCountedKinds(t *testing.T) {
	for k := range uint64(256) {
		_, isCounted := counted(Value{Kind: k, Payload: 64})
		var inMask bool
		switch {
		case k < 64:
			inMask = model.CountedLow>>k&1 != 0
		case k >= 0x80 && k < 0xC0:
			inMask = model.CountedHigh>>(k-0x80)&1 != 0
		}
		if inMask != isCounted {
			t.Errorf("kind %#x: in the masks %v, counted %v", k, inMask, isCounted)
		}
	}
}

// TestPyTemplatesIs: is runs natively on any two values, the interpreter's comparison of kind and
// payload.
func TestPyTemplatesIs(t *testing.T) {
	r := newOpsRuntime(t)
	inner, _ := r.newList(nil)
	other, _ := r.newList(nil)
	vs := append(opValues(t, r), inner, other, Value{Kind: model.KType, Payload: 3})
	window := make([]byte, 16*4)
	for _, x := range vs {
		for _, y := range vs {
			slotBytes(window, 1, None)
			slotBytes(window, 2, x)
			slotBytes(window, 3, y)
			if got := runTemplate(t, bytecode.OpPyIs, 1, 2, 3, nil, window, nil); got != 1 || slotOf(window, 1) != Bool(x == y) {
				t.Errorf("%#x is %#x: exit %d, slot %#x", x, y, got, slotOf(window, 1))
			}
		}
	}
}

// TestPyTemplatesForIter: a forward iterator over a list, a tuple or a range of small ints steps
// natively as next steps it, element, counts and position, the list growing while it runs included, and
// exits to the branch target at the end; the target's old value, counted, is counted one fewer. A str
// iterator, a range of big ints and a target that dies at once hand off.
func TestPyTemplatesForIter(t *testing.T) {
	r := newOpsRuntime(t)
	inner, _ := r.newList([]Value{Int(1)})
	str, _ := r.newStr("ab")
	elems := []Value{Int(7), str, Float(1.5), None, inner, Bool(true)}
	list, _ := r.newList(elems)
	tuple, _ := r.newTuple(elems)
	seqs := []Value{list, tuple, str}
	for _, args := range [][]Value{{Int(3)}, {Int(0), Int(10), Int(3)}, {Int(10), Int(0), Int(-3)}, {Int(5), Int(5)},
		{Int(-7), Int(-1), Int(-2)}, {Int(model.MinSmall), Int(model.MaxSmall), Int(1 << 61)}} {
		rng, err := r.call(typeValue(tyRange), args)
		if err != nil {
			t.Fatal(err)
		}
		seqs = append(seqs, rng)
	}
	huge, err := r.newBig(new(big.Int).Lsh(big.NewInt(1), 70))
	if err != nil {
		t.Fatal(err)
	}
	bigRange, err := r.call(typeValue(tyRange), []Value{huge})
	if err != nil {
		t.Fatal(err)
	}
	seqs = append(seqs, bigRange)
	window := make([]byte, 16*4)
	for _, seq := range seqs {
		a, err := r.getIter(seq)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := r.getIter(seq)
		handoff := seq.Kind == model.KRange && r.isBigRange(seq)
		grown := false
		for step := 0; step < 10; step++ {
			// A range step whose start+pos*step leaves int64 hands off; the interpreter takes it.
			overflow := false
			if seq.Kind == model.KRange && !handoff {
				start, _, by, _ := r.rangeOf(seq)
				p := new(big.Int).Mul(big.NewInt(r.intField(mem.Ref(a.Payload), 1)), big.NewInt(by))
				overflow = !p.IsInt64() || !p.Add(p, big.NewInt(start)).IsInt64()
			}
			want, ok, err := r.next(b)
			if err != nil {
				t.Fatal(err)
			}
			if overflow {
				slotBytes(window, 2, a)
				slotBytes(window, 3, Int(0))
				if got := runTemplate(t, bytecode.OpPyForIter, 0, 2, 3, nil, window, r.m.Bytes()); got != 0 {
					t.Fatalf("%#x step %d: exit %d past int64: want a handoff", seq, step, got)
				}
				if _, _, err := r.next(a); err != nil {
					t.Fatal(err)
				}
				if !ok {
					break
				}
				continue
			}
			// At odd steps the target holds a counted value, which the step lets go of.
			old := Int(0)
			if step%2 == 1 {
				old = inner
			}
			before, beforeOld := countOf(r, want), countOf(r, inner)
			arena := r.m.Bytes()
			slotBytes(window, 2, a)
			slotBytes(window, 3, old)
			for _, deaths := range [][]uint16{{3}, nil} {
				got := runTemplate(t, bytecode.OpPyForIter, 0, 2, 3, deaths, window, arena)
				// A str's step makes a fresh str of its character, as Go's does: equal to Go's.
				cur := slotOf(window, 3)
				fresh := seq.Kind == value.KindString
				same := cur == want || fresh && cur.Kind == value.KindString && r.str(cur) == r.str(want)
				switch {
				case (handoff || deaths != nil) && (got != 0 || slotOf(window, 3) != old):
					t.Fatalf("%#x step %d deaths %v: exit %d: want a handoff", seq, step, deaths, got)
				case handoff || deaths != nil:
				case !ok && got != 2:
					t.Fatalf("%#x step %d: exit %d, want the end", seq, step, got)
				case ok && (got != 1 || !same):
					t.Fatalf("%#x step %d: exit %d, slot %#x, want %#x", seq, step, got, slotOf(window, 3), want)
				case ok && !fresh && before >= 0 && want != old && countOf(r, want) != before+1:
					t.Fatalf("%#x step %d: count %d, want %d", seq, step, countOf(r, want), before+1)
				case ok && old == inner && want != old && countOf(r, inner) != beforeOld-1:
					t.Fatalf("%#x step %d: the old target's count %d, want %d", seq, step, countOf(r, inner), beforeOld-1)
				}
			}
			if handoff {
				break
			}
			if ok {
				r.decRef(want)
				if old == inner {
					r.incRef(inner)
				}
			}
			if pa, pb := r.intField(mem.Ref(a.Payload), 1), r.intField(mem.Ref(b.Payload), 1); pa != pb {
				t.Fatalf("%#x step %d: position %d, want %d", seq, step, pa, pb)
			}
			if !ok {
				break
			}
			if step == 2 && seq == list && !grown {
				grown = true
				if err := r.listAppend(mem.Ref(list.Payload), Int(42)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// TestPyTemplatesListAppend: appending to a list with room runs natively as listAppend does, the value
// counted one reference more and the length one more (a dying value's death takes it back); a full
// list grows in list.append's kernel, and another container hands off untouched.
func TestPyTemplatesListAppend(t *testing.T) {
	r := newOpsRuntime(t)
	inner, _ := r.newList(nil)
	immortal, _ := r.newTuple(nil)
	*r.m.CellPrefixWord(mem.Ref(immortal.Payload)) |= rcImmortal
	list, _ := r.newList(nil) // room for 4
	tuple, _ := r.newTuple(nil)
	window := make([]byte, 16*4)
	arena := r.m.Bytes()
	var want []Value
	grew := false
	for i, v := range []Value{Int(3), inner, Float(2), immortal, Int(9)} {
		grew = grew || r.listLen(mem.Ref(list.Payload)) == int(r.m.ReadU32(r.listItems(mem.Ref(list.Payload)), value.ElemCapOff))
		before := countOf(r, v)
		slotBytes(window, 1, list)
		slotBytes(window, 2, v)
		got := runTemplate(t, bytecode.OpPyListAppend, 1, 2, 0, nil, window, arena)
		switch {
		case got != 1:
			t.Fatalf("append %d: exit %d", i, got)
		case before >= 0 && countOf(r, v) != before+1:
			t.Fatalf("append %d: count %d, want %d", i, countOf(r, v), before+1)
		}
		want = append(want, v)
	}
	got, err := r.items(list)
	if err != nil {
		t.Fatal(err)
	}
	if !grew || !slices.Equal(got, want) {
		t.Fatalf("list %#x, want %#x, grown %v", got, want, grew)
	}
	slotBytes(window, 1, tuple)
	slotBytes(window, 2, Int(1))
	if got := runTemplate(t, bytecode.OpPyListAppend, 1, 2, 0, nil, window, arena); got != 0 {
		t.Errorf("append to a tuple: exit %d, want a handoff", got)
	}
	short, _ := r.newList(nil)
	slotBytes(window, 1, short)
	slotBytes(window, 2, inner)
	before := countOf(r, inner)
	if got := runTemplate(t, bytecode.OpPyListAppend, 1, 2, 0, []uint16{2}, window, arena); got != 1 ||
		r.listLen(mem.Ref(short.Payload)) != 1 || countOf(r, inner) != before || slotOf(window, 2) != (Value{}) {
		t.Errorf("append of a dying list: exit %d: want it appended, its count kept, the slot unbound", got)
	}
	slotBytes(window, 2, Int(4))
	if got := runTemplate(t, bytecode.OpPyListAppend, 1, 2, 0, []uint16{2}, window, arena); got != 1 ||
		slotOf(window, 2) != (Value{}) || r.listLen(mem.Ref(short.Payload)) != 2 {
		t.Errorf("append of a dying int: exit %d, slot %#x", got, slotOf(window, 2))
	}
}

// TestPyTemplatesUnpack: a list or a tuple of exactly 2 to 6 elements unpacks natively into uncounted
// targets, each element counted one reference more (twice for one that is there twice); a wrong length,
// a counted or dying target, a dying source and a dead element hand off with nothing changed.
func TestPyTemplatesUnpack(t *testing.T) {
	r := newOpsRuntime(t)
	inner, _ := r.newList(nil)
	immortal, _ := r.newTuple(nil)
	*r.m.CellPrefixWord(mem.Ref(immortal.Payload)) |= rcImmortal
	var srcs []Value
	for _, xs := range [][]Value{{Int(1), Float(2)}, {inner, immortal}, {inner, inner, Int(3)}, {Int(1)},
		{Int(1), Int(2), Int(3), Int(4)}, {None, inner, Bool(true)}, {inner, Int(1), inner, Float(3), immortal},
		{Int(1), Int(2), Int(3), inner, Int(5), Int(6)}, {Int(1), Int(2), Int(3), Int(4), Int(5), Int(6), Int(7)}} {
		l, _ := r.newList(xs)
		tu, _ := r.newTuple(xs)
		srcs = append(srcs, l, tu)
	}
	window := make([]byte, 16*10)
	arena := r.m.Bytes()
	for _, src := range srcs {
		for _, n := range []uint16{2, 3, 4, 5, 6} {
			for _, c := range []struct {
				deaths []uint16
				target Value
			}{{nil, Int(0)}, {nil, inner}, {[]uint16{2}, Int(0)}, {[]uint16{1}, Int(0)}} {
				mark := len(r.roots)
				xs, _ := r.items(src)
				r.dropRoots(mark)
				before := countOf(r, inner)
				slotBytes(window, 1, src)
				for i := range 6 {
					slotBytes(window, 2+i, c.target)
				}
				got := runTemplate(t, bytecode.OpPyUnpack, 2, 1, n, c.deaths, window, arena)
				// A dying source holding its last reference is left to Go at an owed exit.
				owes := slices.Equal(c.deaths, []uint16{1}) && countOf(r, src) == 1
				native := len(xs) == int(n) && c.target == Int(0) && (c.deaths == nil || owes)
				if !native {
					if got != 0 || countOf(r, inner) != before || slotOf(window, 2) != c.target {
						t.Errorf("%#x into %d, %v, target %#x: exit %d: want a handoff", src, n, c.deaths, c.target, got)
					}
					continue
				}
				occ := 0
				for i, x := range xs {
					if slotOf(window, 2+i) != x {
						t.Errorf("%#x into %d: slot %d %#x, want %#x", src, n, 2+i, slotOf(window, 2+i), x)
					}
					if x == inner {
						occ++
					}
				}
				want := uint64(1)
				if owes {
					want = owedExit
					if slotOf(window, 1) != src {
						t.Errorf("%#x into %d: the dying source %#x, want it left for Go", src, n, slotOf(window, 1))
					}
				}
				if got != want || countOf(r, inner) != before+occ {
					t.Errorf("%#x into %d: exit %d, count %d, want exit %d, count %d", src, n, got, countOf(r, inner), want, before+occ)
				}
				for range occ {
					r.decRef(inner)
				}
			}
		}
	}
	dead, _ := r.newList(nil)
	pair, _ := r.newTuple([]Value{inner, dead})
	w := r.m.CellPrefixWord(mem.Ref(dead.Payload))
	*w |= rcDead
	before := countOf(r, inner)
	slotBytes(window, 1, pair)
	slotBytes(window, 2, Int(0))
	slotBytes(window, 3, Int(0))
	if got := runTemplate(t, bytecode.OpPyUnpack, 2, 1, 2, nil, window, arena); got != 0 || countOf(r, inner) != before {
		t.Errorf("unpacking a dead element: exit %d, count %d (was %d): want a handoff", got, countOf(r, inner), before)
	}
	*w &^= rcDead
}

// TestPyTemplatesUnary: -, + and ~ run natively on small ints and - and + on floats, as neg, unaryPos
// and invert step them, and hand off for -model.MinSmall, bools and the rest.
func TestPyTemplatesUnary(t *testing.T) {
	r := newOpsRuntime(t)
	window := make([]byte, 16*4)
	for _, x := range opValues(t, r) {
		for _, op := range []bytecode.Op{bytecode.OpPyNeg, bytecode.OpPyPos, bytecode.OpPyInvert} {
			var want Value
			var err error
			native := false
			switch op {
			case bytecode.OpPyNeg:
				want, err = r.neg(x)
				native = x.Kind == model.KInt && int64(x.Payload) != model.MinSmall || x.Kind == model.KFloat
			case bytecode.OpPyPos:
				want, err = r.unaryPos(x)
				native = x.Kind == model.KInt || x.Kind == model.KFloat
			case bytecode.OpPyInvert:
				want, err = r.invert(x)
				native = x.Kind == model.KInt
			}
			slotBytes(window, 1, None)
			slotBytes(window, 2, x)
			got := runTemplate(t, op, 1, 2, 0, nil, window, nil)
			switch {
			case !native && (got != 0 || slotOf(window, 1) != None):
				t.Errorf("%v %#x: exit %d, slot %#x: want a handoff", op, x, got, slotOf(window, 1))
			case native && (err != nil || got != 1 || slotOf(window, 1) != want):
				t.Errorf("%v %#x: exit %d, slot %#x: want %#x (%v)", op, x, got, slotOf(window, 1), want, err)
			}
		}
	}
}

// TestPyTemplatesCountedDeaths: a counted death is counted one fewer and unbound, as the interpreter's
// loop lets go of it, where that leaves its object alive with every other reference the instruction
// lets go of; with a death that would free it the template runs the instruction and leaves the deaths
// to Go at an owed exit, or a jump hands the instruction off untouched.
func TestPyTemplatesCountedDeaths(t *testing.T) {
	r := newOpsRuntime(t)
	shared, _ := r.newList([]Value{Int(1), Int(2)})
	r.incRef(shared) // held twice: once by its root, once more
	lonely, _ := r.newList([]Value{Int(1), Int(2)})
	immortal, _ := r.newTuple([]Value{Int(1), Int(2)})
	*r.m.CellPrefixWord(mem.Ref(immortal.Payload)) |= rcImmortal
	window := make([]byte, 16*6)
	arena := r.m.Bytes()
	for _, c := range []struct {
		name   string
		op     bytecode.Op
		a, b   uint16
		c      uint16
		deaths []uint16
		held   Value // slot 4's
		exit   uint64
		drop   int // the count change of held
	}{
		{"is, a shared list dies", bytecode.OpPyIs, 1, 4, 2, []uint16{4}, shared, 1, -1},
		{"is, a lonely list dies", bytecode.OpPyIs, 1, 4, 2, []uint16{4}, lonely, owedExit, 0},
		{"is, an immortal tuple dies", bytecode.OpPyIs, 1, 4, 2, []uint16{4}, immortal, 1, 0},
		{"item of a dying shared list", bytecode.OpPyGetItem, 1, 4, 3, []uint16{4}, shared, 1, -1},
		{"item of a dying lonely list", bytecode.OpPyGetItem, 1, 4, 3, []uint16{4}, lonely, owedExit, 0},
		{"unpack of a dying shared list", bytecode.OpPyUnpack, 1, 4, 2, []uint16{4}, shared, 1, -1},
		{"jump, a shared list dies beside", bytecode.OpPyJumpIfFalse, 0, 3, 0, []uint16{3, 4}, shared, 2, -1},
	} {
		before := countOf(r, c.held)
		for i, v := range []Value{Int(1), Int(0), Int(2), Int(0), c.held, Int(0)} {
			slotBytes(window, i, v)
		}
		got := runTemplate(t, c.op, c.a, c.b, c.c, c.deaths, window, arena)
		if got != c.exit {
			t.Errorf("%s: exit %d, want %d", c.name, got, c.exit)
		}
		if after := countOf(r, c.held); before >= 0 && after != before+c.drop {
			t.Errorf("%s: count %d, want %d", c.name, after, before+c.drop)
		}
		released := got != 0 && got != owedExit
		if released && slotOf(window, 4) != (Value{}) {
			t.Errorf("%s: the death's slot %#x, want unbound", c.name, slotOf(window, 4))
		}
		if !released && slotOf(window, 4) != c.held {
			t.Errorf("%s: exit %d after changing slot 4 to %#x", c.name, got, slotOf(window, 4))
		}
		if released && c.drop != 0 {
			r.incRef(c.held)
		}
		if c.op == bytecode.OpPyGetItem && got != 0 || c.op == bytecode.OpPyUnpack && got != 0 {
			for i := 1; i <= 2; i++ {
				r.decRef(slotOf(window, i))
			}
		}
	}
}

func boolAsInt(v Value) Value {
	if v.Kind == model.KBool {
		return Int(int64(v.Payload))
	}
	return v
}
